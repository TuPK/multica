package execenv

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Squads run side by side in one local directory, so a Claude run must not
// share CLAUDE.md or .claude/skills there with another run.
func TestClaudeInPlaceRunsKeepTheirContextOutOfTheDirectory(t *testing.T) {
	t.Parallel()
	root, repo := t.TempDir(), t.TempDir()
	const stale = "# Project rules\n"
	const oldBlock = "\n\n<!-- BEGIN DELEGORA-RUNTIME (auto-managed; do not edit) -->\nOLD AGENT\n<!-- END DELEGORA-RUNTIME -->\n"
	if err := os.WriteFile(filepath.Join(repo, "CLAUDE.md"), []byte(stale+oldBlock), 0o644); err != nil {
		t.Fatal(err)
	}

	userSkill := filepath.Join(repo, ".claude", "skills", "lint", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(userSkill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userSkill, []byte("user"), 0o644); err != nil {
		t.Fatal(err)
	}

	prepare := func(taskID, agent string) (*Environment, []string) {
		ctx := TaskContextForEnv{
			IssueID: "issue-1", AgentID: agent, AgentName: agent, SharedDirectory: true,
			AgentSkills: []SkillContextForEnv{{Name: "Review", Content: "review"}, {Name: "Lint", Content: "lint"}},
		}
		// The daemon prepares in a helper process, so go across its JSON boundary.
		env, err := PrepareIsolated(context.Background(), preparationHelperTestCommand(), PrepareParams{
			WorkspacesRoot: root, WorkspaceID: "ws", TaskID: taskID, AgentName: agent,
			Provider: "claude", LocalWorkDir: repo, Task: ctx,
		}, testLogger())
		if err != nil {
			t.Fatalf("Prepare %s: %v", agent, err)
		}
		if _, err := InjectRuntimeBrief(env, "claude", ctx); err != nil {
			t.Fatalf("inject %s: %v", agent, err)
		}
		return env, ClaudeContextArgs(env)
	}
	envA, argsA := prepare("aaaaaaaa-0000-0000-0000-00000000000a", "agent-a")
	envB, argsB := prepare("bbbbbbbb-0000-0000-0000-00000000000b", "agent-b")

	if got, _ := os.ReadFile(filepath.Join(repo, "CLAUDE.md")); string(got) != stale {
		t.Errorf("CLAUDE.md = %q, want only the user's content", got)
	}
	if got, _ := os.ReadDir(filepath.Join(repo, ".claude", "skills")); len(got) != 1 {
		t.Errorf("repository skills = %d entries, want only the user's", len(got))
	}
	if _, err := os.Stat(filepath.Join(envA.ClaudeContextDir, ".claude", "skills", "lint-delegora", "SKILL.md")); err != nil {
		t.Errorf("bound skill must not reuse the user's skill name: %v", err)
	}
	for agent, env := range map[string]*Environment{"agent-a": envA, "agent-b": envB} {
		brief, err := os.ReadFile(filepath.Join(env.ClaudeContextDir, claudeBriefFile))
		if err != nil || !strings.Contains(string(brief), "You are: "+agent) {
			t.Errorf("%s: brief does not carry its own identity (err %v)", agent, err)
		}
		if _, err := os.Stat(filepath.Join(env.ClaudeContextDir, ".claude", "skills", "review", "SKILL.md")); err != nil {
			t.Errorf("%s: skill missing: %v", agent, err)
		}
	}
	if !slices.Contains(argsA, "--add-dir") || !slices.Contains(argsA, "--append-system-prompt-file") || slices.Equal(argsA, argsB) {
		t.Errorf("launch args = %v and %v", argsA, argsB)
	}

	// The path is part of the system prompt: a follow-up run of the same agent
	// on the same issue must reuse it or the resumed prompt cache is lost.
	if err := CleanupSidecars(envA.RootDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(envB.ClaudeContextDir, ".claude", "skills", "review", "SKILL.md")); err != nil {
		t.Errorf("cleaning agent-a removed agent-b's skill: %v", err)
	}
	again, _ := prepare("cccccccc-0000-0000-0000-00000000000c", "agent-a")
	if again.ClaudeContextDir != envA.ClaudeContextDir {
		t.Errorf("context dir changed: %s -> %s", envA.ClaudeContextDir, again.ClaudeContextDir)
	}
	if _, err := os.Stat(filepath.Join(again.ClaudeContextDir, ".claude", "skills", "review-delegora")); !os.IsNotExist(err) {
		t.Errorf("stale skill copy accumulated: %v", err)
	}
}

// Cloud workdirs and other providers keep the file-based delivery.
func TestClaudeContextStaysInCloudWorkdir(t *testing.T) {
	t.Parallel()
	ctx := TaskContextForEnv{IssueID: "issue-1", AgentID: "agent-a"}
	env, err := Prepare(PrepareParams{
		WorkspacesRoot: t.TempDir(), WorkspaceID: "ws", TaskID: "dddddddd-0000-0000-0000-000000000000",
		Provider: "claude", Task: ctx,
	}, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := InjectRuntimeBrief(env, "claude", ctx); err != nil {
		t.Fatal(err)
	}
	if env.ClaudeContextDir != "" || ClaudeContextArgs(env) != nil {
		t.Errorf("cloud run got an external context: %q", env.ClaudeContextDir)
	}
	if _, err := os.Stat(filepath.Join(env.WorkDir, "CLAUDE.md")); err != nil {
		t.Errorf("CLAUDE.md missing: %v", err)
	}
}

// A run that holds the local directory alone keeps the file-based delivery.
func TestClaudeContextStaysInUnsharedLocalDirectory(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	env, err := Prepare(PrepareParams{
		WorkspacesRoot: t.TempDir(), WorkspaceID: "ws", TaskID: "eeeeeeee-0000-0000-0000-00000000000e",
		Provider: "claude", LocalWorkDir: repo, Task: TaskContextForEnv{IssueID: "issue-1", AgentID: "agent-a"},
	}, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	if env.ClaudeContextDir != "" {
		t.Errorf("exclusive run got an external context: %q", env.ClaudeContextDir)
	}
}
