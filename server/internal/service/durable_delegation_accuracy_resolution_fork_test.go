package service

import (
	"context"
	"testing"

	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util"
	"github.com/multica-ai/multica/server/pkg/dbid"
)

func TestResolvingPredictionReviewsDelegationAccuracy(t *testing.T) {
	dt := newDelegationTest(t)
	ctx := context.Background()
	const kind = "proposal:hire"
	dt.seedResolved(t, kind, 100, trueN(20))
	if err := dt.del().Enable(ctx, dt.owner, dt.ws, dt.owner.ID, kind, 0.9); err != nil {
		t.Fatalf("enable delegation: %v", err)
	}
	dt.seedResolved(t, kind, 1, falseN(10))
	subject := dbid.NewV7()
	dt.Insert(t, "decision_prediction", testutil.Cols{
		"workspace_id": dt.WorkspaceID, "member_id": util.UUIDToString(dt.owner.ID),
		"subject_type": "proposal", "subject_id": util.UUIDToString(subject),
		"decision_kind": kind, "predicted": "approve", "confidence": 0.9,
	})
	if err := dt.pred().Resolve(ctx, dt.ws, dt.owner.ID, "proposal", subject, "reject"); err != nil {
		t.Fatalf("resolve prediction: %v", err)
	}
	if n := dt.Count(t, `SELECT COUNT(*) FROM principal_delegation WHERE workspace_id = $1 AND member_id = $2 AND decision_kind = $3 AND disabled_at IS NULL`, dt.WorkspaceID, dt.owner.ID, kind); n != 0 {
		t.Fatalf("delegation remains active after accuracy fell below 80%%")
	}
}

// A delegated decision is copied from its prediction, so it always matches. Counting it would let the
// delegation certify its own accuracy, so the accuracy window holds only the person's own decisions.
func TestDelegatedPredictionsDoNotCountTowardAccuracy(t *testing.T) {
	dt := newDelegationTest(t)
	ctx := context.Background()
	const kind = "proposal:hire"
	dt.seedResolved(t, kind, 100, trueN(20))
	subject := dbid.NewV7()
	dt.Insert(t, "decision_prediction", testutil.Cols{
		"workspace_id": dt.WorkspaceID, "member_id": util.UUIDToString(dt.owner.ID),
		"subject_type": "proposal", "subject_id": util.UUIDToString(subject),
		"decision_kind": kind, "predicted": "approve", "confidence": 0.9,
	})
	dt.Exec(t, `UPDATE decision_prediction SET applied_by_delegation = true, actual = predicted, matched = true, resolved_at = now()
		WHERE workspace_id = $1 AND subject_id = $2`, dt.ws, subject)
	matched, n, _, err := dt.pred().Accuracy(ctx, dt.ws, dt.owner.ID, kind)
	if err != nil {
		t.Fatalf("accuracy: %v", err)
	}
	if n != 20 || matched != 20 {
		t.Fatalf("accuracy counts a delegated decision: %d of %d matched, want 20 of 20", matched, n)
	}
}
