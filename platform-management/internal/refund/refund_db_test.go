package refund

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/testdb"
)

// Database tests: skipped unless PLATFORM_TEST_DATABASE_URL names a *_test database and
// DATABASE_URL equals it. Each test seeds its own random order and removes its rows.

type fixture struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *Service
	inv  *fakeInvalidator
	ws   string
	by   Actor
}

// fakeInvalidator counts the cache drops, by workspace.
type fakeInvalidator struct {
	mu    sync.Mutex
	calls []string
}

func (i *fakeInvalidator) Invalidate(ws string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.calls = append(i.calls, ws)
}

func (i *fakeInvalidator) count() int {
	i.mu.Lock()
	defer i.mu.Unlock()
	return len(i.calls)
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	pool := testdb.Open(t)
	inv := &fakeInvalidator{}
	f := &fixture{t: t, pool: pool, svc: New(pool, inv), inv: inv, by: Actor{ID: "11111111-0000-0000-0000-000000000001", Label: "billing@example.test"}}
	if err := pool.QueryRow(context.Background(), `SELECT gen_random_uuid()::text`).Scan(&f.ws); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		pool.Exec(ctx, `DELETE FROM payment_refund WHERE order_id IN (SELECT id FROM billing_order WHERE workspace_id = $1)`, f.ws)
		pool.Exec(ctx, `DELETE FROM billing_order WHERE workspace_id = $1`, f.ws)
		pool.Exec(ctx, `DELETE FROM workspace_subscription WHERE workspace_id = $1`, f.ws)
		pool.Exec(ctx, `DELETE FROM audit_event WHERE target_id IN (SELECT id::text FROM payment_refund WHERE notice_id IN (SELECT id FROM payment_notice WHERE provider = $1))`, f.provider())
		pool.Exec(ctx, `DELETE FROM payment_refund WHERE notice_id IN (SELECT id FROM payment_notice WHERE provider = $1)`, f.provider())
		pool.Exec(ctx, `DELETE FROM payment_notice WHERE provider = $1`, f.provider())
		pool.Exec(ctx, `DELETE FROM audit_event WHERE workspace_id = $1`, f.ws)
	})
	return f
}

// order seeds an order that costs 1000 plus 100 VAT, so the customer paid 1100.
func (f *fixture) order(status string) string {
	f.t.Helper()
	var id string
	err := f.pool.QueryRow(context.Background(), `
		INSERT INTO billing_order (id, workspace_id, kind, plan_key, interval, seats, amount, vat_amount, currency,
		    status, provider, transfer_code, expires_at)
		VALUES (gen_random_uuid(), $1, 'subscribe', 'pro', 'month', 1, 1000, 100, 'vnd', $2, 'manual',
		    'RF' || upper(substr(md5(random()::text), 1, 8)), now() + interval '1 day')
		RETURNING id::text`, f.ws, status).Scan(&id)
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) orderStatus(id string) string {
	f.t.Helper()
	var s string
	if err := f.pool.QueryRow(context.Background(), `SELECT status FROM billing_order WHERE id = $1`, id).Scan(&s); err != nil {
		f.t.Fatal(err)
	}
	return s
}

func wantErrCode(t *testing.T, err error, code string) {
	t.Helper()
	var re *Error
	if !errors.As(err, &re) || re.Code != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
}

func TestRecordRefusesAnOrderThatIsNotPaid(t *testing.T) {
	f := newFixture(t)
	for _, status := range []string{"pending", "expired", "canceled", "refunded"} {
		_, err := f.svc.Record(context.Background(), f.by, f.order(status), NewRefund{Amount: 100, Reason: "r"})
		wantErrCode(t, err, CodeOrderNotPaid)
	}
}

func TestRecordRefusesBadInput(t *testing.T) {
	f := newFixture(t)
	id := f.order("paid")
	for name, in := range map[string]NewRefund{
		"zero amount":    {Amount: 0, Reason: "r"},
		"negative":       {Amount: -5, Reason: "r"},
		"blank reason":   {Amount: 5, Reason: "  "},
		"long reference": {Amount: 5, Reason: "r", ExternalRef: strings.Repeat("x", 101)},
	} {
		if _, err := f.svc.Record(context.Background(), f.by, id, in); err == nil {
			t.Errorf("%s: want a refusal", name)
		}
	}
	_, err := f.svc.Record(context.Background(), f.by, "00000000-0000-0000-0000-00000000dead", NewRefund{Amount: 5, Reason: "r"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown order: %v, want ErrNotFound", err)
	}
}

// The sum of the recorded and completed refunds never passes what the customer paid
// (amount plus VAT); a canceled refund frees its share.
func TestRecordRefusesToPassTheOrderTotal(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := f.order("paid")
	_, err := f.svc.Record(ctx, f.by, id, NewRefund{Amount: 1101, Reason: "r"})
	wantErrCode(t, err, CodeExceedsTotal)
	first, err := f.svc.Record(ctx, f.by, id, NewRefund{Amount: 700, Reason: "r"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Record(ctx, f.by, id, NewRefund{Amount: 401, Reason: "r"})
	wantErrCode(t, err, CodeExceedsTotal)
	if _, err := f.svc.Record(ctx, f.by, id, NewRefund{Amount: 400, Reason: "r"}); err != nil {
		t.Fatalf("the exact remainder: %v", err)
	}
	if _, err := f.svc.Cancel(ctx, f.by, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Record(ctx, f.by, id, NewRefund{Amount: 700, Reason: "r"}); err != nil {
		t.Fatalf("a canceled refund must free its share: %v", err)
	}
}

// Two records that each fit alone but not together: the order lock lets only one in.
func TestConcurrentRecordsCannotPassTheTotal(t *testing.T) {
	f := newFixture(t)
	id := f.order("paid")
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.svc.Record(context.Background(), f.by, id, NewRefund{Amount: 600, Reason: "r"})
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("%d of 4 concurrent records of 600 on a total of 1100 succeeded, want 1", ok)
	}
}

func TestStatusTransitions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := f.order("paid")

	a, err := f.svc.Record(ctx, f.by, id, NewRefund{Amount: 1100, Reason: "customer asked"})
	if err != nil || a.Status != StatusRecorded {
		t.Fatalf("Record = %+v, %v", a, err)
	}
	// Completing needs the transfer reference, from Record or from Complete.
	_, err = f.svc.Complete(ctx, f.by, a.ID, CompleteInput{ExternalRef: ""})
	wantErrCode(t, err, CodeExternalNeeded)

	res, err := f.svc.Complete(ctx, f.by, a.ID, CompleteInput{ExternalRef: "BANKREF-1"})
	if err != nil || res.Refund.Status != StatusCompleted || res.Refund.ExternalRef != "BANKREF-1" || !res.OrderRefunded {
		t.Fatalf("Complete = %+v, %v", res, err)
	}
	if got := f.orderStatus(id); got != "refunded" {
		t.Fatalf("order status = %s, want refunded after the full refund completed", got)
	}
	// A completed refund does not go back, nor to canceled, nor complete twice.
	_, err = f.svc.Complete(ctx, f.by, a.ID, CompleteInput{ExternalRef: "BANKREF-2"})
	wantErrCode(t, err, CodeNotRecorded)
	_, err = f.svc.Cancel(ctx, f.by, a.ID)
	wantErrCode(t, err, CodeNotRecorded)

	// recorded -> canceled leaves the order paid and cannot be completed afterwards.
	id2 := f.order("paid")
	b, err := f.svc.Record(ctx, f.by, id2, NewRefund{Amount: 1100, Reason: "r", ExternalRef: "KEPT-REF"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := f.svc.Cancel(ctx, f.by, b.ID)
	if err != nil || c.Status != StatusCanceled || c.CanceledAt == nil {
		t.Fatalf("Cancel = %+v, %v", c, err)
	}
	_, err = f.svc.Complete(ctx, f.by, b.ID, CompleteInput{ExternalRef: "X"})
	wantErrCode(t, err, CodeNotRecorded)
	if got := f.orderStatus(id2); got != "paid" {
		t.Fatalf("order status = %s, want paid after a cancel", got)
	}
	// The reference stored at Record time is enough to complete.
	id3 := f.order("paid")
	d, _ := f.svc.Record(ctx, f.by, id3, NewRefund{Amount: 1100, Reason: "r", ExternalRef: "KEPT-REF"})
	if res, err := f.svc.Complete(ctx, f.by, d.ID, CompleteInput{ExternalRef: ""}); err != nil || res.Refund.ExternalRef != "KEPT-REF" {
		t.Fatalf("Complete with the stored reference = %+v, %v", res, err)
	}

	_, err = f.svc.Cancel(ctx, f.by, "00000000-0000-0000-0000-00000000dead")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown refund: %v, want ErrNotFound", err)
	}
}

// A partial refund is a record: completing it leaves the order paid.
func TestPartialRefundLeavesTheOrderPaid(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := f.order("paid")
	a, _ := f.svc.Record(ctx, f.by, id, NewRefund{Amount: 500, Reason: "r"})
	res, err := f.svc.Complete(ctx, f.by, a.ID, CompleteInput{ExternalRef: "REF"})
	if err != nil || res.OrderRefunded || f.orderStatus(id) != "paid" {
		t.Fatalf("Complete = %+v, %v; order %s; want the order still paid", res, err, f.orderStatus(id))
	}
	b, _ := f.svc.Record(ctx, f.by, id, NewRefund{Amount: 600, Reason: "r"})
	res, err = f.svc.Complete(ctx, f.by, b.ID, CompleteInput{ExternalRef: "REF2"})
	if err != nil || !res.OrderRefunded || f.orderStatus(id) != "refunded" {
		t.Fatalf("Complete = %+v, %v; want the order refunded once the completed refunds reach the total", res, err)
	}
	list, err := f.svc.List(ctx, id)
	if err != nil || len(list) != 2 {
		t.Fatalf("List = %d rows, %v; want 2", len(list), err)
	}
}

// The audit rows hold ids, the amount, the status and the reference, and nothing of the
// reason, which may hold bank details.
func TestAuditHoldsNoReasonAndNoBankDetail(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := f.order("paid")
	const secretReason = "pay account 9704000011112222 of Nguyen Van Test"
	a, err := f.svc.Record(ctx, f.by, id, NewRefund{Amount: 1100, Reason: secretReason, ExternalRef: "REF-AUDIT"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Complete(ctx, f.by, a.ID, CompleteInput{ExternalRef: ""}); err != nil {
		t.Fatal(err)
	}
	b, _ := f.svc.Record(ctx, f.by, f.order("paid"), NewRefund{Amount: 10, Reason: secretReason})
	if _, err := f.svc.Cancel(ctx, f.by, b.ID); err != nil {
		t.Fatal(err)
	}
	rows, err := f.pool.Query(ctx, `SELECT action, actor_type, actor_id, target_type, target_id, detail::text
		FROM audit_event WHERE workspace_id = $1 ORDER BY created_at, id`, f.ws)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var actions []string
	for rows.Next() {
		var action, actorType, actorID, targetType, targetID, detail string
		if err := rows.Scan(&action, &actorType, &actorID, &targetType, &targetID, &detail); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, action)
		for _, bad := range []string{"9704000011112222", "Nguyen", "customer", secretReason} {
			if strings.Contains(detail, bad) {
				t.Errorf("%s detail holds %q: %s", action, bad, detail)
			}
		}
		if action == audit.ActionBillingOrderRefunded {
			targetType = "payment_refund" // the order is its target
		}
		if actorType != audit.ActorStaff || actorID != f.by.ID || targetType != "payment_refund" {
			t.Errorf("%s: actor %s/%s target %s", action, actorType, actorID, targetType)
		}
		if action == audit.ActionPaymentRefundCompleted {
			for _, want := range []string{id, a.ID, `"amount": 1100`, `"status": "completed"`, "REF-AUDIT"} {
				if !strings.Contains(detail, want) {
					t.Errorf("completed detail lacks %q: %s", want, detail)
				}
			}
		}
	}
	want := []string{audit.ActionPaymentRefundRecorded, audit.ActionPaymentRefundCompleted, audit.ActionBillingOrderRefunded,
		audit.ActionPaymentRefundRevocationSkipped, audit.ActionPaymentRefundRecorded, audit.ActionPaymentRefundCanceled}
	// Rows of one transaction share a timestamp, so compare without the order.
	sort.Strings(actions)
	sort.Strings(want)
	if strings.Join(actions, ",") != strings.Join(want, ",") {
		t.Fatalf("audit actions = %v, want %v", actions, want)
	}
}
