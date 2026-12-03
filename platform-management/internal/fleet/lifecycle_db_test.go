package fleet

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/internal/testdb"
)

// Database tests of the lifecycle's store methods and of the queue reader:
// skipped unless PLATFORM_TEST_DATABASE_URL names a *_test database.

func TestStoreLifecycleQueries(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	s := f.store

	owner, ok, err := s.WorkspaceOwner(ctx, f.ws)
	if err != nil || !ok || owner != f.owner {
		t.Fatalf("WorkspaceOwner = %q %v %v, want the owner", owner, ok, err)
	}
	if _, ok, _ := s.WorkspaceOwner(ctx, "00000000-0000-0000-0000-00000000dead"); ok {
		t.Fatal("a workspace that does not exist has an owner")
	}

	before, err := s.CountActiveNodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := NewInstanceID()
	n, created, err := s.CreateNode(ctx, f.ws, f.owner, id, "")
	if err != nil || !created {
		t.Fatalf("CreateNode: %v %v", created, err)
	}
	if after, _ := s.CountActiveNodes(ctx); after != before+1 {
		t.Fatalf("active nodes = %d, want %d (pending counts)", after, before+1)
	}
	if _, err := s.SetStatus(ctx, n.ID, StatusStopped); err != nil {
		t.Fatal(err)
	}
	if after, _ := s.CountActiveNodes(ctx); after != before {
		t.Fatalf("active nodes = %d, want %d (stopped does not count)", after, before)
	}

	if _, ok, _ := s.TokenExpiry(ctx, n.ID); ok {
		t.Fatal("a node without tokens has an expiry")
	}
	soon, later := time.Now().Add(time.Hour).Truncate(time.Second), time.Now().Add(48*time.Hour).Truncate(time.Second)
	if _, err := s.IssueToken(ctx, n.ID, soon); err != nil {
		t.Fatal(err)
	}
	if _, err := s.IssueToken(ctx, n.ID, later); err != nil {
		t.Fatal(err)
	}
	if exp, ok, _ := s.TokenExpiry(ctx, n.ID); !ok || !exp.Equal(later) {
		t.Fatalf("expiry = %v %v, want %v", exp, ok, later)
	}
	if err := s.RevokeTokens(ctx, n.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.TokenExpiry(ctx, n.ID); ok {
		t.Fatal("revoked tokens still give an expiry")
	}

	at := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	if err := s.TouchNode(ctx, n.ID, at); err != nil {
		t.Fatal(err)
	}
	all, err := s.ListAllNodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got *Node
	for i := range all {
		if all[i].ID == n.ID {
			got = &all[i]
		}
	}
	if got == nil || !got.LastActiveAt.Equal(at) || got.Status != StatusStopped {
		t.Fatalf("listed node = %+v, want last active %v and stopped", got, at)
	}
}

func TestPGQueueReadsWorkAndCannotWrite(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	f := newFixture(t)
	var agent string
	if err := f.pool.QueryRow(ctx, `INSERT INTO agent (workspace_id, name, runtime_mode) VALUES ($1, 'queue test', 'local') RETURNING id::text`, f.ws).Scan(&agent); err != nil {
		t.Skipf("cannot insert an agent in this schema: %v", err)
	}
	var runtime string
	if err := f.pool.QueryRow(ctx, `INSERT INTO agent_runtime (workspace_id, name, runtime_mode, provider) VALUES ($1, 'queue test', 'local', 'claude') RETURNING id::text`, f.ws).Scan(&runtime); err != nil {
		t.Skipf("cannot insert a runtime in this schema: %v", err)
	}
	t.Cleanup(func() {
		pool.Exec(context.Background(), `DELETE FROM agent_task_queue WHERE agent_id = $1`, agent)
		pool.Exec(context.Background(), `DELETE FROM agent WHERE id = $1`, agent)
		pool.Exec(context.Background(), `DELETE FROM agent_runtime WHERE id = $1`, runtime)
	})
	insert := func(status string, completed bool) {
		t.Helper()
		q := `INSERT INTO agent_task_queue (agent_id, status, runtime_id) VALUES ($1, $2, $3)`
		if completed {
			q = `INSERT INTO agent_task_queue (agent_id, status, runtime_id, completed_at) VALUES ($1, $2, $3, now())`
		}
		if _, err := pool.Exec(ctx, q, agent, status, runtime); err != nil {
			t.Fatalf("insert task: %v", err)
		}
	}
	insert("queued", false)
	insert("queued", false)
	insert("running", false)
	insert("dispatched", false)
	insert("completed", true)
	insert("cancelled", false)

	q, err := NewPGQueue(ctx, os.Getenv("PLATFORM_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	got, err := q.Work(ctx, []string{f.ws, "00000000-0000-0000-0000-00000000dead"})
	if err != nil {
		t.Fatal(err)
	}
	w := got[f.ws]
	if w.Queued != 2 || w.Running != 2 || w.LastActivity.IsZero() || w.LastActivity.Before(time.Now().Add(-time.Minute)) {
		t.Fatalf("work = %+v, want 2 queued, 2 running and recent activity", w)
	}
	if _, ok := got["00000000-0000-0000-0000-00000000dead"]; ok {
		t.Fatal("work for a workspace without tasks")
	}
	// The reader's connections refuse writes.
	if _, err := q.pool.Exec(ctx, `UPDATE agent_task_queue SET status = 'failed' WHERE agent_id = $1`, agent); err == nil {
		t.Fatal("the queue reader's connection accepted a write")
	}
	var queued int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM agent_task_queue WHERE agent_id = $1 AND status = 'queued'`, agent).Scan(&queued); err != nil || queued != 2 {
		t.Fatalf("queued rows = %d %v after the write attempt, want 2", queued, err)
	}
}
