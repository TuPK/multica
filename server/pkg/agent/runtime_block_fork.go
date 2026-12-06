package agent

import "strings"

// isForkBlockedChildEnvKey reports whether an env var carries database
// credentials that must never reach an agent CLI child process.
func isForkBlockedChildEnvKey(key string) bool {
	upper := strings.ToUpper(key)
	return strings.HasPrefix(upper, "DATABASE_") ||
		strings.HasPrefix(upper, "PG") ||
		upper == "DB_URL" ||
		upper == "DB_PASSWORD"
}

// claudeForkDenyRules returns the --disallowedTools rules that keep Claude
// from driving Postgres client tools or reading .env files.
func claudeForkDenyRules() []string {
	return []string{
		"Bash(psql:*)",
		"Bash(dropdb:*)",
		"Bash(createdb:*)",
		"Bash(pg_dump:*)",
		"Bash(pg_restore:*)",
		"Read(**/.env*)",
		"Read(//**/.env*)",
	}
}
