package signupapproval

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/multica-ai/multica/platform-management/internal/testdb"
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
