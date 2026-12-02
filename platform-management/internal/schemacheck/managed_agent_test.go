package schemacheck

import "testing"

// The managed agent tables (migrations 1151 to 1160) are read and written by the
// platform service, so their migrations must be in Required. Migration 1161 is
// the enqueue trigger on agent_task_queue; the platform does not read it.
func TestManagedAgentMigrationsAreRequired(t *testing.T) {
	const lo, hi = 1151, 1160
	probe, err := unlistedMigrations(migrationsDir, lo, hi, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(probe) != 10 {
		t.Fatalf("scan found %v in %d to %d; want the ten managed agent migrations", probe, lo, hi)
	}
	unlisted, err := unlistedMigrations(migrationsDir, lo, hi, Required)
	if err != nil {
		t.Fatal(err)
	}
	if len(unlisted) > 0 {
		t.Fatalf("managed agent migrations missing from schemacheck.Required: %v", unlisted)
	}
}
