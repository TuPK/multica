package notification

import (
	"slices"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/staff"
)

// The sweep sends each queue's notices to the roles that may decide it on every
// object. These are the roles of the matrix in internal/staff.
func TestEachQueueGoesToTheRolesThatMayDecideIt(t *testing.T) {
	want := map[string][]string{
		KindSignupApproval:   {"system_admin"},
		KindPaymentNotice:    {"system_admin", "billing"},
		KindQuotaRequest:     {"system_admin"},
		KindDeletionApproval: {"system_admin"},
	}
	if len(sources) != len(want) {
		t.Fatalf("sources has %d queues, want %d", len(sources), len(want))
	}
	for _, src := range sources {
		got := rolesOf(src.action)
		if !slices.Equal(got, want[src.kind]) {
			t.Errorf("%s: roles %v, want %v", src.kind, got, want[src.kind])
		}
	}
}

func TestEveryRoleOfASourceCanDecideItsQueue(t *testing.T) {
	for _, src := range sources {
		for _, r := range staff.RolesWith(src.action) {
			if !r.Permits(src.action) {
				t.Errorf("%s: role %s is listed for %s but does not permit it", src.kind, r, src.action)
			}
		}
	}
}

func TestSourceKindsAndDestinationsAreDistinct(t *testing.T) {
	kinds := map[string]bool{}
	destinations := map[string]bool{}
	for _, src := range sources {
		if kinds[src.kind] {
			t.Errorf("kind %q is used by two queues", src.kind)
		}
		if destinations[src.destination] {
			t.Errorf("destination %q is used by two queues", src.destination)
		}
		kinds[src.kind] = true
		destinations[src.destination] = true
	}
}

func TestParseIDRefusesWhatIsNotAUUID(t *testing.T) {
	for _, bad := range []string{"", "not-a-uuid", "12345678-1234-1234-1234-12345678901"} {
		if _, err := parseID(bad); err == nil {
			t.Errorf("parseID(%q) accepted a value that is not a UUID", bad)
		}
	}
	const good = "0b6f5f3e-2a5e-4a3c-9d7b-6f1e2c3d4e5f"
	id, err := parseID(good)
	if err != nil {
		t.Fatalf("parseID(%q): %v", good, err)
	}
	if got := uuidText(id); got != good {
		t.Errorf("uuidText = %q, want %q", got, good)
	}
}
