package handler

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/TuPK/multica/server/internal/service"
)

func jobReplyIssueStatus(t *testing.T, issueID string) string {
	t.Helper()
	var status string
	dbfx.QueryRow(t, `SELECT status FROM issue WHERE id = $1`, issueID).Scan(&status)
	return status
}

func jobReplyComments(t *testing.T, issueID string) (n int, author, content string) {
	t.Helper()
	dbfx.QueryRow(t, `SELECT count(*) FROM comment WHERE issue_id = $1`, issueID).Scan(&n)
	if n > 0 {
		dbfx.QueryRow(t, `SELECT author_id::text, content FROM comment WHERE issue_id = $1 ORDER BY created_at DESC LIMIT 1`, issueID).Scan(&author, &content)
	}
	return
}

func TestJobReplyActionsRunTheIssueHandlersAsTheMember(t *testing.T) {
	actions := NewJobReplyActions(testHandler)
	ctx := context.Background()
	ws, user := mustUUID(t, testWorkspaceID), mustUUID(t, testUserID)

	issueID := createTestIssue(t, "Job closed from chat", "in_review", "none")
	defer deleteTestIssue(t, issueID)
	issue := mustUUID(t, issueID)

	res, err := actions.AddRevisionComment(ctx, ws, user, issue, "thêm giá")
	if err != nil || res != service.JobActionApplied {
		t.Fatalf("AddRevisionComment = %v, %v", res, err)
	}
	if n, author, content := jobReplyComments(t, issueID); n != 1 || author != testUserID || content != "thêm giá" {
		t.Fatalf("comments = %d, author %q, content %q; want one written by the member", n, author, content)
	}

	res, err = actions.CloseIssue(ctx, ws, user, issue)
	if err != nil || res != service.JobActionApplied {
		t.Fatalf("CloseIssue = %v, %v", res, err)
	}
	if got := jobReplyIssueStatus(t, issueID); got != "done" {
		t.Fatalf("status = %q, want done", got)
	}
}

func TestJobReplyActionsRefuseAViewerAndANonMember(t *testing.T) {
	actions := NewJobReplyActions(testHandler)
	ctx := context.Background()
	ws := mustUUID(t, testWorkspaceID)

	viewer := dbfx.User(t, "job reply viewer", fmt.Sprintf("job-reply-viewer-%s@delegora.test", uuid.NewString()[:8]))
	dbfx.Member(t, testWorkspaceID, viewer, "viewer")
	outsider := dbfx.User(t, "job reply outsider", fmt.Sprintf("job-reply-outsider-%s@delegora.test", uuid.NewString()[:8]))

	issueID := createTestIssue(t, "Job a viewer cannot close", "in_review", "none")
	defer deleteTestIssue(t, issueID)
	issue := mustUUID(t, issueID)

	for name, person := range map[string]string{"viewer": viewer, "non-member": outsider} {
		res, err := actions.CloseIssue(ctx, ws, mustUUID(t, person), issue)
		if err != nil || res != service.JobActionRefused {
			t.Fatalf("%s CloseIssue = %v, %v; want a refusal", name, res, err)
		}
		res, err = actions.AddRevisionComment(ctx, ws, mustUUID(t, person), issue, "thêm giá")
		if err != nil || res != service.JobActionRefused {
			t.Fatalf("%s AddRevisionComment = %v, %v; want a refusal", name, res, err)
		}
	}
	if got := jobReplyIssueStatus(t, issueID); got != "in_review" {
		t.Fatalf("status = %q; a refused person moved the job", got)
	}
	if n, _, _ := jobReplyComments(t, issueID); n != 0 {
		t.Fatalf("comments = %d; a refused person commented", n)
	}
}
