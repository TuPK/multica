// Package testdb opens the platform's test database. The platform module
// cannot import the server's testutil, so it has its own guarded helper.
package testdb

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// guard returns why the test database must not be used, or "" when it may be.
// The reason never contains the DSN.
func guard(testDSN, databaseURL string) string {
	if testDSN == "" {
		return "PLATFORM_TEST_DATABASE_URL is not set"
	}
	cfg, err := pgx.ParseConfig(testDSN)
	if err != nil {
		return "PLATFORM_TEST_DATABASE_URL cannot be parsed"
	}
	if name := cfg.Database; !strings.HasSuffix(name, "_test") || name == "delegora" {
		return "PLATFORM_TEST_DATABASE_URL must name a database ending in _test"
	}
	if databaseURL != testDSN {
		return "DATABASE_URL must equal PLATFORM_TEST_DATABASE_URL"
	}
	return ""
}

// Open returns a pool on PLATFORM_TEST_DATABASE_URL. It skips the test unless
// that database's name ends in _test and DATABASE_URL equals the same DSN.
func Open(t testing.TB) *pgxpool.Pool {
	t.Helper()
	if reason := guard(os.Getenv("PLATFORM_TEST_DATABASE_URL"), os.Getenv("DATABASE_URL")); reason != "" {
		t.Skip(reason)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, os.Getenv("PLATFORM_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping test database: %v", err)
	}
	return pool
}

// ReasonPrefix starts the change_reason of every payment account row that
// EnsurePaymentAccount writes.
const ReasonPrefix = "testdb: "

// EnsurePaymentAccount makes sure the database has an active payment account for
// currency, because the platform refuses an order without one. When one exists
// it is left as it is. Otherwise a row is written with a made-up number that only
// looks sealed, and it is removed, with the order links that point at it, when
// the test ends. A test that reads the account's number writes its own account.
func EnsurePaymentAccount(t testing.TB, pool *pgxpool.Pool, currency string) {
	t.Helper()
	ctx := context.Background()
	var active int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM platform_payment_account WHERE currency = $1 AND state = 'active'`, currency).Scan(&active); err != nil {
		t.Fatalf("read active payment accounts: %v", err)
	}
	if active > 0 {
		return
	}
	var id string
	err := pool.QueryRow(ctx, `
		INSERT INTO platform_payment_account (id, version, state, currency, bank_bin, bank_short_name,
			account_number_sealed, account_name_sealed, key_id, account_last4, fingerprint, created_by, change_reason)
		VALUES (gen_random_uuid(), (SELECT COALESCE(max(version), 0) + 1 FROM platform_payment_account WHERE currency = $1),
			'active', $1, '970400', 'Fakebank', '\x00', '\x00', 1, '0067', 'unsealed-test-fingerprint', gen_random_uuid(), $2)
		RETURNING id::text`, currency, ReasonPrefix+"active "+currency).Scan(&id)
	if err != nil {
		t.Fatalf("write a payment account: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM billing_order_payment_account WHERE payment_account_id = $1`, id); err != nil {
			t.Errorf("clean order links: %v", err)
		}
		if _, err := pool.Exec(context.Background(), `DELETE FROM platform_payment_account WHERE id = $1`, id); err != nil {
			t.Errorf("clean payment account: %v", err)
		}
	})
}
