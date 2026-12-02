package testutil

import (
	"os"
	"path/filepath"
)

// IsolateTempDirFromGit keeps tests that build a project tree under os.TempDir
// from finding a git repository above it. Cursor treats the nearest enclosing
// repository as the project, so a stray .git in /tmp (or any parent of the
// temp dir) makes every scratch directory a part of that repository, and code
// that refuses an enclosing project fails for a reason the test does not
// control. When os.TempDir has such an ancestor, TMPDIR (TMP and TEMP on
// Windows) moves to a scratch directory under the first of the user's cache
// directory, home, and /var/tmp that has none. With no such ancestor, or no
// candidate that is clean, nothing changes.
//
// Call it first in TestMain, before IsolateUserHome: the scratch home it makes
// is created under the new temp dir, and the candidates are read from the real
// home. The returned function removes the scratch directory.
func IsolateTempDirFromGit(pattern string) (func(), error) {
	var candidates []string
	if dir, err := os.UserCacheDir(); err == nil {
		candidates = append(candidates, dir)
	}
	if dir, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, dir)
	}
	candidates = append(candidates, "/var/tmp")
	return isolateTempDir(pattern, ".git", candidates)
}

// isolateTempDir is IsolateTempDirFromGit with the marker and the candidates
// given, so a test can plant its own marker.
func isolateTempDir(pattern, marker string, candidates []string) (func(), error) {
	noop := func() {}
	if !hasAncestorMarker(os.TempDir(), marker) {
		return noop, nil
	}
	for _, base := range candidates {
		if base == "" || hasAncestorMarker(base, marker) {
			continue
		}
		if err := os.MkdirAll(base, 0o700); err != nil {
			continue
		}
		dir, err := os.MkdirTemp(base, pattern)
		if err != nil {
			continue
		}
		cleanup := func() { _ = os.RemoveAll(dir) }
		for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
			if err := os.Setenv(key, dir); err != nil {
				cleanup()
				return noop, err
			}
		}
		return cleanup, nil
	}
	return noop, nil
}

// hasAncestorMarker reports whether dir, or any directory above it, holds an
// entry called marker. Symlinks in dir are resolved first.
func hasAncestorMarker(dir, marker string) bool {
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
