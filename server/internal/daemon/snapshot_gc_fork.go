package daemon

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// snapshotOrphanTTL removes a snapshot whose request the server no longer knows, or that
// belongs to no request, this long after its last use.
const snapshotOrphanTTL = 14 * 24 * time.Hour

// gcSnapshots removes the snapshots of closed requests and the ones nobody asks for. One
// that a run still reads stays.
func (d *Daemon) gcSnapshots(ctx context.Context) {
	keys, _ := filepath.Glob(filepath.Join(d.cfg.WorkspacesRoot, snapshotsDirName, "*", "*"))
	for _, keyDir := range keys {
		if ctx.Err() != nil {
			return
		}
		if !d.snapshotExpired(ctx, keyDir) {
			continue
		}
		freed, err := removeUnusedSnapshots(ctx, keyDir)
		if err != nil {
			d.logger.Warn("gc: remove project snapshot failed", "path", keyDir, "error", err)
		} else if freed {
			d.logger.Info("gc: project snapshot removed", "path", keyDir)
		}
	}
}

func (d *Daemon) snapshotExpired(ctx context.Context, keyDir string) bool {
	lastUse := time.Time{}
	entries, err := os.ReadDir(keyDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.ModTime().After(lastUse) {
			lastUse = info.ModTime()
		}
	}
	old := time.Since(lastUse) > snapshotOrphanTTL
	key := filepath.Base(keyDir)
	if strings.HasPrefix(key, "task-") {
		return old
	}
	status, err := d.client.GetIssueGCCheck(ctx, key)
	if err != nil {
		return old && isAccessNotFound(err)
	}
	terminal, _ := issueGCLifecycle(IssueGCCheckResult{Found: true, Status: status.Status, Category: status.Category})
	return terminal
}

// removeUnusedSnapshots removes the copies of one request that no run reads, each while
// holding its turn: a run that starts now waits and makes a new one.
func removeUnusedSnapshots(ctx context.Context, keyDir string) (freed bool, err error) {
	entries, err := os.ReadDir(keyDir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		name, _, _ := strings.Cut(e.Name(), ".tmp-")
		use, err := lockSnapshot(ctx, filepath.Join(keyDir, name))
		if err != nil {
			return freed, err
		}
		if !use.inUse() {
			err = removeSnapshot(filepath.Join(keyDir, e.Name()))
			freed = freed || err == nil
		}
		<-use.turn
		if err != nil {
			return freed, err
		}
	}
	_ = os.Remove(keyDir) // only when empty
	return freed, nil
}
