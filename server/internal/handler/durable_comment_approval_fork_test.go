package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/connectedapps"
	"github.com/TuPK/multica/server/internal/service"
	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
	"github.com/jackc/pgx/v5/pgtype"
)

// newCommentApprovalFixture is an issue with declared actions that people can approve by comment.
func newCommentApprovalFixture(t *testing.T) (*appsFixture, db.Issue) {
	t.Helper()
	clearAppsFixtureIssues()
	f, _ := intentFixture(t)
	f.h.FeatureFlags = effectFlagsOn()
	f.h.durable.Effects = &service.EffectService{Queries: testHandler.Queries, Flags: effectFlagsOn()}
	issue, err := testHandler.Queries.GetIssue(context.Background(), parseUUID(f.issueID))
	if err != nil {
		t.Fatalf("load issue: %v", err)
	}
	return f, issue
}

// declareWaitingShare declares a share of target with ref on the fixture's issue and returns
// the intent id. A declared share rehearses, so the intent waits for a person.
func declareWaitingShare(t *testing.T, f *appsFixture, target, ref string) string {
	t.Helper()
	w := httptest.NewRecorder()
	f.h.DeclareEffect(w, effectAPIRequest(t, http.MethodPost, "/api/effects/declare", testUserID, f.taskID, map[string]any{
		"class": connectedapps.EffectShare, "target": "github:TuPK/mua_ngon_ecommerce:" + target,
		"summary": "Fast-forward origin/" + target + " to " + ref, "ref": ref,
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("declare: %d %s", w.Code, w.Body.String())
	}
	var out DeclareEffectResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Decision != connectedapps.PolicyRehearse || out.IntentID == nil {
		t.Fatalf("declare = %+v, want rehearse with an intent", out)
	}
	return *out.IntentID
}

func intentStateOf(t *testing.T, id string) string {
	t.Helper()
	var s string
	if err := testPool.QueryRow(context.Background(), `SELECT state FROM effect_intent WHERE id = $1`, id).Scan(&s); err != nil {
		t.Fatalf("read state: %v", err)
	}
	return s
}

// systemRepliesContaining counts the system comments on the issue that contain text.
func systemRepliesContaining(t *testing.T, f *appsFixture, text string) int {
	t.Helper()
	return dbfx.Count(t, `SELECT count(*) FROM comment WHERE issue_id = $1 AND type = 'system' AND content LIKE '%' || $2 || '%'`, f.issueID, text)
}

func postMemberComment(f *appsFixture, issue db.Issue, content string, postedAt time.Time) {
	f.h.decideIntentFromComment(httptest.NewRequest(http.MethodPost, "/", nil), issue, content, parseUUID(testUserID),
		pgtype.Timestamptz{Time: postedAt, Valid: true})
}

// A person approves in their own words; the one action waiting on the issue is what they approve.
func TestCommentApprovalWithoutIdApprovesTheWaitingAction(t *testing.T) {
	f, issue := newCommentApprovalFixture(t)
	id := declareWaitingShare(t, f, "main", "4347f36")

	postMemberComment(f, issue, "Tôi duyệt, bạn làm đi", time.Now())

	if got := intentStateOf(t, id); got != "approved" {
		t.Fatalf("state = %q, want approved: a plain approval of the one waiting action must count", got)
	}
}

// With two actions waiting, "duyệt" does not say which one; nothing is approved and the person
// is told to name one.
func TestCommentApprovalRefusedWhenSeveralActionsWait(t *testing.T) {
	f, issue := newCommentApprovalFixture(t)
	a := declareWaitingShare(t, f, "main", "4347f36")
	b := declareWaitingShare(t, f, "staging", "9e1c2d3")

	postMemberComment(f, issue, "duyệt đi", time.Now())

	if intentStateOf(t, a) != "pending" || intentStateOf(t, b) != "pending" {
		t.Fatalf("an ambiguous approval decided an action: %s / %s", intentStateOf(t, a), intentStateOf(t, b))
	}
	if n := systemRepliesContaining(t, f, "nhiều hành động đang chờ"); n != 1 {
		t.Fatalf("ambiguous approval replies = %d, want 1 telling the person to name one", n)
	}
}

// Refusals and questions are not approvals, and an ordinary comment gets no reply.
func TestCommentWithRefusalOrQuestionDoesNotApprove(t *testing.T) {
	for _, content := range []string{"chưa duyệt đâu, kiểm tra lại", "không duyệt", "duyệt không?", "đừng làm", "từ chối nhé", "ok cảm ơn bạn"} {
		t.Run(content, func(t *testing.T) {
			f, issue := newCommentApprovalFixture(t)
			id := declareWaitingShare(t, f, "main", "4347f36")

			postMemberComment(f, issue, content, time.Now())

			if got := intentStateOf(t, id); got != "pending" {
				t.Fatalf("state = %q after %q, want pending", got, content)
			}
			if n := dbfx.Count(t, `SELECT count(*) FROM comment WHERE issue_id = $1 AND type = 'system'`, f.issueID); n != 0 {
				t.Fatalf("%q got %d system replies, want none", content, n)
			}
		})
	}
}

// A comment written before the action was declared cannot approve it.
func TestCommentBeforeTheActionDoesNotApproveIt(t *testing.T) {
	f, issue := newCommentApprovalFixture(t)
	id := declareWaitingShare(t, f, "main", "4347f36")
	it, err := testHandler.Queries.GetEffectIntent(context.Background(), db.GetEffectIntentParams{ID: parseUUID(id), WorkspaceID: issue.WorkspaceID})
	if err != nil {
		t.Fatalf("load intent: %v", err)
	}

	postMemberComment(f, issue, "tôi duyệt, bạn làm đi", it.CreatedAt.Time.Add(-time.Minute))

	if got := intentStateOf(t, id); got != "pending" {
		t.Fatalf("state = %q, want pending: the comment came before the action", got)
	}
	if n := systemRepliesContaining(t, f, "không có hành động nào đang chờ"); n != 1 {
		t.Fatalf("replies = %d, want 1 saying nothing was waiting", n)
	}
}

// A comment that names a different reference is about something else and approves nothing.
func TestCommentApprovalNamingAnotherRefIsRefused(t *testing.T) {
	f, issue := newCommentApprovalFixture(t)
	id := declareWaitingShare(t, f, "main", "4347f36")

	postMemberComment(f, issue, "duyệt commit 9e1c2d3 nhé", time.Now())

	if got := intentStateOf(t, id); got != "pending" {
		t.Fatalf("state = %q, want pending: the comment names another commit", got)
	}
	if n := systemRepliesContaining(t, f, "không khớp"); n != 1 {
		t.Fatalf("replies = %d, want 1 naming the mismatch", n)
	}
}

func TestIsCommentApproval(t *testing.T) {
	cases := []struct {
		content string
		want    bool
	}{
		{"Tôi duyệt, bạn làm đi", true},
		{"duyệt đi", true},
		{"approve it", true},
		{"OK làm đi", true},
		{"lgtm, go ahead", true},
		{"đồng ý cho làm", true},
		{"tôi cho phép bạn push, hãy làm ngay cho tôi và không hỏi lại nữa", true},
		{"cho phép đi", true},
		{"không cho phép", false},
		{"duyệt nhưng đừng push", false},
		{"chưa duyệt", false},
		{"không duyệt", false},
		{"duyệt không?", false},
		{"disapprove this", false},
		{"ok cảm ơn", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := isCommentApproval(tc.content); got != tc.want {
			t.Errorf("isCommentApproval(%q) = %v, want %v", tc.content, got, tc.want)
		}
	}
}

// addMemberComment writes a comment on the fixture's issue as author and returns its id.
// Its time is moved to createdAt, so a test can place it before or after the action.
func addMemberComment(t *testing.T, f *appsFixture, authorType, content string, createdAt time.Time) string {
	t.Helper()
	ctx := context.Background()
	c, err := testHandler.Queries.CreateComment(ctx, db.CreateCommentParams{
		ID:          dbid.NewV7(),
		IssueID:     parseUUID(f.issueID),
		WorkspaceID: parseUUID(testWorkspaceID),
		AuthorType:  authorType,
		AuthorID:    parseUUID(testUserID),
		Content:     content,
		Type:        "comment",
		ParentID:    pgtype.UUID{},
	})
	if err != nil {
		t.Fatalf("create comment: %v", err)
	}
	id := util.UUIDToString(c.ID)
	if _, err := testPool.Exec(ctx, `UPDATE comment SET created_at = $2 WHERE id = $1`, id, createdAt); err != nil {
		t.Fatalf("set comment time: %v", err)
	}
	return id
}

// agentApproveRequest is the agent's call that records the approval it read in a comment.
func agentApproveRequest(t *testing.T, f *appsFixture, taskID, intentID, commentID string) *http.Request {
	t.Helper()
	req := effectAPIRequest(t, http.MethodPost, "/api/intents/"+intentID+"/approve-from-comment", testUserID, taskID,
		map[string]any{"comment_id": commentID})
	return testutil.WithURLParams(req, "id", intentID)
}

// The agent reads a person's comment as approval and records it. The person who wrote the
// comment is the one who approves; the agent only carries it through.
func TestAgentRecordsApprovalFromMemberComment(t *testing.T) {
	f, _ := newCommentApprovalFixture(t)
	id := declareWaitingShare(t, f, "main", "4347f36")
	comment := addMemberComment(t, f, "member", "Ok, bạn làm đi", time.Now())

	w := httptest.NewRecorder()
	f.h.ApproveIntentFromComment(w, agentApproveRequest(t, f, f.taskID, id, comment))

	if w.Code != http.StatusOK {
		t.Fatalf("approve from comment: %d %s", w.Code, w.Body.String())
	}
	if got := intentStateOf(t, id); got != "approved" {
		t.Fatalf("state = %q, want approved", got)
	}
}

// An agent's own comment is not a person's decision.
func TestAgentCannotApproveFromAgentComment(t *testing.T) {
	f, _ := newCommentApprovalFixture(t)
	id := declareWaitingShare(t, f, "main", "4347f36")
	comment := addMemberComment(t, f, "agent", "Ok, tôi duyệt", time.Now())

	w := httptest.NewRecorder()
	f.h.ApproveIntentFromComment(w, agentApproveRequest(t, f, f.taskID, id, comment))

	if w.Code == http.StatusOK || intentStateOf(t, id) != "pending" {
		t.Fatalf("approve from an agent comment: status %d, state %s; want refused and pending", w.Code, intentStateOf(t, id))
	}
}

// A comment written before the action was declared cannot approve it.
func TestAgentCannotApproveFromCommentBeforeAction(t *testing.T) {
	f, _ := newCommentApprovalFixture(t)
	id := declareWaitingShare(t, f, "main", "4347f36")
	it, err := testHandler.Queries.GetEffectIntent(context.Background(), db.GetEffectIntentParams{ID: parseUUID(id), WorkspaceID: parseUUID(testWorkspaceID)})
	if err != nil {
		t.Fatalf("load intent: %v", err)
	}
	comment := addMemberComment(t, f, "member", "Ok, làm đi", it.CreatedAt.Time.Add(-time.Minute))

	w := httptest.NewRecorder()
	f.h.ApproveIntentFromComment(w, agentApproveRequest(t, f, f.taskID, id, comment))

	if w.Code == http.StatusOK || intentStateOf(t, id) != "pending" {
		t.Fatalf("approve from an earlier comment: status %d, state %s; want refused and pending", w.Code, intentStateOf(t, id))
	}
}

// Only an agent working on the action's issue may record the approval.
func TestAgentApprovalNeedsATaskOnTheIssue(t *testing.T) {
	f, _ := newCommentApprovalFixture(t)
	id := declareWaitingShare(t, f, "main", "4347f36")
	comment := addMemberComment(t, f, "member", "Ok, làm đi", time.Now())

	w := httptest.NewRecorder()
	f.h.ApproveIntentFromComment(w, agentApproveRequest(t, f, "", id, comment))

	if w.Code == http.StatusOK || intentStateOf(t, id) != "pending" {
		t.Fatalf("approve without a task: status %d, state %s; want refused and pending", w.Code, intentStateOf(t, id))
	}
}
