package audit

import "testing"

// The managed machine actions are stored in audit_event.action, so a rename is a
// data change. Each one is in Catalog, which the audit log filters read.
func TestFleetActionsAreDefinedAndCataloged(t *testing.T) {
	cases := map[string]string{
		"fleet.node_stopped": ActionFleetNodeStopped,
		"fleet.node_removed": ActionFleetNodeRemoved,
		"model_cap.changed":  ActionModelCapChanged,
	}
	for want, got := range cases {
		if got != want {
			t.Errorf("constant = %q, want %q", got, want)
		}
		found := false
		for _, a := range Catalog {
			found = found || a == want
		}
		if !found {
			t.Errorf("%s is not in Catalog", want)
		}
	}
}
