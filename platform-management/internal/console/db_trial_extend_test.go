package console

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/internal/testdb"
)

// Database test of the trial extension query: it runs the SQL on the real user
// table. Skipped unless PLATFORM_TEST_DATABASE_URL names a *_test database and
// DATABASE_URL equals it. The accounts it makes are removed afterwards.
func TestExtendUserTrialsOnRealDatabase(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	stamp := time.Now().UnixNano()

	insertUser := func(name, trialEnd string) string {
		t.Helper()
		var id string
		err := pool.QueryRow(ctx,
			`INSERT INTO "user" (name, email, trial_ends_at) VALUES ($1, $2, `+trialEnd+`) RETURNING id::text`,
			name, fmt.Sprintf("trial-%s-%d@example.test", name, stamp),
		).Scan(&id)
		if err != nil {
			t.Fatalf("insert %s: %v", name, err)
		}
		t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM "user" WHERE id = $1::uuid`, id) })
		return id
	}
	ended := insertUser("ended", "now() - interval '1 hour'")
	noTrial := insertUser("notrial", "NULL")
	missing := "ffffffff-ffff-4fff-8fff-ffffffffffff"

	runner := NewPgxRunner(pool)
	var moved []TrialExtended
	err := runner.InTx(ctx, func(tx Tx) error {
		var err error
		moved, err = tx.ExtendUserTrials(ctx, []string{ended, noTrial, missing}, 7)
		return err
	})
	if err != nil {
		t.Fatalf("extend: %v", err)
	}

	byID := map[string]TrialExtended{}
	for _, m := range moved {
		byID[m.ID] = m
	}
	if len(moved) != 2 || byID[missing].ID != "" {
		t.Fatalf("moved = %+v, want the two accounts that exist and not the missing id", moved)
	}
	// An ended trial counts from now: it now ends about seven days from now.
	e := byID[ended]
	if e.NewTrial {
		t.Fatalf("the ended trial reports new_trial")
	}
	if d := time.Until(e.TrialEndsAt) - 7*24*time.Hour; d < -time.Minute || d > time.Minute {
		t.Fatalf("trial end %s is not about seven days from now", e.TrialEndsAt)
	}
	// The account with no trial starts one that ends about seven days from now.
	n := byID[noTrial]
	if !n.NewTrial {
		t.Fatalf("the account without a trial does not report new_trial")
	}
	if d := time.Until(n.TrialEndsAt) - 7*24*time.Hour; d < -time.Minute || d > time.Minute {
		t.Fatalf("new trial end %s is not about seven days from now", n.TrialEndsAt)
	}

	var stored time.Time
	if err := pool.QueryRow(ctx, `SELECT trial_ends_at FROM "user" WHERE id = $1::uuid`, noTrial).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if d := stored.Sub(n.TrialEndsAt); d < -time.Second || d > time.Second {
		t.Fatalf("stored trial end %s differs from the returned %s", stored, n.TrialEndsAt)
	}
}
