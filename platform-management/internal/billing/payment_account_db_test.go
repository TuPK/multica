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
