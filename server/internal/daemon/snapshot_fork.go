package daemon

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TuPK/multica/server/internal/sdlcaudit"
)

// Snapshot mode: every run of one request reads the same read-only copy of a local
// directory, made when the first of them starts. The directory itself is only read, no run
// waits for another one, and all runs see one version even while people keep working.
//
//	<WorkspacesRoot>/.snapshots/<workspace>/<key>/<resource>/{tree, manifest.json}

const (
	localDirectoryModeSnapshot = "snapshot"
	snapshotsDirName           = ".snapshots"
	snapshotMaxBytesEnv        = "DELEGORA_SNAPSHOT_MAX_BYTES"
	defaultSnapshotMaxBytes    = 2 << 30
	// snapshotListCap bounds the path lists of a manifest; a report needs the kind of files
	// that are missing, not every one.
	snapshotListCap = 200
	// snapshotLink is the name of the copy in the working directory of a run.
	snapshotLink = "project"
)

// UsesSnapshot reports whether this assignment is read through a snapshot.
func (a *localDirectoryAssignment) UsesSnapshot() bool {
	return a != nil && strings.TrimSpace(a.Ref.ExecutionMode) == localDirectoryModeSnapshot
}

// Snapshot is a read-only copy of a local directory.
type Snapshot struct {
	Path         string // the copy of the directory itself, inside the tree when it is part of a repository
	ManifestPath string
	Manifest     sdlcaudit.SnapshotManifest
}

// snapshotUse guards one snapshot: turn is held while it is made or removed, runs counts the
// runs that read it. Package level because the path is the identity, whichever daemon asks.
type snapshotUse struct {
	turn chan struct{}
	runs int
}

var (
	snapshotUsesMu sync.Mutex
	snapshotUses   = map[string]*snapshotUse{}
)

func lockSnapshot(ctx context.Context, dir string) (*snapshotUse, error) {
	snapshotUsesMu.Lock()
	use := snapshotUses[dir]
	if use == nil {
		use = &snapshotUse{turn: make(chan struct{}, 1)}
		snapshotUses[dir] = use
	}
	snapshotUsesMu.Unlock()
	select {
	case use.turn <- struct{}{}:
		return use, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (u *snapshotUse) addRun(n int) {
	snapshotUsesMu.Lock()
	defer snapshotUsesMu.Unlock()
	u.runs += n
}

func (u *snapshotUse) inUse() bool {
	snapshotUsesMu.Lock()
	defer snapshotUsesMu.Unlock()
	return u.runs > 0
}

// prepareProjectSnapshot makes the snapshot a run reads, or finds the one of an earlier run,
// and returns the task with its directory resource pointing at the copy: the run is never
// told where the original is. snapshot is nil when the task has no directory in this mode.
// release must be called when the run has ended.
func (d *Daemon) prepareProjectSnapshot(ctx context.Context, task Task, taskLog *slog.Logger) (out Task, snapshot *Snapshot, release func(), err error) {
	release = func() {}
	a, err := localDirectoryAssignmentForTask(task, d.cfg.DaemonID)
	if err != nil || !a.UsesSnapshot() {
		return task, nil, release, nil // handleTask has already refused a broken resource
	}
	key, ownKey := task.SnapshotKey, false
	if key == "" {
		// A chat turn has no request to share a copy with, and reads the folder as it is now.
		key, ownKey = "task-"+task.ID, true
	}
	resource := slices.IndexFunc(task.ProjectResources, func(r ProjectResourceData) bool {
		var ref localDirectoryRef
		return r.ResourceType == localDirectoryResourceType && json.Unmarshal(r.ResourceRef, &ref) == nil && strings.TrimSpace(ref.DaemonID) == d.cfg.DaemonID
	})
	dir := filepath.Join(d.cfg.WorkspacesRoot, snapshotsDirName, task.WorkspaceID, key, cmp.Or(task.ProjectResources[resource].ID, "folder"))
	for _, part := range []string{task.WorkspaceID, key} {
		if part == "" || !filepath.IsLocal(part) || strings.ContainsAny(part, `/\`) {
			return task, nil, release, fmt.Errorf("local_directory snapshot: %q is not a folder name", part)
		}
	}
	snap, use, err := d.ensureSnapshot(ctx, a, dir, task, taskLog)
	if err != nil {
		return task, nil, release, fmt.Errorf("local_directory snapshot of %s: %w", a.AbsPath, err)
	}
	release = sync.OnceFunc(func() {
		use.addRun(-1)
		if ownKey {
			if err := removeSnapshot(filepath.Dir(dir)); err != nil {
				taskLog.Warn("local_directory: remove the snapshot of a run", "error", err)
			}
		}
	})
	ref := a.Ref
	ref.LocalPath = snap.Path
	raw, err := json.Marshal(ref)
	if err != nil {
		return task, nil, release, err
	}
	task.ProjectResources = slices.Clone(task.ProjectResources)
	task.ProjectResources[resource].ResourceRef = raw
	return task, &snap, release, nil
}

// ensureSnapshot returns the snapshot at dir, making it when it is not there. The copy
// appears by a rename, so an interrupted one is never taken for a finished one.
func (d *Daemon) ensureSnapshot(ctx context.Context, a *localDirectoryAssignment, dir string, task Task, taskLog *slog.Logger) (Snapshot, *snapshotUse, error) {
	use, err := lockSnapshot(ctx, dir)
	if err != nil {
		return Snapshot{}, nil, err
	}
	defer func() { <-use.turn }()
	snap, err := readSnapshot(dir, a.AbsPath)
	if err != nil {
		if snap, err = d.makeSnapshot(ctx, a, dir, task, taskLog); err != nil {
			return Snapshot{}, nil, err
		}
	}
	now := time.Now() // the last use, for removing what nobody asks for any more
	_ = os.Chtimes(dir, now, now)
	use.addRun(1)
	return snap, use, nil
}

func readSnapshot(dir, source string) (Snapshot, error) {
	snap := Snapshot{ManifestPath: filepath.Join(dir, "manifest.json")}
	raw, err := os.ReadFile(snap.ManifestPath)
	if err != nil {
		return snap, err
	}
	if err := json.Unmarshal(raw, &snap.Manifest); err != nil {
		return snap, err
	}
	snap.Path = filepath.Join(dir, snap.Manifest.Tree, filepath.FromSlash(snap.Manifest.Folder))
	if st, err := os.Stat(snap.Path); err != nil || !st.IsDir() {
		return snap, fmt.Errorf("the copy of %s is gone", source)
	}
	return snap, nil
}

func (d *Daemon) makeSnapshot(ctx context.Context, a *localDirectoryAssignment, dir string, task Task, taskLog *slog.Logger) (Snapshot, error) {
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return Snapshot{}, err
	}
	stale, _ := filepath.Glob(dir + ".tmp-*")
	for _, old := range append(stale, dir) {
		if err := removeSnapshot(old); err != nil {
			return Snapshot{}, err
		}
	}
	tmp, err := os.MkdirTemp(parent, filepath.Base(dir)+".tmp-")
	if err != nil {
		return Snapshot{}, err
	}
	defer removeSnapshot(tmp) // nothing is left at this path after the rename
	started := time.Now()
	m := sdlcaudit.SnapshotManifest{Tree: "tree"}
	tree := filepath.Join(tmp, m.Tree)
	isRepo, err := cloneForSnapshot(ctx, a.RealPath, tree, &m)
	if err == nil && !isRepo {
		var release func()
		if release, err = d.waitForFolder(ctx, a, task, taskLog); err == nil {
			err = copyForSnapshot(ctx, a.RealPath, tree, snapshotMaxBytes(), &m)
			release()
		}
	}
	if err == nil {
		err = sealSnapshot(ctx, tree, &m)
	}
	if err != nil {
		return Snapshot{}, err
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return Snapshot{}, err
	}
	if err := os.WriteFile(filepath.Join(tmp, "manifest.json"), raw, 0o444); err != nil {
		return Snapshot{}, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		return Snapshot{}, err
	}
	taskLog.Info("local_directory: snapshot made", "files", len(m.Files), "head", m.Head, "git", isRepo, "duration", time.Since(started))
	return readSnapshot(dir, a.AbsPath)
}

func snapshotGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "core.hooksPath=" + os.DevNull}, args...)...)
	// No lock file in the audited repository, no download, no prompt.
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_LFS_SKIP_SMUDGE=1", "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1")
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			err = fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(exit.Stderr)))
		}
		return "", err
	}
	return string(out), nil
}

// cloneForSnapshot copies the repository src is in, at its current commit. It returns false
// for a folder that git does not hold: no repository, no commit yet, or a folder that the
// repository ignores.
func cloneForSnapshot(ctx context.Context, src, tree string, m *sdlcaudit.SnapshotManifest) (bool, error) {
	top, err := snapshotGit(ctx, src, "rev-parse", "--show-toplevel")
	if err != nil {
		return false, ctx.Err()
	}
	top = strings.TrimSpace(top)
	head, err := snapshotGit(ctx, src, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return false, ctx.Err()
	}
	prefix, err := snapshotGit(ctx, src, "rev-parse", "--show-prefix")
	if err != nil {
		return false, err
	}
	folder := strings.TrimSuffix(strings.TrimSpace(prefix), "/")
	if folder != "" {
		if held, err := snapshotGit(ctx, top, "ls-tree", "-d", "HEAD", "--", folder); err != nil || held == "" {
			return false, err
		}
	}
	m.Head, m.Folder = strings.TrimSpace(head), folder
	remotes, err := snapshotGit(ctx, src, "remote")
	if err != nil {
		return false, err
	}
	m.Remote = strings.TrimSpace(remotes) != ""
	changed, err := snapshotGit(ctx, src, "status", "--porcelain", "-z", "--no-renames", "--", ".")
	if err != nil {
		return false, err
	}
	for _, entry := range strings.Split(changed, "\x00") {
		if len(entry) > 3 {
			note(&m.Uncommitted, entry[3:])
		}
	}
	// A mirror keeps every branch and tag under its own name, so an older version can still
	// be named. A plain clone turns branches into remote branches, which go with the remote.
	if _, err := snapshotGit(ctx, filepath.Dir(tree), "clone", "--quiet", "--mirror", "--template=", "--", top, filepath.Join(tree, ".git")); err != nil {
		return false, err
	}
	for _, args := range [][]string{
		{"config", "core.bare", "false"},
		{"config", "--remove-section", "remote.origin"},
		{"checkout", "--quiet", "--force", "--detach", m.Head},
	} {
		if _, err := snapshotGit(ctx, tree, args...); err != nil {
			return false, err
		}
	}
	entries, err := snapshotGit(ctx, tree, "ls-tree", "-r", "-z", "HEAD")
	if err != nil {
		return false, err
	}
	for _, entry := range strings.Split(entries, "\x00") {
		if meta, name, ok := strings.Cut(entry, "\t"); ok && strings.HasPrefix(meta, "160000 ") {
			note(&m.Unreadable, name+" (submodule)")
		}
	}
	return true, nil
}

func note(list *[]string, item string) {
	if len(*list) < snapshotListCap {
		*list = append(*list, item)
	}
}

// waitForFolder takes the path lock for the time of a copy, so that the copy does not catch
// an in-place run halfway through its edits.
func (d *Daemon) waitForFolder(ctx context.Context, a *localDirectoryAssignment, task Task, taskLog *slog.Logger) (func(), error) {
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	waiting := false
	defer func() {
		if waiting {
			d.resourceWaitTasks.Add(-1)
		}
	}()
	return d.localPathLocks.Acquire(waitCtx, a.RealPath, "", task.ID, func(holder string) {
		waiting = true
		d.resourceWaitTasks.Add(1)
		taskLog.Info("local_directory: snapshot waiting for holder", "holder", holder)
		if err := d.client.MarkTaskWaitingLocalDirectory(waitCtx, task.ID, a.DisplayName()); err != nil {
			taskLog.Warn("local_directory: mark waiting status failed", "error", err)
		}
		cancelled := d.watchTaskCancellation(waitCtx, task.ID, cmp.Or(d.cancelPollInterval, 5*time.Second), taskLog)
		go func() {
			select {
			case <-cancelled:
				cancel()
			case <-waitCtx.Done():
			}
		}()
	})
}

func snapshotMaxBytes() int64 {
	n, err := intFromEnv(snapshotMaxBytesEnv, defaultSnapshotMaxBytes)
	if err != nil || n <= 0 {
		return defaultSnapshotMaxBytes
	}
	return int64(n)
}

// copyForSnapshot copies a folder that is not in git. Over the limit it fails and names the
// largest parts, which is what the person has to move out.
func copyForSnapshot(ctx context.Context, src, dst string, limit int64, m *sdlcaudit.SnapshotManifest) error {
	total, parts := int64(0), map[string]int64{}
	err := filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || !e.Type().IsRegular() {
			return nil // an unreadable folder is reported by the copy below
		}
		if info, err := e.Info(); err == nil {
			rel, _ := filepath.Rel(src, p)
			top, _, _ := strings.Cut(rel, string(filepath.Separator))
			parts[top] += info.Size()
			total += info.Size()
		}
		return nil
	})
	if err != nil {
		return err
	}
	if total > limit {
		names := slices.SortedFunc(maps.Keys(parts), func(a, b string) int { return cmp.Compare(parts[b], parts[a]) })
		largest := []string{}
		for _, name := range names[:min(3, len(names))] {
			largest = append(largest, fmt.Sprintf("%s (%d MiB)", name, parts[name]>>20))
		}
		return fmt.Errorf("the folder holds %d MiB, more than the limit of %d MiB for a folder without git; choose a smaller folder or raise %s; largest: %s",
			total>>20, limit>>20, snapshotMaxBytesEnv, strings.Join(largest, ", "))
	}
	return filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, relErr := filepath.Rel(src, p)
		if relErr != nil {
			return relErr
		}
		to := filepath.Join(dst, rel)
		if err != nil {
			note(&m.Unreadable, filepath.ToSlash(rel))
			if e != nil && e.IsDir() && rel != "." {
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case e.IsDir():
			return os.MkdirAll(to, 0o755)
		case e.Type().IsRegular():
			return copySnapshotFile(p, to, filepath.ToSlash(rel), m)
		case e.Type()&fs.ModeSymlink != 0:
			target, err := filepath.EvalSymlinks(p)
			inside := ""
			if err == nil {
				inside, err = filepath.Rel(src, target)
			}
			if err != nil || !filepath.IsLocal(inside) {
				note(&m.Unreadable, filepath.ToSlash(rel)+" (link out of the folder)")
				return nil
			}
			back, err := filepath.Rel(filepath.Dir(rel), inside)
			if err != nil {
				return err
			}
			if os.Symlink(back, to) != nil { // Windows without the right to make links
				note(&m.Unreadable, filepath.ToSlash(rel)+" (link)")
			}
		}
		return nil
	})
}

func copySnapshotFile(from, to, rel string, m *sdlcaudit.SnapshotManifest) error {
	in, err := os.Open(from)
	if err != nil {
		note(&m.Unreadable, rel)
		return nil
	}
	defer in.Close()
	mode := fs.FileMode(0o644)
	if st, err := in.Stat(); err == nil {
		mode |= st.Mode().Perm() & 0o111
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// sealSnapshot lists the files with their hashes and takes away the right to write.
func sealSnapshot(ctx context.Context, tree string, m *sdlcaudit.SnapshotManifest) error {
	m.Files = map[string]string{}
	gitDir := filepath.Join(tree, ".git")
	dirs := []string{}
	err := filepath.WalkDir(tree, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e.IsDir() {
			dirs = append(dirs, p)
			// Object files can be hard links into the original repository: git already keeps
			// them read-only, and a change of mode here would reach the original.
			if m.Head != "" && p == filepath.Join(gitDir, "objects") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(tree, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if e.Type()&fs.ModeSymlink != 0 && m.Head != "" {
			if target, err := filepath.EvalSymlinks(p); err == nil {
				if in, err := filepath.Rel(tree, target); err != nil || !filepath.IsLocal(in) {
					note(&m.Unreadable, rel+" (link out of the folder)")
				}
			}
		}
		if !e.Type().IsRegular() {
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		if !strings.HasPrefix(rel, ".git/") && !strings.Contains(rel, "/.git/") {
			sum, lfs, err := hashSnapshotFile(p)
			if err != nil {
				return err
			}
			m.Files[rel] = sum
			if lfs {
				note(&m.Unreadable, rel+" (Git LFS pointer)")
			}
		}
		return os.Chmod(p, info.Mode().Perm()&^0o222)
	})
	if err != nil {
		return err
	}
	for _, dir := range slices.Backward(dirs) {
		if err := os.Chmod(dir, 0o555); err != nil {
			return err
		}
	}
	return nil
}

func hashSnapshotFile(p string) (sum string, lfs bool, err error) {
	f, err := os.Open(p)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	const pointer = "version https://git-lfs.github.com/spec/"
	start := make([]byte, len(pointer))
	n, err := io.ReadFull(f, start)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", false, err
	}
	h := sha256.New()
	h.Write(start[:n])
	if _, err := io.Copy(h, f); err != nil {
		return "", false, err
	}
	return hex.EncodeToString(h.Sum(nil)), string(start[:n]) == pointer, nil
}

// removeSnapshot removes a snapshot or a folder of them. Folders get the right to write back
// first; files keep theirs, because an object file can be shared with the original.
func removeSnapshot(dir string) error {
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	_ = filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if e != nil && e.IsDir() {
			_ = os.Chmod(p, 0o755)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

// linkSnapshot puts the snapshot at ./project in the working directory of a run. A machine
// that cannot make links still has the path in the environment.
func linkSnapshot(workDir string, snap *Snapshot, taskLog *slog.Logger) {
	if snap == nil {
		return
	}
	link := filepath.Join(workDir, snapshotLink)
	if st, err := os.Lstat(link); err == nil {
		if st.Mode()&fs.ModeSymlink == 0 {
			taskLog.Warn("local_directory: the working directory already has a folder of this name", "name", snapshotLink)
			return
		}
		_ = os.Remove(link)
	}
	if err := os.Symlink(snap.Path, link); err != nil {
		taskLog.Warn("local_directory: link the snapshot", "error", err)
	}
}

func snapshotEnvironment(env map[string]string, snap *Snapshot) {
	if snap != nil {
		env["DELEGORA_PROJECT_SNAPSHOT"] = snap.Path
		env["DELEGORA_PROJECT_SNAPSHOT_MANIFEST"] = snap.ManifestPath
	}
}

// buildSnapshotBlock tells the run what it reads. Without it the agent takes the empty
// working directory for the project, or looks for the original folder.
func buildSnapshotBlock(path string) string {
	if path == "" {
		return ""
	}
	return fmt.Sprintf("## Project files (read-only)\n\n"+
		"The project's folder is a read-only copy at `./%s` (`%s`). Every run of this request reads this same copy, so its content does not follow later changes in the original.\n\n"+
		"- Read the project there. Write your own files in your working directory.\n"+
		"- Do not change the copy, and do not look for the original folder on this machine. Nothing you write reaches it.\n\n", snapshotLink, path)
}

// WithProjectSnapshot names the read-only copy of the project folder this run reads.
func WithProjectSnapshot(snap *Snapshot) PromptOption {
	return func(o *promptOpts) {
		if snap != nil {
			o.projectSnapshot = snap.Path
		}
	}
}
