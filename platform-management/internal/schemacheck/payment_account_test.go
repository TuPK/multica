package schemacheck

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// normalizedSQL returns a migration file without comments, lower-cased, on one line.
func normalizedSQL(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(migrationsDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(strings.Fields(strings.ToLower(sqlLineComment.ReplaceAllString(sqlBlockComment.ReplaceAllString(string(raw), " "), " "))), " ")
}

func TestPaymentAccountMigrationsAreRequired(t *testing.T) {
	for _, v := range []string{
		"1166_platform_payment_account",
		"1167_billing_order_payment_account",
		"1168_platform_payment_account_id_uidx",
		"1169_platform_payment_account_active_uidx",
	} {
		if !slices.Contains(Required, v) {
			t.Errorf("Required lacks %s", v)
		}
	}
}

func TestPaymentAccountTableHasNoKeysAndChecksItsState(t *testing.T) {
	up := normalizedSQL(t, "1166_platform_payment_account.up.sql")
	for _, banned := range []string{"references", "primary key", "on delete", "on update", "create index", "create unique index"} {
		if strings.Contains(up, banned) {
			t.Errorf("1166 contains %q: no foreign key, cascade or index belongs in the table migration", banned)
		}
	}
	if !strings.Contains(up, "check (state in ('pending_activation', 'active', 'retired'))") {
		t.Errorf("1166 does not check state: %s", up)
	}
	for _, col := range []string{"account_number_sealed bytea not null", "account_name_sealed bytea not null", "key_id int not null", "account_last4 text not null", "fingerprint text not null"} {
		if !strings.Contains(up, col) {
			t.Errorf("1166 lacks %q", col)
		}
	}
}

func TestBillingOrderPaymentAccountIsASideTableWithoutKeys(t *testing.T) {
	up := normalizedSQL(t, "1167_billing_order_payment_account.up.sql")
	for _, banned := range []string{"references", "on delete", "on update", "alter table", "create index", "create unique index"} {
		if strings.Contains(up, banned) {
			t.Errorf("1167 contains %q", banned)
		}
	}
	for _, want := range []string{
		"create table if not exists billing_order_payment_account",
		"order_id uuid primary key",
		"payment_account_id uuid not null",
		"payment_account_version int not null",
	} {
		if !strings.Contains(up, want) {
			t.Errorf("1167 lacks %q", want)
		}
	}
}

func TestPaymentAccountIndexesAreBuiltConcurrently(t *testing.T) {
	for file, want := range map[string]string{
		"1168_platform_payment_account_id_uidx.up.sql":     "create unique index concurrently if not exists platform_payment_account_id_uidx on platform_payment_account (id);",
		"1169_platform_payment_account_active_uidx.up.sql": "create unique index concurrently if not exists platform_payment_account_active_uidx on platform_payment_account (currency) where state = 'active';",
	} {
		if got := normalizedSQL(t, file); got != want {
			t.Errorf("%s = %q, want %q", file, got, want)
		}
	}
}

// The scan in TestEveryPlatformTableMigrationIsRequired covers 651 to 699 only;
// this one covers the migrations numbered from 1100.
func TestEveryLaterPlatformTableMigrationIsRequired(t *testing.T) {
	unlisted, err := unlistedMigrations(migrationsDir, 1100, 9999, Required)
	if err != nil {
		t.Fatal(err)
	}
	if len(unlisted) > 0 {
		t.Fatalf("migrations touch platform tables but are missing from schemacheck.Required: %v", unlisted)
	}
	probe, err := unlistedMigrations(migrationsDir, 1100, 9999, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(probe) == 0 {
		t.Fatal("scan found no platform-table migration from 1100; the patterns are not matching")
	}
}
