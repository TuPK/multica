package connectedapps

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

// recordingEffectGate records the outcomes the settle step writes. It is the only store a
// refused call touches, so the test needs nothing else.
type recordingEffectGate struct {
	outcomes []string
}

func (g *recordingEffectGate) Gate(context.Context, EffectRequest) (EffectRecord, error) {
	return EffectRecord{}, nil
}

func (g *recordingEffectGate) Finish(_ context.Context, _, _ pgtype.UUID, outcome string, _ *UndoSpec) error {
	g.outcomes = append(g.outcomes, outcome)
	return nil
}

// TestRefusedCallSettlesItsEvent covers the gap a refused call leaves in the log. A confirmed
// call has no approval path, so it must close as blocked instead of waiting forever. A
// rehearsed call is settled by its intent, and a blocked call was settled at the gate.
func TestRefusedCallSettlesItsEvent(t *testing.T) {
	for _, tc := range []struct {
		policy string
		want   []string
	}{
		{PolicyAllow, []string{"blocked"}},
		{PolicyConfirm, []string{"blocked"}},
		{PolicyRehearse, nil},
		{PolicyBlock, nil},
	} {
		t.Run(tc.policy, func(t *testing.T) {
			gate := &recordingEffectGate{}
			s := &Service{effects: gate}
			ticket := effectTicket{
				policy: tc.policy,
				ws:     pgtype.UUID{Bytes: [16]byte{1}, Valid: true},
				event:  pgtype.UUID{Bytes: [16]byte{2}, Valid: true},
			}
			s.settleRefusal(context.Background(), ticket)
			if len(gate.outcomes) != len(tc.want) {
				t.Fatalf("settle calls = %v, want %v", gate.outcomes, tc.want)
			}
			for i, outcome := range tc.want {
				if gate.outcomes[i] != outcome {
					t.Fatalf("outcome %d = %q, want %q", i, gate.outcomes[i], outcome)
				}
			}
		})
	}
}
