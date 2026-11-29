package service

import (
	"context"
	"testing"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/dbid"
)

func TestDelegatedSettleResolvesOnlyAppliedPrediction(t *testing.T) {
	pt := newPrincipalTest(t, true)
	ctx := context.Background()
	member, err := pt.q.GetMemberByUserAndWorkspace(ctx, db.GetMemberByUserAndWorkspaceParams{WorkspaceID: pt.ws, UserID: pt.owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	subject, prediction := dbid.NewV7(), dbid.NewV7()
	pt.Exec(t, `INSERT INTO principal_delegation (id,workspace_id,member_id,decision_kind,min_confidence) VALUES ($1,$2,$3,'inquiry',0.9)`, dbid.NewV7(), pt.ws, member.ID)
	pt.Exec(t, `INSERT INTO decision_prediction (id,workspace_id,member_id,subject_type,subject_id,decision_kind,predicted,confidence) VALUES ($1,$2,$3,'inquiry',$4,'inquiry','yes',0.95), ($5,$2,$6,'inquiry',$4,'inquiry','no',0.95)`, prediction, pt.ws, member.ID, subject, dbid.NewV7(), pt.other.ID)
	err = pt.pred().delegation().Settle(ctx, pt.ws, &DelegatedDecision{PredictionID: prediction}, "inquiry", subject, pt.owner.ID, "yes", AskInput{}, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if n := pt.Count(t, `SELECT count(*) FROM decision_prediction WHERE workspace_id=$1 AND id=$2 AND actual='yes' AND matched=true AND resolved_at IS NOT NULL AND applied_by_delegation`, pt.ws, prediction); n != 1 {
		t.Fatalf("applied prediction resolved rows = %d", n)
	}
	if n := pt.Count(t, `SELECT count(*) FROM decision_prediction WHERE workspace_id=$1 AND subject_id=$2 AND member_id=$3 AND actual IS NULL AND matched IS NULL AND resolved_at IS NULL`, pt.ws, subject, pt.other.ID); n != 1 {
		t.Fatalf("other member pending rows = %d", n)
	}
}

func TestProposalDecisionResolvesDecidersPrediction(t *testing.T) {
	d := newDecideEnv(t)
	proposal, pred := d.predicted(t, ProposalDecisionReject, "proposal:general", 0.95)
	other := dbid.NewV7()
	d.fx.Exec(t, `INSERT INTO decision_prediction (id,workspace_id,member_id,subject_type,subject_id,decision_kind,predicted,confidence) VALUES ($1,$2,$3,'proposal',$4,'proposal:general','approve',0.95)`, other, d.ws, d.policyEnv.member, proposal)
	if _, err := d.props.Decide(context.Background(), ProposalDecideParams{WorkspaceID: d.ws, ProposalID: proposal, DeciderID: d.owner, Decision: ProposalDecisionReject}); err != nil {
		t.Fatal(err)
	}
	if n := d.fx.Count(t, `SELECT count(*) FROM decision_prediction WHERE workspace_id=$1 AND id=$2 AND actual='reject' AND matched=true AND resolved_at IS NOT NULL`, d.ws, pred.ID); n != 1 {
		t.Fatalf("decider resolved predictions = %d", n)
	}
	if n := d.fx.Count(t, `SELECT count(*) FROM decision_prediction WHERE workspace_id=$1 AND id=$2 AND actual IS NULL AND matched IS NULL AND resolved_at IS NULL`, d.ws, other); n != 1 {
		t.Fatalf("other member pending predictions = %d", n)
	}
}
