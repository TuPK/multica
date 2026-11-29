package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/featureflags"
	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/dbid"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

type rejectGovernanceTx struct{ pgx.Tx }

type failedGovernanceRow struct{}

func (failedGovernanceRow) Scan(...any) error { return errors.New("injected governance failure") }
func (t rejectGovernanceTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, "INSERT INTO governance_event") {
		return failedGovernanceRow{}
	}
	return t.Tx.QueryRow(ctx, sql, args...)
}

type rejectGovernanceStarter struct{ TxStarter }

func (s rejectGovernanceStarter) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return rejectGovernanceTx{tx}, nil
}

func reviewIntent(t *testing.T, pt principalTest, state, source string) (pgtype.UUID, pgtype.UUID) {
	t.Helper()
	id := dbid.NewV7()
	pt.Exec(t, `INSERT INTO effect_intent (id, workspace_id, source, target, effect_class, reversibility, call, call_sha256, preview, state, expires_at) VALUES ($1,$2,$3,'tool','write','reversible','{}','hash','{}',$4,now()+interval '1 day')`, id, pt.ws, source, state)
	pred := dbid.NewV7()
	pt.Exec(t, `INSERT INTO decision_prediction (id, workspace_id, member_id, subject_type, subject_id, decision_kind, predicted, confidence, applied_by_delegation, resolved_at) VALUES ($1,$2,$3,'effect_intent',$4,'effect:write','approve',0.95,true,now())`, pred, pt.ws, pt.owner.ID, id)
	return id, pred
}

func TestDelegationRevertRejectsUnexecutedIntents(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.Cleanup(t, `DELETE FROM effect_intent WHERE workspace_id = $1`, pt.WorkspaceID)
	for _, tc := range []struct{ state, source string }{{"approved", "declared"}, {"approved", "connected_app"}, {"rejected", "connected_app"}, {"failed", "connected_app"}, {"withdrawn", "connected_app"}, {"expired", "connected_app"}} {
		t.Run(tc.source+"_"+tc.state, func(t *testing.T) {
			_, pred := reviewIntent(t, pt, tc.state, tc.source)
			s := &DelegationService{Queries: pt.q, TxStarter: pt.Pool}
			if err := s.OnReverted(context.Background(), pt.ws, pt.owner, pred); !errors.Is(err, ErrDelegationNotUndoable) {
				t.Fatalf("revert = %v, want not undoable", err)
			}
			if n := pt.Count(t, `SELECT count(*) FROM governance_event WHERE workspace_id=$1 AND kind='principal_delegation_reverted' AND subject_id=$2`, pt.ws, pred); n != 0 {
				t.Fatalf("revert events = %d", n)
			}
		})
	}
}

func TestDelegationUndoGovernanceFailureKeepsClaim(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.Cleanup(t, `DELETE FROM effect_intent WHERE workspace_id = $1`, pt.WorkspaceID)
	pt.Cleanup(t, `DELETE FROM effect_event WHERE workspace_id = $1`, pt.WorkspaceID)
	id, pred := reviewIntent(t, pt, "executed", "connected_app")
	ev := dbid.NewV7()
	pt.Exec(t, `INSERT INTO effect_event (id,workspace_id,member_id,source,target,effect_class,reversibility,decision,status,summary,intent_id,undo,undo_until) VALUES ($1,$2,$3,'connected_app','tool','write','reversible','allow','executed','test',$4,'{"tool":"inverse","args":{}}',now()+interval '1 day')`, ev, pt.ws, pt.owner.ID, id)
	undo := &fakeUndoExecutor{}
	s := &DelegationService{Queries: pt.q, TxStarter: rejectGovernanceStarter{pt.Pool}, AppsUndo: undo}
	if err := s.OnReverted(context.Background(), pt.ws, pt.owner, pred); err == nil {
		t.Fatal("expected governance failure")
	}
	if n := pt.Count(t, `SELECT count(*) FROM effect_event WHERE id=$1 AND workspace_id=$2 AND status='undoing'`, ev, pt.ws); n != 1 {
		t.Fatal("undo claim not preserved")
	}
	s.TxStarter = pt.Pool
	if err := s.OnReverted(context.Background(), pt.ws, pt.owner, pred); !errors.Is(err, ErrDelegationUndoInProgress) {
		t.Fatalf("retry = %v", err)
	}
	if len(undo.calls) != 1 {
		t.Fatalf("provider calls = %d", len(undo.calls))
	}
	if n := pt.Count(t, `SELECT count(*) FROM governance_event WHERE workspace_id=$1 AND subject_id=$2 AND kind='principal_delegation_reverted'`, pt.ws, pred); n != 0 {
		t.Fatalf("events = %d", n)
	}
}

func TestRecentDelegatedDecisionsOrderByApplication(t *testing.T) {
	pt := newPrincipalTest(t, true)
	early := dbid.NewV7()
	for i := 0; i < 21; i++ {
		id := dbid.NewV7()
		created := time.Now().Add(-time.Duration(i) * time.Hour)
		resolved := time.Now().Add(-time.Duration(i) * time.Minute)
		if i == 20 {
			id = early
			resolved = time.Now().Add(-24 * time.Hour)
		}
		pt.Insert(t, "decision_prediction", testutil.Cols{"id": util.UUIDToString(id), "workspace_id": pt.WorkspaceID, "member_id": util.UUIDToString(pt.owner.ID), "subject_type": "proposal", "subject_id": util.UUIDToString(dbid.NewV7()), "decision_kind": "proposal:review_order", "predicted": "approve", "confidence": 0.9, "applied_by_delegation": true, "created_at": created, "resolved_at": resolved})
	}
	pt.Exec(t, `UPDATE decision_prediction SET applied_by_delegation=false WHERE id=$1 AND workspace_id=$2`, early, pt.ws)
	if n, err := pt.q.MarkPredictionAppliedByDelegation(context.Background(), db.MarkPredictionAppliedByDelegationParams{ID: early, WorkspaceID: pt.ws}); err != nil || n != 1 {
		t.Fatalf("mark applied: rows=%d err=%v", n, err)
	}
	ids, err := pt.q.ListRecentDelegatedPredictionIDs(context.Background(), db.ListRecentDelegatedPredictionIDsParams{WorkspaceID: pt.ws, MemberID: pt.owner.ID, DecisionKind: "proposal:review_order"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 20 || ids[0] != early {
		t.Fatal(fmt.Sprintf("recent decisions = %v, want early-created first", ids))
	}
}

func TestDelegationReviewApprovedProposalCannotRevert(t *testing.T) {
	d := newDecideEnv(t)
	pred := d.delegatedApproval(t)
	err := d.props.Principal.delegation().OnReverted(context.Background(), d.ws, PrincipalActor{Type: GovernanceActorMember, ID: d.member}, pred.ID)
	if !errors.Is(err, ErrDelegationNotReversible) {
		t.Fatalf("revert = %v", err)
	}
	if n := d.fx.Count(t, `SELECT count(*) FROM governance_event WHERE workspace_id=$1 AND kind='principal_delegation_reverted' AND subject_id=$2`, d.ws, pred.ID); n != 0 {
		t.Fatalf("revert events = %d", n)
	}
}

func TestDelegationReviewExpiredUndoDoesNotCallProvider(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.Cleanup(t, `DELETE FROM effect_intent WHERE workspace_id=$1`, pt.WorkspaceID)
	pt.Cleanup(t, `DELETE FROM effect_event WHERE workspace_id=$1`, pt.WorkspaceID)
	id, pred := reviewIntent(t, pt, "executed", "connected_app")
	pt.Exec(t, `INSERT INTO effect_event (id,workspace_id,member_id,source,target,effect_class,reversibility,decision,status,summary,intent_id,undo,undo_until) VALUES ($1,$2,$3,'connected_app','tool','write','reversible','allow','executed','test',$4,'{"tool":"inverse","args":{}}',now()-interval '1 second')`, dbid.NewV7(), pt.ws, pt.owner.ID, id)
	undo := &fakeUndoExecutor{}
	s := &DelegationService{Queries: pt.q, TxStarter: pt.Pool, AppsUndo: undo}
	if err := s.OnReverted(context.Background(), pt.ws, pt.owner, pred); !errors.Is(err, ErrDelegationUndoWindowClosed) {
		t.Fatalf("revert = %v", err)
	}
	if len(undo.calls) != 0 {
		t.Fatalf("provider calls = %d", len(undo.calls))
	}
	if n := pt.Count(t, `SELECT count(*) FROM governance_event WHERE workspace_id=$1 AND subject_id=$2 AND kind='principal_delegation_reverted'`, pt.ws, pred); n != 0 {
		t.Fatalf("events = %d", n)
	}
}

func TestDelegationReviewRetryDisablesAfterCommittedRevert(t *testing.T) {
	dt := newDelegationTest(t)
	ctx := context.Background()
	kind := "review_retry"
	dt.Exec(t, `INSERT INTO principal_delegation (id,workspace_id,member_id,decision_kind,min_confidence) VALUES ($1,$2,$3,$4,0.9)`, dbid.NewV7(), dt.ws, dt.owner.ID, kind)
	for i := 0; i < 2; i++ {
		pred := dbid.NewV7()
		dt.Exec(t, `INSERT INTO decision_prediction (id,workspace_id,member_id,subject_type,subject_id,decision_kind,predicted,confidence,applied_by_delegation,resolved_at) VALUES ($1,$2,$3,'inquiry',$4,$5,'yes',0.95,true,now())`, pred, dt.ws, dt.owner.ID, dbid.NewV7(), kind)
		if err := dt.del().logEvent(ctx, dt.ws, dt.owner.ID, GovernanceKindPrincipalDelegationRevert, "decision_prediction", pred, map[string]any{}); err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			if err := dt.del().OnReverted(ctx, dt.ws, dt.owner, pred); err != nil {
				t.Fatal(err)
			}
		}
	}
	if n := dt.Count(t, `SELECT count(*) FROM principal_delegation WHERE workspace_id=$1 AND member_id=$2 AND decision_kind=$3 AND disabled_at IS NULL`, dt.ws, dt.owner.ID, kind); n != 0 {
		t.Fatalf("active delegations = %d", n)
	}
}

func TestDelegationReviewOutcomeUrgentAndMultipleCriteria(t *testing.T) {
	for _, tc := range []struct {
		name     string
		urgent   bool
		criteria int
		want     int
	}{{"urgent", true, 1, 0}, {"multiple", false, 2, 0}, {"single", false, 1, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			vf := newVerificationFixture(t)
			provider := featureflag.NewStaticProvider()
			provider.Set(featureflags.DurablePrincipal, featureflag.Rule{Default: true})
			provider.Set(featureflags.DurableOutcomes, featureflag.Rule{Default: true})
			vf.checks.Flags = featureflag.NewService(provider)
			ctx := context.Background()
			issue := vf.doneIssue(t, vf.doer)
			if tc.urgent {
				vf.Exec(t, `UPDATE issue SET priority='urgent' WHERE id=$1 AND workspace_id=$2`, issue, vf.ws)
			}
			for i := 0; i < tc.criteria; i++ {
				vf.addCriterion(t, issue, fmt.Sprintf("manual %d", i), CheckKindManual, map[string]any{})
			}
			outcome := vf.currentOutcome(t, issue)
			vf.Cleanup(t, `DELETE FROM principal_delegation WHERE workspace_id=$1`, vf.WorkspaceID)
			vf.Cleanup(t, `DELETE FROM decision_prediction WHERE workspace_id=$1`, vf.WorkspaceID)
			vf.Exec(t, `INSERT INTO principal_delegation (id,workspace_id,member_id,decision_kind,min_confidence) VALUES ($1,$2,$3,'outcome',0.9)`, dbid.NewV7(), vf.ws, vf.member.ID)
			predID := dbid.NewV7()
			vf.Exec(t, `INSERT INTO decision_prediction (id,workspace_id,member_id,subject_type,subject_id,decision_kind,predicted,confidence) VALUES ($1,$2,$3,'outcome_check',$4,'outcome','pass',0.95)`, predID, vf.ws, vf.member.ID, outcome.ID)
			pred, err := vf.q.GetDecisionPredictionByID(ctx, db.GetDecisionPredictionByIDParams{ID: predID, WorkspaceID: vf.ws})
			if err != nil {
				t.Fatal(err)
			}
			p := &PredictionService{Queries: vf.q, TxStarter: vf.Pool, Flags: vf.checks.Flags, Checks: vf.checks}
			p.delegateOutcomeCheck(ctx, pred)
			if n := vf.Count(t, `SELECT count(*) FROM outcome_verification WHERE workspace_id=$1 AND outcome_id=$2 AND verifier_type='member'`, vf.ws, outcome.ID); n != tc.want {
				t.Fatalf("verifications = %d", n)
			}
			if n := vf.Count(t, `SELECT count(*) FROM decision_prediction WHERE workspace_id=$1 AND id=$2 AND applied_by_delegation`, vf.ws, pred.ID); n != tc.want {
				t.Fatalf("applied = %d", n)
			}
		})
	}
}
