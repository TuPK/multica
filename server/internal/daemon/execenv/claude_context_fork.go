package execenv

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// An in-place local_directory workdir can be shared: rooms run side by side in
// it, and chat turns skip its lock.
// One CLAUDE.md block and one .claude/skills tree cannot serve two runs, and an
// agent's `git add -A` commits both. Claude runs that share a directory therefore
// get their brief and skills from a daemon-owned directory passed on the command
// line. A run that holds the directory alone keeps the file-based delivery.

const claudeBriefFile = "brief.md"

// claudeContextDirFor returns that directory, or "" when the run keeps the
// file-based delivery. The path is stable per agent and subject because it
// appears in the system prompt: a new path on every run would invalidate a
// resumed session's prompt cache. It sits beside the workspaces root so the
// workspace GC never treats it as an env root.
func claudeContextDirFor(params PrepareParams) string {
	if params.Provider != "claude" || params.LocalWorkDir == "" || !params.Task.SharedDirectory {
		return ""
	}
	t := params.Task
	scope := params.TaskID
	for _, id := range []string{t.IssueID, t.ChatSessionID, t.DocID, t.AutopilotRunID} {
		if id != "" {
			scope = id
			break
		}
	}
	return filepath.Join(filepath.Clean(params.WorkspacesRoot)+"_claude-context", filepath.Base("agent-"+t.AgentID), filepath.Base(scope))
}

// prepareClaudeContextDir empties what an interrupted run left behind.
func prepareClaudeContextDir(dir string) error {
	if dir == "" {
		return nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("reset claude context dir: %w", err)
	}
	return os.MkdirAll(dir, 0o755)
}

// InjectRuntimeBrief writes the runtime brief where this run's CLI will read it.
func InjectRuntimeBrief(env *Environment, provider string, ctx TaskContextForEnv) (string, error) {
	if env.ClaudeContextDir == "" {
		return InjectRuntimeConfig(env.WorkDir, provider, ctx)
	}
	// Claude still loads the directory's own CLAUDE.md; drop a block an earlier
	// run left there so it cannot speak for another agent.
	if err := CleanupRuntimeConfig(env.WorkDir, provider); err != nil {
		return "", err
	}
	brief := buildMetaSkillContent(provider, ctx)
	if err := os.MkdirAll(env.ClaudeContextDir, 0o755); err != nil {
		return brief, err
	}
	return brief, os.WriteFile(filepath.Join(env.ClaudeContextDir, claudeBriefFile), []byte(brief), 0o644)
}

// ClaudeContextArgs returns the flags that load the external context.
func ClaudeContextArgs(env *Environment) []string {
	if env.ClaudeContextDir == "" {
		return nil
	}
	args := []string{"--add-dir", env.ClaudeContextDir}
	brief := filepath.Join(env.ClaudeContextDir, claudeBriefFile)
	if _, err := os.Stat(brief); err == nil {
		args = append(args, "--append-system-prompt-file", brief)
	}
	return args
}

// allocateSkillDir is allocateCollisionFreeSkillDir that also avoids the names
// the shared directory already offers, so Claude never sees two skills with one
// name.
func allocateSkillDir(skillsDir, sharedSkillsDir, baseSlug string) (string, string, error) {
	if sharedSkillsDir == "" {
		return allocateCollisionFreeSkillDir(skillsDir, baseSlug)
	}
	for i := 0; ; i++ {
		slug := skillSlugCandidate(baseSlug, i)
		if _, err := os.Lstat(filepath.Join(sharedSkillsDir, slug)); errors.Is(err, fs.ErrNotExist) {
			return allocateCollisionFreeSkillDir(skillsDir, slug)
		} else if err != nil {
			return "", "", fmt.Errorf("stat shared skill %s: %w", slug, err)
		}
	}
}

// WithClaudeContextArgs appends those flags to a copy of args.
func WithClaudeContextArgs(args []string, env *Environment) []string {
	return append(append([]string(nil), args...), ClaudeContextArgs(env)...)
}
