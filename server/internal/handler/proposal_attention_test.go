package handler

import (
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
)

// filingAsLeader files one proposal for the fixture squad and returns the
// response: the caller checks the status.
func (fx proposalTestFixture) filingAsLeader(t *testing.T, name string) *testutil.Response {
	t.Helper()
	req := asAgent(newRequest("POST", "/api/proposals", proposalBody(fx.SquadID, fx.title(name), nil)), fx.LeaderID, fx.LeaderTaskID)
	return testutil.Call(t, testHandler.CreateProposal, req)
}

// Recomputing again with the same decisions writes the same caps.
func TestRecomputeSquadAttention_IsIdempotent(t *testing.T) {
	e := newDigestEnv(t)
	squad := e.squad(t, "Idempotent squad")
	seedDecisions(t, e.WorkspaceID, squad, "rejected", 5)
	recomputeAttention(t)
	first := getAttention(t, e.WorkspaceID, squad)
	recomputeAttention(t)
	second := getAttention(t, e.WorkspaceID, squad)
	if first.PendingCap != second.PendingCap || first.WeeklyCap != second.WeeklyCap || first.SampleSize != second.SampleSize || first.Reason != second.Reason {
		t.Fatalf("second recompute changed the caps: %+v then %+v", first, second)
	}
}
