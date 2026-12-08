package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/catalog"
	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/issuestatus"
	"github.com/TuPK/multica/server/internal/logger"
	"github.com/TuPK/multica/server/internal/projectaccess"
	"github.com/TuPK/multica/server/internal/service"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
)

// Sign-off of squad work (profession packs, spec 7.2). A squad whose template declares a credential signs its work off:
// an issue assigned to that squad moves into the done group only when a member who holds a confirmed, unrevoked,
// unexpired credential of that kind makes the move. Agents and guests never do. Nothing here runs while
// profession_packs is off. The single and the batch update both call it, so neither path can skip it.

// squadSignoffRules maps a squad template id to the credential its finished work needs. Tests replace it.
var squadSignoffRules = catalogSquadSignoffRules

// squadRegisterIDs lists the registers a squad template requires. Tests replace it.
var squadRegisterIDs = service.SquadRegisters

type squadSignoffRule struct {
	Credential string `json:"credential"`
	// Template is the squad template the rule belongs to; it is not part of the catalog's rule.
	Template string `json:"-"`
}

var (
	squadSignoffOnce sync.Once
	squadSignoffData map[string]squadSignoffRule
)

// catalogSquadSignoffRules reads the sign-off rules the catalog builds, once. A catalog that is not built has none.
func catalogSquadSignoffRules() map[string]squadSignoffRule {
	squadSignoffOnce.Do(func() {
		squadSignoffData = map[string]squadSignoffRule{}
		if raw := catalog.SquadSignoffJSON(); len(raw) > 0 {
			if err := json.Unmarshal(raw, &squadSignoffData); err != nil {
				slog.Error("squad sign-off rules are unreadable", "error", err)
				squadSignoffData = map[string]squadSignoffRule{}
			}
		}
	})
	return squadSignoffData
}

// credentialKindLabels names each credential kind in the words the company reads on a comment.
var credentialKindLabels = map[string]string{
	service.CredentialKindTaxAgent:         "đại lý thuế",
	service.CredentialKindAccountant:       "kế toán",
	service.CredentialKindTeacher:          "giáo viên",
	service.CredentialKindRealEstateBroker: "môi giới bất động sản",
	service.CredentialKindLawyer:           "luật sư",
	service.CredentialKindOther:            "chuyên môn khác",
}

// signoffRuleFor returns the sign-off rule of the squad an issue is assigned to. ok is false when the issue is not
// assigned to a squad whose template signs off.
func (h *Handler) signoffRuleFor(ctx context.Context, issue db.Issue) (squadSignoffRule, bool, error) {
	if !issue.AssigneeType.Valid || issue.AssigneeType.String != "squad" || !issue.AssigneeID.Valid {
		return squadSignoffRule{}, false, nil
	}
	squad, err := h.Queries.GetSquadInWorkspace(ctx, db.GetSquadInWorkspaceParams{ID: issue.AssigneeID, WorkspaceID: issue.WorkspaceID})
	if errors.Is(err, pgx.ErrNoRows) {
		return squadSignoffRule{}, false, nil
	}
	if err != nil {
		return squadSignoffRule{}, false, fmt.Errorf("load squad: %w", err)
	}
	if !squad.TemplateKey.Valid {
		return squadSignoffRule{}, false, nil
	}
	rule, ok := squadSignoffRules()[squad.TemplateKey.String]
	rule.Template = squad.TemplateKey.String
	return rule, ok, nil
}

// movesIntoDone reports whether a status change takes an issue from outside the done group into it.
func (h *Handler) movesIntoDone(ctx context.Context, ws pgtype.UUID, from, to string) bool {
	return issuestatus.Category(ctx, h.Queries, ws, to) == issuestatus.CategoryDone &&
		issuestatus.Category(ctx, h.Queries, ws, from) != issuestatus.CategoryDone
}

// signoffEnabled reports whether profession_packs is on. A nil flag service reads as off.
func (h *Handler) signoffEnabled(ctx context.Context) bool {
	return h.FeatureFlags != nil && featureflags.ProfessionPacksEnabled(ctx, h.FeatureFlags)
}

// signoffRequired is the refusal for a move that needs a credentialed member.
func signoffRequired(rule squadSignoffRule) error {
	return &flowRejection{
		Status:  http.StatusForbidden,
		Code:    "signoff_required",
		Message: "this work is completed by a member with a confirmed " + credentialKindLabels[rule.Credential] + " credential; an agent or a member without one cannot move it to done",
		Fields:  map[string]any{"credential": rule.Credential},
	}
}

// checkSignoff applies the sign-off rule to one prospective update of prev. It returns the refusal for a move into done
// that the actor may not make, nil for every other write, and an error when the rule cannot be read.
func (h *Handler) checkSignoff(r *http.Request, prev db.Issue, params db.UpdateIssueParams, actor flowActor) error {
	ctx := r.Context()
	if !h.signoffEnabled(ctx) {
		return nil
	}
	if !params.Status.Valid || params.Status.String == prev.Status {
		return nil
	}
	if !h.movesIntoDone(ctx, prev.WorkspaceID, prev.Status, params.Status.String) {
		return nil
	}
	rule, ok, err := h.signoffRuleFor(ctx, prev)
	if err != nil || !ok {
		return err
	}
	if actor.Type != "member" || actor.Member == nil || projectaccess.IsGuestRole(actor.Member.Role) {
		return signoffRequired(rule)
	}
	_, held, err := service.ValidCredential(ctx, h.Queries, prev.WorkspaceID, actor.Member.UserID, rule.Credential, time.Now())
	if err != nil {
		return err
	}
	if !held {
		return signoffRequired(rule)
	}
	return nil
}

// refuseUnsignedCompletion writes the answer to a write that the sign-off rule refuses, and reports true when the caller
// must stop. A failure to read the rule is a 500: the write is not made.
func (h *Handler) refuseUnsignedCompletion(w http.ResponseWriter, r *http.Request, prev db.Issue, params db.UpdateIssueParams, actor flowActor) bool {
	err := h.checkSignoff(r, prev, params, actor)
	if err == nil {
		return false
	}
	if writeFlowRejection(w, err) {
		return true
	}
	slog.Error("check sign-off", append(logger.RequestAttrs(r), "error", err)...)
	writeError(w, http.StatusInternalServerError, "failed to check sign-off")
	return true
}

// afterSignoff records a completed sign-off once its move has landed: a governance entry, and a comment that says who
// checked and completed the draft and under which register it was written. It does nothing for a write that did not move
// the issue into done, or for an issue of a squad that signs off nothing. Best effort: the move is already done.
func (h *Handler) afterSignoff(ctx context.Context, prev, issue db.Issue, actor flowActor) {
	if !h.signoffEnabled(ctx) || actor.Member == nil || !h.movesIntoDone(ctx, issue.WorkspaceID, prev.Status, issue.Status) {
		return
	}
	rule, ok, err := h.signoffRuleFor(ctx, issue)
	if err != nil {
		slog.Warn("sign-off: load squad rule", "issue_id", uuidToString(issue.ID), "error", err)
		return
	}
	if !ok {
		return
	}
	cred, held, err := service.ValidCredential(ctx, h.Queries, issue.WorkspaceID, actor.Member.UserID, rule.Credential, time.Now())
	if err != nil || !held {
		slog.Warn("sign-off: no valid credential at the move", "issue_id", uuidToString(issue.ID), "error", err)
		return
	}
	// The detail keys avoid "credential": the governance log redacts any key that names one, and neither the kind nor the record id is a secret.
	if err := service.NewGovernanceLog().Record(ctx, h.Queries, service.GovernanceEvent{
		WorkspaceID: issue.WorkspaceID,
		Kind:        service.GovernanceKindSignoff,
		ActorType:   service.GovernanceActorMember,
		ActorID:     actor.Member.UserID,
		SubjectType: "issue",
		SubjectID:   issue.ID,
		Summary:     "Work completed with a credentialed sign-off",
		Details:     map[string]any{"record_kind": rule.Credential, "record_id": uuidToString(cred.ID)},
	}); err != nil {
		slog.Warn("sign-off: record governance", "issue_id", uuidToString(issue.ID), "error", err)
	}
	if _, err := h.Queries.CreateComment(ctx, db.CreateCommentParams{
		ID:          dbid.NewV7(),
		IssueID:     issue.ID,
		WorkspaceID: issue.WorkspaceID,
		AuthorType:  "system",
		AuthorID:    pgtype.UUID{Valid: true},
		Content:     h.signoffLabel(ctx, actor.Member.UserID, rule),
		Type:        "system",
	}); err != nil {
		slog.Warn("sign-off: write label comment", "issue_id", uuidToString(issue.ID), "error", err)
	}
}

// signoffLabel is the comment that marks a finished draft as checked. It names the register the draft followed, when the
// squad requires one, and never the credential number.
func (h *Handler) signoffLabel(ctx context.Context, userID pgtype.UUID, rule squadSignoffRule) string {
	signer := "thành viên"
	if user, err := h.Queries.GetUser(ctx, userID); err == nil && user.Name != "" {
		signer = user.Name
	}
	label := "Bản nháp do AI soạn"
	if regs := squadRegisterIDs(rule.Template); len(regs) > 0 {
		label += " theo Sổ quy định chuẩn " + strings.Join(registerLabels(regs), ", ")
	}
	return label + "; đã soát và hoàn tất bởi " + signer + ", " + credentialKindLabels[rule.Credential] + "."
}

// registerLabels pairs each register id with the version the server serves.
func registerLabels(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if reg, ok := regulationRegisters()[id]; ok {
			out = append(out, id+" v"+reg.Version)
			continue
		}
		out = append(out, id)
	}
	return out
}
