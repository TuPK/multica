package billing

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/internal/paymentaccount"
	"github.com/TuPK/multica/platform-management/internal/paymentnotice"
)

// DB-backed: the real listener, reconciler, notice store and payment account service,
// with a webhook that the test signs itself. No bank is called. Every row it writes is
// removed when the test ends.

type verificationFixture struct {
	*reconFixture
	accounts *paymentaccount.Service
	handler  http.Handler
	accountID,
	code string
	events []string
}

func newVerificationFixture(t *testing.T) *verificationFixture {
	t.Helper()
	f := &verificationFixture{reconFixture: newReconFixture(t)}
	ctx := context.Background()
	f.seedSubscription(0)
	f.accounts = paymentaccount.NewService(f.pool, nil)

	f.accountID = f.pendingAccount()
	t.Cleanup(func() {
		for _, e := range f.events {
			f.pool.Exec(ctx, `DELETE FROM audit_event WHERE target_type = 'payment_notice' AND target_id IN
				(SELECT id::text FROM payment_notice WHERE provider = 'sepay' AND provider_event_id = $1)`, e)
			f.pool.Exec(ctx, `DELETE FROM payment_notice WHERE provider = 'sepay' AND provider_event_id = $1`, e)
		}
	})

	v, err := f.accounts.CreateVerification(ctx, paymentaccount.Actor{ID: f.staff, Label: "staff@example.com"}, f.accountID)
	if err != nil {
		t.Fatalf("create verification: %v", err)
	}
	f.code = v.Code

	reg, err := NewRegistry("vnd=sepay", func(string) string { return testSePaySecret })
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	f.handler = NewWebhookHandler(WebhookDeps{
		Registry: reg, Notices: f.notices, Reconciler: f.rec, Verifier: f.accounts,
		Log: slog.New(slog.NewTextHandler(&logs, nil)),
	})
	return f
}

// post sends a signed SePay notification with a new event id and returns the id.
func (f *verificationFixture) post(event int64, content string, amount int64) int {
	f.t.Helper()
	f.events = append(f.events, strconv.FormatInt(event, 10))
	body := sepayBody(event, content, amount)
	return postWebhook(f.handler, webhookTestPath, body, sepayHeaders(testSePaySecret, body)).Code
}

func (f *verificationFixture) verified() bool {
	f.t.Helper()
	return f.count(`SELECT count(*) FROM platform_payment_account WHERE id = $1 AND verified_at IS NOT NULL`, f.accountID) == 1
}

func (f *verificationFixture) noticeCount(event int64) int {
	f.t.Helper()
	return f.count(`SELECT count(*) FROM payment_notice WHERE provider = 'sepay' AND provider_event_id = $1`, strconv.FormatInt(event, 10))
}

func eventID() int64 { return time.Now().UnixNano() % 1_000_000_000_000 }

// A signed test transfer verifies the version. It creates no order, changes none, and
// leaves no notice, even when its note also holds the transfer code of a pending order.
func TestDBSignedTestTransferVerifiesTheAccountAndTouchesNoOrder(t *testing.T) {
	f := newVerificationFixture(t)
	o := f.order()
	before := f.orderJSON(o.ID)
	orders := f.count(`SELECT count(*) FROM billing_order`)
	workspaceOrders := f.count(`SELECT count(*) FROM billing_order WHERE workspace_id = $1`, f.ws)
	auditRows := f.count(`SELECT count(*) FROM audit_event WHERE workspace_id = $1`, f.ws)
	event := eventID()

	if code := f.post(event, "MB "+f.code+" "+o.TransferCode, paymentaccount.VerificationAmount); code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if !f.verified() {
		t.Fatal("the version is not verified")
	}
	if got := f.orderJSON(o.ID); got != before {
		t.Fatalf("the order changed:\nbefore %s\nafter  %s", before, got)
	}
	if got := f.orderStatus(o.ID); got != StatusPending {
		t.Fatalf("order status = %s, want pending", got)
	}
	if n := f.count(`SELECT count(*) FROM billing_order`); n != orders {
		t.Fatalf("billing_order rows = %d, want %d", n, orders)
	}
	if n := f.count(`SELECT count(*) FROM billing_order WHERE workspace_id = $1`, f.ws); n != workspaceOrders {
		t.Fatalf("orders of the workspace = %d, want %d", n, workspaceOrders)
	}
	if n := f.noticeCount(event); n != 0 {
		t.Fatalf("a test transfer left %d notices", n)
	}
	if n := f.count(`SELECT count(*) FROM audit_event WHERE workspace_id = $1`, f.ws); n != auditRows {
		t.Fatalf("a test transfer wrote %d audit rows for the workspace", n-auditRows)
	}

	// The provider sends the same event again: nothing more happens.
	if code := f.post(event, f.code, paymentaccount.VerificationAmount); code != http.StatusOK || f.noticeCount(event) != 0 {
		t.Fatalf("repeat: status %d, %d notices", code, f.noticeCount(event))
	}
}

// A transfer with a wrong amount or a code the version does not have verifies nothing
// and is kept as an ordinary notice for staff, so the money stays visible. No order moves.
func TestDBMismatchedTestTransferVerifiesNothingAndNeedsReview(t *testing.T) {
	f := newVerificationFixture(t)
	o := f.order()
	before := f.orderJSON(o.ID)

	for _, c := range []struct {
		name, content string
		amount        int64
	}{
		{"wrong amount", f.code, paymentaccount.VerificationAmount + 1},
		{"unknown code", "VRFJKLMNPQR", paymentaccount.VerificationAmount},
	} {
		event := eventID()
		if code := f.post(event, c.content, c.amount); code != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200", c.name, code)
		}
		if f.verified() {
			t.Fatalf("%s verified the version", c.name)
		}
		var state, reason string
		if err := f.pool.QueryRow(context.Background(),
			`SELECT state, COALESCE(review_reason, '') FROM payment_notice WHERE provider = 'sepay' AND provider_event_id = $1`,
			strconv.FormatInt(event, 10)).Scan(&state, &reason); err != nil {
			t.Fatalf("%s: read the notice: %v", c.name, err)
		}
		if state != string(paymentnotice.StateNeedsReview) || reason != ReasonUnknownCode {
			t.Fatalf("%s: notice is %s/%s, want needs_review/%s", c.name, state, reason, ReasonUnknownCode)
		}
		time.Sleep(time.Millisecond)
	}
	if got := f.orderJSON(o.ID); got != before {
		t.Fatalf("the order changed:\nbefore %s\nafter  %s", before, got)
	}
}
