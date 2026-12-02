package billing

import (
	"context"
	"errors"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/testdb"
)

// DB-backed: a new order is linked to the active payment account in the
// transaction that creates it, and is refused when there is none.

// A new order records the id and the version of the account that was active.
func TestCreateOrderLinksTheActivePaymentAccount(t *testing.T) {
	f := newDBFixture(t)
	ctx := context.Background()
	o, created, err := f.service(nil, nil).CreateOrder(ctx, f.draft("link-1"))
	if err != nil || !created {
		t.Fatalf("CreateOrder = %v, %v", created, err)
	}
	var accountID string
	var version int32
	if err := f.pool.QueryRow(ctx, `
		SELECT payment_account_id::text, payment_account_version FROM billing_order_payment_account WHERE order_id = $1`, o.ID).Scan(&accountID, &version); err != nil {
		t.Fatalf("the order has no link row: %v", err)
	}
	var wantID string
	var wantVersion int32
	if err := f.pool.QueryRow(ctx, `SELECT id::text, version FROM platform_payment_account WHERE currency = 'vnd' AND state = 'active'`).Scan(&wantID, &wantVersion); err != nil {
		t.Fatal(err)
	}
	if accountID != wantID || version != wantVersion {
		t.Fatalf("link = %s v%d, want the active account %s v%d", accountID, version, wantID, wantVersion)
	}

	// The same key again returns the first order and writes no second link.
	again, created, err := f.service(nil, nil).CreateOrder(ctx, f.draft("link-1"))
	if err != nil || created || again.ID != o.ID {
		t.Fatalf("repeat = %v, %v, %v", again.ID, created, err)
	}
	var links int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM billing_order_payment_account WHERE order_id = $1`, o.ID).Scan(&links); err != nil || links != 1 {
		t.Fatalf("link rows = %d, %v; want 1", links, err)
	}
}

// With no active account the order is refused and nothing is written: no order,
// no link and no billing.order_created audit row.
func TestCreateOrderWithoutAnActivePaymentAccountCreatesNothing(t *testing.T) {
	f := newDBFixture(t)
	ctx := context.Background()
	var foreign int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM platform_payment_account WHERE currency = 'vnd' AND state = 'active' AND change_reason NOT LIKE $1`,
		testdb.ReasonPrefix+"%").Scan(&foreign); err != nil {
		t.Fatal(err)
	}
	if foreign > 0 {
		t.Skip("the test database holds an active vnd payment account that this test did not write")
	}
	if _, err := f.pool.Exec(ctx, `UPDATE platform_payment_account SET state = 'retired' WHERE currency = 'vnd' AND state = 'active'`); err != nil {
		t.Fatal(err)
	}

	d := f.draft("no-account-1")
	_, created, err := f.service(nil, nil).CreateOrder(ctx, d)
	if !errors.Is(err, ErrPaymentAccountNotConfigured) || created {
		t.Fatalf("CreateOrder = %v, %v; want ErrPaymentAccountNotConfigured", created, err)
	}
	for name, q := range map[string]string{
		"orders":     `SELECT count(*) FROM billing_order WHERE workspace_id = $1`,
		"audit rows": `SELECT count(*) FROM audit_event WHERE workspace_id = $1`,
	} {
		var n int
		if err := f.pool.QueryRow(ctx, q, f.ws).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("%s written = %d, want 0", name, n)
		}
	}
}

// pendingAccount writes a vnd version that waits for activation, with the next version
// number, and removes it and its audit rows when the test ends. The sealed columns hold
// a value that only looks sealed: nothing here opens the account.
func (f *dbFixture) pendingAccount() string {
	f.t.Helper()
	ctx := context.Background()
	var id string
	if err := f.pool.QueryRow(ctx, `
		INSERT INTO platform_payment_account (id, version, state, currency, bank_bin, bank_short_name,
			account_number_sealed, account_name_sealed, key_id, account_last4, fingerprint, created_by, change_reason)
		VALUES (gen_random_uuid(), (SELECT COALESCE(max(version), 0) + 1 FROM platform_payment_account WHERE currency = 'vnd'),
			'pending_activation', 'vnd', '970400', 'Fakebank', '\x00', '\x00', 1, '0067', 'unsealed-test-fingerprint',
			$1::uuid, 'billing-test: pending')
		RETURNING id::text`, f.staff).Scan(&id); err != nil {
		f.t.Fatalf("write a pending payment account: %v", err)
	}
	f.t.Cleanup(func() {
		f.pool.Exec(ctx, `DELETE FROM audit_event WHERE target_type = 'payment_account' AND target_id = $1`, id)
		f.pool.Exec(ctx, `DELETE FROM platform_payment_account WHERE id = $1`, id)
	})
	return id
}

// A version that waits for activation, verified or not, is never the account of a new
// order: the order links the active version, and with none active it is refused.
func TestCreateOrderNeverUsesAVersionThatWaitsForActivation(t *testing.T) {
	f := newDBFixture(t)
	ctx := context.Background()
	pending := f.pendingAccount()

	for _, verified := range []bool{false, true} {
		if verified {
			if _, err := f.pool.Exec(ctx, `UPDATE platform_payment_account SET verified_at = now(), verified_by = 'manual:test' WHERE id = $1`, pending); err != nil {
				t.Fatal(err)
			}
		}
		key := "pending-link-" + map[bool]string{false: "unverified", true: "verified"}[verified]
		o, created, err := f.service(nil, nil).CreateOrder(ctx, f.draft(key))
		if err != nil || !created {
			t.Fatalf("verified=%v: CreateOrder = %v, %v", verified, created, err)
		}
		var linked, state string
		if err := f.pool.QueryRow(ctx, `
			SELECT l.payment_account_id::text, a.state FROM billing_order_payment_account l
			JOIN platform_payment_account a ON a.id = l.payment_account_id WHERE l.order_id = $1`, o.ID).Scan(&linked, &state); err != nil {
			t.Fatalf("verified=%v: no link row: %v", verified, err)
		}
		if linked == pending || state != "active" {
			t.Fatalf("verified=%v: the order is linked to %s in state %s", verified, linked, state)
		}
	}

	var foreign int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM platform_payment_account WHERE currency = 'vnd' AND state = 'active' AND change_reason NOT LIKE $1`,
		testdb.ReasonPrefix+"%").Scan(&foreign); err != nil {
		t.Fatal(err)
	}
	if foreign > 0 {
		t.Skip("the test database holds an active vnd payment account that this test did not write")
	}
	if _, err := f.pool.Exec(ctx, `UPDATE platform_payment_account SET state = 'retired' WHERE currency = 'vnd' AND state = 'active'`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.service(nil, nil).CreateOrder(ctx, f.draft("pending-only")); !errors.Is(err, ErrPaymentAccountNotConfigured) {
		t.Fatalf("CreateOrder with only a waiting version = %v, want ErrPaymentAccountNotConfigured", err)
	}
}
