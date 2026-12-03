package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/testutil"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// jobNoticeChat is the chat app the fixture registers its notifier under. The
// service is channel-neutral; the fixture needs no real adapter.
const jobNoticeChat = channel.Type("zalo")

// fakeJobNotifier stands in for the chat platform. It records each message and
// answers with the errors it is given, in order, then with nil.
type fakeJobNotifier struct {
	mu   sync.Mutex
	sent []jobNoticeSend
	errs []error
}

type jobNoticeSend struct {
	binding channel.Binding
	msg     channel.Message
}

func (f *fakeJobNotifier) Send(_ context.Context, b channel.Binding, m channel.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, jobNoticeSend{binding: b, msg: m})
	if len(f.errs) > 0 {
		err := f.errs[0]
		f.errs = f.errs[1:]
		return err
	}
	return nil
}

// to returns what was sent to one chat id.
func (f *fakeJobNotifier) to(chatID string) []jobNoticeSend {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []jobNoticeSend
	for _, s := range f.sent {
		if s.binding.ChannelUserID == chatID {
			out = append(out, s)
		}
	}
	return out
}

func (f *fakeJobNotifier) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

var jobNoticeSeq atomic.Int64

// jobNoticeStart is the test clock's starting instant: 09:00 UTC.
var jobNoticeStart = time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)

// jobNoticePerson is a workspace member and the chat they linked.
type jobNoticePerson struct {
	userID string
	chatID string
}

type jobNoticeFixture struct {
	t        *testing.T
	pool     *pgxpool.Pool
	q        *db.Queries
	fx       *testutil.Fixture
	ws       string
	slug     string
	owner    string
	install  string
	flag     *featureflag.StaticProvider
	svc      *JobNoticeService
	notifier *fakeJobNotifier
	clock    time.Time
}

func newJobNoticeFixture(t *testing.T) *jobNoticeFixture {
	t.Helper()
	pool := sharedTestPool(t)
	n := jobNoticeSeq.Add(1)
	fx := testutil.New(pool, "", "")
	owner := fx.User(t, "notice owner", fmt.Sprintf("job-notice-owner-%d@delegora.test", n))
	slug := fmt.Sprintf("job-notice-ws-%d", n)
	ws := fx.Workspace(t, "job notice ws", slug)
	fx.Member(t, ws, owner, "owner")
	fx.WorkspaceID = ws
	fx.UserID = owner
	// The queue and the preference table have no foreign keys, so the workspace
	// teardown leaves their rows behind.
	fx.Cleanup(t, "DELETE FROM job_notice_delivery WHERE workspace_id = $1", ws)
	fx.Cleanup(t, "DELETE FROM job_notice_preference WHERE workspace_id = $1", ws)
	fx.Cleanup(t, "DELETE FROM brief_push_preference WHERE workspace_id = $1", ws)

	install := fx.Insert(t, "channel_installation", testutil.Cols{
		"workspace_id": ws, "agent_id": uuid.NewString(), "channel_type": string(jobNoticeChat),
		"installer_user_id": owner, "status": "active",
		"config": fmt.Sprintf(`{"app_id":"job-notice-bot-%d"}`, n),
	})

	provider := featureflag.NewStaticProvider()
	provider.Set(featureflags.ZaloChannel, featureflag.Rule{Default: true})
	f := &jobNoticeFixture{
		t: t, pool: pool, q: db.New(pool), fx: fx, ws: ws, slug: slug, owner: owner,
		install: install, flag: provider, notifier: &fakeJobNotifier{}, clock: jobNoticeStart,
	}
	f.svc = NewJobNoticeService(f.q, pool, "https://app.example", featureflag.NewService(provider))
	f.svc.now = func() time.Time { return f.clock }
	f.svc.RegisterNotifier(jobNoticeChat, f.notifier)
	return f
}

func (f *jobNoticeFixture) setFlag(on bool) {
	f.flag.Set(featureflags.ZaloChannel, featureflag.Rule{Default: on})
}

// member adds a workspace member. With linked they also have a chat bound to the
// fixture's installation.
func (f *jobNoticeFixture) member(linked bool) jobNoticePerson {
	f.t.Helper()
	seq := jobNoticeSeq.Add(1)
	userID := f.fx.User(f.t, fmt.Sprintf("notice member %d", seq), fmt.Sprintf("job-notice-member-%d@delegora.test", seq))
	f.fx.Member(f.t, f.ws, userID, "member")
	p := jobNoticePerson{userID: userID, chatID: fmt.Sprintf("chat-%d", seq)}
	if linked {
		f.link(p)
	}
	return p
}

func (f *jobNoticeFixture) link(p jobNoticePerson) string {
	f.t.Helper()
	return f.fx.Insert(f.t, "channel_user_binding", testutil.Cols{
		"workspace_id": f.ws, "multica_user_id": p.userID, "installation_id": f.install,
		"channel_type": string(jobNoticeChat), "channel_user_id": p.chatID,
	})
}

// preference writes a person's choice.
func (f *jobNoticeFixture) preference(p jobNoticePerson, enabled, summary bool) {
	f.t.Helper()
	f.fx.InsertNoID(f.t, "job_notice_preference", testutil.Cols{
		"workspace_id": f.ws, "user_id": p.userID, "enabled": enabled, "include_summary": summary,
	}, "workspace_id = $1 AND user_id = $2", f.ws, p.userID)
}

// issue files a job asked for by requester.
func (f *jobNoticeFixture) issue(requester jobNoticePerson, title string) string {
	f.t.Helper()
	return f.fx.Issue(f.t, title, testutil.Cols{"requester_user_id": requester.userID, "creator_type": "member", "creator_id": f.owner})
}

func (f *jobNoticeFixture) onStatus(issueID, status, category string) {
	f.t.Helper()
	if err := f.svc.OnIssueStatus(context.Background(), mustTestUUID(issueID), status, category); err != nil {
		f.t.Fatalf("OnIssueStatus(%s): %v", status, err)
	}
}

func (f *jobNoticeFixture) deliver() {
	f.t.Helper()
	if err := f.svc.Deliver(context.Background()); err != nil {
		f.t.Fatalf("Deliver: %v", err)
	}
}

type noticeRow struct {
	User      string
	Milestone string
	State     string
	LastError string
	Ref       int
	Attempts  int
	Next      time.Time
	Expires   time.Time
}

// rows reads the queue rows of one issue, oldest first.
func (f *jobNoticeFixture) rows(issueID string) []noticeRow {
	f.t.Helper()
	res, err := f.pool.Query(context.Background(), `
		SELECT user_id::text, milestone, state, last_error, ref_number, attempts, next_attempt_at, expires_at
		FROM job_notice_delivery WHERE issue_id = $1 ORDER BY created_at, milestone`, issueID)
	if err != nil {
		f.t.Fatalf("read rows: %v", err)
	}
	defer res.Close()
	var out []noticeRow
	for res.Next() {
		var r noticeRow
		if err := res.Scan(&r.User, &r.Milestone, &r.State, &r.LastError, &r.Ref, &r.Attempts, &r.Next, &r.Expires); err != nil {
			f.t.Fatalf("scan row: %v", err)
		}
		out = append(out, r)
	}
	return out
}

func (f *jobNoticeFixture) onlyRow(issueID string) noticeRow {
	f.t.Helper()
	rows := f.rows(issueID)
	if len(rows) != 1 {
		f.t.Fatalf("rows for the issue = %+v, want exactly one", rows)
	}
	return rows[0]
}

func (f *jobNoticeFixture) wantNoRows(issueID, why string) {
	f.t.Helper()
	if rows := f.rows(issueID); len(rows) != 0 {
		f.t.Fatalf("%s: rows = %+v, want none", why, rows)
	}
}

func TestJobNoticeMilestoneMapping(t *testing.T) {
	for _, tc := range []struct {
		status, category string
		want             JobMilestone
		ok               bool
	}{
		{"in_review", "in_review", JobMilestoneNeedsYou, true},
		{"blocked", "blocked", JobMilestoneNeedsYou, true},
		{"done", "done", JobMilestoneDone, true},
		{"in_review", "", JobMilestoneNeedsYou, true},
		{"done", "", JobMilestoneDone, true},
		// A custom status is judged by its category.
		{"qa_signoff", "done", JobMilestoneDone, true},
		{"qa_signoff", "completed", JobMilestoneDone, true},
		{"qa_signoff", "started", "", false},
		{"qa_signoff", "in_progress", "", false},
		{"cancelled", "cancelled", "", false},
		{"qa_dropped", "closed", "", false},
		{"in_progress", "in_progress", "", false},
		{"todo", "todo", "", false},
		{"backlog", "", "", false},
		{"", "", "", false},
	} {
		got, ok := jobMilestoneFor(tc.status, tc.category)
		if got != tc.want || ok != tc.ok {
			t.Errorf("jobMilestoneFor(%q, %q) = %q, %v; want %q, %v", tc.status, tc.category, got, ok, tc.want, tc.ok)
		}
	}
}

func TestJobNoticeInReviewQueuesOneNeedsYouRow(t *testing.T) {
	f := newJobNoticeFixture(t)
	req := f.member(true)
	issue := f.issue(req, "Quote for the printing job")

	f.onStatus(issue, "in_review", "in_review")

	row := f.onlyRow(issue)
	if row.User != req.userID || row.Milestone != "needs_you" || row.State != "pending" || row.Attempts != 0 {
		t.Fatalf("row = %+v", row)
	}
	if !row.Next.Equal(f.clock) {
		t.Fatalf("first attempt at %v, want it due now (%v)", row.Next, f.clock)
	}
	if want := f.clock.Add(7 * 24 * time.Hour); !row.Expires.Equal(want) {
		t.Fatalf("expires_at = %v, want %v", row.Expires, want)
	}
	f.onStatus(issue, "blocked", "blocked")
	if got := f.onlyRow(issue); got.Milestone != "needs_you" {
		t.Fatalf("blocked after in_review must not add a row: %+v", f.rows(issue))
	}
}

func TestJobNoticeBlockedAlsoNeedsYou(t *testing.T) {
	f := newJobNoticeFixture(t)
	req := f.member(true)
	issue := f.issue(req, "Stuck job")
	f.onStatus(issue, "blocked", "blocked")
	if row := f.onlyRow(issue); row.Milestone != "needs_you" {
		t.Fatalf("row = %+v", row)
	}
}

func TestJobNoticeBackAndForthSendsOnce(t *testing.T) {
	f := newJobNoticeFixture(t)
	req := f.member(true)
	issue := f.issue(req, "Flip flop")

	for i := 0; i < 3; i++ {
		f.onStatus(issue, "in_review", "in_review")
		f.clock = f.clock.Add(5 * time.Second)
		f.onStatus(issue, "in_progress", "in_progress")
		f.clock = f.clock.Add(5 * time.Second)
	}
	f.onStatus(issue, "in_review", "in_review")
	f.onStatus(issue, "in_review", "in_review")

	if rows := f.rows(issue); len(rows) != 1 {
		t.Fatalf("rows after flipping back and forth = %+v, want one", rows)
	}
	f.deliver()
	if got := len(f.notifier.to(req.chatID)); got != 1 {
		t.Fatalf("messages sent = %d, want 1", got)
	}
	// Once it is sent, another trip to in_review adds nothing and sends nothing.
	f.onStatus(issue, "in_review", "in_review")
	f.deliver()
	if got := len(f.notifier.to(req.chatID)); got != 1 || len(f.rows(issue)) != 1 {
		t.Fatalf("after a sent notice: messages = %d, rows = %+v", got, f.rows(issue))
	}
}

func TestJobNoticeConcurrentStatusEventsMakeOneRow(t *testing.T) {
	f := newJobNoticeFixture(t)
	req := f.member(true)
	issue := f.issue(req, "Raced")

	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- f.svc.OnIssueStatus(context.Background(), mustTestUUID(issue), "in_review", "in_review")
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("OnIssueStatus: %v", err)
		}
	}
	if rows := f.rows(issue); len(rows) != 1 {
		t.Fatalf("rows = %+v, want one", rows)
	}
}

func TestJobNoticeRefNumbersAreCountedPerPersonAndNeverShared(t *testing.T) {
	f := newJobNoticeFixture(t)
	a, b := f.member(true), f.member(true)
	const n = 6
	var issuesA []string
	for i := 0; i < n; i++ {
		issuesA = append(issuesA, f.issue(a, fmt.Sprintf("A job %d", i)))
	}
	issueB := f.issue(b, "B job")

	// All of A's notices are queued at once: the numbers must still be distinct.
	var wg sync.WaitGroup
	for _, id := range issuesA {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f.svc.OnIssueStatus(context.Background(), mustTestUUID(id), "in_review", "in_review"); err != nil {
				t.Errorf("OnIssueStatus: %v", err)
			}
		}()
	}
	wg.Wait()
	f.onStatus(issueB, "in_review", "in_review")

	seen := map[int]bool{}
	for _, id := range issuesA {
		row := f.onlyRow(id)
		if row.Ref < 1 || seen[row.Ref] {
			t.Fatalf("ref %d is repeated or not positive: %+v", row.Ref, row)
		}
		seen[row.Ref] = true
	}
	if len(seen) != n {
		t.Fatalf("refs = %v, want %d distinct", seen, n)
	}
	if got := f.onlyRow(issueB).Ref; got != 1 {
		t.Fatalf("another person's first notice is #%d, want #1", got)
	}
}

func TestJobNoticeDoneIsAnotherRow(t *testing.T) {
	f := newJobNoticeFixture(t)
	req := f.member(true)
	issue := f.issue(req, "Finish me")

	f.onStatus(issue, "in_review", "in_review")
	f.onStatus(issue, "done", "done")

	rows := f.rows(issue)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want needs_you and done", rows)
	}
	got := map[string]int{}
	for _, r := range rows {
		got[r.Milestone] = r.Ref
	}
	if got["needs_you"] == 0 || got["done"] == 0 || got["needs_you"] == got["done"] {
		t.Fatalf("milestones and numbers = %v", got)
	}
	f.onStatus(issue, "done", "done")
	if len(f.rows(issue)) != 2 {
		t.Fatalf("done twice added a row: %+v", f.rows(issue))
	}
}

func TestJobNoticeCustomDoneStatusAndCancelled(t *testing.T) {
	f := newJobNoticeFixture(t)
	req := f.member(true)
	custom := f.issue(req, "Custom end")
	f.onStatus(custom, "qa_signoff", "done")
	if row := f.onlyRow(custom); row.Milestone != "done" {
		t.Fatalf("row = %+v", row)
	}
	for _, c := range [][2]string{{"cancelled", "cancelled"}, {"qa_dropped", "closed"}, {"in_progress", "in_progress"}, {"todo", "todo"}} {
		issue := f.issue(req, "Quiet "+c[0])
		f.onStatus(issue, c[0], c[1])
		f.wantNoRows(issue, c[0])
	}
}

func TestJobNoticeOnlyTheRequesterWhoLinkedAChatAndKeptNoticesOnIsTold(t *testing.T) {
	t.Run("someone who did not ask for the job", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		asker := f.member(false)
		bystander := f.member(true)
		issue := f.issue(asker, "Not yours")
		// The bystander is the assignee-like third person; they linked a chat but did not ask.
		f.onStatus(issue, "in_review", "in_review")
		f.wantNoRows(issue, "requester has no chat; the linked bystander must not stand in")
		f.deliver()
		if got := len(f.notifier.to(bystander.chatID)); got != 0 {
			t.Fatalf("bystander received %d messages", got)
		}
	})
	t.Run("requester without a linked chat", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(false)
		issue := f.issue(req, "No chat")
		f.onStatus(issue, "in_review", "in_review")
		f.wantNoRows(issue, "no chat linked")
	})
	t.Run("requester who turned notices off", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(true)
		f.preference(req, false, true)
		issue := f.issue(req, "Muted")
		f.onStatus(issue, "in_review", "in_review")
		f.wantNoRows(issue, "notices off")
	})
	t.Run("requester who left the workspace", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(true)
		issue := f.issue(req, "Left")
		f.fx.Exec(t, "DELETE FROM member WHERE workspace_id = $1 AND user_id = $2", f.ws, req.userID)
		f.onStatus(issue, "in_review", "in_review")
		f.wantNoRows(issue, "left the workspace")
	})
	t.Run("a chat linked in another workspace", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		other := newJobNoticeFixture(t)
		req := f.member(false)
		// The same person is a member here, but only linked a chat in the other workspace.
		other.fx.Member(t, other.ws, req.userID, "member")
		other.link(req)
		issue := f.issue(req, "Other workspace chat")
		f.onStatus(issue, "in_review", "in_review")
		f.wantNoRows(issue, "chat belongs to another workspace")
	})
	t.Run("no requester recorded falls back to a member creator", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		creator := f.member(true)
		issue := f.fx.Issue(t, "Made by hand", testutil.Cols{"creator_type": "member", "creator_id": creator.userID})
		f.onStatus(issue, "in_review", "in_review")
		if row := f.onlyRow(issue); row.User != creator.userID {
			t.Fatalf("row = %+v", row)
		}
	})
	t.Run("an agent-made job with no requester", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		f.member(true)
		issue := f.fx.Issue(t, "Agent job", testutil.Cols{"creator_type": "agent", "creator_id": uuid.NewString()})
		f.onStatus(issue, "in_review", "in_review")
		f.wantNoRows(issue, "nobody asked")
	})
	t.Run("a person with no preference row is told", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(true)
		issue := f.issue(req, "Default on")
		f.onStatus(issue, "in_review", "in_review")
		f.onlyRow(issue)
	})
}

func TestJobNoticeIgnoresAnIssueThatIsGone(t *testing.T) {
	f := newJobNoticeFixture(t)
	if err := f.svc.OnIssueStatus(context.Background(), mustTestUUID(uuid.NewString()), "in_review", "in_review"); err != nil {
		t.Fatalf("OnIssueStatus on a missing issue: %v", err)
	}
}

func TestJobNoticeFlagOffDoesNothing(t *testing.T) {
	f := newJobNoticeFixture(t)
	req := f.member(true)
	issue := f.issue(req, "Flag test")

	f.setFlag(false)
	f.onStatus(issue, "in_review", "in_review")
	f.wantNoRows(issue, "flag off")

	// A row queued while the flag was on is not sent after it goes off.
	f.setFlag(true)
	f.onStatus(issue, "in_review", "in_review")
	f.setFlag(false)
	f.deliver()
	if got := len(f.notifier.to(req.chatID)); got != 0 {
		t.Fatalf("sent %d messages with the flag off", got)
	}
	if row := f.onlyRow(issue); row.State != "pending" || row.Attempts != 0 {
		t.Fatalf("a row was touched with the flag off: %+v", row)
	}
	// Turning it back on sends it.
	f.setFlag(true)
	f.deliver()
	if got := len(f.notifier.to(req.chatID)); got != 1 {
		t.Fatalf("sent %d messages after the flag came back, want 1", got)
	}

	// A service built without a flag service is off.
	bare := NewJobNoticeService(f.q, f.pool, "https://app.example", nil)
	bare.RegisterNotifier(jobNoticeChat, f.notifier)
	other := f.issue(req, "No flag service")
	if err := bare.OnIssueStatus(context.Background(), mustTestUUID(other), "in_review", "in_review"); err != nil {
		t.Fatal(err)
	}
	f.wantNoRows(other, "no flag service")
}

func TestJobNoticeSendsTheNoticeOnce(t *testing.T) {
	f := newJobNoticeFixture(t)
	req := f.member(true)
	issue := f.issue(req, "Print the flyers")
	f.fx.Comment(t, issue, "First line of the result\nSecond line\nThird line\nFourth line should not be sent", testutil.Cols{"author_type": "agent", "author_id": uuid.NewString()})

	f.onStatus(issue, "in_review", "in_review")
	f.deliver()
	f.deliver()

	sent := f.notifier.to(req.chatID)
	if len(sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sent))
	}
	got := sent[0]
	if got.binding.InstallationID != mustTestUUID(f.install) || got.binding.ChannelType != jobNoticeChat {
		t.Fatalf("binding = %+v", got.binding)
	}
	row := f.onlyRow(issue)
	if row.State != "sent" || row.Attempts != 1 {
		t.Fatalf("row = %+v", row)
	}
	text := got.msg.Text
	for _, want := range []string{"#1", "Print the flyers", "First line of the result", "Third line", "https://app.example/" + f.slug + "/issues/"} {
		if !strings.Contains(text, want) {
			t.Errorf("message lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Fourth line") {
		t.Errorf("message carries a fourth summary line:\n%s", text)
	}
	if len(got.msg.Buttons) != 0 {
		t.Errorf("a notice carries no buttons: %+v", got.msg.Buttons)
	}
}

func TestJobNoticeContentLimits(t *testing.T) {
	f := newJobNoticeFixture(t)
	req := f.member(true)
	long := strings.Repeat("đ", 5000)
	issue := f.issue(req, long)
	var lines []string
	for i := 0; i < 20; i++ {
		lines = append(lines, strings.Repeat("ế", 900))
	}
	f.fx.Comment(t, issue, strings.Join(lines, "\n"), testutil.Cols{"author_type": "agent", "author_id": uuid.NewString()})

	f.onStatus(issue, "in_review", "in_review")
	f.deliver()

	sent := f.notifier.to(req.chatID)
	if len(sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sent))
	}
	text := sent[0].msg.Text
	if n := utf8.RuneCountInString(text); n > 2000 {
		t.Fatalf("message is %d characters, the limit is 2000", n)
	}
	if !strings.Contains(text, "https://app.example/"+f.slug+"/issues/") {
		t.Fatalf("the link was cut off:\n%s", text)
	}
	if n := strings.Count(text, "ế"); n == 0 || n > 3*jobNoticeSummaryLineRunes {
		t.Fatalf("summary carries %d characters of the result", n)
	}
}

func TestJobNoticeSummaryRules(t *testing.T) {
	agent := testutil.Cols{"author_type": "agent", "author_id": uuid.NewString()}
	t.Run("at most three lines, markdown and mention links cleaned", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(true)
		issue := f.issue(req, "Summary")
		f.fx.Comment(t, issue, "## Result\n\n- **Draft** ready, see [@Ann](mention://member/0b3c7a3e-0000-4000-8000-000000000001)\n> quoted note\n```\ncode\n```", agent)
		f.onStatus(issue, "in_review", "in_review")
		f.deliver()
		text := f.notifier.to(req.chatID)[0].msg.Text
		for _, bad := range []string{"mention://", "**", "## ", "0b3c7a3e"} {
			if strings.Contains(text, bad) {
				t.Errorf("message keeps %q:\n%s", bad, text)
			}
		}
		for _, want := range []string{"Result", "Draft ready, see @Ann", "quoted note"} {
			if !strings.Contains(text, want) {
				t.Errorf("message lacks %q:\n%s", want, text)
			}
		}
		if strings.Contains(text, "code") {
			t.Errorf("a fourth line got in:\n%s", text)
		}
	})
	t.Run("a person's own comment is not a result", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(true)
		issue := f.issue(req, "Mine")
		f.fx.Comment(t, issue, "my private remark", testutil.Cols{"author_type": "member", "author_id": req.userID})
		f.onStatus(issue, "in_review", "in_review")
		f.deliver()
		if text := f.notifier.to(req.chatID)[0].msg.Text; strings.Contains(text, "private remark") {
			t.Fatalf("message carries a member comment:\n%s", text)
		}
	})
	t.Run("the person can turn the summary off", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(true)
		f.preference(req, true, false)
		issue := f.issue(req, "No summary please")
		f.fx.Comment(t, issue, "The secret result line", agent)
		f.onStatus(issue, "in_review", "in_review")
		f.deliver()
		text := f.notifier.to(req.chatID)[0].msg.Text
		if strings.Contains(text, "secret result") || !strings.Contains(text, "No summary please") {
			t.Fatalf("message = %q", text)
		}
	})
	t.Run("a finished job carries no summary", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(true)
		issue := f.issue(req, "All done")
		f.fx.Comment(t, issue, "The whole final result", agent)
		f.onStatus(issue, "done", "done")
		f.deliver()
		text := f.notifier.to(req.chatID)[0].msg.Text
		if strings.Contains(text, "whole final result") || !strings.Contains(text, "All done") {
			t.Fatalf("message = %q", text)
		}
	})
	t.Run("the two milestones read differently", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(true)
		issue := f.issue(req, "Two notices")
		f.onStatus(issue, "in_review", "in_review")
		f.onStatus(issue, "done", "done")
		f.deliver()
		sent := f.notifier.to(req.chatID)
		if len(sent) != 2 || sent[0].msg.Text == sent[1].msg.Text {
			t.Fatalf("messages = %+v", sent)
		}
	})
}

func TestJobNoticeRetriesAt1_2_4_8MinutesThenFails(t *testing.T) {
	f := newJobNoticeFixture(t)
	req := f.member(true)
	issue := f.issue(req, "Flaky send")
	boom := errors.New("platform unavailable")
	f.notifier.errs = []error{boom, boom, boom, boom, boom, boom}

	f.onStatus(issue, "in_review", "in_review")
	for i, wait := range []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute} {
		f.deliver()
		row := f.onlyRow(issue)
		if row.State != "pending" || row.Attempts != i+1 {
			t.Fatalf("after failure %d: %+v", i+1, row)
		}
		if got := row.Next.Sub(f.clock); got != wait {
			t.Fatalf("after failure %d the next attempt is in %v, want %v", i+1, got, wait)
		}
		// Before it is due, nothing is sent.
		before := len(f.notifier.to(req.chatID))
		f.clock = f.clock.Add(wait - time.Second)
		f.deliver()
		if len(f.notifier.to(req.chatID)) != before {
			t.Fatalf("sent again %v early", time.Second)
		}
		f.clock = f.clock.Add(time.Second)
	}
	f.deliver()
	row := f.onlyRow(issue)
	if row.State != "failed" || row.Attempts != 5 || !strings.Contains(row.LastError, "platform unavailable") {
		t.Fatalf("after the fifth failure: %+v", row)
	}
	if got := len(f.notifier.to(req.chatID)); got != 5 {
		t.Fatalf("sends = %d, want 5", got)
	}
	f.clock = f.clock.Add(24 * time.Hour)
	f.deliver()
	if got := len(f.notifier.to(req.chatID)); got != 5 {
		t.Fatalf("a failed row was sent again: %d sends", got)
	}
}

func TestJobNoticeFailedSendLeavesTheJobAlone(t *testing.T) {
	f := newJobNoticeFixture(t)
	req := f.member(true)
	issue := f.issue(req, "Job survives")
	f.notifier.errs = []error{errors.New("down")}
	f.onStatus(issue, "in_review", "in_review")
	f.deliver()
	var status string
	if err := f.pool.QueryRow(context.Background(), "SELECT status FROM issue WHERE id = $1", issue).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "todo" {
		t.Fatalf("issue status changed to %q", status)
	}
}

func TestJobNoticePermanentAndRateLimitedErrors(t *testing.T) {
	t.Run("a blocked bot fails at once", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(true)
		issue := f.issue(req, "Blocked bot")
		f.notifier.errs = []error{channel.PermanentDeliveryError(errors.New("the person blocked the bot"))}
		f.onStatus(issue, "in_review", "in_review")
		f.deliver()
		row := f.onlyRow(issue)
		if row.State != "failed" || row.Attempts != 1 || !strings.Contains(row.LastError, "blocked the bot") {
			t.Fatalf("row = %+v", row)
		}
	})
	t.Run("a rate limit waits at least as long as the platform asked", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(true)
		issue := f.issue(req, "Rate limited")
		f.notifier.errs = []error{&channel.DeliveryError{Err: errors.New("quota reached"), RetryAfter: 30 * time.Minute}}
		f.onStatus(issue, "in_review", "in_review")
		f.deliver()
		row := f.onlyRow(issue)
		if row.State != "pending" || row.Next.Sub(f.clock) != 30*time.Minute {
			t.Fatalf("row = %+v", row)
		}
	})
}

func TestJobNoticeQuietHoursDeferTheNotice(t *testing.T) {
	t.Run("the workspace's window", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(true)
		f.clock = time.Date(2026, 1, 10, 23, 30, 0, 0, time.UTC)
		if _, err := f.q.SetWorkspaceQuietHours(context.Background(), db.SetWorkspaceQuietHoursParams{
			WorkspaceID: mustTestUUID(f.ws), QuietEnabled: true,
			QuietStart: clockTime("22:00"), QuietEnd: clockTime("07:30"), QuietTimezone: "UTC",
		}); err != nil {
			t.Fatal(err)
		}
		issue := f.issue(req, "Night job")
		f.onStatus(issue, "in_review", "in_review")
		f.deliver()

		row := f.onlyRow(issue)
		wantEnd := time.Date(2026, 1, 11, 7, 30, 0, 0, time.UTC)
		if row.State != "deferred" || !row.Next.Equal(wantEnd) || row.Attempts != 0 {
			t.Fatalf("row = %+v, want deferred until %v", row, wantEnd)
		}
		if got := len(f.notifier.to(req.chatID)); got != 0 {
			t.Fatalf("sent %d messages inside quiet hours", got)
		}
		// Still quiet a minute before the window ends.
		f.clock = wantEnd.Add(-time.Minute)
		f.deliver()
		if f.notifier.total() != 0 {
			t.Fatal("sent before the window ended")
		}
		f.clock = wantEnd
		f.deliver()
		if got := len(f.notifier.to(req.chatID)); got != 1 {
			t.Fatalf("sent %d messages after the window, want 1", got)
		}
		if row := f.onlyRow(issue); row.State != "sent" {
			t.Fatalf("row = %+v", row)
		}
	})
	t.Run("the window in the workspace's own timezone", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(true)
		// 15:00 UTC is 22:00 in Asia/Ho_Chi_Minh (UTC+7).
		f.clock = time.Date(2026, 1, 10, 15, 0, 0, 0, time.UTC)
		if _, err := f.q.SetWorkspaceQuietHours(context.Background(), db.SetWorkspaceQuietHoursParams{
			WorkspaceID: mustTestUUID(f.ws), QuietEnabled: true,
			QuietStart: clockTime("21:00"), QuietEnd: clockTime("06:00"), QuietTimezone: "Asia/Ho_Chi_Minh",
		}); err != nil {
			t.Fatal(err)
		}
		issue := f.issue(req, "Local night")
		f.onStatus(issue, "in_review", "in_review")
		f.deliver()
		row := f.onlyRow(issue)
		wantEnd := time.Date(2026, 1, 10, 23, 0, 0, 0, time.UTC) // 06:00 the next local morning
		if row.State != "deferred" || !row.Next.Equal(wantEnd) {
			t.Fatalf("row = %+v, want deferred until %v", row, wantEnd)
		}
	})
	t.Run("outside the window it is sent", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(true)
		if _, err := f.q.SetWorkspaceQuietHours(context.Background(), db.SetWorkspaceQuietHoursParams{
			WorkspaceID: mustTestUUID(f.ws), QuietEnabled: true,
			QuietStart: clockTime("22:00"), QuietEnd: clockTime("07:00"), QuietTimezone: "UTC",
		}); err != nil {
			t.Fatal(err)
		}
		issue := f.issue(req, "Day job")
		f.onStatus(issue, "in_review", "in_review")
		f.deliver()
		if got := len(f.notifier.to(req.chatID)); got != 1 {
			t.Fatalf("sent %d messages, want 1", got)
		}
	})
	t.Run("the person's own quiet hours for chat pushes", func(t *testing.T) {
		f := newJobNoticeFixture(t)
		req := f.member(true)
		f.fx.Insert(t, "brief_push_preference", testutil.Cols{
			"workspace_id": f.ws, "member_id": req.userID, "brief_push": false,
			"quiet_hours_start": int16(8), "quiet_hours_end": int16(10),
		})
		issue := f.issue(req, "Personal quiet")
		f.onStatus(issue, "in_review", "in_review")
		f.deliver()
		row := f.onlyRow(issue)
		wantEnd := time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC)
		if row.State != "deferred" || !row.Next.Equal(wantEnd) {
			t.Fatalf("row = %+v, want deferred until %v", row, wantEnd)
		}
		if f.notifier.total() != 0 {
			t.Fatal("sent inside the person's quiet hours")
		}
	})
}

func TestJobNoticeChecksThePersonAgainBeforeSending(t *testing.T) {
	type setup struct {
		name   string
		change func(f *jobNoticeFixture, p jobNoticePerson, binding string, issue string)
	}
	for _, tc := range []setup{
		{"left the workspace", func(f *jobNoticeFixture, p jobNoticePerson, _, _ string) {
			f.fx.Exec(f.t, "DELETE FROM member WHERE workspace_id = $1 AND user_id = $2", f.ws, p.userID)
		}},
		{"unlinked the chat", func(f *jobNoticeFixture, _ jobNoticePerson, binding, _ string) {
			f.fx.Exec(f.t, "DELETE FROM channel_user_binding WHERE id = $1", binding)
		}},
		{"turned notices off", func(f *jobNoticeFixture, p jobNoticePerson, _, _ string) {
			f.preference(p, false, true)
		}},
		{"the bot was removed", func(f *jobNoticeFixture, _ jobNoticePerson, _, _ string) {
			f.fx.Exec(f.t, "UPDATE channel_installation SET status = 'revoked' WHERE id = $1", f.install)
		}},
		{"the job was deleted", func(f *jobNoticeFixture, _ jobNoticePerson, _, issue string) {
			// A row that survived an issue delete (the sweep missed it) still sends nothing.
			f.fx.Exec(f.t, "DELETE FROM issue WHERE id = $1", issue)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newJobNoticeFixture(t)
			req := f.member(false)
			binding := f.link(req)
			issue := f.issue(req, "Changed my mind")
			f.onStatus(issue, "in_review", "in_review")
			if len(f.rows(issue)) != 1 {
				t.Fatalf("setup: rows = %+v", f.rows(issue))
			}

			tc.change(f, req, binding, issue)
			f.deliver()

			if got := len(f.notifier.to(req.chatID)); got != 0 {
				t.Fatalf("sent %d messages", got)
			}
			row := f.onlyRow(issue)
			if row.State != "failed" || row.LastError == "" || row.Attempts != 0 {
				t.Fatalf("row = %+v, want failed with a reason and no attempt", row)
			}
		})
	}
}

func TestJobNoticeDoesNotNamePrivateProjectJobs(t *testing.T) {
	f := newJobNoticeFixture(t)
	req := f.member(false)
	f.link(req)
	project := f.fx.Project(t, "Private room", testutil.Cols{"visibility": "private"})
	issue := f.fx.Issue(t, "Secret title", testutil.Cols{"requester_user_id": req.userID, "project_id": project})
	f.onStatus(issue, "in_review", "in_review")
	f.deliver()
	if got := len(f.notifier.to(req.chatID)); got != 0 {
		t.Fatalf("a job in a project the person cannot see was announced: %d messages", got)
	}
	if row := f.onlyRow(issue); row.State != "failed" {
		t.Fatalf("row = %+v", row)
	}
}

func TestJobNoticeExpiredRowIsNotSent(t *testing.T) {
	f := newJobNoticeFixture(t)
	req := f.member(true)
	issue := f.issue(req, "Too late")
	f.onStatus(issue, "in_review", "in_review")
	f.clock = f.clock.Add(8 * 24 * time.Hour)
	f.deliver()
	if f.notifier.total() != 0 {
		t.Fatal("an expired notice was sent")
	}
	if row := f.onlyRow(issue); row.State != "failed" {
		t.Fatalf("row = %+v", row)
	}
}

func TestJobNoticeDeletingTheIssueRemovesItsRows(t *testing.T) {
	f := newJobNoticeFixture(t)
	req := f.member(true)
	doomed, kept := f.issue(req, "Doomed"), f.issue(req, "Kept")
	f.onStatus(doomed, "in_review", "in_review")
	f.onStatus(doomed, "done", "done")
	f.onStatus(kept, "in_review", "in_review")

	if err := f.q.DeleteIssue(context.Background(), db.DeleteIssueParams{ID: mustTestUUID(doomed), WorkspaceID: mustTestUUID(f.ws)}); err != nil {
		t.Fatalf("DeleteIssue: %v", err)
	}
	f.wantNoRows(doomed, "issue deleted")
	f.onlyRow(kept)
}

func TestJobNoticeWorkspaceAndAccountSweeps(t *testing.T) {
	f := newJobNoticeFixture(t)
	a, b := f.member(true), f.member(true)
	ia, ib := f.issue(a, "A"), f.issue(b, "B")
	f.onStatus(ia, "in_review", "in_review")
	f.onStatus(ib, "in_review", "in_review")
	f.preference(a, true, true)
	ctx := context.Background()

	if err := f.q.DeleteUserJobNotices(ctx, mustTestUUID(a.userID)); err != nil {
		t.Fatal(err)
	}
	f.wantNoRows(ia, "account deleted")
	f.onlyRow(ib)
	if n := f.fx.Count(t, "SELECT count(*) FROM job_notice_preference WHERE user_id = $1", a.userID); n != 0 {
		t.Fatalf("preference rows left: %d", n)
	}

	if err := f.q.DeleteWorkspaceJobNotices(ctx, mustTestUUID(f.ws)); err != nil {
		t.Fatal(err)
	}
	if n := f.fx.Count(t, "SELECT count(*) FROM job_notice_preference WHERE workspace_id = $1", f.ws); n != 0 {
		t.Fatalf("preference rows left after the workspace sweep: %d", n)
	}
	f.wantNoRows(ib, "workspace deleted")
}

func TestJobNoticeOnlyRegisteredChatsReceive(t *testing.T) {
	f := newJobNoticeFixture(t)
	// A person with a chat on an app that has no notice sender gets nothing.
	userID := f.fx.User(t, "other app", fmt.Sprintf("job-notice-other-app-%d@delegora.test", jobNoticeSeq.Add(1)))
	f.fx.Member(t, f.ws, userID, "member")
	f.fx.Insert(t, "channel_user_binding", testutil.Cols{
		"workspace_id": f.ws, "multica_user_id": userID, "installation_id": uuid.NewString(),
		"channel_type": "telegram", "channel_user_id": "tg-1",
	})
	issue := f.issue(jobNoticePerson{userID: userID}, "Telegram person")
	f.onStatus(issue, "in_review", "in_review")
	f.wantNoRows(issue, "telegram has no job notice sender")
}
