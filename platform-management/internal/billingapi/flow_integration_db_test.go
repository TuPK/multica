package billingapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/platform-management/internal/billing"
	"github.com/TuPK/multica/platform-management/internal/invoice"
	"github.com/TuPK/multica/platform-management/internal/paymentaccount"
	"github.com/TuPK/multica/platform-management/internal/paymentnotice"
	"github.com/TuPK/multica/platform-management/internal/plan"
	"github.com/TuPK/multica/platform-management/internal/subscription"
	"github.com/TuPK/multica/platform-management/internal/testdb"
	"github.com/TuPK/multica/platform-management/internal/trust"
)

// Whole-flow integration test of a bank transfer: an active payment account,
// checkout, payment instructions with a QR payload, a signed SePay webhook, the
// paid order and the e-invoice queue. It runs on the test database only and
// makes no network call: the webhook is posted to the real handler in process,
// and the e-invoice provider is the fake of package invoice.
//
// Fake data only: the account number, the bank bin, the holder, the plan prices
// and the webhook secret below are made up for this test.
const (
	flowBIN        = "970400"
	flowNumber     = "1234500067"
	flowHolder     = "FAKE ACCOUNT HOLDER"
	flowBank       = "Fakebank"
	flowSecret     = "flow-test-webhook-secret"
	flowReason     = "flow-test: "
	flowCipherKey  = "0123456789abcdef0123456789abcdef" // 32 bytes
	flowSigTime    = "1700000000"
	flowSeatPrice  = 100000
	flowTestSeats  = 2
	flowOrderTotal = 220000 // amount 200000 + VAT 20000
)

type flowWorld struct {
	t    *testing.T
	pool *pgxpool.Pool
	ctx  context.Context
	api  http.Handler
	hook http.Handler
	plan string
	// admin is the only active system administrator of the test database: the
	// account is created, verified and activated through the real service.
	admin paymentaccount.Actor
	svc   *paymentaccount.Service
}

func newFlowWorld(t *testing.T) *flowWorld {
	t.Helper()
	pool := testdb.Open(t)
	ctx := context.Background()
	var foreign int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM platform_payment_account WHERE currency = 'vnd' AND change_reason NOT LIKE $1`, flowReason+"%").Scan(&foreign); err != nil {
		t.Fatal(err)
	}
	if foreign > 0 {
		t.Skip("the test database holds vnd payment accounts that this test did not write")
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM platform_staff WHERE role = 'system_admin' AND revoked_at IS NULL`).Scan(&foreign); err != nil {
		t.Fatal(err)
	}
	if foreign > 0 {
		t.Skip("the test database already has a system administrator; the single-administrator path would not apply")
	}
	s := suffix(t)
	w := &flowWorld{t: t, pool: pool, ctx: ctx, plan: "f" + s}

	// The administrator is a staff row written directly: no service creates staff
	// in this package's reach, and the account service reads this table.
	var admin string
	if err := pool.QueryRow(ctx, `INSERT INTO "user" (name, email) VALUES ('Flow Admin', $1) RETURNING id::text`, "flow-admin-"+s+"@example.test").Scan(&admin); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO platform_staff (user_id, role) VALUES ($1, 'system_admin')`, admin); err != nil {
		t.Fatal(err)
	}
	w.admin = paymentaccount.Actor{ID: admin, Label: "flow-admin-" + s + "@example.test"}

	m, y := int64(flowSeatPrice), int64(flowSeatPrice*10)
	one := 1
	if err := plan.NewPgxRunner(pool).InTx(ctx, func(tx plan.Tx) error {
		return tx.Upsert(ctx, plan.Plan{
			Key: w.plan, Name: "Flow test", Currency: "vnd", IsPublic: true, SeatPriceMonth: &m, SeatPriceYear: &y, MinSeats: &one,
			Limits: plan.Limits{}, Features: map[string]bool{},
		})
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		pool.Exec(bg, `DELETE FROM billing_order_payment_account WHERE payment_account_id IN (SELECT id FROM platform_payment_account WHERE change_reason LIKE $1)`, flowReason+"%")
		pool.Exec(bg, `DELETE FROM audit_event WHERE target_type = 'payment_account' AND target_id IN (SELECT id::text FROM platform_payment_account WHERE change_reason LIKE $1)`, flowReason+"%")
		pool.Exec(bg, `DELETE FROM platform_payment_account WHERE change_reason LIKE $1`, flowReason+"%")
		pool.Exec(bg, `DELETE FROM platform_staff WHERE user_id = $1`, admin)
		pool.Exec(bg, `DELETE FROM "user" WHERE id = $1`, admin)
		pool.Exec(bg, `DELETE FROM plan WHERE key = $1`, w.plan)
	})

	cipher, err := paymentaccount.NewCipher([]byte(flowCipherKey), paymentaccount.CurrentKeyID)
	if err != nil {
		t.Fatal(err)
	}
	w.svc = paymentaccount.NewService(pool, cipher)

	orders, err := billing.New(billing.Deps{
		Runner: billing.NewPgxRunner(pool), Provider: billing.ProviderSePay,
		Workspaces: noWorkspaceCache{}, Entitlements: noCache{},
	})
	if err != nil {
		t.Fatal(err)
	}
	reg, err := billing.NewRegistry("vnd="+billing.ProviderSePay, func(string) string { return flowSecret })
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(Deps{
		Subscriptions: subscription.NewPgxReader(pool), Plans: plan.NewPgxReader(pool), Members: subscription.NewPgxMembers(pool),
		Orders: orders, Workspaces: NewPgxWorkspaces(pool), IndividualMaxSeats: 5, VATRate: billing.DefaultVATRate, AppURL: "https://app.example.com",
		PendingOrders: NewPgxPendingOrderReader(pool), Providers: reg, Accounts: paymentaccount.NewReader(pool, cipher),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	w.api = h.Handler(trust.New(trust.DefaultCIDRs()).RequireUser)

	notices := paymentnotice.NewPgxStore(pool)
	rec := billing.NewReconciler(orders, billing.NewPgxReconcileStore(pool))
	hook := billing.NewWebhookHandler(billing.WebhookDeps{
		Registry: reg, Notices: notices, Reconciler: rec, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	w.hook = hook
	return w
}

// workspace writes a user, a workspace and the owner membership, and removes them
// with their orders when the test ends.
func (w *flowWorld) workspace() (ws, user string) {
	w.t.Helper()
	s := suffix(w.t)
	if err := w.pool.QueryRow(w.ctx, `INSERT INTO "user" (name, email) VALUES ('Flow Owner', $1) RETURNING id::text`, "flow-"+s+"@example.test").Scan(&user); err != nil {
		w.t.Fatal(err)
	}
	if err := w.pool.QueryRow(w.ctx, `INSERT INTO workspace (name, slug) VALUES ($1, $2) RETURNING id::text`, "Flow Test "+s, "flow-test-"+s).Scan(&ws); err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.pool.Exec(w.ctx, `INSERT INTO member (workspace_id, user_id, role) VALUES ($1, $2, 'owner')`, ws, user); err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() {
		bg := context.Background()
		var ids []string
		rows, err := w.pool.Query(bg, `SELECT id::text FROM billing_order WHERE workspace_id = $1`, ws)
		if err == nil {
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					ids = append(ids, id)
				}
			}
			rows.Close()
		}
		for _, id := range ids {
			w.pool.Exec(bg, `DELETE FROM einvoice_issuance WHERE order_id = $1`, id)
			w.pool.Exec(bg, `DELETE FROM audit_event WHERE target_id = $1`, id)
			w.pool.Exec(bg, `DELETE FROM audit_event WHERE target_id IN (SELECT id::text FROM payment_notice WHERE order_id = $1)`, id)
			w.pool.Exec(bg, `DELETE FROM payment_notice WHERE order_id = $1`, id)
		}
		for _, q := range []string{
			`DELETE FROM audit_event WHERE workspace_id = $1`, `DELETE FROM billing_order WHERE workspace_id = $1`,
			`DELETE FROM workspace_subscription WHERE workspace_id = $1`, `DELETE FROM member WHERE workspace_id = $1`,
			`DELETE FROM workspace WHERE id = $1`,
		} {
			w.pool.Exec(bg, q, ws)
		}
		w.pool.Exec(bg, `DELETE FROM "user" WHERE id = $1`, user)
	})
	return ws, user
}

func (w *flowWorld) request(method, path, user, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:5000"
	req.Header.Set(trust.UserHeader, user)
	rec := httptest.NewRecorder()
	w.api.ServeHTTP(rec, req)
	return rec
}

func (w *flowWorld) checkout(ws, user, key string) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"workspace_id":%q,"interval":"month","idempotency_key":%q,"plan_key":%q,"seats":%d}`, ws, key, w.plan, flowTestSeats)
	return w.request(http.MethodPost, checkoutPath, user, body)
}

type flowOrder struct {
	ID, Status, Code, Provider string
	Amount, VAT                int64
}

func (o flowOrder) total() int64 { return o.Amount + o.VAT }

func (w *flowWorld) orders(ws string) []flowOrder {
	w.t.Helper()
	rows, err := w.pool.Query(w.ctx, `SELECT id::text, status, transfer_code, provider, amount, vat_amount FROM billing_order WHERE workspace_id = $1 ORDER BY created_at`, ws)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	var out []flowOrder
	for rows.Next() {
		var o flowOrder
		if err := rows.Scan(&o.ID, &o.Status, &o.Code, &o.Provider, &o.Amount, &o.VAT); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, o)
	}
	return out
}

func (w *flowWorld) onlyOrder(ws string) flowOrder {
	w.t.Helper()
	got := w.orders(ws)
	if len(got) != 1 {
		w.t.Fatalf("orders of the workspace = %d, want 1", len(got))
	}
	return got[0]
}

func (w *flowWorld) orderRow(id string) string {
	w.t.Helper()
	var s string
	if err := w.pool.QueryRow(w.ctx, `SELECT row_to_json(o)::text FROM billing_order o WHERE id = $1`, id).Scan(&s); err != nil {
		w.t.Fatal(err)
	}
	return s
}

func (w *flowWorld) count(q string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.pool.QueryRow(w.ctx, q, args...).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// activateAccount makes the fake account the active vnd version through the
// account service: create, make a verification code, confirm the test transfer
// by hand, activate. The administrator is the only one, so the single-administrator
// rule lets the creator approve.
func (w *flowWorld) activateAccount() paymentaccount.Change {
	w.t.Helper()
	c, err := w.svc.Create(w.ctx, w.admin, paymentaccount.NewAccount{
		BankBIN: flowBIN, BankShortName: flowBank, AccountNumber: flowNumber, AccountName: flowHolder,
		Currency: "vnd", ChangeReason: flowReason + "fake account",
	})
	if err != nil {
		w.t.Fatalf("create account: %v", err)
	}
	if _, err := w.svc.CreateVerification(w.ctx, w.admin, c.Account.ID); err != nil {
		w.t.Fatalf("create verification: %v", err)
	}
	if _, err := w.svc.ConfirmVerification(w.ctx, w.admin, c.Account.ID, "flow test reference"); err != nil {
		w.t.Fatalf("confirm verification: %v", err)
	}
	got, err := w.svc.Activate(w.ctx, w.admin, c.Account.ID)
	if err != nil {
		w.t.Fatalf("activate account: %v", err)
	}
	return got
}

// post sends a SePay webhook signed with flowSecret, the way SePay signs it:
// HMAC-SHA256 over "{timestamp}.{body}".
func (w *flowWorld) post(eventID int64, content string, amount int64, sign bool) *httptest.ResponseRecorder {
	w.t.Helper()
	body := fmt.Sprintf(`{"id":%d,"content":%q,"transactionDate":"2026-01-02 10:00:00","transferType":"in","transferAmount":%d}`, eventID, content, amount)
	req := httptest.NewRequest(http.MethodPost, "/api/payments/webhook/"+billing.ProviderSePay, bytes.NewBufferString(body))
	req.Header.Set("X-SePay-Timestamp", flowSigTime)
	if sign {
		mac := hmac.New(sha256.New, []byte(flowSecret))
		mac.Write([]byte(flowSigTime + "." + body))
		req.Header.Set("X-SePay-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	} else {
		req.Header.Set("X-SePay-Signature", "sha256="+strings.Repeat("0", 64))
	}
	rec := httptest.NewRecorder()
	w.hook.ServeHTTP(rec, req)
	return rec
}

func (w *flowWorld) notice(eventID int64) paymentnotice.Notice {
	w.t.Helper()
	n, inserted, err := paymentnotice.NewPgxStore(w.pool).Insert(w.ctx, paymentnotice.NewNotice{Provider: billing.ProviderSePay, ProviderEventID: strconv.FormatInt(eventID, 10)})
	if err != nil || inserted {
		w.t.Fatalf("notice of event %d: inserted=%v err=%v; want a stored notice", eventID, inserted, err)
	}
	return n
}

// eventID returns an event id no other run uses.
func (w *flowWorld) eventID() int64 {
	var id int64
	if err := w.pool.QueryRow(w.ctx, `SELECT (random() * 1e12)::bigint + 1e9::bigint`).Scan(&id); err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() {
		bg := context.Background()
		s := strconv.FormatInt(id, 10)
		w.pool.Exec(bg, `DELETE FROM audit_event WHERE target_id IN (SELECT id::text FROM payment_notice WHERE provider = 'sepay' AND provider_event_id = $1)`, s)
		w.pool.Exec(bg, `DELETE FROM payment_notice WHERE provider = 'sepay' AND provider_event_id = $1`, s)
	})
	return id
}

// With no active payment account a checkout is refused with a retryable 503 and
// writes no order.
func TestFlowCheckoutWithoutAnActiveAccountIsRefused(t *testing.T) {
	w := newFlowWorld(t)
	ws, user := w.workspace()

	rec := w.checkout(ws, user, "no-account")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"code":"payment_account_not_configured"`) {
		t.Fatalf("checkout = %d %s; want 503 payment_account_not_configured", rec.Code, rec.Body)
	}
	if n := len(w.orders(ws)); n != 0 {
		t.Fatalf("orders written = %d, want 0", n)
	}
}

// The whole transfer flow with one account, from activation to the e-invoice queue.
func TestFlowBankTransferFromCheckoutToInvoiceQueue(t *testing.T) {
	w := newFlowWorld(t)
	start := time.Now().UTC().Add(-time.Minute)
	active := w.activateAccount()

	// Checkout: a pending order of the sepay provider, linked to the active version.
	// A second workspace's order and a not-yet-paid order must stay untouched.
	ws, user := w.workspace()
	if rec := w.checkout(ws, user, "flow-a"); rec.Code != http.StatusOK {
		t.Fatalf("checkout = %d %s", rec.Code, rec.Body)
	}
	order := w.onlyOrder(ws)
	if order.Status != "pending" || order.Provider != billing.ProviderSePay || order.total() != flowOrderTotal || !billing.ValidTransferCode(order.Code) {
		t.Fatalf("order = %+v; want pending sepay order of %d with a valid transfer code", order, flowOrderTotal)
	}
	var linkedID string
	var linkedVersion int32
	if err := w.pool.QueryRow(w.ctx, `SELECT payment_account_id::text, payment_account_version FROM billing_order_payment_account WHERE order_id = $1`, order.ID).Scan(&linkedID, &linkedVersion); err != nil {
		t.Fatalf("the order has no payment account link: %v", err)
	}
	if linkedID != active.Account.ID || linkedVersion != active.Account.Version {
		t.Fatalf("link = %s v%d, want %s v%d", linkedID, linkedVersion, active.Account.ID, active.Account.Version)
	}

	bystanderWS, bystanderUser := w.workspace()
	if rec := w.checkout(bystanderWS, bystanderUser, "flow-bystander"); rec.Code != http.StatusOK {
		t.Fatalf("bystander checkout = %d %s", rec.Code, rec.Body)
	}
	bystander := w.onlyOrder(bystanderWS)
	bystanderBefore := w.orderRow(bystander.ID)

	// Instructions and QR payload.
	rec := w.request(http.MethodGet, "/api/v1/subscriptions/"+ws+"/payment-instructions", user, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("instructions = %d %s", rec.Code, rec.Body)
	}
	var resp paymentInstructionsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	in, ok := resp.Orders[order.ID]
	if !ok || len(resp.Orders) != 1 || len(resp.Errors) != 0 {
		t.Fatalf("instructions = %s; want exactly this order", rec.Body)
	}
	if in.AccountNumber != flowNumber || in.AccountName != flowHolder || in.BankBIN != flowBIN || in.BankShortName != flowBank ||
		in.Amount != order.total() || in.TransferCode != order.Code {
		t.Fatalf("instructions = %+v; want the fake account, amount %d and code %s", in, order.total(), order.Code)
	}
	checkQRPayload(t, in.QRPayload, flowBIN, flowNumber, order.total(), order.Code)

	// A webhook with a wrong signature changes nothing.
	ev := w.eventID()
	content := "FAKE PAYER pays " + order.Code
	if rec := w.post(ev, content, order.total(), false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned webhook = %d, want 401", rec.Code)
	}
	if got := w.onlyOrder(ws); got.Status != "pending" {
		t.Fatalf("order status after a bad signature = %s", got.Status)
	}

	// The signed webhook pays the order, once.
	if rec := w.post(ev, content, order.total(), true); rec.Code != http.StatusOK {
		t.Fatalf("webhook = %d %s", rec.Code, rec.Body)
	}
	if got := w.onlyOrder(ws); got.Status != "paid" {
		t.Fatalf("order status = %s, want paid", got.Status)
	}
	n := w.notice(ev)
	if n.State != paymentnotice.StateApplied || n.OrderID != order.ID || n.Amount != order.total() || n.TransferCode != order.Code {
		t.Fatalf("notice = %s order %q amount %d; want applied to %s for %d", n.State, n.OrderID, n.Amount, order.ID, order.total())
	}
	paidRow := w.orderRow(order.ID)
	if got := w.orderRow(bystander.ID); got != bystanderBefore {
		t.Fatalf("an unrelated order changed:\n%s\n%s", bystanderBefore, got)
	}

	// The same event again is idempotent.
	if rec := w.post(ev, content, order.total(), true); rec.Code != http.StatusOK {
		t.Fatalf("repeated webhook = %d", rec.Code)
	}
	if got := w.orderRow(order.ID); got != paidRow {
		t.Fatalf("the paid order changed on a repeated event:\n%s\n%s", paidRow, got)
	}
	if c := w.count(`SELECT count(*) FROM payment_notice WHERE provider = 'sepay' AND provider_event_id = $1`, strconv.FormatInt(ev, 10)); c != 1 {
		t.Fatalf("notices of the event = %d, want 1", c)
	}
	if c := w.count(`SELECT count(*) FROM audit_event WHERE action = 'billing.order_paid' AND target_id = $1`, order.ID); c != 1 {
		t.Fatalf("billing.order_paid rows = %d, want 1", c)
	}

	// A further transfer for the paid order, with a new event, is a duplicate for
	// staff to review. The order does not change.
	dup := w.eventID()
	if rec := w.post(dup, content, order.total(), true); rec.Code != http.StatusOK {
		t.Fatalf("duplicate webhook = %d", rec.Code)
	}
	if d := w.notice(dup); d.State != paymentnotice.StateNeedsReview || d.ReviewReason != billing.ReasonDuplicatePayment || d.OrderID != "" {
		t.Fatalf("duplicate notice = %s/%s/order %q; want needs_review/duplicate_payment", d.State, d.ReviewReason, d.OrderID)
	}
	if got := w.orderRow(order.ID); got != paidRow {
		t.Fatalf("the paid order changed on a duplicate payment:\n%s\n%s", paidRow, got)
	}

	// Underpaid: the notice goes to review and the order stays pending.
	under := w.eventID()
	if rec := w.post(under, "FAKE PAYER pays "+bystander.Code, bystander.total()-1, true); rec.Code != http.StatusOK {
		t.Fatalf("underpaid webhook = %d", rec.Code)
	}
	if u := w.notice(under); u.State != paymentnotice.StateNeedsReview || u.ReviewReason != billing.ReasonUnderpaid {
		t.Fatalf("underpaid notice = %s/%s; want needs_review/underpaid", u.State, u.ReviewReason)
	}
	if got := w.orderRow(bystander.ID); got != bystanderBefore {
		t.Fatalf("the underpaid order changed:\n%s\n%s", bystanderBefore, got)
	}

	// E-invoice queue: the paid order gets one pending record; the unpaid one none.
	// The e-invoice provider is the in-memory fake, so nothing is sent.
	fake := invoice.NewFake()
	svc := invoice.NewService(invoice.NewPgxStore(w.pool), fake, invoice.Config{StartAt: start, MaxAttempts: 3})
	if _, err := svc.Enqueue(w.ctx); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	if _, err := svc.Enqueue(w.ctx); err != nil {
		t.Fatalf("second Enqueue: %v", err)
	}
	var state string
	if c := w.count(`SELECT count(*) FROM einvoice_issuance WHERE order_id = $1`, order.ID); c != 1 {
		t.Fatalf("invoice records of the paid order = %d, want 1", c)
	}
	if err := w.pool.QueryRow(w.ctx, `SELECT state FROM einvoice_issuance WHERE order_id = $1`, order.ID).Scan(&state); err != nil || state != "pending" {
		t.Fatalf("invoice record state = %q, %v; want pending", state, err)
	}
	if c := w.count(`SELECT count(*) FROM einvoice_issuance WHERE order_id = $1`, bystander.ID); c != 0 {
		t.Fatalf("invoice records of the unpaid order = %d, want 0", c)
	}
	if fake.IssueCalls() != 0 {
		t.Fatalf("the fake provider was called %d times by Enqueue, want 0", fake.IssueCalls())
	}
}

// checkQRPayload reads a VietQR payload without the code that made it: it splits
// the top-level fields, checks the CRC-16/CCITT-FALSE of tag 63 with its own
// bit-by-bit routine, and compares the amount, bank, account and note.
func checkQRPayload(t *testing.T, payload, bin, account string, amount int64, note string) {
	t.Helper()
	if len(payload) < 8 || payload[len(payload)-8:len(payload)-4] != "6304" {
		t.Fatalf("payload does not end with a CRC field: %q", payload)
	}
	var crc uint16 = 0xFFFF
	for _, b := range []byte(payload[:len(payload)-4]) {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	if got, want := payload[len(payload)-4:], fmt.Sprintf("%04X", crc); got != want {
		t.Fatalf("CRC = %s, want %s", got, want)
	}
	tags := splitTLV(t, payload)
	if tags["54"] != strconv.FormatInt(amount, 10) || tags["53"] != "704" || tags["58"] != "VN" {
		t.Fatalf("tags 53/54/58 = %q/%q/%q; want 704/%d/VN", tags["53"], tags["54"], tags["58"], amount)
	}
	if got := splitTLV(t, tags["62"])["08"]; got != note {
		t.Fatalf("note = %q, want %q", got, note)
	}
	merchant := splitTLV(t, tags["38"])
	beneficiary := splitTLV(t, merchant["01"])
	if beneficiary["00"] != bin || beneficiary["01"] != account {
		t.Fatalf("beneficiary = %q/%q, want %s/%s", beneficiary["00"], beneficiary["01"], bin, account)
	}
}

// splitTLV reads consecutive tag(2) length(2) value fields.
func splitTLV(t *testing.T, s string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for len(s) > 0 {
		if len(s) < 4 {
			t.Fatalf("truncated TLV near %q", s)
		}
		n, err := strconv.Atoi(s[2:4])
		if err != nil || len(s) < 4+n {
			t.Fatalf("bad TLV length near %q", s)
		}
		out[s[:2]] = s[4 : 4+n]
		s = s[4+n:]
	}
	return out
}
