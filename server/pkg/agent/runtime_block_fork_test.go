package agent

import (
	"log/slog"
	"strings"
	"testing"
)

// Database credentials must not reach any agent CLI child, and Claude runs
// must not be able to read .env files or drive Postgres client tools. All
// values below are fake; the tests never read a real .env or connect to a DB.
func TestMergeEnvDropsDatabaseCredentials(t *testing.T) {
	t.Parallel()

	env := mergeEnv([]string{
		"PATH=/usr/bin",
		"DATABASE_URL=postgres://fake-user:fake-secret@fake-host/fake-db",
		"DATABASE_URL_READONLY=postgres://fake-ro@fake-host/fake-db",
		"DB_URL=postgres://fake-host/fake-db",
		"DB_PASSWORD=fake-secret",
		"PGHOST=fake-host",
		"PGPASSWORD=fake-secret",
		"PGPASSFILE=/fake/pgpass",
	}, map[string]string{
		"DELEGORA_TOKEN": "mat_task",
		"DATABASE_URL":   "postgres://fake-custom@fake-host/fake-db",
	})

	keys := make(map[string]bool, len(env))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		keys[key] = true
	}
	for _, key := range []string{"DATABASE_URL", "DATABASE_URL_READONLY", "DB_URL", "DB_PASSWORD", "PGHOST", "PGPASSWORD", "PGPASSFILE"} {
		if keys[key] {
			t.Fatalf("child env still carries database variable %s", key)
		}
	}
	for _, key := range []string{"PATH", "DELEGORA_TOKEN"} {
		if !keys[key] {
			t.Fatalf("child env lost required variable %s", key)
		}
	}
}

func TestIsForkBlockedChildEnvKey(t *testing.T) {
	t.Parallel()

	blocked := []string{"DATABASE_URL", "database_url", "DATABASE_URL_READONLY", "DB_URL", "DB_PASSWORD", "PGHOST", "PGPASSWORD"}
	for _, key := range blocked {
		if !isForkBlockedChildEnvKey(key) {
			t.Fatalf("isForkBlockedChildEnvKey(%q) = false, want true", key)
		}
	}
	allowed := []string{"PATH", "HOME", "DELEGORA_TOKEN", "DELEGORA_SERVER_URL", "CLAUDE_CODE_USE_BEDROCK"}
	for _, key := range allowed {
		if isForkBlockedChildEnvKey(key) {
			t.Fatalf("isForkBlockedChildEnvKey(%q) = true, want false", key)
		}
	}
}

func TestBuildClaudeArgsDeniesDatabaseToolsAndEnvFiles(t *testing.T) {
	t.Parallel()

	args := buildClaudeArgs(ExecOptions{}, slog.Default())
	denied := ""
	for i, a := range args {
		if a == "--disallowedTools" && i+1 < len(args) {
			denied = args[i+1]
		}
	}
	if denied == "" {
		t.Fatalf("missing --disallowedTools: %v", args)
	}
	for _, want := range []string{
		"Bash(psql:*)",
		"Bash(dropdb:*)",
		"Bash(createdb:*)",
		"Bash(pg_dump:*)",
		"Bash(pg_restore:*)",
		"Read(**/.env*)",
		"Read(//**/.env*)",
	} {
		if !strings.Contains(","+denied+",", ","+want+",") {
			t.Fatalf("disallowedTools %q is missing %q", denied, want)
		}
	}
}
