package service

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/connectedapps"
	"github.com/multica-ai/multica/server/pkg/dbid"
)

type accountUndoStub struct{ providerCalls int }

func (s *accountUndoStub) ExecuteUndo(ctx context.Context, ws, member pgtype.UUID, target string, spec connectedapps.UndoSpec) (map[string]any, error) {
	if spec.AccountID == "" {
		return (&connectedapps.Service{}).ExecuteUndo(ctx, ws, member, target, spec)
	}
	s.providerCalls++
	return map[string]any{"ok": true}, nil
}

func TestDelegationUndoNotSentCanRetry(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.Cleanup(t, `DELETE FROM effect_intent WHERE workspace_id=$1`, pt.WorkspaceID)
	pt.Cleanup(t, `DELETE FROM effect_event WHERE workspace_id=$1`, pt.WorkspaceID)
	id, pred := reviewIntent(t, pt, "executed", "connected_app")
	ev := dbid.NewV7()
	pt.Exec(t, `INSERT INTO effect_event (id,workspace_id,member_id,source,target,effect_class,reversibility,decision,status,summary,intent_id,undo,undo_until) VALUES ($1,$2,$3,'connected_app','gmail/tool','write','reversible','allow','executed','test',$4,'{"tool":"inverse","args":{}}',now()+interval '1 day')`, ev, pt.ws, pt.owner.ID, id)
	undo := &accountUndoStub{}
	s := &DelegationService{Queries: pt.q, TxStarter: pt.Pool, AppsUndo: undo}
	ctx := context.Background()
	if err := s.OnReverted(ctx, pt.ws, pt.owner, pred); !errors.Is(err, connectedapps.ErrIntentNotSent) || !errors.Is(err, connectedapps.ErrUndoAccountUnknown) {
		t.Fatalf("first revert = %v, want missing account before send", err)
	}
	if n := pt.Count(t, `SELECT count(*) FROM effect_event WHERE id=$1 AND workspace_id=$2 AND status='executed'`, ev, pt.ws); n != 1 || undo.providerCalls != 0 {
		t.Fatalf("executed effects = %d, provider calls = %d", n, undo.providerCalls)
	}
	if n := pt.Count(t, `SELECT count(*) FROM governance_event WHERE workspace_id=$1 AND subject_id=$2 AND kind='principal_delegation_reverted'`, pt.ws, pred); n != 0 {
		t.Fatalf("revert events = %d", n)
	}
	pt.Exec(t, `UPDATE effect_event SET undo='{"tool":"inverse","account_id":"account-1","args":{}}' WHERE id=$1 AND workspace_id=$2`, ev, pt.ws)
	if err := s.OnReverted(ctx, pt.ws, pt.owner, pred); err != nil {
		t.Fatalf("retry revert: %v", err)
	}
	if n := pt.Count(t, `SELECT count(*) FROM effect_event WHERE id=$1 AND workspace_id=$2 AND status='undone'`, ev, pt.ws); n != 1 || undo.providerCalls != 1 {
		t.Fatalf("undone effects = %d, provider calls = %d", n, undo.providerCalls)
	}
	if n := pt.Count(t, `SELECT count(*) FROM governance_event WHERE workspace_id=$1 AND subject_id=$2 AND kind='principal_delegation_reverted'`, pt.ws, pred); n != 1 {
		t.Fatalf("revert events = %d", n)
	}
}

func TestDelegationRevertInquiryRequiresOriginalAnswer(t *testing.T) {
	for _, state := range []string{"reopened", "changed", "unchanged"} {
		t.Run(state, func(t *testing.T) {
			d := newInquiryEnv(t, false)
			inquiry := d.askInquiry(t)
			pred := dbid.NewV7()
			d.fx.Exec(t, `INSERT INTO decision_prediction (id,workspace_id,member_id,subject_type,subject_id,decision_kind,predicted,confidence,applied_by_delegation,resolved_at) VALUES ($1,$2,$3,'inquiry',$4,'inquiry','yes',0.95,true,now())`, pred, d.ws, d.member, inquiry.ID)
			d.fx.Exec(t, `UPDATE brief_inquiry SET answered_at=now(), answer_excerpt='yes' WHERE workspace_id=$1 AND id=$2`, d.ws, inquiry.ID)
			switch state {
			case "reopened":
				d.fx.Exec(t, `UPDATE brief_inquiry SET answered_at=NULL, answer_excerpt=NULL WHERE workspace_id=$1 AND id=$2`, d.ws, inquiry.ID)
			case "changed":
				d.fx.Exec(t, `UPDATE brief_inquiry SET answered_at=now(), answer_excerpt='no' WHERE workspace_id=$1 AND id=$2`, d.ws, inquiry.ID)
			}
			s := d.props.Principal.delegation()
			actor := PrincipalActor{Type: GovernanceActorMember, ID: d.member}
			err := s.OnReverted(context.Background(), d.ws, actor, pred)
			if state != "unchanged" {
				if !errors.Is(err, ErrDelegationNotUndoable) {
					t.Fatalf("revert = %v, want not undoable", err)
				}
				if state == "changed" && !d.inquiryAnswered(t, inquiry.ID, "no") {
					t.Fatal("changed answer was not preserved")
				}
			} else {
				if err != nil {
					t.Fatalf("revert: %v", err)
				}
				if err := s.OnReverted(context.Background(), d.ws, actor, pred); err != nil {
					t.Fatalf("repeat revert: %v", err)
				}
				if n := d.fx.Count(t, `SELECT count(*) FROM brief_inquiry WHERE workspace_id=$1 AND id=$2 AND answered_at IS NULL AND answer_excerpt IS NULL`, d.ws, inquiry.ID); n != 1 {
					t.Fatalf("reopened inquiries = %d", n)
				}
			}
			want := 0
			if state == "unchanged" {
				want = 1
			}
			if n := d.fx.Count(t, `SELECT count(*) FROM governance_event WHERE workspace_id=$1 AND subject_id=$2 AND kind='principal_delegation_reverted'`, d.ws, pred); n != want {
				t.Fatalf("revert events = %d, want %d", n, want)
			}
		})
	}
}

func TestNonReversibleDelegatedDecisionsAreNotApplied(t *testing.T) {
	for _, tc := range []struct{ subject, decision string }{
		{"proposal", "reject"}, {"proposal", "approve"},
		{"effect_intent", "reject"}, {"effect_intent", "approve"}, {"outcome_check", "pass"},
	} {
		t.Run(tc.subject+"/"+tc.decision, func(t *testing.T) {
			called := false
			s := &DelegationService{}
			err := s.Settle(context.Background(), pgtype.UUID{}, &DelegatedDecision{}, tc.subject, pgtype.UUID{}, pgtype.UUID{}, tc.decision, AskInput{}, func() error { called = true; return nil })
			if !errors.Is(err, ErrDelegationNotEligible) || called {
				t.Fatalf("err = %v, decision called = %v; want ineligible and no decision", err, called)
			}
		})
	}
}
