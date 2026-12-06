package handler

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// standingApprovalWindow is how long an owner's or admin's approval written with nothing waiting
// stays open for the agent's next declaration on the issue. It matches the intent lifetime.
const standingApprovalWindow = 72 * time.Hour

// standingApprovalScan caps how many comments one declaration reads. The oldest come first, so an
// approval past this many later comments is not seen.
const standingApprovalScan = 200

// effectTargetMaxRunes matches the intent target limit, so the target matches the stored one.
const effectTargetMaxRunes = 300

// standingApprovalCutoff is the time before which an approval comment no longer counts. It is the
// later of the window start and the last decision on this target: a comment that already decided
// an intent is older than that decision, so it cannot approve a second one.
func (h *Handler) standingApprovalCutoff(ctx context.Context, ws, issue pgtype.UUID, target string) time.Time {
	cutoff := time.Now().Add(-standingApprovalWindow)
	if !issue.Valid {
		return cutoff
	}
	if runes := []rune(target); len(runes) > effectTargetMaxRunes {
		target = string(runes[:effectTargetMaxRunes])
	}
	latest, err := h.Queries.GetLatestEffectIntentForTarget(ctx, db.GetLatestEffectIntentForTargetParams{
		WorkspaceID: ws, IssueID: issue, Target: target,
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		// Unknown history: no approval may carry over, so none is taken from an old comment.
		slog.Warn("standing approval: latest intent for target", "error", err)
		return time.Now()
	default:
		last := latest.CreatedAt.Time
		if latest.DecidedAt.Valid {
			last = latest.DecidedAt.Time
		}
		if last.After(cutoff) {
			cutoff = last
		}
	}
	return cutoff
}

// applyStandingApproval approves a hold the agent just declared, when an owner or admin approved
// an action on the issue after the cutoff and the comment does not name another reference. It
// returns true when the intent was approved.
func (h *Handler) applyStandingApproval(ctx context.Context, ws pgtype.UUID, it db.EffectIntent, cutoff time.Time) bool {
	if !it.IssueID.Valid {
		return false
	}
	comments, err := h.Queries.ListCommentsSinceForIssue(ctx, db.ListCommentsSinceForIssueParams{
		IssueID: it.IssueID, WorkspaceID: ws,
		CreatedAt: pgtype.Timestamptz{Time: cutoff, Valid: true}, Limit: standingApprovalScan,
	})
	if err != nil {
		slog.Warn("standing approval: list comments", "error", err, "issue_id", util.UUIDToString(it.IssueID))
		return false
	}
	// Newest first: the most recent approval decides.
	for i := len(comments) - 1; i >= 0; i-- {
		c := comments[i]
		if c.AuthorType != "member" || !isCommentApproval(c.Content) {
			continue
		}
		if _, _, named := parseCommentDecision(c.Content); named {
			continue
		}
		if referenceMismatch(c.Content, it) != "" {
			continue
		}
		member, err := h.Queries.GetMemberByUserAndWorkspace(ctx, db.GetMemberByUserAndWorkspaceParams{UserID: c.AuthorID, WorkspaceID: ws})
		if err != nil || (member.Role != "owner" && member.Role != "admin") {
			continue
		}
		note := sanitizeNullBytes(strings.TrimSpace(c.Content))
		if _, err := h.durable.Intents.ApproveAsPerson(ctx, ws, member.UserID, it.ID, nil, note); err != nil {
			slog.Warn("standing approval: approve intent", "error", err, "intent_id", util.UUIDToString(it.ID))
			return false
		}
		return true
	}
	return false
}

// nothingWaitingReply says what an approval written with nothing waiting does. An owner's or
// admin's approval is kept for the agent's next declaration on the issue; anyone else's is not.
func (h *Handler) nothingWaitingReply(ctx context.Context, ws, author pgtype.UUID) string {
	const base = "Chưa duyệt: lúc comment này không có hành động nào đang chờ trên issue. "
	member, err := h.Queries.GetMemberByUserAndWorkspace(ctx, db.GetMemberByUserAndWorkspaceParams{UserID: author, WorkspaceID: ws})
	if err == nil && (member.Role == "owner" || member.Role == "admin") {
		return base + "Duyệt này được giữ trong 72 giờ và áp dụng cho lần khai báo tiếp theo của agent trên issue này, trừ khi comment nêu một mã khác."
	}
	return base + "Nếu hành động được khai báo sau, hãy comment lại."
}
