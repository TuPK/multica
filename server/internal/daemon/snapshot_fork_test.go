package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/sdlcaudit"
)

func snapshotDaemon(t *testing.T, handler http.HandlerFunc) *Daemon {
	t.Helper()
	if handler == nil {
		handler = func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) }
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	d := New(Config{ServerBaseURL: srv.URL, DaemonID: "machine", WorkspacesRoot: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { _ = removeSnapshot(filepath.Join(d.cfg.WorkspacesRoot, snapshotsDirName)) }) // t.TempDir cannot remove read-only folders
	return d
}

func snapshotTask(t *testing.T, id, key, folder, mode string) Task {
	t.Helper()
	ref, err := json.Marshal(localDirectoryRef{LocalPath: folder, DaemonID: "machine", ExecutionMode: mode})
	if err != nil {
		t.Fatal(err)
	}
	return Task{ID: id, WorkspaceID: "ws", SnapshotKey: key,
		ProjectResources: []ProjectResourceData{{ID: "res", ResourceType: localDirectoryResourceType, ResourceRef: ref}}}
}

func takeSnapshot(t *testing.T, d *Daemon, task Task) *Snapshot {
	t.Helper()
	_, snap, release, err := d.prepareProjectSnapshot(t.Context(), task, d.logger)
	if err != nil || snap == nil {
		t.Fatalf("snapshot = %v, %v", snap, err)
	}
	t.Cleanup(release)
	return snap
}

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func sourceRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, files)
	inRepo(t, dir, "init", "-q", "-b", "main")
	commitAll(t, dir)
	return dir
}

func inRepo(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "protocol.file.allow=always"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitAll(t *testing.T, dir string) {
	t.Helper()
	inRepo(t, dir, "add", "-A")
	inRepo(t, dir, "commit", "-qm", "c")
}

func readText(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// While another squad edits the folder in place, eight runs start: none waits, and they all
// read one copy.
func TestEightRunsOfOneSquadShareASnapshot(t *testing.T) {
	var waits atomic.Int32
	d := snapshotDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/wait-local-directory") {
			waits.Add(1)
		}
		_, _ = w.Write([]byte(`{}`))
	})
	repo := sourceRepo(t, map[string]string{"a.go": "1"})
	real, _ := filepath.EvalSymlinks(repo)
	hold, err := d.localPathLocks.Acquire(t.Context(), real, "other-squad", "in-place", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer hold()

	made := make([]*Snapshot, 8)
	var wg sync.WaitGroup
	for i := range made {
		wg.Go(func() {
			task := snapshotTask(t, fmt.Sprintf("run-%d", i), "request", repo, localDirectoryModeSnapshot)
			release, abort := d.acquireLocalDirectoryLockIfNeeded(t.Context(), task, d.logger, newTestTaskSlot(i))
			if release != nil || abort {
				t.Errorf("run %d took the path lock (%v) or was refused (%v)", i, release != nil, abort)
			}
			_, snap, done, err := d.prepareProjectSnapshot(t.Context(), task, d.logger)
			if err != nil {
				t.Errorf("run %d: %v", i, err)
				return
			}
			defer done()
			made[i] = snap
		})
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	first, _ := os.Stat(made[0].ManifestPath)
	for _, snap := range made {
		if st, err := os.Stat(snap.ManifestPath); err != nil || !os.SameFile(first, st) {
			t.Fatalf("not one snapshot: %v", err)
		}
	}
	if waits.Load() != 0 {
		t.Errorf("%d runs waited for the folder", waits.Load())
	}
	if left, _ := filepath.Glob(filepath.Join(d.cfg.WorkspacesRoot, snapshotsDirName, "ws", "request", "*.tmp-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestLeaderReadsTheSnapshotButNeverAnInPlaceFolder(t *testing.T) {
	dir := t.TempDir()
	for mode, want := range map[string]bool{localDirectoryModeSnapshot: true, localDirectoryModeInPlace: false, localDirectoryModeWorktree: false, "": false} {
		task := snapshotTask(t, "lead", "request", dir, mode)
		task.IsLeaderTask = true
		if a, err := localDirectoryAssignmentForTask(task, "machine"); err != nil || (a != nil) != want {
			t.Errorf("mode %q: assignment %v, %v", mode, a, err)
		}
	}
}

func TestSnapshotOfASubfolderOfARepo(t *testing.T) {
	d := snapshotDaemon(t, nil)
	repo := sourceRepo(t, map[string]string{"product/a.go": "1", "other/b.go": "2", ".gitignore": "notes/\n"})
	snap := takeSnapshot(t, d, snapshotTask(t, "t", "r1", filepath.Join(repo, "product"), localDirectoryModeSnapshot))
	if got := readText(t, filepath.Join(snap.Path, "a.go")); got != "1" || filepath.Base(snap.Path) != "product" {
		t.Errorf("path %s holds %q", snap.Path, got)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(snap.Path), ".git")); err != nil {
		t.Errorf("the history is missing: %v", err)
	}

	// A folder the repository ignores is not in its commits, so it is copied as it is.
	write(t, repo, map[string]string{"notes/plan.md": "plan"})
	snap = takeSnapshot(t, d, snapshotTask(t, "t", "r2", filepath.Join(repo, "notes"), localDirectoryModeSnapshot))
	if got := readText(t, filepath.Join(snap.Path, "plan.md")); got != "plan" || snap.Manifest.Head != "" {
		t.Errorf("ignored folder: %q, head %q", got, snap.Manifest.Head)
	}
}

func TestSnapshotIgnoresLaterEdits(t *testing.T) {
	d := snapshotDaemon(t, nil)
	repo := sourceRepo(t, map[string]string{"a.go": "1"})
	inRepo(t, repo, "tag", "v1")
	inRepo(t, repo, "branch", "release-1")
	write(t, repo, map[string]string{"a.go": "2"})
	commitAll(t, repo)
	before := inRepo(t, repo, "worktree", "list") + inRepo(t, repo, "for-each-ref") + inRepo(t, repo, "count-objects", "-v")
	modes := func() (out []string) {
		_ = filepath.WalkDir(repo, func(p string, e os.DirEntry, _ error) error {
			if info, err := e.Info(); err == nil {
				out = append(out, p+info.Mode().String())
			}
			return nil
		})
		return out
	}
	wantModes := modes()

	snap := takeSnapshot(t, d, snapshotTask(t, "t1", "r1", repo, localDirectoryModeSnapshot))
	if after := inRepo(t, repo, "worktree", "list") + inRepo(t, repo, "for-each-ref") + inRepo(t, repo, "count-objects", "-v"); after != before {
		t.Errorf("the source repository changed:\n%s\nbefore:\n%s", after, before)
	}
	if !slices.Equal(modes(), wantModes) {
		t.Error("the snapshot changed files or modes in the source")
	}
	write(t, repo, map[string]string{"a.go": "3"})
	commitAll(t, repo)
	if again := takeSnapshot(t, d, snapshotTask(t, "t2", "r1", repo, localDirectoryModeSnapshot)); again.Path != snap.Path || readText(t, filepath.Join(again.Path, "a.go")) != "2" {
		t.Error("a later run of the request reads another version")
	}
	for _, ref := range []string{"v1", "release-1"} { // an older version can still be named
		if got := inRepo(t, snap.Path, "show", ref+":a.go"); got != "1" {
			t.Errorf("%s:a.go = %q", ref, got)
		}
	}
	if remotes := inRepo(t, snap.Path, "remote"); remotes != "" {
		t.Errorf("remotes = %q", remotes)
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		if err := os.WriteFile(filepath.Join(snap.Path, "a.go"), nil, 0o644); err == nil {
			t.Error("a file of the snapshot can be written")
		}
		if err := os.WriteFile(filepath.Join(snap.Path, "new.go"), nil, 0o644); err == nil {
			t.Error("a file can be added to the snapshot")
		}
	}
	if fresh := takeSnapshot(t, d, snapshotTask(t, "t3", "r2", repo, localDirectoryModeSnapshot)); readText(t, filepath.Join(fresh.Path, "a.go")) != "3" {
		t.Error("a new request does not read the current version")
	}
}

func TestSnapshotReportsUncommittedChanges(t *testing.T) {
	d := snapshotDaemon(t, nil)
	repo := sourceRepo(t, map[string]string{"a.go": "1"})
	write(t, repo, map[string]string{"a.go": "draft", "new.go": "draft"})
	inRepo(t, repo, "remote", "add", "origin", "https://example.com/shop.git")
	snap := takeSnapshot(t, d, snapshotTask(t, "t", "r", repo, localDirectoryModeSnapshot))
	if m := snap.Manifest; !slices.Equal(m.Uncommitted, []string{"a.go", "new.go"}) || !m.Remote || m.Head == "" {
		t.Errorf("manifest = %+v", m)
	}
	if readText(t, filepath.Join(snap.Path, "a.go")) != "1" {
		t.Error("the snapshot holds the uncommitted change")
	}
	if cfg := readText(t, filepath.Join(snap.Path, ".git", "config")); strings.Contains(cfg, "example.com") {
		t.Errorf("the copy names the remote: %s", cfg)
	}
}

func TestSnapshotListsSubmodulesAndLFSPointers(t *testing.T) {
	d := snapshotDaemon(t, nil)
	lib := sourceRepo(t, map[string]string{"l.go": "1"})
	repo := sourceRepo(t, map[string]string{"big.bin": "version https://git-lfs.github.com/spec/v1\noid sha256:0\nsize 9\n"})
	inRepo(t, repo, "submodule", "--quiet", "add", lib, "lib")
	commitAll(t, repo)
	snap := takeSnapshot(t, d, snapshotTask(t, "t", "r", repo, localDirectoryModeSnapshot))
	if got := snap.Manifest.Unreadable; !slices.Equal(got, []string{"lib (submodule)", "big.bin (Git LFS pointer)"}) {
		t.Errorf("unreadable = %q", got)
	}
}

func TestSnapshotOfAPlainFolderWaitsForAnInPlaceRun(t *testing.T) {
	waiting := make(chan struct{}, 1)
	d := snapshotDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/wait-local-directory") {
			waiting <- struct{}{}
		}
		_, _ = w.Write([]byte(`{"status":"dispatched"}`))
	})
	dir := t.TempDir()
	write(t, dir, map[string]string{"SRS.md": "half"})
	real, _ := filepath.EvalSymlinks(dir)
	release, err := d.localPathLocks.Acquire(t.Context(), real, "squad", "in-place", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan string, 1)
	go func() {
		_, snap, done, err := d.prepareProjectSnapshot(t.Context(), snapshotTask(t, "t", "r", dir, localDirectoryModeSnapshot), d.logger)
		defer done()
		if err != nil {
			got <- err.Error()
			return
		}
		raw, _ := os.ReadFile(filepath.Join(snap.Path, "SRS.md"))
		got <- string(raw)
	}()
	select {
	case <-waiting:
	case s := <-got:
		t.Fatalf("copied during the in-place run: %q", s)
	}
	write(t, dir, map[string]string{"SRS.md": "whole"})
	release()
	if s := <-got; s != "whole" {
		t.Errorf("copy holds %q", s)
	}
	if holder := d.localPathLocks.Holder(real); holder != "" {
		t.Errorf("the folder is still held by %s after the copy", holder)
	}
}

func TestSnapshotOverTheLimitNamesTheFolder(t *testing.T) {
	d := snapshotDaemon(t, nil)
	dir := t.TempDir()
	write(t, dir, map[string]string{"SRS.md": "x", "video/demo.mp4": strings.Repeat("x", 3<<20)})
	t.Setenv(snapshotMaxBytesEnv, "2097152")
	_, _, _, err := d.prepareProjectSnapshot(t.Context(), snapshotTask(t, "t", "r", dir, localDirectoryModeSnapshot), d.logger)
	if err == nil || !strings.Contains(err.Error(), "video (3 MiB)") || !strings.Contains(err.Error(), "2 MiB") || !strings.Contains(err.Error(), snapshotMaxBytesEnv) {
		t.Fatalf("error = %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(d.cfg.WorkspacesRoot, snapshotsDirName, "ws", "r", "*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestSnapshotSkipsSymlinksOutOfTheFolder(t *testing.T) {
	d := snapshotDaemon(t, nil)
	outside, dir := t.TempDir(), t.TempDir()
	write(t, outside, map[string]string{"secret.txt": "s"})
	write(t, dir, map[string]string{"docs/SRS.md": "srs"})
	for link, target := range map[string]string{"out": outside, "docs/again.md": filepath.Join(dir, "docs", "SRS.md")} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Skip("no right to make links here")
		}
	}
	snap := takeSnapshot(t, d, snapshotTask(t, "t", "r", dir, localDirectoryModeSnapshot))
	if _, err := os.Lstat(filepath.Join(snap.Path, "out")); !os.IsNotExist(err) {
		t.Errorf("the link out of the folder was copied: %v", err)
	}
	if got := snap.Manifest.Unreadable; !slices.Equal(got, []string{"out (link out of the folder)"}) {
		t.Errorf("unreadable = %q", got)
	}
	link, err := os.Readlink(filepath.Join(snap.Path, "docs", "again.md"))
	if err != nil || link != "SRS.md" {
		t.Errorf("the link inside the folder points at %q (%v), want the copy", link, err)
	}
}

func TestInterruptedSnapshotIsRebuilt(t *testing.T) {
	d := snapshotDaemon(t, nil)
	repo := sourceRepo(t, map[string]string{"a.go": "1"})
	parent := filepath.Join(d.cfg.WorkspacesRoot, snapshotsDirName, "ws", "r")
	write(t, parent, map[string]string{"res.tmp-1/tree/a.go": "ha", "res/tree/a.go": "ha"}) // no manifest: never finished
	snap := takeSnapshot(t, d, snapshotTask(t, "t", "r", repo, localDirectoryModeSnapshot))
	if readText(t, filepath.Join(snap.Path, "a.go")) != "1" {
		t.Error("the unfinished copy is used")
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 1 {
		t.Errorf("left behind: %v", entries)
	}
}

// The audit reads the daemon's manifest at the end of every task.
func TestSnapshotManifestIsTheOneTheAuditChecks(t *testing.T) {
	d := snapshotDaemon(t, nil)
	repo := sourceRepo(t, map[string]string{"product/a.go": "1", "b.go": "2"})
	snap := takeSnapshot(t, d, snapshotTask(t, "t", "r", filepath.Join(repo, "product"), localDirectoryModeSnapshot))
	if changed, err := (&sdlcaudit.Run{}).CheckSourceUntouched(snap.ManifestPath); err != nil || len(changed) > 0 {
		t.Fatalf("changed = %v, %v", changed, err)
	}
	if err := os.Chmod(filepath.Join(snap.Path, "a.go"), 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, snap.Path, map[string]string{"a.go": "x"})
	if changed, err := (&sdlcaudit.Run{}).CheckSourceUntouched(snap.ManifestPath); err != nil || !slices.Equal(changed, []string{"product/a.go"}) {
		t.Fatalf("changed = %v, %v", changed, err)
	}
}

func TestSnapshotOfAChatTurnGoesWithIt(t *testing.T) {
	d := snapshotDaemon(t, nil)
	repo := sourceRepo(t, map[string]string{"a.go": "1"})
	task, snap, release, err := d.prepareProjectSnapshot(t.Context(), snapshotTask(t, "chat-run", "", repo, localDirectoryModeSnapshot), d.logger)
	if err != nil {
		t.Fatal(err)
	}
	if raw := string(task.ProjectResources[0].ResourceRef); strings.Contains(raw, repo) || !strings.Contains(raw, filepath.Base(snap.Path)) {
		t.Errorf("the run is told where the original is: %s", raw)
	}
	release()
	release()
	if left, _ := filepath.Glob(filepath.Join(d.cfg.WorkspacesRoot, snapshotsDirName, "ws", "*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestSnapshotGC(t *testing.T) {
	status := map[string]string{"open": "in_progress", "done": "done", "done-in-use": "done", "cancelled": "cancelled"}
	d := snapshotDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/daemon/issues/"), "/gc-check")
		if status[key] == "" {
			http.Error(w, `{"error":"issue not found"}`, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": status[key], "updated_at": time.Now()})
	})
	repo := sourceRepo(t, map[string]string{"deep/a.go": "1"})
	root := filepath.Join(d.cfg.WorkspacesRoot, snapshotsDirName, "ws")
	for _, key := range []string{"open", "done", "done-in-use", "cancelled", "unknown-new", "unknown-old", "task-new", "task-old"} {
		_, _, release, err := d.prepareProjectSnapshot(t.Context(), snapshotTask(t, "t", key, repo, localDirectoryModeSnapshot), d.logger)
		if err != nil {
			t.Fatal(err)
		}
		if key == "done-in-use" {
			defer release()
		} else {
			release()
		}
		if strings.HasSuffix(key, "-old") {
			long := time.Now().Add(-snapshotOrphanTTL - time.Hour)
			if err := os.Chtimes(filepath.Join(root, key, "res"), long, long); err != nil {
				t.Fatal(err)
			}
		}
	}
	d.runGC(t.Context())
	left := []string{}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if want := []string{"done-in-use", "open", "task-new", "unknown-new"}; !slices.Equal(left, want) {
		t.Errorf("left = %v, want %v", left, want)
	}
	if readText(t, filepath.Join(repo, "deep", "a.go")) != "1" || inRepo(t, repo, "fsck") != "" {
		t.Error("removing a snapshot touched the source")
	}
}

func TestRunTaskReadsTheSnapshot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-script agent fixture is POSIX-only")
	}
	t.Setenv("HOME", t.TempDir())
	repo := sourceRepo(t, map[string]string{"a.go": "audited"})
	seen := filepath.Join(t.TempDir(), "seen.txt")
	agent := filepath.Join(t.TempDir(), "claude")
	writeTestExecutable(t, agent, []byte(`#!/bin/sh
{ pwd; cat project/a.go; echo; echo "$DELEGORA_PROJECT_SNAPSHOT"; echo "$DELEGORA_PROJECT_SNAPSHOT_MANIFEST"; } > "$SEEN"
echo draft > result.txt
IFS= read -r line
printf '%s\n' "$line" >> "$SEEN"
printf '%s\n' '{"type":"system","session_id":"s"}'
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"session_id":"s","result":"done"}'
`))
	base := snapshotDaemon(t, nil)
	cfg := base.cfg
	cfg.AgentTimeout, cfg.Agents = 5*time.Second, map[string]AgentEntry{"claude": {Path: agent}}
	d := &Daemon{client: base.client, logger: base.logger, localPathLocks: NewLocalPathLocker(),
		workspaces: map[string]*workspaceState{}, activeEnvRoots: map[string]int{}, cfg: cfg}
	task := snapshotTask(t, "task-one", "request", repo, localDirectoryModeSnapshot)
	task.IssueID, task.IssueIdentifier, task.RuntimeID, task.AgentID, task.AuthToken = "issue", "ABC-1", "rt", "agent", "mat_test"
	task.IsLeaderTask = true // a lead reads the copy too
	task.Agent = &AgentData{ID: "agent", Name: "auditor", CustomEnv: map[string]string{"SEEN": seen}}
	result, err := d.runTask(context.Background(), task, "claude", 0, d.logger)
	if err != nil || result.Status != "completed" || result.BranchName != "" {
		t.Fatalf("result = %+v, %v", result, err)
	}
	got := strings.Split(readText(t, seen), "\n")
	if got[0] != result.WorkDir || strings.HasPrefix(got[0], repo) || got[1] != "audited" {
		t.Fatalf("the agent worked in %q and read %q", got[0], got[1])
	}
	if st, err := os.Stat(filepath.Join(got[2], "a.go")); err != nil || st.IsDir() {
		t.Errorf("DELEGORA_PROJECT_SNAPSHOT = %q: %v", got[2], err)
	}
	if _, err := sdlcaudit.SnapshotRemote(got[3]); err != nil {
		t.Errorf("DELEGORA_PROJECT_SNAPSHOT_MANIFEST = %q: %v", got[3], err)
	}
	if prompt := got[4]; !strings.Contains(prompt, "read-only copy at `./project`") || strings.Contains(prompt, repo) {
		t.Errorf("prompt = %s", prompt)
	}
	if st := inRepo(t, repo, "status", "--porcelain"); st != "" {
		t.Errorf("the source changed: %s", st)
	}
}
