package service

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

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
