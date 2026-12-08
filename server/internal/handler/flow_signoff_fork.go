package handler

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/TuPK/multica/server/internal/projectaccess"
	"github.com/TuPK/multica/server/internal/service"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// flowSignoffGate applies the sign-off rule (signoff_fork.go) to a flow's move of a request into done. A flow writes the
// request's status in two places, a routed decision and a resumed step, and both call it before they write. The rule
// holds the same as for a direct move: the actor must be a member who holds a confirmed credential of the squad's kind.
// Agents, guests, and writes with no actor are refused. Nothing here runs while profession_packs is off.
func (h *Handler) flowSignoffGate(ctx context.Context, request db.Issue, to string) error {
	if !h.signoffEnabled(ctx) || !h.movesIntoDone(ctx, request.WorkspaceID, request.Status, to) {
		return nil
	}
	rule, ok, err := h.signoffRuleFor(ctx, request)
	if err != nil || !ok {
		return err
	}
	actor, _ := ctx.Value(flowActorCtxKey{}).(flowIssueActor)
	if actor.actor.Type != service.GovernanceActorMember {
		return signoffRequired(rule)
	}
	member, err := h.Queries.GetMemberByUserAndWorkspace(ctx, db.GetMemberByUserAndWorkspaceParams{UserID: actor.actor.ID, WorkspaceID: request.WorkspaceID})
	if errors.Is(err, pgx.ErrNoRows) {
		return signoffRequired(rule)
	}
	if err != nil {
		return err
	}
	if projectaccess.IsGuestRole(member.Role) {
		return signoffRequired(rule)
	}
	_, held, err := service.ValidCredential(ctx, h.Queries, request.WorkspaceID, actor.actor.ID, rule.Credential, time.Now())
	if err != nil {
		return err
	}
	if !held {
		return signoffRequired(rule)
	}
	return nil
}
