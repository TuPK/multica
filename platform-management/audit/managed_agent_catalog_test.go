package audit

import "testing"

// The managed agent actions are stored in audit_event.action, so a rename is a
// data change. Each one is in Catalog, which the audit log filters read.
func TestManagedAgentActionsAreDefinedAndCataloged(t *testing.T) {
	cases := map[string]string{
		"managed_agent.create":             ActionManagedAgentCreated,
		"managed_agent.update":             ActionManagedAgentUpdated,
		"managed_agent.free_task_cap":      ActionManagedAgentFreeTaskCap,
		"managed_agent.pause":              ActionManagedAgentPaused,
		"managed_agent.resume":             ActionManagedAgentResumed,
		"managed_agent.metering_scheduled": ActionManagedAgentMeteringScheduled,
		"managed_agent.period_closed":      ActionManagedAgentPeriodClosed,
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
