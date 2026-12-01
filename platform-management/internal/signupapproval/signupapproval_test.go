package signupapproval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/internal/config"
	"github.com/TuPK/multica/platform-management/internal/emailhash"
	"github.com/TuPK/multica/platform-management/internal/mailer"
	"github.com/TuPK/multica/platform-management/internal/testdb"
)

// Database tests of the operator queue for public signups. They run only when
// testdb.Open allows the test database, and remove the rows they wrote.

func newFixture(t *testing.T) (*Service, func(sql string, args ...any) int, func(sql string, args ...any) string, func(email, status string, created time.Time) string) {
	t.Helper()
	pool := testdb.Open(t)
	ctx := context.Background()
	svc := New(Deps{Pool: pool})

	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return n
	}
	str := func(sql string, args ...any) string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, sql, args...).Scan(&s); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return s
	}
	insert := func(email, status string, created time.Time) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx,
			`INSERT INTO "user" (name, email, approval_status, created_at) VALUES ('Signup', $1, $2, $3) RETURNING id::text`,
			email, status, created).Scan(&id); err != nil {
			t.Fatalf("insert user: %v", err)
		}
		t.Cleanup(func() {
			pool.Exec(context.Background(), `DELETE FROM audit_event WHERE target_type = 'user' AND target_id = $1`, id)
			pool.Exec(context.Background(), `DELETE FROM "user" WHERE id = $1`, id)
		})
		return id
	}
	return svc, count, str, insert
}

func uniqueEmail(prefix string) string {
	return fmt.Sprintf("%s-%d@signup-approval.test", prefix, time.Now().UnixNano())
}

var operator = Actor{ID: "00000000-0000-0000-0000-0000000000a1", Label: "operator@example.test"}

func TestApproveMovesPendingUserToApprovedAndRecordsWhoAndWhen(t *testing.T) {
	svc, count, str, insert := newFixture(t)
	id := insert(uniqueEmail("approve"), "pending", time.Now())

	got, err := svc.Approve(context.Background(), operator, id)
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if got.ApprovalStatus != StateApproved {
		t.Fatalf("status = %q, want approved", got.ApprovalStatus)
	}
	if got.DecidedBy != operator.ID || got.DecidedAt == nil {
		t.Fatalf("decision not recorded: by=%q at=%v", got.DecidedBy, got.DecidedAt)
	}
	if n := count(`SELECT count(*) FROM audit_event WHERE action = $1 AND target_id = $2 AND actor_id = $3`,
		ActionApproved, id, operator.ID); n != 1 {
		t.Fatalf("approved audit rows = %d, want 1", n)
	}
	if s := str(`SELECT approval_status FROM "user" WHERE id = $1`, id); s != StateApproved {
		t.Fatalf("stored status = %q", s)
	}
}

func TestRejectKeepsUserOutAndRecordsAudit(t *testing.T) {
	svc, count, str, insert := newFixture(t)
	id := insert(uniqueEmail("reject"), "pending", time.Now())

	got, err := svc.Reject(context.Background(), operator, id)
	if err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if got.ApprovalStatus != StateRejected {
		t.Fatalf("status = %q, want rejected", got.ApprovalStatus)
	}
	if s := str(`SELECT approval_status FROM "user" WHERE id = $1`, id); s != StateRejected {
		t.Fatalf("stored status = %q", s)
	}
	if n := count(`SELECT count(*) FROM audit_event WHERE action = $1 AND target_id = $2`, ActionRejected, id); n != 1 {
		t.Fatalf("rejected audit rows = %d, want 1", n)
	}
}

// A decided account is final here: a second decision is refused with 409 and
// writes no second audit row.
func TestDecidingTwiceIsRefusedWithoutSecondAudit(t *testing.T) {
	svc, count, _, insert := newFixture(t)
	id := insert(uniqueEmail("twice"), "pending", time.Now())
	if _, err := svc.Approve(context.Background(), operator, id); err != nil {
		t.Fatalf("first Approve: %v", err)
	}

	_, err := svc.Reject(context.Background(), operator, id)
	var e *Error
	if !errors.As(err, &e) || e.Status != http.StatusConflict || e.Code != CodeNotPending {
		t.Fatalf("second decision err = %v, want 409 %s", err, CodeNotPending)
	}
	if n := count(`SELECT count(*) FROM audit_event WHERE target_id = $1`, id); n != 1 {
		t.Fatalf("audit rows for the user = %d, want 1", n)
	}
}

func TestDecidingUnknownUserIsNotFound(t *testing.T) {
	svc, _, _, _ := newFixture(t)
	for _, id := range []string{"not-a-uuid", "00000000-0000-0000-0000-00000000dead"} {
		if _, err := svc.Approve(context.Background(), operator, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Approve(%q) err = %v, want ErrNotFound", id, err)
		}
	}
}

// The queue lists only pending accounts, oldest first.
func TestQueueListsPendingOldestFirst(t *testing.T) {
	svc, _, _, insert := newFixture(t)
	base := time.Now().Add(-time.Hour)
	newest := insert(uniqueEmail("q-new"), "pending", base.Add(2*time.Minute))
	oldest := insert(uniqueEmail("q-old"), "pending", base)
	approved := insert(uniqueEmail("q-approved"), "approved", base.Add(time.Minute))

	users, err := svc.Queue(context.Background(), 1000)
	if err != nil {
		t.Fatalf("Queue: %v", err)
	}
	var ids []string
	for _, u := range users {
		if u.ApprovalStatus != StatePending {
			t.Fatalf("queue returned %s status", u.ApprovalStatus)
		}
		ids = append(ids, u.ID)
	}
	if !containsInOrder(ids, oldest, newest) || contains(ids, approved) {
		t.Fatalf("queue = %v; want %s before %s and no approved row", ids, oldest, newest)
	}
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func containsInOrder(xs []string, first, second string) bool {
	i, j := -1, -1
	for k, v := range xs {
		if v == first && i < 0 {
			i = k
		}
		if v == second && j < 0 {
			j = k
		}
	}
	return i >= 0 && j >= 0 && i < j
}

type fakeStore struct {
	mu      sync.Mutex
	user    User
	notice  *NoticeInfo
	decided bool
	err     error
}

func (f *fakeStore) Queue(context.Context, int32) ([]User, error) {
	return nil, nil
}

func (f *fakeStore) Decide(_ context.Context, by Actor, id, state, _ string) (User, *NoticeInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return User{}, nil, f.err
	}
	if f.user.ID != id {
		return User{}, nil, ErrNotFound
	}
	if f.decided || f.user.ApprovalStatus != StatePending {
		return User{}, nil, &Error{
			Status:  http.StatusConflict,
			Code:    CodeNotPending,
			Message: "the account has already been decided",
			Extra:   map[string]any{"approval_status": f.user.ApprovalStatus},
		}
	}
	f.decided = true
	now := time.Now().UTC()
	f.user.ApprovalStatus = state
	f.user.DecidedAt = &now
	f.user.DecidedBy = by.ID
	if state == StateApproved {
		return f.user, f.notice, nil
	}
	return f.user, nil, nil
}

type recordedEmail struct {
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	HTML    string   `json:"html"`
}

type recordingHTTP struct {
	mu    sync.Mutex
	sent  []recordedEmail
	fail  error
	calls int
}

func (r *recordingHTTP) Do(req *http.Request) (*http.Response, error) {
	var payload recordedEmail
	if req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(raw, &payload)
	}
	r.mu.Lock()
	r.calls++
	if r.fail != nil {
		r.mu.Unlock()
		return nil, r.fail
	}
	r.sent = append(r.sent, payload)
	r.mu.Unlock()
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":"ok"}`))}, nil
}

func newTestMailer(t *testing.T, httpClient *recordingHTTP) *mailer.Mailer {
	t.Helper()
	m, err := mailer.New(
		config.Email{Provider: config.ProviderResend, From: "platform@example.com", ResendAPIKey: "re_test_key"},
		httpClient,
		nil,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	if err != nil {
		t.Fatalf("mailer.New: %v", err)
	}
	return m
}

func TestApproveSendsOneEmailWithPlanAndAccountKind(t *testing.T) {
	httpRec := &recordingHTTP{}
	trialEnd := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	store := &fakeStore{
		user: User{
			ID:             "11111111-1111-1111-1111-111111111111",
			Email:          "approved-user@example.com",
			Name:           "Approved User",
			ApprovalStatus: StatePending,
		},
		notice: &NoticeInfo{
			PlanKey:     "pro",
			PlanName:    "Pro",
			AccountKind: "business",
			Language:    "vi",
			TrialEndsAt: &trialEnd,
		},
	}
	svc := New(Deps{
		Store:  store,
		Mailer: newTestMailer(t, httpRec),
		AppURL: "https://app.example.com",
	})

	got, err := svc.Approve(context.Background(), operator, store.user.ID)
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if got.ApprovalStatus != StateApproved {
		t.Fatalf("status = %q, want approved", got.ApprovalStatus)
	}

	httpRec.mu.Lock()
	defer httpRec.mu.Unlock()
	if len(httpRec.sent) != 1 {
		t.Fatalf("sent email count = %d, want 1", len(httpRec.sent))
	}
	email := httpRec.sent[0]
	if len(email.To) != 1 || email.To[0] != "approved-user@example.com" {
		t.Fatalf("recipient = %v, want [approved-user@example.com]", email.To)
	}
	for _, want := range []string{"kích hoạt", "Pro", "Doanh nghiệp", "08/12/2026", "https://app.example.com"} {
		if !strings.Contains(email.HTML, want) {
			t.Errorf("email body missing %q:\n%s", want, email.HTML)
		}
	}

	// Re-approving an already decided account returns 409 and sends 0 additional emails.
	_, err = svc.Approve(context.Background(), operator, store.user.ID)
	var e *Error
	if !errors.As(err, &e) || e.Status != http.StatusConflict || e.Code != CodeNotPending {
		t.Fatalf("second Approve err = %v, want 409 %s", err, CodeNotPending)
	}
	if len(httpRec.sent) != 1 {
		t.Fatalf("sent email count after second Approve = %d, want 1", len(httpRec.sent))
	}
}

func TestRejectAndStoreFailureSendNoEmail(t *testing.T) {
	httpRec := &recordingHTTP{}
	rejectStore := &fakeStore{
		user: User{
			ID:             "22222222-2222-2222-2222-222222222222",
			Email:          "rejected-user@example.com",
			ApprovalStatus: StatePending,
		},
	}
	svc := New(Deps{Store: rejectStore, Mailer: newTestMailer(t, httpRec)})

	got, err := svc.Reject(context.Background(), operator, rejectStore.user.ID)
	if err != nil {
		t.Fatalf("Reject: %v", err)
	}
	if got.ApprovalStatus != StateRejected {
		t.Fatalf("status = %q, want rejected", got.ApprovalStatus)
	}

	errStore := &fakeStore{err: errors.New("commit failed")}
	failSvc := New(Deps{Store: errStore, Mailer: newTestMailer(t, httpRec)})
	if _, err := failSvc.Approve(context.Background(), operator, rejectStore.user.ID); err == nil {
		t.Fatal("expected error from failing store")
	}

	if httpRec.calls != 0 {
		t.Fatalf("mail calls = %d, want 0", httpRec.calls)
	}
}

func TestApproveLogsEmailHashOnlyWhenMailerFails(t *testing.T) {
	httpRec := &recordingHTTP{fail: errors.New("smtp down")}
	var logs bytes.Buffer
	userEmail := "mailer-fail@example.com"
	store := &fakeStore{
		user: User{
			ID:             "33333333-3333-3333-3333-333333333333",
			Email:          userEmail,
			ApprovalStatus: StatePending,
		},
		notice: &NoticeInfo{PlanKey: "free", AccountKind: "individual", Language: "en"},
	}
	svc := New(Deps{
		Store:  store,
		Mailer: newTestMailer(t, httpRec),
		Log:    slog.New(slog.NewTextHandler(&logs, nil)),
	})

	got, err := svc.Approve(context.Background(), operator, store.user.ID)
	if err != nil {
		t.Fatalf("Approve should not fail when mailer errors: %v", err)
	}
	if got.ApprovalStatus != StateApproved {
		t.Fatalf("status = %q, want approved", got.ApprovalStatus)
	}
	if httpRec.calls != 1 {
		t.Fatalf("mail attempts = %d, want 1", httpRec.calls)
	}
	out := logs.String()
	if strings.Contains(out, userEmail) {
		t.Fatalf("logs leaked raw email %q:\n%s", userEmail, out)
	}
	if !strings.Contains(out, emailhash.Of(userEmail)) {
		t.Fatalf("logs missing email_hash %q:\n%s", emailhash.Of(userEmail), out)
	}
}

func TestApproveDBReadsWorkspaceSubscriptionAndBillingProfileAndEmailsOnce(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	httpRec := &recordingHTTP{}
	svc := New(Deps{
		Pool:   pool,
		Mailer: newTestMailer(t, httpRec),
		AppURL: "https://app.example.com",
	})

	email := uniqueEmail("db-pro-biz")
	planKey := fmt.Sprintf("pro_test_%d", time.Now().UnixNano())
	slug := fmt.Sprintf("ws-approval-%d", time.Now().UnixNano())
	trialEnd := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	var userID, wsID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO "user" (name, email, approval_status, language, trial_ends_at) VALUES ('Signup Pro', $1, 'pending', 'vi', $2) RETURNING id::text`,
		email, trialEnd,
	).Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO workspace (name, slug) VALUES ('Approval Co', $1) RETURNING id::text`,
		slug,
	).Scan(&wsID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM billing_profile WHERE workspace_id = $1`, wsID)
		_, _ = pool.Exec(bg, `DELETE FROM workspace_subscription WHERE workspace_id = $1`, wsID)
		_, _ = pool.Exec(bg, `DELETE FROM member WHERE workspace_id = $1`, wsID)
		_, _ = pool.Exec(bg, `DELETE FROM plan WHERE key = $1`, planKey)
		_, _ = pool.Exec(bg, `DELETE FROM workspace WHERE id = $1`, wsID)
		_, _ = pool.Exec(bg, `DELETE FROM audit_event WHERE target_type = 'user' AND target_id = $1`, userID)
		_, _ = pool.Exec(bg, `DELETE FROM "user" WHERE id = $1`, userID)
	})

	if _, err := pool.Exec(ctx,
		`INSERT INTO member (workspace_id, user_id, role) VALUES ($1, $2, 'owner')`,
		wsID, userID,
	); err != nil {
		t.Fatalf("insert member: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO plan (key, name, currency, sort) VALUES ($1, 'Pro Plus', 'USD', 20)`,
		planKey,
	); err != nil {
		t.Fatalf("insert plan: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO workspace_subscription (workspace_id, plan_key, status) VALUES ($1, $2, 'active')`,
		wsID, planKey,
	); err != nil {
		t.Fatalf("insert subscription: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO billing_profile (workspace_id, account_kind) VALUES ($1, 'business')`,
		wsID,
	); err != nil {
		t.Fatalf("insert billing_profile: %v", err)
	}

	got, err := svc.Approve(ctx, operator, userID)
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if got.ApprovalStatus != StateApproved {
		t.Fatalf("status = %q, want approved", got.ApprovalStatus)
	}

	httpRec.mu.Lock()
	if len(httpRec.sent) != 1 {
		httpRec.mu.Unlock()
		t.Fatalf("sent email count = %d, want 1", len(httpRec.sent))
	}
	sent := httpRec.sent[0]
	httpRec.mu.Unlock()

	if len(sent.To) != 1 || sent.To[0] != email {
		t.Fatalf("recipient = %v, want [%s]", sent.To, email)
	}
	for _, want := range []string{"kích hoạt", "Pro Plus", "Doanh nghiệp", "10/12/2026"} {
		if !strings.Contains(sent.HTML, want) {
			t.Errorf("email body missing %q:\n%s", want, sent.HTML)
		}
	}

	// Second approve returns 409 and sends no second email.
	if _, err := svc.Approve(ctx, operator, userID); err == nil {
		t.Fatal("expected second Approve to fail")
	}
	httpRec.mu.Lock()
	defer httpRec.mu.Unlock()
	if len(httpRec.sent) != 1 {
		t.Fatalf("sent email count after second Approve = %d, want 1", len(httpRec.sent))
	}
}

func TestApproveDBDefaultsWithoutWorkspaceToFreeAndIndividual(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	httpRec := &recordingHTTP{}
	svc := New(Deps{Pool: pool, Mailer: newTestMailer(t, httpRec)})

	email := uniqueEmail("db-free-ind")
	var userID string
	if err := pool.QueryRow(ctx,
		`INSERT INTO "user" (name, email, approval_status, language) VALUES ('Signup Default', $1, 'pending', 'en') RETURNING id::text`,
		email,
	).Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM audit_event WHERE target_type = 'user' AND target_id = $1`, userID)
		_, _ = pool.Exec(bg, `DELETE FROM "user" WHERE id = $1`, userID)
	})

	if _, err := svc.Approve(ctx, operator, userID); err != nil {
		t.Fatalf("Approve: %v", err)
	}

	httpRec.mu.Lock()
	defer httpRec.mu.Unlock()
	if len(httpRec.sent) != 1 {
		t.Fatalf("sent email count = %d, want 1", len(httpRec.sent))
	}
	sent := httpRec.sent[0]
	if len(sent.To) != 1 || sent.To[0] != email {
		t.Fatalf("recipient = %v, want [%s]", sent.To, email)
	}
	for _, want := range []string{"activated", "Free", "Individual"} {
		if !strings.Contains(sent.HTML, want) {
			t.Errorf("email body missing %q:\n%s", want, sent.HTML)
		}
	}
}
