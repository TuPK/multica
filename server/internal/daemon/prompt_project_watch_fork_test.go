package daemon

import (
	"strings"
	"testing"
)

func TestPromptNamesTheProjectWatch(t *testing.T) {
	prompt := func(rule string) string {
		return buildPromptBody(Task{IssueID: "issue-1", WakeupID: "w-1", HandoffNote: "- ABC-12", WakeupSystemRule: rule}, "claude")
	}
	watch := prompt("project_watch")
	if strings.Contains(watch, "sub-issue rule") || !strings.Contains(watch, projectWatchWakeupNote) || !strings.Contains(watch, "- ABC-12") {
		t.Errorf("the prompt does not say why the run began:\n%s", watch)
	}
	for _, rule := range []string{"child_done", "blockers_done"} {
		if got := prompt(rule); !strings.Contains(got, "sub-issue rule") || strings.Contains(got, projectWatchWakeupNote) {
			t.Errorf("the prompt of %s changed", rule)
		}
	}
}
