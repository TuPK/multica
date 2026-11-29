package connectedapps

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type effectResultFinisher interface {
	FinishWithResult(ctx context.Context, workspaceID, eventID pgtype.UUID, outcome string, undo *UndoSpec, result map[string]any) error
}

// effectTicket is one gated call: the decision to enforce, and the event and undo
// to settle once the call has run.
type effectTicket struct {
	policy    string
	ws        pgtype.UUID
	event     pgtype.UUID
	undo      *UndoSpec
	accountID string
	// effectBlocked is set when the effect policy, not the account rule, blocked the
	// call. The refusal then answers with the effect_blocked code.
	effectBlocked bool
	// req is the request the gate decided on, kept for an intent a rehearsal makes.
	req EffectRequest
}

// gateEffect logs one tool call with the effect gate and returns the decision to
// enforce (durable spec 4.4). prior is the account and agent decision the gateway
// already reached. With no gate wired, prior stands. A gate error fails closed: the
// call is blocked and no event is written.
func (s *Service) gateEffect(ctx context.Context, rn *run, toolkit, tool, class, summary, prior string) effectTicket {
	if s.effects == nil {
		return effectTicket{policy: prior, ws: rn.workspaceID}
	}
	effect := MapAppClass(class)
	rev, undo := ToolEffect(toolkit, tool, effect)
	req := EffectRequest{
		WS:            rn.workspaceID,
		TaskID:        rn.task.ID,
		AgentID:       rn.agent.ID,
		MemberID:      rn.triggeredBy,
		IssueID:       rn.task.IssueID,
		Source:        SourceConnectedApp,
		Target:        toolkit + "/" + tool,
		Class:         effect,
		Reversibility: rev,
		Summary:       summary,
		Undo:          undo,
		Prior:         prior,
	}
	rec, err := s.effects.Gate(ctx, req)
	if err != nil {
		slog.Error("effect gate failed; blocking the app call", "error", err, "toolkit", toolkit, "tool", tool)
		return effectTicket{policy: PolicyBlock, ws: rn.workspaceID}
	}
	return effectTicket{
		policy:        rec.Decision,
		ws:            rn.workspaceID,
		event:         rec.EventID,
		undo:          undo,
		effectBlocked: rec.Decision == PolicyBlock && prior != PolicyBlock,
		req:           req,
	}
}

// gateApprovedEffect routes an already-approved app action request through the
// same effect gate as the gateway. Prior is PolicyAllow so an approved request is
// not re-prompted, while blocking effect policies (e.g. shadow tasks, paused
// company, block overrides) still stop execution and record the blocked event.
func (s *Service) gateApprovedEffect(ctx context.Context, req db.AppActionRequest, class string) effectTicket {
	rn := &run{
		workspaceID: req.WorkspaceID,
		task:        db.AgentTaskQueue{ID: req.TaskID, IssueID: req.IssueID},
		agent:       db.Agent{ID: req.AgentID},
		triggeredBy: req.ApproverUserID,
	}
	return s.gateEffect(ctx, rn, req.ToolkitSlug, req.ToolSlug, class, req.Summary, PolicyAllow)
}

// settleEffect records the outcome of a gated call: executed (with its undo, resolved
// from the result, and the provider result), failed, or blocked when a later refusal
// stopped it. It does nothing for a ticket with no event.
func (s *Service) settleEffect(ctx context.Context, t effectTicket, outcome string, result map[string]any) {
	if s.effects == nil || !t.event.Valid {
		return
	}
	var undo *UndoSpec
	if outcome == "executed" {
		undo = ResolveStoredUndo(t.undo, result)
		if undo != nil {
			undo.AccountID = t.accountID
		}
	}
	var err error
	if f, ok := s.effects.(effectResultFinisher); ok {
		err = f.FinishWithResult(ctx, t.ws, t.event, outcome, undo, result)
	} else {
		err = s.effects.Finish(ctx, t.ws, t.event, outcome, undo)
	}
	if err != nil {
		slog.Error("effect settle failed", "error", err, "outcome", outcome)
	}
}

// settleRefusal records a gated call that a later check stopped. A blocked call is
// already settled at the gate. A rehearsed call is held as an intent, which settles
// the event later. A confirmed call has no approval path, so it closes as blocked
// rather than waiting forever.
func (s *Service) settleRefusal(ctx context.Context, t effectTicket) {
	if t.policy == PolicyAllow || t.policy == PolicyConfirm {
		s.settleEffect(ctx, t, "blocked", nil)
	}
}
