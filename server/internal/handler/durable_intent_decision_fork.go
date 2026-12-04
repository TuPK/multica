package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/TuPK/multica/server/internal/connectedapps"
	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/service"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
	"github.com/jackc/pgx/v5/pgtype"
)

// effectRefMax caps the reference an agent declares with an action (a commit SHA, a
// message id). It is one line, so a person can quote it in a comment.
const effectRefMax = 200

// declaredCall is the call a declared action stores: its reference only, so the call hash
// changes with the commit it names. A declared action has no tool call the platform runs.
func declaredCall(ref string) connectedapps.CanonicalCall {
	if ref == "" {
		return connectedapps.CanonicalCall{}
	}
	return connectedapps.CanonicalCall{Args: map[string]any{"ref": ref}}
}

// declaredRef returns the reference a declared action's stored call names, or "" when it
// names none.
func declaredRef(callJSON []byte) string {
	var call connectedapps.CanonicalCall
	if json.Unmarshal(callJSON, &call) != nil {
		return ""
	}
	ref, _ := call.Args["ref"].(string)
	return ref
}

// intentToken is what a comment approval must quote after the intent id. A declared action
// is matched by the reference the agent declared (a commit SHA). An action the platform runs
// is matched by the hash of the exact call, so the approval covers that call and nothing else.
func intentToken(it db.EffectIntent) string {
	if it.Source == connectedapps.SourceDeclared {
		return declaredRef(it.Call)
	}
	return it.CallSha256
}

// commentDecisionLine is the first line of a comment that approves a declared action:
// "duyệt <intent id> <ref>" (or "approve ..."). The intent id must be the full UUID and
// the token the intent shows: the reference the agent declared, or the call hash.
var commentDecisionLine = regexp.MustCompile(`(?i)^(duyệt|duyet|approve)\s+([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\s+(\S+)$`)

// parseCommentDecision reads an approval from a comment's first line. Any other comment,
// including one that merely mentions an intent id, is not a decision.
func parseCommentDecision(content string) (intentID, ref string, ok bool) {
	first, _, _ := strings.Cut(strings.TrimSpace(content), "\n")
	m := commentDecisionLine.FindStringSubmatch(strings.TrimSpace(first))
	if m == nil {
		return "", "", false
	}
	return m[2], m[3], true
}

// decideIntentFromComment applies an approval a member wrote as a comment on the issue
// the action belongs to (durable spec 5.3). The approval goes through the same
// intent approval as the Inbox card; a refusal is answered with a system comment that
// says why, so the person is never left guessing. It does nothing for an ordinary comment.
func (h *Handler) decideIntentFromComment(r *http.Request, issue db.Issue, content string, authorID pgtype.UUID) {
	if !featureflags.DurableEffectsEnabled(r.Context(), h.FeatureFlags) || h.durable.Intents == nil {
		return
	}
	intentID, ref, ok := parseCommentDecision(content)
	if !ok {
		return
	}
	ctx := r.Context()
	refuse := func(msg string) { h.postDecisionReply(ctx, issue, msg) }

	id, err := util.ParseUUID(intentID)
	if err != nil {
		refuse("Chưa duyệt: mã hành động không hợp lệ.")
		return
	}
	it, err := h.Queries.GetEffectIntent(ctx, db.GetEffectIntentParams{ID: id, WorkspaceID: issue.WorkspaceID})
	if err != nil {
		refuse("Chưa duyệt: không tìm thấy hành động có mã " + intentID + " trong workspace này.")
		return
	}
	if !it.IssueID.Valid || util.UUIDToString(it.IssueID) != util.UUIDToString(issue.ID) {
		refuse("Chưa duyệt: duyệt trên đúng issue mà hành động này thuộc về.")
		return
	}
	if it.State != "pending" {
		refuse("Chưa duyệt: hành động này đã được xử lý (" + it.State + ").")
		return
	}
	want := intentToken(it)
	if want == "" {
		refuse("Chưa duyệt: hành động này không có mã tham chiếu để đối chiếu. Duyệt trong Inbox.")
		return
	}
	if ref != want {
		refuse(fmt.Sprintf("Chưa duyệt: mã không khớp. Hành động này có mã `%s`.", want))
		return
	}
	member, err := h.Queries.GetMemberByUserAndWorkspace(ctx, db.GetMemberByUserAndWorkspaceParams{UserID: authorID, WorkspaceID: issue.WorkspaceID})
	if err != nil {
		refuse("Chưa duyệt: không xác định được người duyệt.")
		return
	}
	if member.Role != "owner" && member.Role != "admin" {
		ev, err := h.Queries.GetEffectEventByIntent(ctx, db.GetEffectEventByIntentParams{IntentID: id, WorkspaceID: issue.WorkspaceID})
		if err != nil || ev.MemberID != member.UserID {
			refuse("Chưa duyệt: chỉ chủ sở hữu, quản trị viên hoặc người thực hiện hành động này mới duyệt được.")
			return
		}
	}

	note := sanitizeNullBytes(strings.TrimSpace(content))
	if _, err := h.durable.Intents.ApproveAsPerson(ctx, issue.WorkspaceID, member.UserID, id, nil, note); err != nil {
		if errors.Is(err, service.ErrIntentNotPending) {
			refuse("Chưa duyệt: hành động này vừa được xử lý.")
			return
		}
		slog.Warn("comment decision: approve intent", "error", err, "intent_id", intentID)
		refuse("Chưa duyệt: lỗi khi ghi quyết định. Thử lại hoặc duyệt trong Inbox.")
	}
}

// postDecisionReply leaves the system comment that answers a comment decision.
func (h *Handler) postDecisionReply(ctx context.Context, issue db.Issue, content string) {
	if _, err := h.Queries.CreateComment(ctx, db.CreateCommentParams{
		ID:          dbid.NewV7(),
		IssueID:     issue.ID,
		WorkspaceID: issue.WorkspaceID,
		AuthorType:  "system",
		AuthorID:    pgtype.UUID{Valid: true},
		Content:     content,
		Type:        "system",
		ParentID:    pgtype.UUID{},
	}); err != nil {
		slog.Warn("comment decision: post reply", "error", err, "issue_id", util.UUIDToString(issue.ID))
	}
}
