package paymentaccount

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/platform-management/internal/db"
	"github.com/TuPK/multica/platform-management/internal/testdb"
)

// DB-backed: skipped unless PLATFORM_TEST_DATABASE_URL names a database ending
// in _test, as testdb.Open requires.

const testCurrency = "ZZT"

func cleanTestRows(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	clean := func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM platform_payment_account WHERE currency = $1`, testCurrency); err != nil {
			t.Fatalf("clean test rows: %v", err)
		}
	}
	clean()
	t.Cleanup(clean)
}

func insertSample(t *testing.T, q *db.Queries, c *Cipher, id pgtype.UUID, version int32, number string) db.PlatformPaymentAccount {
	t.Helper()
	s, err := c.Seal(id, version, number, sampleName)
	if err != nil {
		t.Fatal(err)
	}
	row, err := q.InsertPaymentAccount(context.Background(), db.InsertPaymentAccountParams{
		ID: id, Version: version, Currency: testCurrency, BankBin: sampleBIN, BankShortName: sampleBank,
		AccountNumberSealed: s.AccountNumberSealed, AccountNameSealed: s.AccountNameSealed,
		KeyID: s.KeyID, AccountLast4: s.AccountLast4, Fingerprint: s.Fingerprint,
		CreatedBy: sampleCreator, ChangeReason: "test",
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	return row
}

func TestStoredRowOpensAndLifecycleIsGuarded(t *testing.T) {
	pool := testdb.Open(t)
	cleanTestRows(t, pool)
	ctx := context.Background()
	q := db.New(pool)
	c := newCipher(t, sampleKey, CurrentKeyID)

	first := insertSample(t, q, c, uuidOf(101), 1, sampleNumber)
	if first.State != StatePendingActivation {
		t.Fatalf("state = %q, want %s", first.State, StatePendingActivation)
	}
	got, err := q.GetPaymentAccount(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := c.Open(got)
	if err != nil || opened.AccountNumber != sampleNumber {
		t.Fatalf("stored row did not open: %v", err)
	}

	if _, err := q.GetActivePaymentAccount(ctx, testCurrency); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("active before activation: %v", err)
	}
	if n, _ := q.RetirePaymentAccount(ctx, first.ID); n != 0 {
		t.Fatal("retired a row that was not active")
	}
	if n, err := q.ActivatePaymentAccount(ctx, db.ActivatePaymentAccountParams{ID: first.ID, ActivatedBy: sampleCreator}); err != nil || n != 1 {
		t.Fatalf("activate: n=%d err=%v", n, err)
	}
	if n, _ := q.ActivatePaymentAccount(ctx, db.ActivatePaymentAccountParams{ID: first.ID, ActivatedBy: sampleCreator}); n != 0 {
		t.Fatal("activated a row twice")
	}
	active, err := q.GetActivePaymentAccount(ctx, testCurrency)
	if err != nil || active.ID != first.ID || !active.ActivatedAt.Valid {
		t.Fatalf("active row: %+v, %v", FromRow(active), err)
	}

	// One active row per currency: the second one cannot activate until the first retires.
	second := insertSample(t, q, c, uuidOf(102), 2, "1234500099")
	_, err = q.ActivatePaymentAccount(ctx, db.ActivatePaymentAccountParams{ID: second.ID, ActivatedBy: sampleCreator})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		t.Fatalf("second active row: %v, want unique violation", err)
	}
	if n, err := q.RetirePaymentAccount(ctx, first.ID); err != nil || n != 1 {
		t.Fatalf("retire: n=%d err=%v", n, err)
	}
	if n, err := q.ActivatePaymentAccount(ctx, db.ActivatePaymentAccountParams{ID: second.ID, ActivatedBy: sampleCreator}); err != nil || n != 1 {
		t.Fatalf("activate second: n=%d err=%v", n, err)
	}
	retired, _ := q.GetPaymentAccount(ctx, first.ID)
	if retired.State != StateRetired || !retired.RetiredAt.Valid {
		t.Fatalf("first row after retire: %s", FromRow(retired).State)
	}

	// The id is unique.
	if _, err := q.InsertPaymentAccount(ctx, db.InsertPaymentAccountParams{
		ID: first.ID, Version: 9, Currency: testCurrency, BankBin: sampleBIN, BankShortName: sampleBank,
		AccountNumberSealed: first.AccountNumberSealed, AccountNameSealed: first.AccountNameSealed,
		KeyID: first.KeyID, AccountLast4: first.AccountLast4, Fingerprint: first.Fingerprint,
		CreatedBy: sampleCreator, ChangeReason: "test",
	}); err == nil {
		t.Fatal("inserted a second row with the same id")
	}

	// The state is checked by the database.
	_, err = pool.Exec(ctx, `UPDATE platform_payment_account SET state = 'deleted' WHERE id = $1`, second.ID)
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("bad state: %v, want check violation", err)
	}

	list, err := q.ListPaymentAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, r := range list {
		if r.Currency == testCurrency {
			seen++
		}
	}
	if seen != 2 {
		t.Fatalf("list shows %d rows of the test currency, want 2", seen)
	}
}

func TestCheckKeyAgainstTheTable(t *testing.T) {
	pool := testdb.Open(t)
	cleanTestRows(t, pool)
	ctx := context.Background()
	q := db.New(pool)

	// Rows from other tests of this database are not ours to remove, so the
	// empty-table case runs in a transaction-free way only when the table is empty.
	if n, err := q.CountPaymentAccounts(ctx); err != nil {
		t.Fatal(err)
	} else if n == 0 {
		if err := CheckKey(ctx, nil, q); err != nil {
			t.Fatalf("empty table, no key: %v", err)
		}
	}

	insertSample(t, q, newCipher(t, sampleKey, CurrentKeyID), uuidOf(103), 1, sampleNumber)
	// SamplePaymentAccount reads the newest row, which is the one just inserted.
	if err := CheckKey(ctx, sampleKey, q); err != nil {
		t.Fatalf("right key: %v", err)
	}
	err := CheckKey(ctx, nil, q)
	if err == nil || !strings.Contains(err.Error(), EnvKey) {
		t.Fatalf("no key with rows: %v", err)
	}
	if err := CheckKey(ctx, otherKey, q); err == nil {
		t.Fatal("wrong key opened the stored row")
	}
}
