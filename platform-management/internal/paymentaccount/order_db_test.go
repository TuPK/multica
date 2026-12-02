package paymentaccount

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/billing"
	"github.com/TuPK/multica/platform-management/internal/db"
)

// DB-backed, on the fixture of service_db_test.go. The numbers are made up.
const newerNumber = "7654300012"

func (f *svcFixture) activate(c Change) {
	f.t.Helper()
	if _, err := f.svc.Activate(context.Background(), actorB, c.Account.ID); err != nil {
		f.t.Fatalf("activate: %v", err)
	}
}

// link links a new order id to the active account the way the order writers do.
func (f *svcFixture) link() string {
	f.t.Helper()
	var id string
	if err := f.pool.QueryRow(context.Background(), `SELECT gen_random_uuid()::text`).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	uid, err := parseUUID(id)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := billing.LinkPaymentAccount(context.Background(), db.New(f.pool), uid, svcCurrency); err != nil {
		f.t.Fatalf("link: %v", err)
	}
	return id
}

// An order reads the version it was linked to, also after that version was
// retired and a newer one became active (Q18), and a new order reads the new one.
func TestReaderKeepsTheVersionAnOrderWasLinkedTo(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	older := f.ready(sampleNumber)
	f.activate(older)
	oldOrder := f.link()

	newer := f.ready(newerNumber)
	f.activate(newer)
	if got := f.state(older.Account.ID); got != StateRetired {
		t.Fatalf("older version state = %s, want retired", got)
	}
	newOrder := f.link()
	unlinked := "cccccccc-0000-0000-0000-00000000dead"

	var links int
	if err := f.pool.QueryRow(ctx, `
		SELECT count(*) FROM billing_order_payment_account
		WHERE (order_id = $1 AND payment_account_id = $2 AND payment_account_version = $3)
		   OR (order_id = $4 AND payment_account_id = $5 AND payment_account_version = $6)`,
		oldOrder, older.Account.ID, older.Account.Version, newOrder, newer.Account.ID, newer.Account.Version).Scan(&links); err != nil {
		t.Fatal(err)
	}
	if links != 2 {
		t.Fatalf("matching link rows = %d, want 2", links)
	}

	got, err := NewReader(f.pool, f.cipher).ForOrders(ctx, []string{oldOrder, newOrder, unlinked})
	if err != nil {
		t.Fatal(err)
	}
	if a := got.Found[oldOrder]; a.AccountNumber != sampleNumber || a.AccountName != sampleName || a.Version != older.Account.Version || a.PaymentAccountID != older.Account.ID {
		t.Fatalf("old order reads version %d with the wrong number or name", a.Version)
	}
	if a := got.Found[newOrder]; a.AccountNumber != newerNumber || a.Version != newer.Account.Version || a.BankShortName != sampleBank {
		t.Fatalf("new order reads version %d with the wrong number", a.Version)
	}
	if _, ok := got.Found[unlinked]; ok || len(got.Unreadable) != 0 || len(got.Found) != 2 {
		t.Fatalf("result = %d found, unreadable %v; an order without a link must have no entry", len(got.Found), got.Unreadable)
	}
}

// A version that does not open under the key is reported as unreadable and its
// order has no entry in Found.
func TestReaderReportsAnUnopenableVersion(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	c := f.ready(sampleNumber)
	f.activate(c)
	order := f.link()

	for name, r := range map[string]*Reader{
		"another key": NewReader(f.pool, newCipher(t, otherKey, CurrentKeyID)),
		"no key":      NewReader(f.pool, nil),
	} {
		got, err := r.ForOrders(ctx, []string{order})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(got.Found) != 0 || len(got.Unreadable) != 1 || got.Unreadable[0] != order {
			t.Fatalf("%s: found %d, unreadable %v", name, len(got.Found), got.Unreadable)
		}
	}
	if got, err := NewReader(f.pool, f.cipher).ForOrders(ctx, nil); err != nil || len(got.Found) != 0 {
		t.Fatalf("no orders: %v, %v", got, err)
	}
}

// Q16: verify compares the typed number with the stored one and answers a bool.
// The audit row holds the id, the version and the result, and no number.
func TestServiceVerifyMatchesFingerprintAndAuditsWithoutTheNumber(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	older := f.ready(sampleNumber)
	f.activate(older)
	newer := f.ready(newerNumber)
	f.activate(newer) // the older version is retired; it can still be verified

	for _, c := range []struct {
		id, number string
		want       bool
	}{
		{older.Account.ID, sampleNumber, true},
		{older.Account.ID, "  " + sampleNumber + " ", true},
		{older.Account.ID, newerNumber, false},
		{newer.Account.ID, newerNumber, true},
		{newer.Account.ID, sampleNumber, false},
	} {
		got, err := f.svc.Verify(ctx, actorA, c.id, c.number)
		if err != nil || got != c.want {
			t.Fatalf("Verify(%s, %q) = %v, %v; want %v", c.id, c.number, got, err, c.want)
		}
	}

	rows := f.auditRows(audit.ActionPaymentAccountVerified, older.Account.ID)
	if len(rows) != 3 {
		t.Fatalf("audit rows of the older version = %d, want 3", len(rows))
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(rows[0]), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail) != 3 || detail["payment_account_id"] != older.Account.ID || detail["version"] != float64(older.Account.Version) || detail["match"] != true {
		t.Fatalf("audit detail = %v, want only the id, the version and the result", detail)
	}
	var actor, label string
	if err := f.pool.QueryRow(ctx, `SELECT actor_id, actor_label FROM audit_event WHERE action = $1 AND target_id = $2 ORDER BY created_at LIMIT 1`,
		audit.ActionPaymentAccountVerified, older.Account.ID).Scan(&actor, &label); err != nil || actor != actorA.ID || label != actorA.Label {
		t.Fatalf("audit actor = %q %q, %v", actor, label, err)
	}
	for _, n := range []string{sampleNumber, newerNumber, sampleName} {
		var leaked int
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM audit_event WHERE action = $1 AND (detail::text LIKE $2 OR target_label LIKE $2 OR actor_label LIKE $2)`,
			audit.ActionPaymentAccountVerified, "%"+n+"%").Scan(&leaked); err != nil || leaked != 0 {
			t.Fatalf("an audit row holds %q: %d, %v", n, leaked, err)
		}
	}
	if strings.Contains(strings.Join(rows, ""), "fingerprint") {
		t.Fatalf("an audit row holds a fingerprint: %v", rows)
	}
}

func TestServiceVerifyRefusals(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	c := f.ready(sampleNumber)

	for _, n := range []string{"", "   ", strings.Repeat("1", maxVerifyChars+1)} {
		_, err := f.svc.Verify(ctx, actorA, c.Account.ID, n)
		wantRefusal(t, err, 400, CodeInvalid)
	}
	if _, err := f.svc.Verify(ctx, actorA, "not-a-uuid", sampleNumber); err != ErrNotFound {
		t.Fatalf("malformed id: %v", err)
	}
	if _, err := f.svc.Verify(ctx, actorA, "cccccccc-0000-0000-0000-00000000dead", sampleNumber); err != ErrNotFound {
		t.Fatalf("unknown id: %v", err)
	}
	_, err := NewService(f.pool, nil).Verify(ctx, actorA, c.Account.ID, sampleNumber)
	wantRefusal(t, err, 503, CodeNotConfigured)
	if rows := f.auditRows(audit.ActionPaymentAccountVerified, c.Account.ID); len(rows) != 0 {
		t.Fatalf("a refused verification wrote %d audit rows", len(rows))
	}
}
