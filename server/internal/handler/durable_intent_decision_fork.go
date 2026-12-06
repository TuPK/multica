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

// commentApprovalWords are how a person approves in their own words, in Vietnamese and English.
// A word counts only as a whole word, so "disapprove" is not "approve".
var commentApprovalWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(duyệt|duyet|approve|đồng ý|dong y|làm đi|lam di|cứ làm|cu lam|cho phép|cho phep|go ahead|lgtm)(?:[^\p{L}]|$)`)

// commentRefusalNearApproval finds a refusal word that stands next to an approval word: at most two
// words apart, in one clause. "không duyệt" and "duyệt nhưng đừng" refuse; "cho phép bạn push, …
// và không hỏi lại nữa" does not, since the "không" belongs to another clause.
var commentRefusalNearApproval = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(duyệt|duyet|approve|đồng ý|dong y|làm đi|lam di|cứ làm|cu lam|cho phép|cho phep|go ahead|lgtm)(?:[ \t]+\p{L}+){0,2}[ \t]+(không|khong|chưa|chua|đừng|dừng|khoan|từ chối|tu choi|reject|hold|wait|don't|dont|not|no)|(không|khong|chưa|chua|đừng|dừng|khoan|từ chối|tu choi|reject|hold|wait|don't|dont|not|no)(?:[ \t]+\p{L}+){0,2}[ \t]+(duyệt|duyet|approve|đồng ý|dong y|làm đi|lam di|cứ làm|cu lam|cho phép|cho phep|go ahead|lgtm))(?:[^\p{L}]|$)`)

// isCommentApproval reads a comment as an approval: it carries an approval word, no refusal word
// beside one, and asks nothing. It says what the comment means, not what it approves; the
// caller checks the action the comment is about.
func isCommentApproval(content string) bool {
	return commentApprovalWords.MatchString(content) &&
		!commentRefusalNearApproval.MatchString(content) &&
		!strings.Contains(content, "?")
}

var (
	uuidInText   = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	hexRefInText = regexp.MustCompile(`(?i)\b[0-9a-f]{7,40}\b`)
)

// decideIntentFromComment applies an approval a member wrote as a comment on the issue the
// action belongs to (durable spec 5.3). A comment that quotes the intent id and token on its
// first line is an exact decision. Any other comment that reads as an approval decides the one
// action waiting on the issue, if there is exactly one. A refusal is answered with a system
// comment that says why. An ordinary comment does nothing.
func (h *Handler) decideIntentFromComment(r *http.Request, issue db.Issue, content string, authorID pgtype.UUID, postedAt pgtype.Timestamptz) {
	if !featureflags.DurableEffectsEnabled(r.Context(), h.FeatureFlags) || h.durable.Intents == nil {
		return
	}
	if intentID, ref, ok := parseCommentDecision(content); ok {
		h.approveNamedIntentFromComment(r.Context(), issue, content, authorID, intentID, ref)
		return
	}
	if isCommentApproval(content) {
		h.approveWaitingIntentFromComment(r.Context(), issue, content, authorID, postedAt)
	}
}

// approveNamedIntentFromComment applies an exact approval: the full intent id and its token.
func (h *Handler) approveNamedIntentFromComment(ctx context.Context, issue db.Issue, content string, authorID pgtype.UUID, intentID, ref string) {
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
	h.approveIntentAsMember(ctx, issue, it, authorID, content)
}

// approveWaitingIntentFromComment applies an approval written in the person's own words. It
// decides the one action waiting on the issue when the comment was written. Several waiting
// actions, or a comment naming another reference, approve nothing: the person is told to name one.
func (h *Handler) approveWaitingIntentFromComment(ctx context.Context, issue db.Issue, content string, authorID pgtype.UUID, postedAt pgtype.Timestamptz) {
	refuse := func(msg string) { h.postDecisionReply(ctx, issue, msg) }

	pending, err := h.Queries.ListPendingEffectIntentsForIssue(ctx, db.ListPendingEffectIntentsForIssueParams{WorkspaceID: issue.WorkspaceID, IssueID: issue.ID})
	if err != nil {
		slog.Warn("comment decision: list pending intents", "error", err, "issue_id", util.UUIDToString(issue.ID))
		refuse("Chưa duyệt: lỗi khi tìm hành động đang chờ. Thử lại hoặc duyệt trong Inbox.")
		return
	}
	var waiting []db.EffectIntent
	for _, it := range pending {
		if !postedAt.Valid || !it.CreatedAt.Valid || !it.CreatedAt.Time.After(postedAt.Time) {
			waiting = append(waiting, it)
		}
	}
	switch len(waiting) {
	case 0:
		refuse(h.nothingWaitingReply(ctx, issue.WorkspaceID, authorID))
		return
	case 1:
	default:
		var list strings.Builder
		for _, it := range waiting {
			fmt.Fprintf(&list, "\n- `%s` %s (mã `%s`)", util.UUIDToString(it.ID), it.Target, intentToken(it))
		}
		refuse("Chưa duyệt: có nhiều hành động đang chờ, nên không rõ duyệt cái nào. Hãy comment dòng `duyệt <mã> <ref>` cho đúng hành động:" + list.String())
		return
	}
	it := waiting[0]
	if msg := referenceMismatch(content, it); msg != "" {
		refuse(msg)
		return
	}
	h.approveIntentAsMember(ctx, issue, it, authorID, content)
}

// referenceMismatch names what a comment quotes that is not the waiting action: another intent
// id, or another commit or message reference. It returns "" when the comment quotes nothing else.
func referenceMismatch(content string, it db.EffectIntent) string {
	for _, id := range uuidInText.FindAllString(content, -1) {
		if !strings.EqualFold(id, util.UUIDToString(it.ID)) {
			return "Chưa duyệt: comment nhắc tới mã khác với hành động đang chờ (`" + util.UUIDToString(it.ID) + "`)."
		}
	}
	want := intentToken(it)
	for _, ref := range hexRefInText.FindAllString(content, -1) {
		if want != "" && !strings.EqualFold(ref, want) {
			return fmt.Sprintf("Chưa duyệt: mã `%s` trong comment không khớp mã của hành động (`%s`).", ref, want)
		}
	}
	return ""
}

// approveIntentAsMember records the approval for the member who wrote the comment, when that
// member may decide the action: an owner, an admin, or the person who made the action.
func (h *Handler) approveIntentAsMember(ctx context.Context, issue db.Issue, it db.EffectIntent, authorID pgtype.UUID, content string) {
	refuse := func(msg string) { h.postDecisionReply(ctx, issue, msg) }

	member, err := h.Queries.GetMemberByUserAndWorkspace(ctx, db.GetMemberByUserAndWorkspaceParams{UserID: authorID, WorkspaceID: issue.WorkspaceID})
	if err != nil {
		refuse("Chưa duyệt: không xác định được người duyệt.")
		return
	}
	if !h.memberMayDecide(ctx, member, it) {
		refuse("Chưa duyệt: chỉ chủ sở hữu, quản trị viên hoặc người thực hiện hành động này mới duyệt được.")
		return
	}

	note := sanitizeNullBytes(strings.TrimSpace(content))
	if _, err := h.durable.Intents.ApproveAsPerson(ctx, issue.WorkspaceID, member.UserID, it.ID, nil, note); err != nil {
		if errors.Is(err, service.ErrIntentNotPending) {
			refuse("Chưa duyệt: hành động này vừa được xử lý.")
			return
		}
		slog.Warn("comment decision: approve intent", "error", err, "intent_id", util.UUIDToString(it.ID))
		refuse("Chưa duyệt: lỗi khi ghi quyết định. Thử lại hoặc duyệt trong Inbox.")
	}
}

// memberMayDecide reports whether a member may decide an action: an owner, an admin, or the
// member the action was made for.
func (h *Handler) memberMayDecide(ctx context.Context, member db.Member, it db.EffectIntent) bool {
	if member.Role == "owner" || member.Role == "admin" {
		return true
	}
	ev, err := h.Queries.GetEffectEventByIntent(ctx, db.GetEffectEventByIntentParams{IntentID: it.ID, WorkspaceID: it.WorkspaceID})
	return err == nil && ev.MemberID == member.UserID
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
