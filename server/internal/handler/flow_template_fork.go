package handler

import (
	"cmp"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/catalog"
	"github.com/TuPK/multica/server/internal/issueworkflow"
	"github.com/TuPK/multica/server/internal/logger"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// Installing a schema 2 flow of the catalog on a squad. The client names the flow and who has
// which role; the document itself is always the server's own.

// flowTemplateSource is the generated flows.json; a test replaces it.
var flowTemplateSource = catalog.FlowsJSON

type flowTemplate struct {
	ID   string          `json:"id"`
	Rev  string          `json:"rev"`
	Name string          `json:"name"`
	Auto bool            `json:"auto"`
	Doc  json.RawMessage `json:"doc"`
}

func findFlowTemplate(ref string) (flowTemplate, bool) {
	var all map[string]flowTemplate
	if json.Unmarshal(flowTemplateSource(), &all) != nil {
		return flowTemplate{}, false
	}
	id, rev, _ := strings.Cut(ref, "@")
	t, ok := all[id]
	return t, ok && t.Rev == rev && len(t.Doc) > 0
}

type installFlowTemplateRequest struct {
	TemplateRef string `json:"template_ref"`
	// Agents is who has each role of the flow: role key to agent id.
	Agents map[string]string `json:"agents"`
}

// InstallFlowTemplate answers 201 with the workflow it made, or 200 with the one the squad
// already has from the same revision and the same agents.
func (h *Handler) InstallFlowTemplate(w http.ResponseWriter, r *http.Request) {
	workspaceID := workspaceIDFromURL(r, "workspaceId")
	member, ok := h.requireWorkspaceMember(w, r, workspaceID, "workspace not found")
	if !ok {
		return
	}
	if h.refuseFlowAgent(w, r, member, workspaceID, "flow_workflow_forbidden", "an agent does not install a workflow") {
		return
	}
	if !isWorkspaceAdmin(member) {
		writeErrorCode(w, http.StatusForbidden, "flow_workflow_forbidden", "only workspace admins can create a workflow that runs on a flow")
		return
	}
	squad, _, ok := h.loadSquadInWorkspace(w, r)
	if !ok {
		return
	}
	if squad.ArchivedAt.Valid {
		writeError(w, http.StatusConflict, "squad is archived")
		return
	}
	a := flowAuthoring{member: member, squad: squad, workspaceID: workspaceID, wsUUID: squad.WorkspaceID}
	var req installFlowTemplateRequest
	if !decodeFlowBody(w, r, &req) {
		return
	}
	template, ok := findFlowTemplate(req.TemplateRef)
	if !ok {
		writeErrorCode(w, http.StatusNotFound, "flow_template_unknown", "this server has no such flow; update the app or the server so both have the same catalog")
		return
	}
	doc, issues := issueworkflow.ParseFlowDoc(template.Doc)
	if len(issues) > 0 {
		flowRejectJSON(w, http.StatusUnprocessableEntity, "flow_template_invalid", "the flow of the catalog has errors", map[string]any{"issues": issues})
		return
	}
	for i, role := range doc.Roles {
		if role.Kind != issueworkflow.RoleKindAgent {
			continue
		}
		agentID := req.Agents[role.Key]
		if agentID == "" {
			writeErrorCode(w, http.StatusBadRequest, "flow_template_role_missing", fmt.Sprintf("no agent for role %q", role.Key))
			return
		}
		doc.Roles[i].Bind = &issueworkflow.RoleBind{AgentIDs: []string{agentID}}
	}

	ctx := r.Context()
	tx, err := h.TxStarter.Begin(ctx)
	if err != nil {
		writeFlowError(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	qtx := h.Queries.WithTx(tx)
	if err := qtx.LockIssueStatusCatalog(ctx, a.wsUUID); err != nil {
		writeFlowError(w, r, err)
		return
	}
	rows, err := qtx.ListIssueWorkflows(ctx, a.wsUUID)
	if err != nil {
		writeFlowError(w, r, err)
		return
	}
	taken := map[string]bool{}
	for _, row := range rows {
		taken[strings.ToLower(row.Name)] = true
		if row.TemplateRef.String == req.TemplateRef && row.SquadID == squad.ID && maps.Equal(flowRowAgents(row), docAgents(doc)) {
			h.writeIssueWorkflow(w, r, http.StatusOK, row)
			return
		}
	}

	// Default keeps the statuses the workspace had before this flow adds its own.
	if _, err := issueworkflow.EnsureDefault(ctx, qtx, a.wsUUID); err != nil {
		writeFlowError(w, r, err)
		return
	}
	createdStatuses, status, code, msg := h.resolveDocStatuses(r, qtx, a, &doc, true)
	if status != 0 {
		writeErrorCode(w, status, code, msg)
		return
	}
	vctx, err := h.flowValidateContext(ctx, qtx, a, true)
	if err != nil {
		writeFlowError(w, r, err)
		return
	}
	if issues := issueworkflow.ValidateFlowDoc(doc, vctx); issueworkflow.HasErrors(issues) {
		flowRejectJSON(w, http.StatusUnprocessableEntity, "flow_workflow_invalid", "the flow does not fit the squad", map[string]any{"issues": issues})
		return
	}
	flowConfig, err := json.Marshal(doc)
	if err != nil {
		writeFlowError(w, r, err)
		return
	}
	steps, err := docStatusSteps(doc)
	if err != nil {
		writeFlowError(w, r, err)
		return
	}
	row, err := qtx.CreateIssueWorkflow(ctx, db.CreateIssueWorkflowParams{
		WorkspaceID: a.wsUUID, Name: flowTemplateRowName(template, squad.Name, taken), InitialStatusKey: issueworkflow.StartStatus,
		Steps: steps, OwnerID: member.UserID, SquadID: squad.ID, FlowConfig: flowConfig,
		TemplateRef: pgtype.Text{String: req.TemplateRef, Valid: true},
	})
	if err == nil && template.Auto {
		row, err = qtx.SetIssueWorkflowFlowAuto(ctx, db.SetIssueWorkflowFlowAutoParams{FlowAuto: true, ID: row.ID, WorkspaceID: a.wsUUID})
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		if isUniqueViolation(err) {
			writeErrorCode(w, http.StatusConflict, "workflow_name_taken", "a workflow with this name already exists")
			return
		}
		slog.Warn("install flow template failed", append(logger.RequestAttrs(r), "error", err)...)
		writeFlowError(w, r, err)
		return
	}
	if len(createdStatuses) > 0 {
		h.publishIssueStatusChanged(workspaceID, member, "created")
	}
	h.publishIssueWorkflowChanged(workspaceID, member, "created")
	h.writeIssueWorkflow(w, r, http.StatusCreated, row)
}

func docAgents(doc issueworkflow.FlowDoc) map[string]string {
	out := map[string]string{}
	for _, role := range doc.Roles {
		if role.Bind != nil {
			out[role.Key] = strings.Join(role.Bind.AgentIDs, ",")
		}
	}
	return out
}

func flowRowAgents(row db.IssueWorkflow) map[string]string {
	doc, issues := issueworkflow.ParseFlowDoc(row.FlowConfig)
	if len(issues) > 0 {
		return nil
	}
	return docAgents(doc)
}

// flowTemplateRowName is "<flow name> · <rev>", with the squad's name, then a number, when a
// workflow of the workspace has it already.
func flowTemplateRowName(t flowTemplate, squadName string, taken map[string]bool) string {
	name := clipRunes(cmp.Or(t.Name, squadName), 40) + " · " + t.Rev
	if taken[strings.ToLower(name)] {
		name = clipRunes(cmp.Or(t.Name, squadName), 20) + " · " + clipRunes(squadName, 20) + " · " + t.Rev
	}
	for n, base := 2, name; taken[strings.ToLower(name)]; n++ {
		name = fmt.Sprintf("%s · %d", base, n)
	}
	return name
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	return strings.TrimSpace(string(r[:min(n, len(r))]))
}
