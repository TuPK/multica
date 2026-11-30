package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type inquiryFailureStarter struct {
	TxStarter
	step string
}
type inquiryFailureTx struct {
	pgx.Tx
	step string
}

type inquiryFailureRow struct{}

func (inquiryFailureRow) Scan(...any) error { return errors.New("injected governance failure") }

func (s inquiryFailureStarter) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return inquiryFailureTx{tx, s.step}, nil
}
func (tx inquiryFailureTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if tx.step == "mark" && strings.Contains(sql, "-- name: MarkPredictionAppliedByDelegation") {
		return pgconn.CommandTag{}, errors.New("injected mark failure")
	}
	if tx.step == "resolve" && strings.Contains(sql, "-- name: ResolveDecisionPredictions") {
		return pgconn.CommandTag{}, errors.New("injected resolution failure")
	}
	return tx.Tx.Exec(ctx, sql, args...)
}
func (tx inquiryFailureTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if tx.step == "event" && strings.Contains(sql, "INSERT INTO governance_event") {
		return inquiryFailureRow{}
	}
	return tx.Tx.QueryRow(ctx, sql, args...)
}

// A failure at any step of a delegated inquiry answer leaves the inquiry open, the prediction unapplied
// and no delegation entry: the answer, the resolution, the applied mark and the log commit together.
func TestInquiryDelegationIsAtomic(t *testing.T) {
	for _, step := range []string{"resolve", "mark", "event"} {
		t.Run(step, func(t *testing.T) {
			d := newInquiryEnv(t, true)
			inquiry := d.askInquiry(t)
			d.props.Principal.TxStarter = inquiryFailureStarter{sharedTestPool(t), step}
			in := PredictionInput{WorkspaceID: d.ws, MemberID: d.member, SubjectType: "inquiry", SubjectID: inquiry.ID, DecisionKind: "inquiry", Predicted: "yes", Confidence: 0.95}
			actor := PrincipalActor{Type: GovernanceActorAgent, ID: d.agent}
			if _, err := d.props.Principal.Record(context.Background(), actor, in); err != nil {
				t.Fatalf("record prediction: %v", err)
			}
			if n := d.fx.Count(t, `SELECT count(*) FROM brief_inquiry WHERE workspace_id=$1 AND id=$2 AND answered_at IS NULL`, d.ws, inquiry.ID); n != 1 {
				t.Fatal("inquiry did not remain unanswered")
			}
			if n := d.fx.Count(t, `SELECT count(*) FROM decision_prediction WHERE workspace_id=$1 AND subject_id=$2 AND applied_by_delegation=false AND resolved_at IS NULL`, d.ws, inquiry.ID); n != 1 {
				t.Fatal("prediction was applied or resolved")
			}
			if n := d.fx.Count(t, `SELECT count(*) FROM governance_event WHERE workspace_id=$1 AND kind='principal_delegated_decision' AND subject_id IN (SELECT id FROM decision_prediction WHERE workspace_id=$1 AND subject_id=$2)`, d.ws, inquiry.ID); n != 0 {
				t.Fatal("delegation event persisted")
			}
		})
	}
}
