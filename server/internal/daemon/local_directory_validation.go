package daemon

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Reasons ValidateLocalDirectory reports. The first six are the ones the desktop
// app returns from apps/desktop/src/main/local-directory.ts, so the web and the
// desktop picker agree on what each failure means. Keep those in step.
// LocalDirectoryReasonRestricted is web-only: the desktop picker never checks
// the daemon's own folders, so it has no such reason.
const (
	LocalDirectoryReasonNotAbsolute  = "not_absolute"
	LocalDirectoryReasonNotFound     = "not_found"
	LocalDirectoryReasonNotDirectory = "not_a_directory"
	LocalDirectoryReasonNotReadable  = "not_readable"
	LocalDirectoryReasonNotWritable  = "not_writable"
	LocalDirectoryReasonError        = "error"
	LocalDirectoryReasonRestricted   = "restricted"
)

// LocalDirectoryGuard names the daemon's own folders that a web check refuses
// even though they exist. DataRoot is refused with every folder under it, since
// the daemon keeps its workspaces there. InstallDir is refused only as itself:
// a project can sit below an install that lives inside a repository.
type LocalDirectoryGuard struct {
	DataRoot   string
	InstallDir string
}

// localDirectoryGuard returns the guard for this daemon's data root and the
// folder its executable was started from.
func (d *Daemon) localDirectoryGuard() LocalDirectoryGuard {
	g := LocalDirectoryGuard{DataRoot: d.cfg.WorkspacesRoot}
	if exe, err := os.Executable(); err == nil {
		g.InstallDir = filepath.Dir(exe)
	}
	return g
}

// resolved returns the guard with each folder's symlinks resolved, so a check
// on a resolved real path compares like with like (macOS /var is /private/var).
func (g LocalDirectoryGuard) resolved() LocalDirectoryGuard {
	return LocalDirectoryGuard{
		DataRoot:   resolveLocalPath(g.DataRoot),
		InstallDir: resolveLocalPath(g.InstallDir),
	}
}

// blocks reports whether p is the install folder, the data root, or under it.
func (g LocalDirectoryGuard) blocks(p string) bool {
	clean := filepath.Clean(p)
	if g.DataRoot != "" && (localPathsEqual(clean, g.DataRoot, foldLocalPathCase) || localPathHasDir(clean, g.DataRoot, foldLocalPathCase)) {
		return true
	}
	return g.InstallDir != "" && localPathsEqual(clean, g.InstallDir, foldLocalPathCase)
}

// localPathHasDir reports whether p is below dir, ignoring case when fold is set.
func localPathHasDir(p, dir string, fold bool) bool {
	prefix := dir + string(filepath.Separator)
	if fold {
		return len(p) >= len(prefix) && strings.EqualFold(p[:len(prefix)], prefix)
	}
	return strings.HasPrefix(p, prefix)
}

func resolveLocalPath(p string) string {
	if p == "" {
		return ""
	}
	clean := filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(r)
	}
	return clean
}

// LocalDirectoryValidation is the outcome of ValidateLocalDirectory. Reason is
// empty when OK is true.
type LocalDirectoryValidation struct {
	OK     bool
	Reason string
}

// ValidateLocalDirectory checks that path names an existing directory this
// process can read and write. It mirrors validateLocalDirectory in the desktop
// app, check for check and in the same order. The desktop code is TypeScript
// and cannot be imported here, so a change to either side must change the other.
//
// The desktop also reports whether the folder sits in a git work tree. The web
// flow does not use that, so it is not computed here.
//
// Before the folder is stat'ed, a path in the task-time blacklist (see
// isBlacklistedLocalPath) or in guard is restricted. The symlink-resolved path
// is checked against the same lists, so a link cannot reach a restricted folder.
// The desktop picker never calls this, so the desktop behavior does not change.
func ValidateLocalDirectory(path string, guard LocalDirectoryGuard) LocalDirectoryValidation {
	if path == "" || !filepath.IsAbs(path) {
		return LocalDirectoryValidation{Reason: LocalDirectoryReasonNotAbsolute}
	}
	if _, blocked := isBlacklistedLocalPath(path); blocked {
		return LocalDirectoryValidation{Reason: LocalDirectoryReasonRestricted}
	}
	guard = guard.resolved()
	if guard.blocks(path) {
		return LocalDirectoryValidation{Reason: LocalDirectoryReasonRestricted}
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return LocalDirectoryValidation{Reason: LocalDirectoryReasonNotFound}
		}
		return LocalDirectoryValidation{Reason: LocalDirectoryReasonError}
	}
	if !info.IsDir() {
		return LocalDirectoryValidation{Reason: LocalDirectoryReasonNotDirectory}
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return LocalDirectoryValidation{Reason: LocalDirectoryReasonError}
	}
	realPath = filepath.Clean(realPath)
	if _, blocked := isBlacklistedRealPath(realPath); blocked || guard.blocks(realPath) {
		return LocalDirectoryValidation{Reason: LocalDirectoryReasonRestricted}
	}
	if !localDirectoryAccessible(path, localDirectoryAccessRead) {
		return LocalDirectoryValidation{Reason: LocalDirectoryReasonNotReadable}
	}
	if !localDirectoryAccessible(path, localDirectoryAccessWrite) {
		return LocalDirectoryValidation{Reason: LocalDirectoryReasonNotWritable}
	}
	return LocalDirectoryValidation{OK: true}
}
