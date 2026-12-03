package handler

import (
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
)

// A run that is only queued does not hold a closed task open. The task's verdict
// is in when it closes; a run queued afterwards (a squad leader's wake-up on the
// closed child, say) waits for its agent's slot and may wait for hours, and it must
// not keep the request on the step. A run that has started still holds the task.
func TestAdvance_RunQueuedAfterCloseDoesNotHoldStep(t *testing.T) {
	f := newTradeFlowFixture(t)
	request := f.newRequest(t)
	f.plan(t, request, nil)
	docs := tasksAt(t, request, "collect", 0)["docs"]

	finishTask(t, docs, f.Agents.Docs, "")
	runtimeID := ""
	dbfx.QueryRow(t, `SELECT runtime_id::text FROM agent WHERE id = $1`, f.Agents.Customs).Scan(&runtimeID)
	dbfx.Task(t, f.Agents.Customs, testutil.Cols{"runtime_id": runtimeID, "issue_id": docs, "status": "queued"})

	if resp := advance(t, request); resp.State.Step != "draft" {
		t.Fatalf("with a run queued on its closed task the request is at %q, want draft", resp.State.Step)
	}
}
