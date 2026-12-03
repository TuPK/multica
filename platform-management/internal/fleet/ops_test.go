package fleet

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Operator actions on one machine, on the in-memory store and the scripted driver.

func TestStopNodeStopsAndKeepsTheMachine(t *testing.T) {
	r := newRig(5)
	now := r.clock.Now()
	n := r.store.seed("ws-a", StatusRunning, now, now.Add(700*time.Hour))

	got, err := r.svc.StopNode(context.Background(), n.ID)
	if err != nil {
		t.Fatalf("StopNode: %v", err)
	}
	if got.ID != n.ID || got.Status != StatusStopped {
		t.Fatalf("StopNode returned %+v, want the stopped node", got)
	}
	if c := r.drv.count("stop"); c != 1 {
		t.Fatalf("driver Stop calls = %d, want 1", c)
	}
	if c := r.drv.count("remove"); c != 0 {
		t.Fatalf("a stop removed the machine")
	}
	if s := r.store.status("ws-a"); s != StatusStopped {
		t.Fatalf("status = %s, want stopped", s)
	}
}

func TestStopNodeRefusesAStoppedOrRemovedMachine(t *testing.T) {
	r := newRig(5)
	now := r.clock.Now()
	a := r.store.seed("ws-a", StatusStopped, now, now.Add(time.Hour))
	b := r.store.seed("ws-b", StatusTerminating, now, now.Add(time.Hour))
	for _, id := range []string{a.ID, b.ID} {
		if _, err := r.svc.StopNode(context.Background(), id); !errors.Is(err, ErrNodeState) {
			t.Errorf("StopNode(%s) = %v, want ErrNodeState", id, err)
		}
	}
	if _, err := r.svc.StopNode(context.Background(), "no-such-node"); !errors.Is(err, ErrNoSuchNode) {
		t.Errorf("StopNode of an unknown id = %v, want ErrNoSuchNode", err)
	}
	if c := r.drv.count("stop"); c != 0 {
		t.Fatalf("a refused stop reached the driver (%d calls)", c)
	}
}

func TestRemoveNodeRevokesTokensKeepsDataAndDeletesTheRecord(t *testing.T) {
	r := newRig(5)
	now := r.clock.Now()
	n := r.store.seed("ws-a", StatusRunning, now, now.Add(700*time.Hour))

	if _, err := r.svc.RemoveNode(context.Background(), n.ID); err != nil {
		t.Fatalf("RemoveNode: %v", err)
	}
	if c := r.drv.count("remove keep=true"); c != 1 {
		t.Fatalf("driver Remove(keepData=true) calls = %d, want 1; calls %v", c, r.drv.calls)
	}
	if _, found, _ := r.store.NodeByID(context.Background(), n.ID); found {
		t.Fatal("the node record is still there")
	}
	if live := r.store.liveTokens(n.ID); live != 0 {
		t.Fatalf("live tokens = %d, want 0", live)
	}
	if _, err := r.svc.RemoveNode(context.Background(), n.ID); !errors.Is(err, ErrNoSuchNode) {
		t.Fatalf("second RemoveNode = %v, want ErrNoSuchNode", err)
	}
}
