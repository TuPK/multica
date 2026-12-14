package service

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/events"
	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// A deferred retry that outlives its runtime binding must follow the agent. The
// agent can move to another runtime while the retry waits for its fire_at, and
// the row keeps the runtime it was created on. Promotion used to key on that
// stale runtime: the old daemon promoted the row to queued, and no claim could
// match it because the claim fence requires agent.runtime_id = task.runtime_id.
// Promotion now keys on the agent's current runtime and re-stamps the row.
func TestDeferredRetryPromotesOnAgentsCurrentRuntime(t *testing.T) {
	ctx := context.Background()
	fixture := newRuntimeClaimAccessFixture(t, "public", true, true, "deferred")
	q := db.New(fixture.pool)
	oldRuntimeID := fixture.runtimeID
	agentID := fixture.agentID

	if _, err := fixture.pool.Exec(ctx,
		`UPDATE agent_task_queue SET fire_at = now() - interval '1 minute' WHERE id = $1`, fixture.taskID,
	); err != nil {
		t.Fatalf("make retry due: %v", err)
	}

	var workspaceID, ownerID pgtype.UUID
	if err := fixture.pool.QueryRow(ctx,
		`SELECT workspace_id, owner_id FROM agent WHERE id = $1`, agentID,
	).Scan(&workspaceID, &ownerID); err != nil {
		t.Fatalf("read agent: %v", err)
	}
	fx := testutil.New(fixture.pool, util.UUIDToString(workspaceID), util.UUIDToString(ownerID))
	newRuntimeID := util.MustParseUUID(fx.Runtime(t, "moved-runtime", testutil.Cols{"visibility": "public"}))

	// Move the agent without re-stamping the deferred row, the state that
	// produced the stranded retries.
	if _, err := fixture.pool.Exec(ctx,
		`UPDATE agent SET runtime_id = $2 WHERE id = $1`, agentID, newRuntimeID,
	); err != nil {
		t.Fatalf("rebind agent: %v", err)
	}

	svc := NewTaskService(q, fixture.pool, nil, events.New())
	if err := svc.PromoteDueDeferredTasksForRuntime(ctx, oldRuntimeID); err != nil {
		t.Fatalf("promote on old runtime: %v", err)
	}
	assertRetryRuntimeAndStatus(t, fixture, "deferred", oldRuntimeID)

	if err := svc.PromoteDueDeferredTasksForRuntime(ctx, newRuntimeID); err != nil {
		t.Fatalf("promote on new runtime: %v", err)
	}
	assertRetryRuntimeAndStatus(t, fixture, "queued", newRuntimeID)

	claimed, err := svc.claimTask(ctx, agentID, newRuntimeID, claimScope{claimPath: claimPathRuntime})
	if err != nil {
		t.Fatalf("claim on new runtime: %v", err)
	}
	if claimed == nil || util.UUIDToString(claimed.ID) != fixture.taskID {
		t.Fatalf("claimed %+v, want the moved retry %s", claimed, fixture.taskID)
	}
}

// assertRetryRuntimeAndStatus checks the retry row's status and runtime after a
// promotion pass.
func assertRetryRuntimeAndStatus(t *testing.T, fixture runtimeClaimAccessFixture, wantStatus string, wantRuntime pgtype.UUID) {
	t.Helper()
	var status string
	var runtimeID pgtype.UUID
	if err := fixture.pool.QueryRow(context.Background(),
		`SELECT status, runtime_id FROM agent_task_queue WHERE id = $1`, fixture.taskID,
	).Scan(&status, &runtimeID); err != nil {
		t.Fatalf("read retry: %v", err)
	}
	if status != wantStatus {
		t.Fatalf("status = %q, want %q", status, wantStatus)
	}
	if runtimeID != wantRuntime {
		t.Fatalf("runtime_id = %s, want %s", util.UUIDToString(runtimeID), util.UUIDToString(wantRuntime))
	}
}
