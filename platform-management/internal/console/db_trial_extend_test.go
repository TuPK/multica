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
// DATABASE_URL equals it. The two accounts it makes are removed afterwards.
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

	runner := NewPgxRunner(pool)
	var moved []TrialExtended
	err := runner.InTx(ctx, func(tx Tx) error {
		var err error
		moved, err = tx.ExtendUserTrials(ctx, []string{ended, noTrial}, 7)
		return err
	})
	if err != nil {
		t.Fatalf("extend: %v", err)
	}

	if len(moved) != 1 || moved[0].ID != ended {
		t.Fatalf("moved = %+v, want only the account with a trial", moved)
	}
	// An ended trial counts from now: it now ends about seven days from now.
	if d := time.Until(moved[0].TrialEndsAt) - 7*24*time.Hour; d < -time.Minute || d > time.Minute {
		t.Fatalf("trial end %s is not about seven days from now", moved[0].TrialEndsAt)
	}

	var stored *time.Time
	if err := pool.QueryRow(ctx, `SELECT trial_ends_at FROM "user" WHERE id = $1::uuid`, noTrial).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != nil {
		t.Fatalf("the account without a trial got %v", *stored)
	}
}
