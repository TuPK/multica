package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/multica-ai/multica/server/internal/util"
)

type predictionBarrierStarter struct {
	TxStarter
	mu      sync.Mutex
	arrived int
	ready   chan struct{}
}

func (b *predictionBarrierStarter) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := b.TxStarter.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &predictionBarrierTx{Tx: tx, barrier: b}, nil
}

type predictionBarrierTx struct {
	pgx.Tx
	barrier *predictionBarrierStarter
}

func (tx *predictionBarrierTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	rows, err := tx.Tx.Query(ctx, sql, args...)
	if err == nil && strings.Contains(sql, "name: ListUnqueuedPendingPredictions") {
		return &predictionBarrierRows{Rows: rows, barrier: tx.barrier}, nil
	}
	return rows, err
}

type predictionBarrierRows struct {
	pgx.Rows
	barrier *predictionBarrierStarter
}

func (r *predictionBarrierRows) Next() bool {
	if r.Rows.Next() {
		return true
	}
	r.barrier.mu.Lock()
	r.barrier.arrived++
	if r.barrier.arrived == 2 {
		close(r.barrier.ready)
	}
	r.barrier.mu.Unlock()
	<-r.barrier.ready
	return false
}

func TestPredictionConcurrentRequestsHaveOneTask(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.enable(t)
	ctx := context.Background()
	subject := realProposal(t, pt)
	ask := predictionAsk(pt, subject)
	pt.Exec(t, `INSERT INTO decision_prediction (workspace_id, member_id, subject_type, subject_id, decision_kind) VALUES ($1, $2, 'proposal', $3, 'proposal:budget')`, pt.WorkspaceID, pt.owner.ID, subject)
	barrier := &predictionBarrierStarter{TxStarter: pt.Pool, ready: make(chan struct{})}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); pred := pt.pred(); pred.TxStarter = barrier; errs <- pred.Request(ctx, ask) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := pt.Count(t, `SELECT count(*) FROM agent_task_queue WHERE agent_id = $1 AND context->>'subject_id' = $2`, pt.secretary.ID, util.UUIDToString(subject)); n != 1 {
		t.Fatalf("tasks = %d, want 1", n)
	}
}

func TestPredictionRetryTerminalTask(t *testing.T) {
	for _, status := range []string{"failed", "cancelled", "completed"} {
		t.Run(status, func(t *testing.T) {
			pt := newPrincipalTest(t, true)
			pt.enable(t)
			ctx := context.Background()
			subject := realProposal(t, pt)
			att := &AttentionService{Queries: pt.q, TxStarter: pt.Pool, Flags: pt.svc.Flags}
			if _, err := att.Admit(ctx, predictionAsk(pt, subject)); err != nil {
				t.Fatal(err)
			}
			pt.Exec(t, `UPDATE agent_task_queue SET status = $1 WHERE id = (SELECT predictor_task_id FROM decision_prediction WHERE workspace_id = $2 AND subject_id = $3)`, status, pt.WorkspaceID, subject)
			if _, err := pt.pred().LearnBatches(ctx, time.Now()); err != nil {
				t.Fatal(err)
			}
			if n := pt.Count(t, `SELECT count(*) FROM agent_task_queue WHERE agent_id = $1 AND context->>'subject_id' = $2`, pt.secretary.ID, util.UUIDToString(subject)); n != 2 {
				t.Fatalf("tasks = %d, want 2", n)
			}
		})
	}
}

func TestPredictionExcludesProposalPayloadMember(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.enable(t)
	ctx := context.Background()
	subject := realProposal(t, pt)
	pt.Exec(t, `UPDATE proposal SET payload = $1::jsonb WHERE workspace_id = $2 AND id = $3`, fmt.Sprintf(`{"member_id":%q}`, util.UUIDToString(pt.owner.ID)), pt.WorkspaceID, subject)
	att := &AttentionService{Queries: pt.q, TxStarter: pt.Pool, Flags: pt.svc.Flags}
	if _, err := att.Admit(ctx, predictionAsk(pt, subject)); err != nil {
		t.Fatal(err)
	}
	if n := pt.Count(t, `SELECT count(*) FROM decision_prediction WHERE workspace_id = $1 AND subject_id = $2`, pt.WorkspaceID, subject); n != 0 {
		t.Fatalf("self predictions = %d", n)
	}
	_, err := pt.pred().Record(ctx, pt.secretary, PredictionInput{WorkspaceID: pt.ws, MemberID: pt.owner.ID, SubjectType: "proposal", SubjectID: subject, DecisionKind: "proposal:budget", Predicted: "approve", Confidence: 0.8})
	if !errors.Is(err, ErrPredictionInvalid) {
		t.Fatalf("record self prediction: %v", err)
	}
}

func TestPredictionRecordRejectsLedgerSubject(t *testing.T) {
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
	_, err := pt.pred().Record(ctx, pt.secretary, PredictionInput{WorkspaceID: pt.ws, MemberID: pt.owner.ID, SubjectType: "proposal", SubjectID: subject, DecisionKind: "proposal:budget", Predicted: "approve", Confidence: 0.8})
	if !errors.Is(err, ErrPredictionInvalid) {
		t.Fatalf("record self prediction: %v", err)
	}
}
