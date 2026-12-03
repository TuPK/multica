package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/testutil"
)

// fakeJobActions records the changes the service asks the app to make. A
// closing that is applied moves the job to done, as the real path does, so later
// replies see it closed.
type fakeJobActions struct {
	f *jobNoticeFixture

	mu      sync.Mutex
	closed  []string
	revised []jobRevision
	result  JobActionResult
	err     error
}

type jobRevision struct{ issue, user, note string }

func (a *fakeJobActions) CloseIssue(ctx context.Context, ws, user, issue pgtype.UUID) (JobActionResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err != nil || a.result != JobActionApplied {
		return a.result, a.err
	}
	id := uuidString(issue)
	a.closed = append(a.closed, id)
	a.f.fx.Exec(a.f.t, `UPDATE issue SET status = 'done' WHERE id = $1`, id)
	return JobActionApplied, nil
}

func (a *fakeJobActions) AddRevisionComment(ctx context.Context, ws, user, issue pgtype.UUID, note string) (JobActionResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err != nil || a.result != JobActionApplied {
		return a.result, a.err
	}
	a.revised = append(a.revised, jobRevision{issue: uuidString(issue), user: uuidString(user), note: note})
	return JobActionApplied, nil
}

func (a *fakeJobActions) calls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.closed) + len(a.revised)
}

type jobReplyFixture struct {
	*jobNoticeFixture
	actions *fakeJobActions
	svc2    *JobReplyService
}

func newJobReplyFixture(t *testing.T) *jobReplyFixture {
	t.Helper()
	f := newJobNoticeFixture(t)
	actions := &fakeJobActions{f: f}
	rs := NewJobReplyService(f.q, actions, "https://app.example")
	rs.now = func() time.Time { return f.clock }
	return &jobReplyFixture{jobNoticeFixture: f, actions: actions, svc2: rs}
}

// waiting files a job that needs the person, sends its notice, and returns the
// job and the number the notice carries.
func (f *jobReplyFixture) waiting(p jobNoticePerson, title string) (string, int) {
	f.t.Helper()
	issue := f.fx.Issue(f.t, title, testutil.Cols{"requester_user_id": p.userID, "creator_type": "member", "creator_id": f.owner, "status": "in_review"})
	f.onStatus(issue, "in_review", "in_review")
	f.deliver()
	row := f.onlyRow(issue)
	if row.State != "sent" {
		f.t.Fatalf("notice state = %q, want sent", row.State)
	}
	return issue, row.Ref
}

func (f *jobReplyFixture) binding(p jobNoticePerson) channel.Binding {
	return channel.Binding{
		WorkspaceID:    mustTestUUID(f.ws),
		DelegoraUserID: mustTestUUID(p.userID),
		InstallationID: mustTestUUID(f.install),
		ChannelType:    jobNoticeChat,
		ChannelUserID:  p.chatID,
	}
}

func (f *jobReplyFixture) apply(b channel.Binding, r JobReply) (string, bool) {
	f.t.Helper()
	answer, handled, err := f.svc2.Apply(context.Background(), b, r)
	if err != nil {
		f.t.Fatalf("Apply(%+v): %v", r, err)
	}
	return answer, handled
}

func (f *jobReplyFixture) status(issue string) string {
	f.t.Helper()
	var s string
	if err := f.pool.QueryRow(context.Background(), `SELECT status FROM issue WHERE id = $1`, issue).Scan(&s); err != nil {
		f.t.Fatalf("read status: %v", err)
	}
	return s
}

func wantContains(t *testing.T, answer string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(answer, p) {
			t.Fatalf("answer %q does not contain %q", answer, p)
		}
	}
}

func TestJobReplyDoneWithANumberClosesThatJob(t *testing.T) {
	f := newJobReplyFixture(t)
	p := f.member(true)
	first, ref1 := f.waiting(p, "Quote for printing")
	second, ref2 := f.waiting(p, "Poster layout")
	if ref1 == ref2 {
		t.Fatalf("refs = %d, %d", ref1, ref2)
	}

	answer, handled := f.apply(f.binding(p), JobReply{Verb: JobReplyDone, Ref: ref2})
	if !handled {
		t.Fatal("a reply with a number was not handled")
	}
	wantContains(t, answer, fmt.Sprintf("#%d", ref2), "Poster layout")
	if len(f.actions.closed) != 1 || f.actions.closed[0] != second {
		t.Fatalf("closed = %v, want only %s", f.actions.closed, second)
	}
	if got := f.status(first); got != "in_review" {
		t.Fatalf("the other job moved to %q", got)
	}
}

func TestJobReplyReviseCommentsAsThePerson(t *testing.T) {
	f := newJobReplyFixture(t)
	p := f.member(true)
	issue, ref := f.waiting(p, "Quote for printing")

	answer, handled := f.apply(f.binding(p), JobReply{Verb: JobReplyRevise, Ref: ref, Note: "thêm giá"})
	if !handled {
		t.Fatal("not handled")
	}
	wantContains(t, answer, fmt.Sprintf("#%d", ref))
	if len(f.actions.revised) != 1 {
		t.Fatalf("revised = %+v", f.actions.revised)
	}
	got := f.actions.revised[0]
	if got.issue != issue || got.user != p.userID || got.note != "thêm giá" {
		t.Fatalf("revision = %+v", got)
	}
	if len(f.actions.closed) != 0 {
		t.Fatalf("a revision closed the job: %v", f.actions.closed)
	}
}

func TestJobReplyWithoutANumberAppliesToTheOnlyWaitingJob(t *testing.T) {
	f := newJobReplyFixture(t)
	p := f.member(true)
	issue, _ := f.waiting(p, "Quote for printing")

	if _, handled := f.apply(f.binding(p), JobReply{Verb: JobReplyDone}); !handled {
		t.Fatal("not handled")
	}
	if len(f.actions.closed) != 1 || f.actions.closed[0] != issue {
		t.Fatalf("closed = %v, want %s", f.actions.closed, issue)
	}

	other := f.member(true)
	issue2, _ := f.waiting(other, "Poster layout")
	if _, handled := f.apply(f.binding(other), JobReply{Verb: JobReplyRevise, Note: "bigger logo"}); !handled {
		t.Fatal("not handled")
	}
	if len(f.actions.revised) != 1 || f.actions.revised[0].issue != issue2 {
		t.Fatalf("revised = %+v, want a comment on %s", f.actions.revised, issue2)
	}
}

func TestJobReplyWithoutANumberAsksWhenSeveralJobsWait(t *testing.T) {
	f := newJobReplyFixture(t)
	p := f.member(true)
	a, refA := f.waiting(p, "Quote for printing")
	b, refB := f.waiting(p, "Poster layout")

	for _, r := range []JobReply{{Verb: JobReplyDone}, {Verb: JobReplyRevise, Note: "thêm giá"}} {
		answer, handled := f.apply(f.binding(p), r)
		if !handled {
			t.Fatalf("%+v not handled", r)
		}
		wantContains(t, answer, fmt.Sprintf("#%d", refA), fmt.Sprintf("#%d", refB), "chưa đổi gì")
	}
	if f.actions.calls() != 0 {
		t.Fatalf("a reply without a number changed something: %+v", f.actions)
	}
	if f.status(a) != "in_review" || f.status(b) != "in_review" {
		t.Fatal("a job moved")
	}
}

func TestJobReplyWithoutANumberAndNothingWaiting(t *testing.T) {
	f := newJobReplyFixture(t)
	p := f.member(true)
	answer, handled := f.apply(f.binding(p), JobReply{Verb: JobReplyDone})
	if !handled {
		t.Fatal("not handled")
	}
	wantContains(t, answer, "không có việc nào", "chưa đổi gì")
	if f.actions.calls() != 0 {
		t.Fatal("something changed")
	}
}

func TestJobReplyAnotherPersonsNumberIsNotFound(t *testing.T) {
	f := newJobReplyFixture(t)
	owner := f.member(true)
	stranger := f.member(true)
	theirs, _ := f.waiting(owner, "Quote for printing")

	// The stranger has no notice #1; the owner's #1 must not answer for them.
	answer, handled := f.apply(f.binding(stranger), JobReply{Verb: JobReplyDone, Ref: 1})
	if !handled {
		t.Fatal("not handled")
	}
	wantContains(t, answer, "không tìm thấy", "#1")
	if strings.Contains(answer, "Quote for printing") {
		t.Fatalf("the answer names another person's job: %q", answer)
	}
	if f.actions.calls() != 0 || f.status(theirs) != "in_review" {
		t.Fatal("another person's job changed")
	}

	// A stranger with a notice of their own gets their own job under the same number.
	mine, ref := f.waiting(stranger, "Poster layout")
	if ref != 1 {
		t.Fatalf("the stranger's first number = %d, want 1", ref)
	}
	f.apply(f.binding(stranger), JobReply{Verb: JobReplyDone, Ref: 1})
	if len(f.actions.closed) != 1 || f.actions.closed[0] != mine {
		t.Fatalf("closed = %v, want only %s", f.actions.closed, mine)
	}
	if f.status(theirs) != "in_review" {
		t.Fatal("the owner's job moved")
	}
}

func TestJobReplyNumbersAndJobsDoNotCrossWorkspaces(t *testing.T) {
	a := newJobReplyFixture(t)
	b := newJobReplyFixture(t)
	person := a.member(true)
	// The same account is a member of the other workspace with a chat linked on its bot.
	b.fx.Member(t, b.ws, person.userID, "member")
	inB := jobNoticePerson{userID: person.userID, chatID: person.chatID + "-b"}
	b.link(inB)

	jobA1, _ := a.waiting(person, "Job in A one")
	jobA2, _ := a.waiting(person, "Job in A two")
	jobB, refB := b.waiting(inB, "Job in B")
	if refB != 1 {
		t.Fatalf("number in B = %d, want its own count from 1", refB)
	}

	// #2 exists in A only.
	answer, _ := b.apply(b.binding(inB), JobReply{Verb: JobReplyDone, Ref: 2})
	wantContains(t, answer, "không tìm thấy")
	if b.actions.calls() != 0 || a.status(jobA2) != "in_review" {
		t.Fatal("a number from the other workspace changed a job")
	}

	// Without a number, only B's one job waits in B, whatever A holds.
	b.apply(b.binding(inB), JobReply{Verb: JobReplyDone})
	if len(b.actions.closed) != 1 || b.actions.closed[0] != jobB {
		t.Fatalf("closed in B = %v, want %s", b.actions.closed, jobB)
	}
	// And #1 in A is A's own first job.
	a.apply(a.binding(person), JobReply{Verb: JobReplyDone, Ref: 1})
	if len(a.actions.closed) != 1 || a.actions.closed[0] != jobA1 {
		t.Fatalf("closed in A = %v, want %s", a.actions.closed, jobA1)
	}

	// Rights follow the workspace: a viewer in B is still a member in A.
	b.fx.Exec(t, `UPDATE member SET role = 'viewer' WHERE workspace_id = $1 AND user_id = $2`, b.ws, person.userID)
	jobB2, _ := b.waiting(inB, "Second job in B")
	answer, _ = b.apply(b.binding(inB), JobReply{Verb: JobReplyDone})
	wantContains(t, answer, "chỉ có quyền xem")
	if b.status(jobB2) != "in_review" {
		t.Fatal("a viewer closed a job")
	}
	if _, handled := a.apply(a.binding(person), JobReply{Verb: JobReplyDone, Ref: 2}); !handled || len(a.actions.closed) != 2 {
		t.Fatalf("the member right in A was lost: closed = %v", a.actions.closed)
	}
}

func TestJobReplyExpiredNumber(t *testing.T) {
	f := newJobReplyFixture(t)
	p := f.member(true)
	issue, ref := f.waiting(p, "Quote for printing")

	f.clock = f.clock.Add(jobNoticeRefTTL + time.Minute)
	answer, handled := f.apply(f.binding(p), JobReply{Verb: JobReplyDone, Ref: ref})
	if !handled {
		t.Fatal("not handled")
	}
	wantContains(t, answer, "hết hạn", "chưa đổi gì")
	if f.actions.calls() != 0 || f.status(issue) != "in_review" {
		t.Fatal("an expired number changed the job")
	}

	// An expired number is not counted as waiting either.
	answer, _ = f.apply(f.binding(p), JobReply{Verb: JobReplyDone})
	wantContains(t, answer, "không có việc nào")
	if f.actions.calls() != 0 {
		t.Fatal("something changed")
	}
}

func TestJobReplyClosedJobNumberNoLongerAnswers(t *testing.T) {
	f := newJobReplyFixture(t)
	p := f.member(true)
	issue, ref := f.waiting(p, "Quote for printing")
	f.fx.Exec(t, `UPDATE issue SET status = 'done' WHERE id = $1`, issue)

	answer, _ := f.apply(f.binding(p), JobReply{Verb: JobReplyRevise, Ref: ref, Note: "thêm giá"})
	wantContains(t, answer, fmt.Sprintf("#%d", ref), "đã đóng", "chưa đổi gì")
	if f.actions.calls() != 0 {
		t.Fatal("a closed job was changed")
	}
}

func TestJobReplyViewerIsRefused(t *testing.T) {
	f := newJobReplyFixture(t)
	p := f.member(true)
	issue, ref := f.waiting(p, "Quote for printing")
	f.fx.Exec(t, `UPDATE member SET role = 'viewer' WHERE workspace_id = $1 AND user_id = $2`, f.ws, p.userID)

	for _, r := range []JobReply{{Verb: JobReplyDone, Ref: ref}, {Verb: JobReplyRevise, Ref: ref, Note: "thêm giá"}, {Verb: JobReplyDone}} {
		answer, handled := f.apply(f.binding(p), r)
		if !handled {
			t.Fatalf("%+v not handled", r)
		}
		wantContains(t, answer, "chỉ có quyền xem", "chưa đổi gì")
	}
	if f.actions.calls() != 0 || f.status(issue) != "in_review" {
		t.Fatal("a viewer changed a job")
	}
}

func TestJobReplyPersonWhoLeftTheWorkspaceChangesNothing(t *testing.T) {
	f := newJobReplyFixture(t)
	p := f.member(true)
	_, ref := f.waiting(p, "Quote for printing")
	f.fx.Exec(t, `DELETE FROM member WHERE workspace_id = $1 AND user_id = $2`, f.ws, p.userID)

	answer, handled := f.apply(f.binding(p), JobReply{Verb: JobReplyDone, Ref: ref})
	if !handled {
		t.Fatal("not handled")
	}
	wantContains(t, answer, "không còn là thành viên")
	if f.actions.calls() != 0 {
		t.Fatal("a person who left changed a job")
	}
}

func TestJobReplyReviseWithoutContentAsksForIt(t *testing.T) {
	f := newJobReplyFixture(t)
	p := f.member(true)
	_, ref := f.waiting(p, "Quote for printing")

	for _, note := range []string{"", "  \n "} {
		answer, handled := f.apply(f.binding(p), JobReply{Verb: JobReplyRevise, Ref: ref, Note: note})
		if !handled {
			t.Fatal("not handled")
		}
		wantContains(t, answer, fmt.Sprintf("SỬA %d", ref), "chưa đổi gì")
	}
	// Without a number too, when one job waits.
	answer, _ := f.apply(f.binding(p), JobReply{Verb: JobReplyRevise})
	wantContains(t, answer, fmt.Sprintf("SỬA %d", ref))
	if f.actions.calls() != 0 {
		t.Fatal("a revision without content was posted")
	}
}

func TestJobReplyCompanyDecisionIsAnsweredWithALink(t *testing.T) {
	f := newJobReplyFixture(t)
	p := f.member(true)
	issue, ref := f.waiting(p, "Budget proposal")
	f.fx.Insert(t, "proposal", testutil.Cols{
		"workspace_id": f.ws, "squad_id": uuid.NewString(), "issue_id": issue,
		"state": "pending", "created_by_type": "agent", "created_by_id": uuid.NewString(),
	})
	f.fx.Cleanup(t, "DELETE FROM proposal WHERE workspace_id = $1", f.ws)

	for _, r := range []JobReply{{Verb: JobReplyDone, Ref: ref}, {Verb: JobReplyRevise, Ref: ref, Note: "thêm giá"}, {Verb: JobReplyDone}} {
		answer, handled := f.apply(f.binding(p), r)
		if !handled {
			t.Fatalf("%+v not handled", r)
		}
		wantContains(t, answer, "quyết định của công ty", "https://app.example/"+f.slug+"/")
	}
	if f.actions.calls() != 0 || f.status(issue) != "in_review" {
		t.Fatal("a company decision was changed from chat")
	}
}

func TestJobReplyRefusedByTheAppChangesNothing(t *testing.T) {
	f := newJobReplyFixture(t)
	p := f.member(true)
	issue, ref := f.waiting(p, "Quote for printing")
	f.actions.result = JobActionRefused

	for _, r := range []JobReply{{Verb: JobReplyDone, Ref: ref}, {Verb: JobReplyRevise, Ref: ref, Note: "thêm giá"}} {
		answer, handled := f.apply(f.binding(p), r)
		if !handled {
			t.Fatalf("%+v not handled", r)
		}
		wantContains(t, answer, "không có quyền", "chưa đổi gì", "https://app.example/")
	}
	if f.actions.calls() != 0 || f.status(issue) != "in_review" {
		t.Fatal("a refused change was applied")
	}
}

func TestJobReplyActionFailureIsAnError(t *testing.T) {
	f := newJobReplyFixture(t)
	p := f.member(true)
	_, ref := f.waiting(p, "Quote for printing")
	f.actions.err = fmt.Errorf("server unavailable")

	answer, _, err := f.svc2.Apply(context.Background(), f.binding(p), JobReply{Verb: JobReplyDone, Ref: ref})
	if err == nil || answer != "" {
		t.Fatalf("answer = %q, err = %v; a failure must not read as a success", answer, err)
	}
}

func TestJobReplyUnknownVerbIsNotHandled(t *testing.T) {
	f := newJobReplyFixture(t)
	p := f.member(true)
	answer, handled := f.apply(f.binding(p), JobReply{})
	if handled || answer != "" {
		t.Fatalf("answer = %q, handled = %v; a message that is not a reply goes to the conversation", answer, handled)
	}
}
