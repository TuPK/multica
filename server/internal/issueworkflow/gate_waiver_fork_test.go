package issueworkflow

import "testing"

// A waived gate passes; only an approved or waived gate passes a step.
func TestGatePassedAcceptsAWaiver(t *testing.T) {
	cases := map[string]bool{
		OutcomeApproved: true,
		OutcomeWaived:   true,
		OutcomeRejected: false,
		OutcomeBlocked:  false,
		"":              false,
	}
	for outcome, want := range cases {
		if got := GatePassed(outcome); got != want {
			t.Errorf("GatePassed(%q) = %v, want %v", outcome, got, want)
		}
	}
}
