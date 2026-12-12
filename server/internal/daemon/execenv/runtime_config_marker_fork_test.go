package execenv

import (
	"os"
	"path/filepath"
	"testing"
)

// Issue and handoff text can quote the markers. Only a marker on its own line
// bounds the block, or cleanup cuts it in half and strands the rest.
func TestCleanupIgnoresMarkersQuotedInTheBrief(t *testing.T) {
	t.Parallel()
	const user = "See `" + runtimeMarkerBegin + "` in the docs.\n"
	dir := t.TempDir()
	path := filepath.Join(dir, "CLAUDE.md")
	if err := os.WriteFile(path, []byte(user), 0o644); err != nil {
		t.Fatal(err)
	}
	brief := "Fix the block ending in `" + runtimeMarkerEnd + "` that was closed.\nMore rules."
	for range 2 {
		if err := writeRuntimeConfigFile(path, brief); err != nil {
			t.Fatal(err)
		}
	}
	if err := CleanupRuntimeConfig(dir, "claude"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != user {
		t.Errorf("after cleanup = %q, want %q", got, user)
	}
}
