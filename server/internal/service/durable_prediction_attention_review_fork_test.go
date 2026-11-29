package service

import (
	"context"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util"
	"github.com/multica-ai/multica/server/pkg/dbid"
)

func TestAttentionPredictionRetryAfterEnqueueFailure(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.enable(t)
	ctx := context.Background()
	subject := realProposal(t, pt)
	ask := predictionAsk(pt, subject)
	att := &AttentionService{Queries: pt.q, TxStarter: predictionFailEnqueueStarter{pt.Pool}, Flags: pt.svc.Flags}
	if _, err := att.Admit(ctx, ask); err != nil {
		t.Fatal(err)
	}
	if n := pt.Count(t, `SELECT COUNT(*) FROM decision_prediction WHERE workspace_id = $1 AND subject_id = $2`, pt.WorkspaceID, util.UUIDToString(subject)); n != 0 {
		t.Fatalf("orphan predictions = %d", n)
	}
	if _, err := pt.pred().LearnBatches(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := pt.Count(t, `SELECT COUNT(*) FROM decision_prediction WHERE workspace_id = $1 AND subject_id = $2 AND predictor_task_id IS NOT NULL`, pt.WorkspaceID, util.UUIDToString(subject)); n != 1 {
		t.Fatalf("queued predictions = %d", n)
	}
}

func TestAttentionPredictionRetryWhenSecretaryGetsRuntime(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.enable(t)
	ctx := context.Background()
	sec := util.UUIDToString(pt.secretary.ID)
	var runtime string
	if err := pt.Pool.QueryRow(ctx, `SELECT runtime_id::text FROM agent WHERE id = $1`, sec).Scan(&runtime); err != nil {
		t.Fatal(err)
	}
	pt.Exec(t, `UPDATE agent SET runtime_id = NULL WHERE id = $1`, sec)
	subject := realProposal(t, pt)
	att := &AttentionService{Queries: pt.q, TxStarter: pt.Pool, Flags: pt.svc.Flags}
	if _, err := att.Admit(ctx, predictionAsk(pt, subject)); err != nil {
		t.Fatal(err)
	}
	pt.Exec(t, `UPDATE agent SET runtime_id = $1 WHERE id = $2`, runtime, sec)
	if _, err := pt.pred().LearnBatches(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := pt.Count(t, `SELECT COUNT(*) FROM decision_prediction WHERE workspace_id = $1 AND subject_id = $2 AND predictor_task_id IS NOT NULL`, pt.WorkspaceID, util.UUIDToString(subject)); n != 1 {
		t.Fatalf("queued predictions = %d", n)
	}
}

func TestAttentionPredictionRetryExcludesPersonConcerned(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.enable(t)
	ctx := context.Background()
	subject := realProposal(t, pt)
	ask := predictionAsk(pt, subject)
	ask.AboutMember = pt.owner.ID
	att := &AttentionService{Queries: pt.q, TxStarter: pt.Pool, Flags: pt.svc.Flags}
	if _, err := att.Admit(ctx, ask); err != nil {
		t.Fatal(err)
	}
	if _, err := pt.pred().LearnBatches(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := pt.Count(t, `SELECT COUNT(*) FROM decision_prediction WHERE workspace_id = $1 AND subject_id = $2`, pt.WorkspaceID, util.UUIDToString(subject)); n != 0 {
		t.Fatalf("predictions about person = %d", n)
	}
}

func TestAttentionPredictionRetriesAreBoundedAndSkipMissingSubjects(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.enable(t)
	ctx := context.Background()
	pt.Cleanup(t, `DELETE FROM attention_ledger WHERE workspace_id=$1`, pt.ws)
	missing := dbid.NewV7()
	pt.Exec(t, `INSERT INTO attention_ledger (workspace_id,subject_type,subject_id,reason,state,week_start,created_at) VALUES ($1,'proposal',$2,'judgment','queued',current_date,now()-interval '2 days')`, pt.ws, missing)
	// One squad holds every proposal: a live squad allows one leader, so a squad per proposal
	// would collide on the secretary.
	squad := pt.Squad(t, "Retry bound", util.UUIDToString(pt.secretary.ID))
	for i := 0; i < attentionPredictionRetryLimit+1; i++ {
		id := util.MustParseUUID(pt.Insert(t, "proposal", testutil.Cols{
			"workspace_id": util.UUIDToString(pt.ws), "squad_id": squad, "issue_id": pt.Issue(t, "a budget question"),
			"created_by_type": "member", "created_by_id": util.UUIDToString(pt.owner.ID), "kind": "budget",
		}))
		pt.Exec(t, `INSERT INTO attention_ledger (workspace_id,subject_type,subject_id,reason,state,week_start) VALUES ($1,'proposal',$2,'judgment','queued',current_date)`, pt.ws, id)
	}
	if _, err := pt.pred().LearnBatches(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := pt.Count(t, `SELECT count(*) FROM decision_prediction WHERE workspace_id=$1 AND predictor_task_id IS NOT NULL`, pt.ws); n != attentionPredictionRetryLimit {
		t.Fatalf("first batch queued %d, want %d", n, attentionPredictionRetryLimit)
	}
	if _, err := pt.pred().LearnBatches(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := pt.Count(t, `SELECT count(*) FROM decision_prediction WHERE workspace_id=$1 AND predictor_task_id IS NOT NULL`, pt.ws); n != attentionPredictionRetryLimit+1 {
		t.Fatalf("second batch queued %d, want %d", n, attentionPredictionRetryLimit+1)
	}
}

func TestAttentionPredictionRetryContinuesAfterSubjectLoadError(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.enable(t)
	ctx := context.Background()
	bad, good := dbid.NewV7(), realProposal(t, pt)
	pt.Cleanup(t, `DELETE FROM attention_ledger WHERE workspace_id=$1`, pt.ws)
	pt.Cleanup(t, `DELETE FROM effect_intent WHERE workspace_id=$1`, pt.ws)
	pt.Exec(t, `INSERT INTO effect_intent (id,workspace_id,source,target,effect_class,reversibility,call,call_sha256,preview,expires_at) VALUES ($1,$2,'connected_app','target','write','reversible','{}','hash','"invalid"',now()+interval '1 day')`, bad, pt.ws)
	pt.Exec(t, `INSERT INTO attention_ledger (workspace_id,subject_type,subject_id,reason,state,week_start,created_at) VALUES ($1,'effect_intent',$2,'judgment','queued',current_date,now()-interval '1 day'), ($1,'proposal',$3,'judgment','queued',current_date,now())`, pt.ws, bad, good)
	if _, err := pt.pred().LearnBatches(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := pt.Count(t, `SELECT count(*) FROM decision_prediction WHERE workspace_id=$1 AND subject_id=$2 AND predictor_task_id IS NOT NULL`, pt.ws, good); n != 1 {
		t.Fatalf("valid subject queued %d predictions, want 1", n)
	}
}
