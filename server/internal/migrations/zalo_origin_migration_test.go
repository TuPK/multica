package migrations

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

const zaloOriginMigrationTestSchema = "zalo_origin_migration_test"

// Every origin the union migration (998) allows. Widening the CHECK for Zalo
// must keep each of them.
var originsBeforeZalo = []string{
	"autopilot", "quick_create", "lark_chat", "slack_chat", "agent_create", "dingtalk_chat",
	"wecom_chat", "telegram_chat", "weixin_chat", "proposal", "squad_request", "directive",
}

func TestZaloOriginMigrationWidensTheCheckAndKeepsEveryValue(t *testing.T) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Skip("integration test requires Postgres at DATABASE_URL")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect to Postgres: %v", err)
	}
	defer pool.Close()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire Postgres connection: %v", err)
	}
	defer conn.Release()

	cleanup := func() {
		_, _ = pool.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+zaloOriginMigrationTestSchema+" CASCADE")
	}
	cleanup()
	t.Cleanup(cleanup)
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+zaloOriginMigrationTestSchema); err != nil {
		t.Fatalf("create isolated migration schema: %v", err)
	}
	if _, err := conn.Exec(ctx, `SELECT set_config('search_path', $1, false)`, zaloOriginMigrationTestSchema); err != nil {
		t.Fatalf("set isolated migration search path: %v", err)
	}

	quoted := "'" + strings.Join(originsBeforeZalo, "', '") + "'"
	if _, err := conn.Exec(ctx, `
		CREATE TABLE issue (id UUID PRIMARY KEY, origin_type TEXT NULL);
		ALTER TABLE issue ADD CONSTRAINT issue_origin_type_check CHECK (origin_type IN (`+quoted+`));
	`); err != nil {
		t.Fatalf("create pre-Zalo issue table: %v", err)
	}

	insert := func(id, origin string) error {
		_, err := conn.Exec(ctx, `INSERT INTO issue (id, origin_type) VALUES ($1, $2)`, id, origin)
		return err
	}
	if err := insert("00000000-0000-4000-8000-000000000001", "zalo_chat"); !isCheckViolation(err) {
		t.Fatalf("zalo_chat before the migration: got %v, want check violation", err)
	}

	applyMigrationFile(t, ctx, conn.Conn(), "1188_issue_origin_zalo.up.sql")
	if err := insert("00000000-0000-4000-8000-000000000002", "zalo_chat"); err != nil {
		t.Fatalf("zalo_chat after the migration: %v", err)
	}
	for i, origin := range originsBeforeZalo {
		id := "00000000-0000-4000-8000-0000000001" + string(rune('0'+i/10)) + string(rune('0'+i%10))
		if err := insert(id, origin); err != nil {
			t.Fatalf("existing origin %q rejected after the migration: %v", origin, err)
		}
	}
	if err := insert("00000000-0000-4000-8000-000000000003", "not_an_origin"); !isCheckViolation(err) {
		t.Fatalf("unknown origin after the migration: got %v, want check violation", err)
	}

	applyMigrationFile(t, ctx, conn.Conn(), "1188_issue_origin_zalo.down.sql")
	if _, err := conn.Exec(ctx, `DELETE FROM issue WHERE origin_type = 'zalo_chat'`); err != nil {
		t.Fatal(err)
	}
	if err := insert("00000000-0000-4000-8000-000000000004", "zalo_chat"); !isCheckViolation(err) {
		t.Fatalf("zalo_chat after the rollback: got %v, want check violation", err)
	}
	if err := insert("00000000-0000-4000-8000-000000000005", "telegram_chat"); err != nil {
		t.Fatalf("telegram_chat after the rollback: %v", err)
	}
}
