package execenv

import (
	"strings"
	"testing"
)

// Every model turn re-reads the whole context, so each kind of run must be told
// to batch independent commands, not only for its opening reads.
func TestBriefAsksToBatchIndependentCommands(t *testing.T) {
	t.Parallel()
	for name, ctx := range map[string]TaskContextForEnv{
		"issue":        {IssueID: "issue-1"},
		"comment":      {IssueID: "issue-1", TriggerCommentID: "comment-1"},
		"chat":         {ChatSessionID: "chat-1"},
		"autopilot":    {AutopilotRunID: "run-1"},
		"quick_create": {QuickCreatePrompt: "file a bug"},
	} {
		out := buildMetaSkillContent("claude", ctx)
		if n := strings.Count(out, "## Batch Your Commands\n"); n != 1 {
			t.Errorf("%s: batching section appears %d times, want 1", name, n)
		}
	}
}
