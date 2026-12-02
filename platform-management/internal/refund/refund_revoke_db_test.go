package refund

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/audit"
)

// Database tests of the refund kinds and of the entitlement revocation. An order costs
// 1000 plus 100 VAT, so the customer paid 1100. The account number below is made up.

const sampleAccount = "1234500067"

func (f *fixture) provider() string { return "refundtest-" + f.ws }

// periodEnd is a fixed instant, whole seconds, so the order and the subscription match.
var periodEnd = time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC)

// paidOrder seeds a paid order whose period ends at end (nil for none).
func (f *fixture) paidOrder(end *time.Time) string {
	f.t.Helper()
	id := f.order("paid")
	if _, err := f.pool.Exec(context.Background(), `UPDATE billing_order SET period_end = $2 WHERE id = $1`, id, end); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// subscription seeds the active pro subscription of the workspace, ending at end.
func (f *fixture) subscription(end time.Time) {
	f.t.Helper()
	_, err := f.pool.Exec(context.Background(), `
		INSERT INTO workspace_subscription (workspace_id, plan_key, status, seats, interval, current_period_start, current_period_end,
		    cancel_at_period_end, limit_overrides, version)
		VALUES ($1, 'pro', 'active', 3, 'month', $2, $3, false, '{}', 7)`, f.ws, end.AddDate(0, -1, 0), end)
	if err != nil {
		f.t.Fatal(err)
	}
}

type subState struct {
	plan, status string
	seats        int
	version      int64
	periodEnd    *time.Time
}

func (f *fixture) sub() subState {
	f.t.Helper()
	var s subState
	if err := f.pool.QueryRow(context.Background(),
		`SELECT plan_key, status, seats, version, current_period_end FROM workspace_subscription WHERE workspace_id = $1`, f.ws,
	).Scan(&s.plan, &s.status, &s.seats, &s.version, &s.periodEnd); err != nil {
		f.t.Fatal(err)
	}
	return s
}

// notice seeds a notice in needs_review for reason, with a transfer of amount.
func (f *fixture) notice(state, reason string, amount int64) string {
	f.t.Helper()
	var id string
	err := f.pool.QueryRow(context.Background(), `
		INSERT INTO payment_notice (provider, provider_event_id, state, review_reason, transfer_code, amount, currency)
		VALUES ($1, 'evt-' || gen_random_uuid()::text, $2, $3, 'RF', $4, 'vnd') RETURNING id::text`,
		f.provider(), state, reason, amount).Scan(&id)
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

type auditRow struct {
	action, targetType, ip, ua, requestID string
	detail                                map[string]any
}

func (f *fixture) audits(action string) []auditRow {
	f.t.Helper()
	rows, err := f.pool.Query(context.Background(), `SELECT action, target_type, ip, user_agent, request_id, detail::text
		FROM audit_event WHERE action = $1 AND (workspace_id = $2 OR target_id IN (
		    SELECT id::text FROM payment_refund WHERE notice_id IN (SELECT id FROM payment_notice WHERE provider = $3)))
		ORDER BY created_at, id`, action, f.ws, f.provider())
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []auditRow
	for rows.Next() {
		var r auditRow
		var raw string
		if err := rows.Scan(&r.action, &r.targetType, &r.ip, &r.ua, &r.requestID, &raw); err != nil {
			f.t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(raw), &r.detail); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func (f *fixture) recordComplete(order string, amount int64, in CompleteInput) Result {
	f.t.Helper()
	ctx := context.Background()
	r, err := f.svc.Record(ctx, f.by, order, NewRefund{Amount: amount, Reason: "customer asked"})
	if err != nil {
		f.t.Fatal(err)
	}
	if in.ExternalRef == "" {
		in.ExternalRef = "BANKREF"
	}
	res, err := f.svc.Complete(ctx, f.by, r.ID, in)
	if err != nil {
		f.t.Fatal(err)
	}
	return res
}

func ptr[T any](v T) *T { return &v }

func TestFullRefundOfTheCurrentPeriodRevokesTheEntitlement(t *testing.T) {
	f := newFixture(t)
	f.by.Origin = audit.NewOrigin("203.0.113.9", strings.Repeat("u", 300), "req-1")
	f.subscription(periodEnd)
	order := f.paidOrder(&periodEnd)

	res := f.recordComplete(order, 1100, CompleteInput{})
	if !res.OrderRefunded || !res.EntitlementRevoked || res.RevocationSkipped != "" || !res.Refund.EntitlementRevoked {
		t.Fatalf("Complete = %+v, want refunded and revoked", res)
	}
	if got := f.orderStatus(order); got != "refunded" {
		t.Fatalf("order = %s, want refunded", got)
	}
	s := f.sub()
	if s.plan != "free" || s.status != "free" || s.seats != 0 || s.version != 8 || s.periodEnd != nil {
		t.Fatalf("subscription = %+v, want free, no seats, no period, version 8", s)
	}
	if f.inv.count() != 1 || f.inv.calls[0] != f.ws {
		t.Fatalf("cache drops = %v, want one for the workspace", f.inv.calls)
	}
	changed := f.audits(audit.ActionSubscriptionChanged)
	if len(changed) != 1 || changed[0].detail["cause"] != "refund" || changed[0].detail["order_id"] != order {
		t.Fatalf("subscription.changed = %+v, want cause refund and the order id", changed)
	}
	if got := f.audits(audit.ActionBillingOrderRefunded); len(got) != 1 || got[0].detail["order_id"] != order || got[0].targetType != "billing_order" {
		t.Fatalf("billing.order_refunded = %+v", got)
	}
	// Every refund and subscription audit row carries the origin; the user agent is cut.
	for _, a := range []string{audit.ActionPaymentRefundRecorded, audit.ActionPaymentRefundCompleted, audit.ActionBillingOrderRefunded, audit.ActionSubscriptionChanged} {
		rows := f.audits(a)
		if len(rows) != 1 || rows[0].ip != "203.0.113.9" || rows[0].requestID != "req-1" || len([]rune(rows[0].ua)) != audit.MaxUserAgentChars {
			t.Errorf("%s origin = %+v", a, rows)
		}
	}
	var revoked, wanted bool
	f.pool.QueryRow(context.Background(), `SELECT entitlement_revoked, revoke_entitlement FROM payment_refund WHERE id = $1`, res.Refund.ID).Scan(&revoked, &wanted)
	if !revoked || !wanted {
		t.Fatalf("stored flags revoked=%v wanted=%v", revoked, wanted)
	}
}

func TestPartialRefundsRevokeOnceWhenTheyReachTheTotal(t *testing.T) {
	f := newFixture(t)
	f.subscription(periodEnd)
	order := f.paidOrder(&periodEnd)

	res := f.recordComplete(order, 500, CompleteInput{})
	if res.OrderRefunded || res.EntitlementRevoked || f.orderStatus(order) != "paid" || f.sub().plan != "pro" || f.sub().version != 7 || f.inv.count() != 0 {
		t.Fatalf("partial refund changed something: %+v, sub %+v", res, f.sub())
	}
	if n := len(f.audits(audit.ActionPaymentRefundRevocationSkipped)) + len(f.audits(audit.ActionBillingOrderRefunded)); n != 0 {
		t.Fatalf("a partial refund wrote %d order audit rows, want 0", n)
	}
	res = f.recordComplete(order, 600, CompleteInput{})
	if !res.OrderRefunded || !res.EntitlementRevoked || f.sub().plan != "free" || f.sub().version != 8 || f.inv.count() != 1 {
		t.Fatalf("second refund = %+v, sub %+v, drops %d", res, f.sub(), f.inv.count())
	}
}

func TestRefundOfAnotherPeriodDoesNotRevoke(t *testing.T) {
	f := newFixture(t)
	f.subscription(periodEnd.AddDate(0, 1, 0)) // the workspace has since renewed
	order := f.paidOrder(&periodEnd)

	res := f.recordComplete(order, 1100, CompleteInput{})
	if !res.OrderRefunded || res.EntitlementRevoked || res.RevocationSkipped != CodeRevokeRequiresCurrentPeriod {
		t.Fatalf("Complete = %+v, want refunded, not revoked, skipped for the period", res)
	}
	if s := f.sub(); s.plan != "pro" || s.version != 7 || f.inv.count() != 0 {
		t.Fatalf("subscription = %+v, drops %d; want it untouched", s, f.inv.count())
	}
	skipped := f.audits(audit.ActionPaymentRefundRevocationSkipped)
	if len(skipped) != 1 || skipped[0].detail["reason"] != CodeRevokeRequiresCurrentPeriod {
		t.Fatalf("revocation_skipped = %+v", skipped)
	}
	// An order with no period, and a workspace with no subscription, skip too.
	f.recordComplete(f.paidOrder(nil), 1100, CompleteInput{})
	if got := len(f.audits(audit.ActionPaymentRefundRevocationSkipped)); got != 2 {
		t.Fatalf("skipped rows = %d, want 2", got)
	}
}

func TestStaffCanKeepTheEntitlementWithAReason(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.subscription(periodEnd)
	order := f.paidOrder(&periodEnd)
	r, err := f.svc.Record(ctx, f.by, order, NewRefund{Amount: 1100, Reason: "customer asked"})
	if err != nil {
		t.Fatal(err)
	}
	const note = "goodwill for account " + sampleAccount
	_, err = f.svc.Complete(ctx, f.by, r.ID, CompleteInput{ExternalRef: "REF", RevokeEntitlement: ptr(false)})
	wantErrCode(t, err, CodeKeepReasonNeeded)

	res, err := f.svc.Complete(ctx, f.by, r.ID, CompleteInput{ExternalRef: "REF", RevokeEntitlement: ptr(false), KeepReason: note})
	if err != nil || !res.OrderRefunded || res.EntitlementRevoked || res.RevocationSkipped != SkipDisabledByStaff {
		t.Fatalf("Complete = %+v, %v", res, err)
	}
	if s := f.sub(); s.plan != "pro" || s.version != 7 || f.inv.count() != 0 {
		t.Fatalf("subscription = %+v; want it untouched", s)
	}
	var reason string
	f.pool.QueryRow(ctx, `SELECT reason FROM payment_refund WHERE id = $1`, r.ID).Scan(&reason)
	if !strings.Contains(reason, note) {
		t.Fatalf("the note is not stored with the refund: %q", reason)
	}
	for _, a := range []string{audit.ActionPaymentRefundCompleted, audit.ActionPaymentRefundRevocationSkipped} {
		for _, row := range f.audits(a) {
			raw, _ := json.Marshal(row.detail)
			if strings.Contains(string(raw), sampleAccount) || strings.Contains(string(raw), "goodwill") {
				t.Errorf("%s audit holds the note: %s", a, raw)
			}
		}
	}
}

func TestCompleteTwiceRevokesOnce(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.subscription(periodEnd)
	order := f.paidOrder(&periodEnd)
	r, _ := f.svc.Record(ctx, f.by, order, NewRefund{Amount: 1100, Reason: "r"})
	if _, err := f.svc.Complete(ctx, f.by, r.ID, CompleteInput{ExternalRef: "A"}); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.Complete(ctx, f.by, r.ID, CompleteInput{ExternalRef: "A"})
	wantErrCode(t, err, CodeNotRecorded)
	if s := f.sub(); s.version != 8 || f.inv.count() != 1 || len(f.audits(audit.ActionSubscriptionChanged)) != 1 {
		t.Fatalf("version %d, drops %d; want one revocation", s.version, f.inv.count())
	}
}

// A notice refund changes no order and no subscription, whatever the reason of the notice.
func TestNoticeRefundChangesNothingElse(t *testing.T) {
	for _, reason := range []string{"duplicate_payment", "late_payment", "unknown_code"} {
		t.Run(reason, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			f.subscription(periodEnd)
			order := f.paidOrder(&periodEnd)
			n := f.notice("needs_review", reason, 1100)

			r, err := f.svc.Record(ctx, f.by, n, NewRefund{Kind: KindNotice, Amount: 1100, Reason: "money returned"})
			if err != nil || r.Kind != KindNotice || r.NoticeID != n || r.OrderID != "" {
				t.Fatalf("Record = %+v, %v", r, err)
			}
			res, err := f.svc.Complete(ctx, f.by, r.ID, CompleteInput{ExternalRef: "OUT-1"})
			if err != nil || res.OrderRefunded || res.EntitlementRevoked || res.Refund.Status != StatusCompleted || res.Refund.RevokeEntitlement {
				t.Fatalf("Complete = %+v, %v", res, err)
			}
			if f.orderStatus(order) != "paid" || f.sub().plan != "pro" || f.sub().version != 7 || f.inv.count() != 0 {
				t.Fatalf("a notice refund changed the order or the subscription")
			}
			var state string
			f.pool.QueryRow(ctx, `SELECT state FROM payment_notice WHERE id = $1`, n).Scan(&state)
			if state != "needs_review" {
				t.Fatalf("notice state = %s, want it untouched", state)
			}
			for _, a := range []string{audit.ActionBillingOrderRefunded, audit.ActionSubscriptionChanged, audit.ActionPaymentRefundRevocationSkipped} {
				if got := f.audits(a); len(got) != 0 {
					t.Errorf("%s rows = %d, want 0", a, len(got))
				}
			}
			if got := f.audits(audit.ActionPaymentRefundCompleted); len(got) != 1 || got[0].detail["notice_id"] != n || got[0].detail["kind"] != KindNotice {
				t.Fatalf("completed audit = %+v", got)
			}
			// The refund used the whole transfer.
			_, err = f.svc.Record(ctx, f.by, n, NewRefund{Kind: KindNotice, Amount: 1, Reason: "r"})
			wantErrCode(t, err, CodeExceedsNotice)
		})
	}
}

func TestNoticeRefundRefusals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	n := f.notice("needs_review", "duplicate_payment", 1000)
	_, err := f.svc.Record(ctx, f.by, n, NewRefund{Kind: KindNotice, Amount: 1001, Reason: "r"})
	wantErrCode(t, err, CodeExceedsNotice)
	first, err := f.svc.Record(ctx, f.by, n, NewRefund{Kind: KindNotice, Amount: 600, Reason: "r"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Record(ctx, f.by, n, NewRefund{Kind: KindNotice, Amount: 401, Reason: "r"})
	wantErrCode(t, err, CodeExceedsNotice)
	if _, err := f.svc.Cancel(ctx, f.by, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Record(ctx, f.by, n, NewRefund{Kind: KindNotice, Amount: 1000, Reason: "r"}); err != nil {
		t.Fatalf("a canceled refund must free its share: %v", err)
	}
	for name, id := range map[string]string{
		"applied":           f.notice("applied", "", 1000),
		"resolved":          f.notice("resolved", "late_payment", 1000),
		"dismissed":         f.notice("dismissed", "late_payment", 1000),
		"other review kind": f.notice("needs_review", "amount_mismatch", 1000),
		"no reason":         f.notice("needs_review", "", 1000),
	} {
		_, err := f.svc.Record(ctx, f.by, id, NewRefund{Kind: KindNotice, Amount: 10, Reason: "r"})
		if e, ok := err.(*Error); !ok || e.Code != CodeNoticeNotRefundable {
			t.Errorf("%s: error = %v, want %s", name, err, CodeNoticeNotRefundable)
		}
	}
}

// A notice has no order, so an order refund cannot be made for it, and an order id is not
// a notice id.
func TestOrderRefundCannotTargetANotice(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	n := f.notice("needs_review", "duplicate_payment", 1100)
	_, err := f.svc.Record(ctx, f.by, n, NewRefund{Amount: 100, Reason: "r"})
	if err != ErrNotFound {
		t.Fatalf("order refund of a notice id: %v, want ErrNotFound", err)
	}
	_, err = f.svc.Record(ctx, f.by, f.paidOrder(&periodEnd), NewRefund{Kind: KindNotice, Amount: 100, Reason: "r"})
	if err != ErrNotFound {
		t.Fatalf("notice refund of an order id: %v, want ErrNotFound", err)
	}
	// The database refuses a row of neither shape.
	_, err = f.pool.Exec(ctx, `INSERT INTO payment_refund (kind, amount, currency, status, reason) VALUES ('order_refund', 1, 'vnd', 'recorded', 'r')`)
	if err == nil {
		t.Fatal("an order refund with no order was inserted")
	}
	_, err = f.pool.Exec(ctx, `INSERT INTO payment_refund (kind, order_id, amount, currency, status, reason) VALUES ('notice_refund', gen_random_uuid(), 1, 'vnd', 'recorded', 'r')`)
	if err == nil {
		t.Fatal("a notice refund with no notice was inserted")
	}
}

func TestRefundAuditHoldsNoAccountNumberOrFreeText(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.subscription(periodEnd)
	reason := "pay account " + sampleAccount + " of Nguyen Van Test"
	r, err := f.svc.Record(ctx, f.by, f.paidOrder(&periodEnd), NewRefund{Amount: 1100, Reason: reason})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Complete(ctx, f.by, r.ID, CompleteInput{ExternalRef: "REF"}); err != nil {
		t.Fatal(err)
	}
	n := f.notice("needs_review", "unknown_code", 500)
	nr, _ := f.svc.Record(ctx, f.by, n, NewRefund{Kind: KindNotice, Amount: 500, Reason: reason})
	f.svc.Complete(ctx, f.by, nr.ID, CompleteInput{ExternalRef: "REF2"})

	var count int
	err = f.pool.QueryRow(ctx, `SELECT count(*) FROM audit_event
		WHERE (workspace_id = $1 OR target_id IN ($2, $3)) AND (detail::text LIKE '%' || $4 || '%' OR detail::text LIKE '%Nguyen%'
		    OR actor_label LIKE '%' || $4 || '%' OR target_label LIKE '%' || $4 || '%')`, f.ws, r.ID, nr.ID, sampleAccount).Scan(&count)
	if err != nil || count != 0 {
		t.Fatalf("audit rows holding the account number or free text = %d, %v", count, err)
	}
}
