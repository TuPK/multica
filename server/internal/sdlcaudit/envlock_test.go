//go:build !windows

package sdlcaudit

import (
	"context"
	"testing"
	"time"
)

func TestEnvironmentLockSerializesTwoRuns(t *testing.T) {
	r := emptyRun(t)
	a := started(t, r, RunSpec{Host: "shop.test:80", Command: shell("sleep 0.6")})
	b := started(t, r, RunSpec{Host: "SHOP.test:80", Command: shell("sleep 0.1")})
	x, y := waited(t, r, a), waited(t, r, b)
	if x.StartedAt.After(y.StartedAt) {
		x, y = y, x
	}
	if y.StartedAt.Before(x.EndedAt.Add(-50 * time.Millisecond)) {
		t.Errorf("%v-%v overlaps %v-%v", x.StartedAt, x.EndedAt, y.StartedAt, y.EndedAt)
	}
}

func TestEnvironmentLockIsFreedWhenTheHolderDies(t *testing.T) {
	r := emptyRun(t)
	file := t.TempDir() + "/pid"
	id := started(t, r, RunSpec{Host: "shop.test:80", Command: shell("echo $PPID > " + file + "; sleep 60")})
	killAndWait(t, childPID(t, file))
	if res := waited(t, r, started(t, r, RunSpec{Host: "shop.test:80", Command: shell("true")})); res.Status != RunDone {
		t.Errorf("%+v", res)
	}
	if res := waited(t, r, id); res.Status != RunAborted {
		t.Errorf("%+v", res)
	}
}

func TestDifferentHostsDoNotWait(t *testing.T) {
	home := t.TempDir()
	release, _, err := LockEnvironment(t.Context(), home, "a:80")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	other, waited, err := LockEnvironment(ctx, home, "b:80")
	if err != nil || waited > 100*time.Millisecond {
		t.Fatal(waited, err)
	}
	other()
	if _, _, err := LockEnvironment(ctx, home, "a:80"); err == nil {
		t.Error("two holders of one environment")
	}
}
