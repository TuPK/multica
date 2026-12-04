package handler

import (
	"net/http"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/testutil"
)

// A principal routine task (a decision prediction or profile learning) links to no
// issue, chat, autopilot or doc. The daemon must still be able to start it, so the
// workspace it carries in its context has to resolve.
func TestStartTask_PrincipalRoutineTaskStartsWithItsContextWorkspace(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := dbfx.Runtime(t, "principal routine runtime "+time.Now().Format(time.RFC3339Nano))
	agentID := dbfx.Agent(t, "principal routine agent "+time.Now().Format(time.RFC3339Nano), runtimeID)
	dispatchedAt := time.Now().UTC().Truncate(time.Microsecond)

	taskID := dbfx.Task(t, agentID, testutil.Cols{
		"runtime_id": runtimeID, "status": "dispatched", "dispatched_at": dispatchedAt,
		"context": `{"kind":"principal_prediction","workspace_id":"` + testWorkspaceID + `"}`,
	})
	req := withURLParam(newOwnerDaemonRequest(http.MethodPost, "/start", map[string]any{
		"runtime_id": runtimeID, "dispatched_at": dispatchedAt.Format(time.RFC3339Nano),
	}), "taskId", taskID)
	testutil.Call(t, testHandler.StartTask, req).Want(http.StatusOK)
}

// A row that exists but whose workspace cannot be resolved is not a deleted task:
// the daemon must not read it as a kill signal, so it is a server error, not a 404.
func TestStartTask_UnresolvableScopeIsNotReportedAsMissing(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	runtimeID := dbfx.Runtime(t, "unresolvable scope runtime "+time.Now().Format(time.RFC3339Nano))
	agentID := dbfx.Agent(t, "unresolvable scope agent "+time.Now().Format(time.RFC3339Nano), runtimeID)
	dispatchedAt := time.Now().UTC().Truncate(time.Microsecond)

	taskID := dbfx.Task(t, agentID, testutil.Cols{
		"runtime_id": runtimeID, "status": "dispatched", "dispatched_at": dispatchedAt,
		"context": `{"kind":"unknown_routine"}`,
	})
	req := withURLParam(newOwnerDaemonRequest(http.MethodPost, "/start", map[string]any{
		"runtime_id": runtimeID, "dispatched_at": dispatchedAt.Format(time.RFC3339Nano),
	}), "taskId", taskID)
	testutil.Call(t, testHandler.StartTask, req).Want(http.StatusInternalServerError)
}
