package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/internal/statement"
	"github.com/TuPK/multica/platform-management/internal/testdb"
)

// Database tests: skipped unless PLATFORM_TEST_DATABASE_URL names a *_test
// database and DATABASE_URL equals it.

func TestReadOnlyTransactionRejectsWrites(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	tx, err := beginReadOnly(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO payment_notice (provider, provider_event_id, state) VALUES ('test', 'readonly-probe', 'received')`)
	if err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("insert in the read-only transaction: %v", err)
	}
}

func TestLoadAndMatch(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	// Fake codes and amounts. Rows are removed when the test ends.
	const stuck, lost, paidCode = "MULTTTTTTT2", "MULTTTTTTT3", "MULTTTTTTT4"
	day := time.Now().In(statement.Location).Format("2006-01-02")
	for _, c := range []string{stuck, paidCode} {
		status, paidAt := "pending", "NULL"
		if c == paidCode {
			status, paidAt = "paid", "now()"
		}
		if _, err := pool.Exec(ctx, `INSERT INTO billing_order (id, workspace_id, kind, plan_key, interval, amount, currency, status, provider, transfer_code, paid_at, expires_at)
			VALUES (gen_random_uuid(), gen_random_uuid(), 'subscription', 'pro', 'month', 1000, 'vnd', $1, 'sepay', $2, `+paidAt+`, now() + interval '1 day')`, status, c); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		pool.Exec(ctx, `DELETE FROM billing_order WHERE transfer_code = ANY($1)`, []string{stuck, lost, paidCode})
		pool.Exec(ctx, `DELETE FROM payment_notice WHERE transfer_code = ANY($1)`, []string{stuck, lost, paidCode})
	})
	txns := []statement.Txn{
		{Line: 2, Day: day, Amount: 1000, Code: stuck},
		{Line: 3, Day: day, Amount: 1000, Code: lost},
		{Line: 4, Day: day, Amount: 1000, Code: paidCode},
	}
	o := options{from: day, to: day, currency: "vnd"}
	orders, notices, err := load(ctx, pool, o, txns)
	if err != nil {
		t.Fatal(err)
	}
	rep := statement.Match(txns, orders, notices, day, day)
	var unmatched, stuckCodes []string
	for _, u := range rep.Unmatched {
		unmatched = append(unmatched, u.Code)
	}
	for _, s := range rep.StuckPending {
		stuckCodes = append(stuckCodes, s.Order.Code)
	}
	if strings.Join(unmatched, ",") != stuck+","+lost || strings.Join(stuckCodes, ",") != stuck {
		t.Errorf("unmatched=%v stuck=%v", unmatched, stuckCodes)
	}
}
