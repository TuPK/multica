package service

import (
	"context"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/util"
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
