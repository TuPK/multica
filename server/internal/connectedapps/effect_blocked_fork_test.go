package connectedapps

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

// decidingEffectGate answers every gated call with one fixed decision and records nothing.
type decidingEffectGate struct {
	decision string
}

func (g decidingEffectGate) Gate(context.Context, EffectRequest) (EffectRecord, error) {
	return EffectRecord{Decision: g.decision}, nil
}

func (g decidingEffectGate) Finish(context.Context, pgtype.UUID, pgtype.UUID, string, *UndoSpec) error {
	return nil
}

// TestGateEffectMarksOnlyEffectBlocks: a block counts as an effect block only when the
// effect policy made it. A call the account rule already blocked keeps the rule text.
func TestGateEffectMarksOnlyEffectBlocks(t *testing.T) {
	rn := &run{workspaceID: pgtype.UUID{Bytes: [16]byte{1}, Valid: true}}
	for _, tc := range []struct {
		name     string
		decision string
		prior    string
		want     bool
	}{
		{"effect blocks a call the rule allows", PolicyBlock, PolicyAllow, true},
		{"rule already blocks the call", PolicyBlock, PolicyBlock, false},
		{"effect allows the call", PolicyAllow, PolicyAllow, false},
		{"effect asks for approval", PolicyConfirm, PolicyAllow, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Service{effects: decidingEffectGate{decision: tc.decision}}
			ticket := s.gateEffect(context.Background(), rn, "gmail", "GMAIL_SEND_EMAIL", ClassSend, "send a mail", tc.prior)
			if ticket.effectBlocked != tc.want {
				t.Fatalf("effectBlocked = %t, want %t (policy %q)", ticket.effectBlocked, tc.want, ticket.policy)
			}
		})
	}
}

// TestBlockedRefusalTextNamesEffectBlockedCode: an effect block answers with the
// effect_blocked code first. The rule block text is unchanged and carries no code.
func TestBlockedRefusalTextNamesEffectBlockedCode(t *testing.T) {
	call := &toolCall{toolkit: "gmail", tool: "GMAIL_SEND_EMAIL", class: ClassSend}

	effect := blockedRefusalText(true, call)
	if !strings.HasPrefix(effect, "effect_blocked: ") {
		t.Fatalf("effect block text %q does not start with the effect_blocked code", effect)
	}
	if !strings.Contains(effect, "GMAIL_SEND_EMAIL") || !strings.Contains(effect, "gmail") {
		t.Fatalf("effect block text %q does not name the tool and toolkit", effect)
	}

	rule := blockedRefusalText(false, call)
	if !strings.HasPrefix(rule, "blocked: ") {
		t.Fatalf("rule block text %q lost its existing prefix", rule)
	}
	if strings.Contains(rule, EffectBlockedCode) {
		t.Fatalf("rule block text %q must not carry the effect_blocked code", rule)
	}
}
