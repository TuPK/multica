package notification

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/platform-management/internal/testdb"
)

// Database tests: skipped unless PLATFORM_TEST_DATABASE_URL names a *_test
// database. Each test creates its own staff, queue items and notices, and
// removes them. The sweep is global, so the assertions look only at the rows of
// this test's queue items and recipients.

type noticeFixture struct {
	t    *testing.T
	ctx  context.Context
	pool *pgxpool.Pool
	svc  *Service

	admin, billing, support, revoked string
	signup, payment, quota, deletion string
	users                            []string
	queueItems                       []string
}

func newNoticeFixture(t *testing.T) *noticeFixture {
	t.Helper()
	pool := testdb.Open(t)
	f := &noticeFixture{t: t, ctx: context.Background(), pool: pool, svc: New(pool)}
	f.admin = f.staffUser("system_admin", false)
	f.billing = f.staffUser("billing", false)
	f.support = f.staffUser("support", false)
	f.revoked = f.staffUser("system_admin", true)

	f.signup = f.queueRow(`INSERT INTO "user" (name, email, approval_status)
		VALUES ('Notification Test', $1, 'pending') RETURNING id::text`, f.email())
	f.payment = f.queueRow(`INSERT INTO payment_notice (provider, provider_event_id, state)
		VALUES ('notification-test', $1, 'needs_review') RETURNING id::text`, "notice-"+randomHex(t))
	f.quota = f.queueRow(`INSERT INTO quota_request (id, workspace_id, gate, requested_value, state)
		VALUES (gen_random_uuid(), gen_random_uuid(), $1, 1, 'pending') RETURNING id::text`, "notification-"+randomHex(t))
	f.deletion = f.queueRow(`INSERT INTO platform_deletion_request
		(id, kind, target_id, reason, state, requested_by)
		VALUES (gen_random_uuid(), 'account', gen_random_uuid(), 'notification test', 'awaiting_approval', $1)
		RETURNING id::text`, f.admin)
	t.Cleanup(f.cleanup)
	return f
}

func randomHex(t *testing.T) string {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func (f *noticeFixture) email() string {
	return "notice-" + randomHex(f.t) + "@example.test"
}

// staffUser creates an account and its staff row; revoked marks the row as
// revoked, which takes the member out of every recipient list.
func (f *noticeFixture) staffUser(role string, revoked bool) string {
	f.t.Helper()
	var id string
	if err := f.pool.QueryRow(f.ctx,
		`INSERT INTO "user" (name, email) VALUES ('Notification Test', $1) RETURNING id::text`, f.email()).Scan(&id); err != nil {
		f.t.Fatalf("create user: %v", err)
	}
	f.users = append(f.users, id)
	var revokedAt any
	if revoked {
		revokedAt = time.Now()
	}
	if _, err := f.pool.Exec(f.ctx,
		`INSERT INTO platform_staff (user_id, role, revoked_at) VALUES ($1, $2, $3)`, id, role, revokedAt); err != nil {
		f.t.Fatalf("create staff row: %v", err)
	}
	return id
}

// queueRow inserts one queue item with query and returns its id.
func (f *noticeFixture) queueRow(query string, args ...any) string {
	f.t.Helper()
	var id string
	if err := f.pool.QueryRow(f.ctx, query, args...).Scan(&id); err != nil {
		f.t.Fatalf("create queue item: %v", err)
	}
	f.queueItems = append(f.queueItems, id)
	return id
}

func (f *noticeFixture) cleanup() {
	ctx := context.Background()
	for _, u := range f.users {
		if _, err := f.pool.Exec(ctx, `DELETE FROM platform_notification WHERE recipient_user_id = $1`, u); err != nil {
			f.t.Errorf("remove notices: %v", err)
		}
		if _, err := f.pool.Exec(ctx, `DELETE FROM platform_staff WHERE user_id = $1`, u); err != nil {
			f.t.Errorf("remove staff row: %v", err)
		}
		if _, err := f.pool.Exec(ctx, `DELETE FROM "user" WHERE id = $1`, u); err != nil {
			f.t.Errorf("remove user: %v", err)
		}
	}
	for _, id := range f.queueItems {
		for _, q := range []string{
			`DELETE FROM "user" WHERE id = $1`,
			`DELETE FROM payment_notice WHERE id = $1`,
			`DELETE FROM quota_request WHERE id = $1`,
			`DELETE FROM platform_deletion_request WHERE id = $1`,
		} {
			// Each id exists in one table only; the others match nothing.
			_, _ = f.pool.Exec(ctx, q, id)
		}
	}
}

// noticesOf returns the kinds of this test's notices that recipient holds.
func (f *noticeFixture) noticesOf(recipient string) map[string]string {
	f.t.Helper()
	rows, err := f.pool.Query(f.ctx,
		`SELECT kind, source_id FROM platform_notification
		 WHERE recipient_user_id = $1 AND source_id = ANY($2)`, recipient, f.queueItems)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var kind, source string
		if err := rows.Scan(&kind, &source); err != nil {
			f.t.Fatal(err)
		}
		out[kind] = source
	}
	if err := rows.Err(); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f *noticeFixture) countOurNotices() int {
	f.t.Helper()
	var n int
	// Count only this test's recipients: the sweep is global, and other packages
	// may run against the same database and add staff with the same roles.
	if err := f.pool.QueryRow(f.ctx,
		`SELECT count(*) FROM platform_notification
		 WHERE source_id = ANY($1) AND recipient_user_id = ANY($2::uuid[])`,
		f.queueItems, f.users).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func TestSweepNoticesGoOnlyToTheRolesThatMayDecide(t *testing.T) {
	f := newNoticeFixture(t)
	for i := 0; i < 2; i++ {
		if _, err := f.svc.Sweep(f.ctx); err != nil {
			t.Fatalf("sweep %d: %v", i+1, err)
		}
	}

	admin := f.noticesOf(f.admin)
	want := map[string]string{
		KindSignupApproval:   f.signup,
		KindPaymentNotice:    f.payment,
		KindQuotaRequest:     f.quota,
		KindDeletionApproval: f.deletion,
	}
	for kind, source := range want {
		if admin[kind] != source {
			t.Errorf("system_admin: %s notice for %s missing (have %v)", kind, source, admin)
		}
	}

	billing := f.noticesOf(f.billing)
	if billing[KindPaymentNotice] != f.payment {
		t.Errorf("billing: no payment notice (have %v)", billing)
	}
	if len(billing) != 1 {
		t.Errorf("billing holds %d of this test's notices, want only the payment notice: %v", len(billing), billing)
	}

	if got := f.noticesOf(f.support); len(got) != 0 {
		t.Errorf("support may not decide any queue here, but holds notices: %v", got)
	}
	if got := f.noticesOf(f.revoked); len(got) != 0 {
		t.Errorf("a revoked staff row holds notices: %v", got)
	}

	// Four notices for the admin and one for billing, however many sweeps ran.
	if n := f.countOurNotices(); n != 5 {
		t.Errorf("notices for this test's items = %d, want 5 after repeated sweeps", n)
	}
}

func TestListAndUnreadCountFollowTheRecipient(t *testing.T) {
	f := newNoticeFixture(t)
	if _, err := f.svc.Sweep(f.ctx); err != nil {
		t.Fatal(err)
	}

	list, err := f.svc.List(f.ctx, f.admin, ListLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) < 4 {
		t.Fatalf("admin has %d notices, want at least this test's 4", len(list))
	}
	for i := 1; i < len(list); i++ {
		if list[i].CreatedAt.After(list[i-1].CreatedAt) {
			t.Fatalf("list is not newest first at index %d", i)
		}
	}

	unread, err := f.svc.UnreadCount(f.ctx, f.admin)
	if err != nil {
		t.Fatal(err)
	}
	if unread < 4 {
		t.Fatalf("unread = %d, want at least 4", unread)
	}
	if other, _ := f.svc.UnreadCount(f.ctx, f.support); other != 0 {
		t.Errorf("support unread = %d, want 0", other)
	}
}

func TestMarkReadOnlyChangesTheRecipientsNotice(t *testing.T) {
	f := newNoticeFixture(t)
	if _, err := f.svc.Sweep(f.ctx); err != nil {
		t.Fatal(err)
	}
	notice := f.noticesOf(f.billing)[KindPaymentNotice]
	if notice == "" {
		t.Fatal("billing has no payment notice to mark")
	}
	var noticeID string
	if err := f.pool.QueryRow(f.ctx,
		`SELECT id::text FROM platform_notification WHERE recipient_user_id = $1 AND source_id = $2`,
		f.billing, notice).Scan(&noticeID); err != nil {
		t.Fatal(err)
	}

	// Another staff member cannot mark it, and nothing changes.
	if ok, err := f.svc.MarkRead(f.ctx, f.admin, noticeID); err != nil || ok {
		t.Fatalf("admin marked billing's notice: ok=%v err=%v", ok, err)
	}
	if ok, err := f.svc.MarkRead(f.ctx, f.billing, "not-an-id"); err == nil || ok {
		t.Fatalf("a malformed notice id was accepted: ok=%v err=%v", ok, err)
	}

	for i := 0; i < 2; i++ {
		ok, err := f.svc.MarkRead(f.ctx, f.billing, noticeID)
		if err != nil || !ok {
			t.Fatalf("mark read %d: ok=%v err=%v", i+1, ok, err)
		}
	}
	if unread, _ := f.svc.UnreadCount(f.ctx, f.billing); unread != 0 {
		t.Errorf("billing unread after marking its only notice = %d, want 0", unread)
	}
}

func TestMarkAllReadClearsOnlyTheRecipientsUnread(t *testing.T) {
	f := newNoticeFixture(t)
	if _, err := f.svc.Sweep(f.ctx); err != nil {
		t.Fatal(err)
	}
	billingBefore, _ := f.svc.UnreadCount(f.ctx, f.billing)

	n, err := f.svc.MarkAllRead(f.ctx, f.admin)
	if err != nil {
		t.Fatal(err)
	}
	if n < 4 {
		t.Errorf("mark all read changed %d notices, want at least this test's 4", n)
	}
	if unread, _ := f.svc.UnreadCount(f.ctx, f.admin); unread != 0 {
		t.Errorf("admin unread after mark all = %d, want 0", unread)
	}
	if after, _ := f.svc.UnreadCount(f.ctx, f.billing); after != billingBefore {
		t.Errorf("billing unread changed from %d to %d by admin's mark all", billingBefore, after)
	}
	if again, _ := f.svc.MarkAllRead(f.ctx, f.admin); again != 0 {
		t.Errorf("second mark all read changed %d notices, want 0", again)
	}
}
