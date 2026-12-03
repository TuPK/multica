package plan

import (
	"slices"
	"testing"
)

// The feature key that lets a workspace have a machine run by the platform.
// The repository ships it off in every plan; the operator turns it on per plan.
func TestCatalogueManagedMachineIsOffInEveryPlan(t *testing.T) {
	if !slices.Contains(FeatureKeys, "managed_machine") {
		t.Fatalf("FeatureKeys = %v, want managed_machine in it", FeatureKeys)
	}
	plans, err := Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range plans {
		on, present := p.Features["managed_machine"]
		if !present {
			t.Errorf("plan %q has no managed_machine key; an off feature must be an explicit false", p.Key)
		}
		if on {
			t.Errorf("plan %q turns managed_machine on; the repository ships it off everywhere", p.Key)
		}
	}
}
