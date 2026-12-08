package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/issueworkflow"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// HandoverFormat names the layout of a handover sheet (spec §9.1). A reader that meets another value must not guess.
const HandoverFormat = "delegora-handover/1"

// The sheet lists at most this many tasks of a request, the newest. Comments read for rule codes are capped the same way.
const (
	handoverMaxTasks    = 300
	handoverMaxComments = 500
)

// Handover states and check results, as the sheet names them.
const (
	HandoverStateOpen      = "open"
	HandoverStateCompleted = "completed"

	HandoverResultPass    = "pass"
	HandoverResultFail    = "fail"
	HandoverResultBlocked = "blocked"
	HandoverResultPending = "pending"

	HandoverRuleCurrent   = "current"
	HandoverRuleChanged   = "changed"
	HandoverRuleWithdrawn = "withdrawn"
	HandoverRuleUnknown   = "unknown"
)

// ErrHandoverNotApplicable is returned for a request that has no flow and no sign-off: it has no sheet.
var ErrHandoverNotApplicable = errors.New("handover: the request has no flow and no sign-off")

// Handover is the sheet of one request (spec §9.1). It carries the names, codes and outcomes the request already
// records. It never carries comment text, tool arguments, profile data or a credential number.
type Handover struct {
	Format      string           `json:"format"`
	GeneratedAt time.Time        `json:"generated_at"`
	State       string           `json:"state"`
	Work        HandoverWork     `json:"work"`
	Performers  []HandoverActor  `json:"performers"`
	Checks      []HandoverCheck  `json:"checks"`
	Rules       []HandoverRule   `json:"rules"`
	Signoff     *HandoverSignoff `json:"signoff"`
	Durable     *HandoverDurable `json:"durable"`
	Truncated   bool             `json:"truncated"`
}

// HandoverWork is the request the sheet is about.
type HandoverWork struct {
	IssueID      string     `json:"issue_id"`
	Identifier   string     `json:"identifier"`
	Title        string     `json:"title"`
	ProjectID    *string    `json:"project_id"`
	ProjectTitle *string    `json:"project_title"`
	DoneAt       *time.Time `json:"done_at"`
}

// HandoverActor is an agent or member that did a work task of the request.
type HandoverActor struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Step     string `json:"step"`
}

// HandoverCheck is the newest round of one gate of the request.
type HandoverCheck struct {
	Step        string     `json:"step"`
	Task        string     `json:"task"`
	Title       string     `json:"title"`
	Result      string     `json:"result"`
	CheckerName string     `json:"checker_name"`
	ClosedAt    *time.Time `json:"closed_at"`

	// assigneeType and assigneeID name who the gate was given to; the sheet shows their name.
	assigneeType string
	assigneeID   pgtype.UUID
}

// HandoverRule is a register row a comment of the request cites, and where that citation stands now.
type HandoverRule struct {
	Regulation   string `json:"regulation"`
	Code         string `json:"code"`
	CitedVersion string `json:"cited_version"`
	Status       string `json:"status"`
	Text         string `json:"text"`
}

// HandoverSignoff is the credentialed completion of the request: who moved it into done, and with which kind.
type HandoverSignoff struct {
	Name           string    `json:"name"`
	CredentialKind string    `json:"credential_kind"`
	SignedAt       time.Time `json:"signed_at"`
}

// HandoverDurable is the durable part of the sheet (spec §11.3). It stays null until that section is built.
type HandoverDurable struct{}

// HandoverService composes handover sheets from the request's own rows and the embedded registers.
type HandoverService struct {
	Queries *db.Queries
	Flags   *featureflag.Service
	Now     func() time.Time
}

// Build composes the sheet of a request. It returns ErrHandoverNotApplicable when profession_packs is off or the
// request has neither a flow nor a sign-off.
func (s *HandoverService) Build(ctx context.Context, issue db.Issue) (Handover, error) {
	if !featureflags.ProfessionPacksEnabled(ctx, s.Flags) {
		return Handover{}, ErrHandoverNotApplicable
	}
	state, hasFlow := handoverFlowState(issue.Flow)
	signed, err := s.isSigned(ctx, issue)
	if err != nil {
		return Handover{}, err
	}
	if !hasFlow && !signed {
		return Handover{}, ErrHandoverNotApplicable
	}

	var graph issueworkflow.Graph
	if hasFlow {
		if graph, err = s.workflowGraph(ctx, issue.WorkspaceID, state.WorkflowID); err != nil {
			return Handover{}, err
		}
	}
	rows, err := s.Queries.ListHandoverTasks(ctx, db.ListHandoverTasksParams{
		ParentIssueID: issue.ID, WorkspaceID: issue.WorkspaceID, RowLimit: handoverMaxTasks + 1,
	})
	if err != nil {
		return Handover{}, err
	}
	tasks, truncated := handoverWindow(rows)
	kinds := handoverKinds(graph, tasks)
	checks := LatestGates(tasks, kinds)
	performers := handoverPerformers(tasks, kinds)

	ctxRow, err := s.Queries.GetHandoverContext(ctx, db.GetHandoverContextParams{
		ProjectID: issue.ProjectID, WorkspaceID: issue.WorkspaceID,
	})
	if err != nil {
		return Handover{}, err
	}

	var transition *db.LatestDoneTransitionRow
	if signed {
		t, err := s.Queries.LatestDoneTransition(ctx, issue.ID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return Handover{}, err
		default:
			transition = &t
		}
	}

	issueIDs := []pgtype.UUID{issue.ID}
	for _, t := range tasks {
		issueIDs = append(issueIDs, t.ID)
	}
	comments, err := s.Queries.ListHandoverComments(ctx, db.ListHandoverCommentsParams{
		WorkspaceID: issue.WorkspaceID, IssueIds: issueIDs, RowLimit: handoverMaxComments,
	})
	if err != nil {
		return Handover{}, err
	}

	names, err := s.handoverNames(ctx, issue.WorkspaceID, checks, performers, transition)
	if err != nil {
		return Handover{}, err
	}
	for i := range checks {
		checks[i].CheckerName = names.name(checks[i].assigneeType, checks[i].assigneeID)
	}
	for i := range performers {
		p := &performers[i]
		p.Name, p.Provider, p.Model = names.actor(p.Type, p.ID)
	}

	out := Handover{
		Format:      HandoverFormat,
		GeneratedAt: s.now(),
		State:       HandoverStateOpen,
		Work: HandoverWork{
			IssueID:    util.UUIDToString(issue.ID),
			Identifier: fmt.Sprintf("%s-%d", ctxRow.IssuePrefix, issue.Number),
			Title:      issue.Title,
		},
		Performers: performers,
		Checks:     checks,
		Rules:      handoverRules(comments),
		Truncated:  truncated,
	}
	if issue.DoneAt.Valid {
		out.State = HandoverStateCompleted
		done := issue.DoneAt.Time
		out.Work.DoneAt = &done
	}
	if issue.ProjectID.Valid {
		projectID := util.UUIDToString(issue.ProjectID)
		out.Work.ProjectID = &projectID
		out.Work.ProjectTitle = &ctxRow.ProjectTitle
	}
	if signed && transition != nil {
		signedAt := transition.CreatedAt.Time
		kind, err := s.signerKind(ctx, issue.WorkspaceID, transition.ActorID, signedAt)
		if err != nil {
			return Handover{}, err
		}
		out.Signoff = &HandoverSignoff{
			Name:           names.member(transition.ActorID),
			CredentialKind: kind,
			SignedAt:       signedAt,
		}
	}
	return out, nil
}

func (s *HandoverService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// isSigned reports whether the request has a sign-off entry in the governance log.
func (s *HandoverService) isSigned(ctx context.Context, issue db.Issue) (bool, error) {
	_, err := s.Queries.GetLatestSignoffEvent(ctx, db.GetLatestSignoffEventParams{WorkspaceID: issue.WorkspaceID, IssueID: issue.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// signerKind is the kind of the credential the signer held when the request was completed. The sign-off entry does
// not carry it: the redaction of governance details drops any key that names a credential. The kind is read from the
// signer's own records instead, the newest one that held at that moment. A credential number is never read here.
func (s *HandoverService) signerKind(ctx context.Context, ws, signer pgtype.UUID, at time.Time) (string, error) {
	creds, err := s.Queries.ListMemberCredentialsOfUser(ctx, db.ListMemberCredentialsOfUserParams{WorkspaceID: ws, UserID: signer})
	if err != nil {
		return "", err
	}
	for _, c := range creds {
		if c.ConfirmedAt.Valid && !c.ConfirmedAt.Time.After(at) &&
			(!c.RevokedAt.Valid || c.RevokedAt.Time.After(at)) && !credentialExpired(c, at) {
			return c.Kind, nil
		}
	}
	return "", nil
}

func (s *HandoverService) workflowGraph(ctx context.Context, ws pgtype.UUID, workflowID string) (issueworkflow.Graph, error) {
	id, err := util.ParseUUID(workflowID)
	if err != nil {
		return issueworkflow.Graph{}, nil
	}
	row, err := s.Queries.GetIssueWorkflow(ctx, db.GetIssueWorkflowParams{ID: id, WorkspaceID: ws})
	if errors.Is(err, pgx.ErrNoRows) {
		return issueworkflow.Graph{}, nil
	}
	if err != nil {
		return issueworkflow.Graph{}, err
	}
	def, err := issueworkflow.Decode(row)
	if err != nil || !def.HasFlow() {
		return issueworkflow.Graph{}, nil
	}
	return def.Graph, nil
}

// handoverNames holds the names the sheet shows, read in one query per kind of actor.
type handoverNames struct {
	agents  map[string]db.ListHandoverAgentsRow
	members map[string]string
}

func (s *HandoverService) handoverNames(ctx context.Context, ws pgtype.UUID, checks []HandoverCheck, performers []HandoverActor, transition *db.LatestDoneTransitionRow) (handoverNames, error) {
	agentIDs := map[string]pgtype.UUID{}
	memberIDs := map[string]pgtype.UUID{}
	add := func(kind string, id pgtype.UUID) {
		if !id.Valid {
			return
		}
		switch kind {
		case "agent":
			agentIDs[util.UUIDToString(id)] = id
		case "member":
			memberIDs[util.UUIDToString(id)] = id
		}
	}
	for _, c := range checks {
		add(c.assigneeType, c.assigneeID)
	}
	for _, p := range performers {
		id, _ := util.ParseUUID(p.ID)
		add(p.Type, id)
	}
	if transition != nil {
		add("member", transition.ActorID)
	}

	out := handoverNames{agents: map[string]db.ListHandoverAgentsRow{}, members: map[string]string{}}
	if len(agentIDs) > 0 {
		rows, err := s.Queries.ListHandoverAgents(ctx, db.ListHandoverAgentsParams{WorkspaceID: ws, AgentIds: uuidValues(agentIDs)})
		if err != nil {
			return out, err
		}
		for _, r := range rows {
			out.agents[util.UUIDToString(r.ID)] = r
		}
	}
	if len(memberIDs) > 0 {
		rows, err := s.Queries.ListHandoverUsers(ctx, uuidValues(memberIDs))
		if err != nil {
			return out, err
		}
		for _, r := range rows {
			out.members[util.UUIDToString(r.ID)] = r.Name
		}
	}
	return out, nil
}

func uuidValues(m map[string]pgtype.UUID) []pgtype.UUID {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]pgtype.UUID, 0, len(keys))
	for _, k := range keys {
		out = append(out, m[k])
	}
	return out
}

func (n handoverNames) name(kind string, id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	if kind == "agent" {
		return n.agents[util.UUIDToString(id)].Name
	}
	return n.members[util.UUIDToString(id)]
}

func (n handoverNames) actor(kind, id string) (name, provider, model string) {
	if kind == "agent" {
		a := n.agents[id]
		return a.Name, a.Provider, a.Model
	}
	return n.members[id], "", ""
}

func (n handoverNames) member(id pgtype.UUID) string {
	return n.members[util.UUIDToString(id)]
}

// handoverFlowState reads issue.flow in either stored form, as the request engine does.
func handoverFlowState(raw []byte) (issueworkflow.State, bool) {
	if len(raw) == 0 {
		return issueworkflow.State{}, false
	}
	var head struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return issueworkflow.State{}, false
	}
	var state issueworkflow.State
	if head.Version == issueworkflow.FlowDocVersion {
		if err := json.Unmarshal(raw, &state); err != nil {
			return issueworkflow.State{}, false
		}
	} else {
		var v1 issueworkflow.FlowState
		if err := json.Unmarshal(raw, &v1); err != nil {
			return issueworkflow.State{}, false
		}
		state = issueworkflow.Adapt(v1)
	}
	return state, state.Step != ""
}

// handoverWindow keeps the newest handoverMaxTasks tasks; rows arrive newest first.
func handoverWindow(rows []db.Issue) ([]db.Issue, bool) {
	if len(rows) > handoverMaxTasks {
		return rows[:handoverMaxTasks], true
	}
	return rows, false
}

// handoverKey identifies a task row by its step and its task key, which carries the instance.
func handoverKey(step, task string) string { return step + "\x00" + task }

// handoverKinds maps each task row to the kind the workflow defines for it ("gate" or "work").
func handoverKinds(g issueworkflow.Graph, rows []db.Issue) map[string]string {
	kinds := map[string]string{}
	for _, r := range rows {
		step, task := r.FlowStep.String, r.FlowTask.String
		if kind := taskKindOf(g, step, task); kind != "" {
			kinds[handoverKey(step, task)] = kind
		}
	}
	return kinds
}

func taskKindOf(g issueworkflow.Graph, step, rawTask string) string {
	s, ok := g.Step(step)
	if !ok {
		return ""
	}
	base := issueworkflow.TaskBaseKey(rawTask)
	for _, t := range s.Tasks {
		if t.Key == base {
			return t.Kind
		}
	}
	return ""
}

// LatestGates returns the newest round of each gate of a request. rows are newest first, so the first row seen for a
// (step, task) is the one kept when two rows share a round.
func LatestGates(rows []db.Issue, kinds map[string]string) []HandoverCheck {
	type gateKey struct{ step, task string }
	newest := map[gateKey]db.Issue{}
	var order []gateKey
	for _, r := range rows {
		step, task := r.FlowStep.String, r.FlowTask.String
		if kinds[handoverKey(step, task)] != issueworkflow.KindGate {
			continue
		}
		k := gateKey{step, task}
		cur, seen := newest[k]
		if !seen {
			order = append(order, k)
			newest[k] = r
			continue
		}
		if r.FlowRound.Int32 > cur.FlowRound.Int32 {
			newest[k] = r
		}
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].step != order[j].step {
			return order[i].step < order[j].step
		}
		return order[i].task < order[j].task
	})
	out := make([]HandoverCheck, 0, len(order))
	for _, k := range order {
		r := newest[k]
		c := HandoverCheck{
			Step:         k.step,
			Task:         k.task,
			Title:        r.Title,
			Result:       gateResult(r.Outcome.String),
			assigneeType: r.AssigneeType.String,
			assigneeID:   r.AssigneeID,
		}
		if r.DoneAt.Valid {
			closed := r.DoneAt.Time
			c.ClosedAt = &closed
		}
		out = append(out, c)
	}
	return out
}

func gateResult(outcome string) string {
	switch outcome {
	case issueworkflow.OutcomeApproved, issueworkflow.OutcomeWaived:
		return HandoverResultPass
	case issueworkflow.OutcomeRejected:
		return HandoverResultFail
	case issueworkflow.OutcomeBlocked:
		return HandoverResultBlocked
	}
	return HandoverResultPending
}

// handoverPerformers lists the agents and members that did a work task, once per (who, step).
func handoverPerformers(rows []db.Issue, kinds map[string]string) []HandoverActor {
	type performerKey struct{ kind, id, step string }
	seen := map[performerKey]bool{}
	out := []HandoverActor{}
	for _, r := range rows {
		step, task := r.FlowStep.String, r.FlowTask.String
		if kinds[handoverKey(step, task)] != issueworkflow.KindWork || !r.AssigneeID.Valid {
			continue
		}
		kind := r.AssigneeType.String
		if kind != "agent" && kind != "member" {
			continue
		}
		id := util.UUIDToString(r.AssigneeID)
		k := performerKey{kind, id, step}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, HandoverActor{Type: kind, ID: id, Step: step})
	}
	return out
}

// handoverRules reads the register codes the comments cite. A code is read only in the register that defines it,
// and its status compares the version the comment names with the register that serves now.
func handoverRules(comments []db.ListHandoverCommentsRow) []HandoverRule {
	regs := Regulations()
	ids := make([]string, 0, len(regs))
	for id := range regs {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	seen := map[HandoverRule]bool{}
	out := []HandoverRule{}
	for _, c := range comments {
		for _, id := range ids {
			reg := regs[id]
			for _, cit := range CitedCodes(c.Content, reg) {
				rule := handoverRuleOf(reg, cit)
				key := HandoverRule{Regulation: rule.Regulation, Code: rule.Code, CitedVersion: rule.CitedVersion}
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, rule)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Regulation != b.Regulation {
			return a.Regulation < b.Regulation
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return CompareSemver(a.CitedVersion, b.CitedVersion) < 0
	})
	return out
}

// handoverRuleOf compares one citation with the register now served. A citation without a version cannot be tied to
// the text the work followed, so it reads as unknown.
func handoverRuleOf(reg Regulation, cit RowCitation) HandoverRule {
	row, _ := reg.Row(cit.Code)
	rule := HandoverRule{Regulation: reg.ID, Code: cit.Code, CitedVersion: cit.Version, Text: row.Text}
	switch {
	case row.Status == rowStatusWithdrawn:
		rule.Status = HandoverRuleWithdrawn
	case cit.Version == "":
		rule.Status = HandoverRuleUnknown
	case CompareSemver(row.ChangedIn, cit.Version) > 0:
		rule.Status = HandoverRuleChanged
	default:
		rule.Status = HandoverRuleCurrent
	}
	return rule
}
