// Copyright 2026 Multica. All rights reserved.

package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
)

// TestMain redirects the home environment variables to one scratch directory
// for the whole binary before any test runs. Config paths resolve through
// os.UserHomeDir — USERPROFILE on Windows, HOME elsewhere — while Hermes uses
// LOCALAPPDATA on Windows. Process-wide redirection isolates tests that forget
// their own redirect; per-test t.Setenv overrides still take precedence.
func TestMain(m *testing.M) {
	if testutil.RunPiCleanupFixture() {
		os.Exit(0)
	}
	for _, key := range []string{
		"DELEGORA_AGENT_ID",
		"DELEGORA_TASK_ID",
		"DELEGORA_TOKEN",
		"DELEGORA_DAEMON_PORT",
		"DELEGORA_WORKSPACE_ID",
		"DELEGORA_SERVER_URL",
		"DELEGORA_TASK_CONFIG_ROOT",
	} {
		os.Unsetenv(key)
	}

	// First, so the scratch home below lands in a temp dir with no git repository
	// above it: the Cursor login workspace tests need the workspace to be its own
	// project.
	cleanTemp, err := testutil.IsolateTempDirFromGit("delegora-daemon-tests-tmp-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "isolate internal/daemon temp dir: %v\n", err)
		os.Exit(1)
	}
	scratchHome, err := testutil.IsolateUserHome("delegora-daemon-tests-home-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "isolate internal/daemon test home: %v\n", err)
		os.Exit(1)
	}
	if err := os.Setenv("LOCALAPPDATA", filepath.Join(scratchHome, "AppData", "Local")); err != nil {
		fmt.Fprintf(os.Stderr, "isolate internal/daemon LOCALAPPDATA: %v\n", err)
		_ = os.RemoveAll(scratchHome)
		os.Exit(1)
	}

	code := m.Run()
	_ = os.RemoveAll(scratchHome)
	cleanTemp()
	os.Exit(code)
}

var redirectTestHome = testutil.RedirectUserHome
