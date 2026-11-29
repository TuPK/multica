package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/connectedapps"
	"github.com/multica-ai/multica/server/internal/util"
)

// TestGateSummaryRedactsCredentials checks the effect log sink for summaries: the summary an
// agent declares is stored at the gate, so a credential in it must not reach the log.
func TestGateSummaryRedactsCredentials(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()
	req := connectedapps.EffectRequest{
		WS: fx.ws, TaskID: util.MustParseUUID(fx.task), AgentID: util.MustParseUUID(fx.agent),
		MemberID: fx.user, IssueID: util.MustParseUUID(fx.issue), Source: connectedapps.SourceConnectedApp,
		Target: "gmail/GMAIL_SEND_EMAIL", Class: connectedapps.EffectWrite,
		Reversibility: connectedapps.ReversibilityReversible,
		Summary:       "send with api_key=sekret-gate-123 in the body", Prior: connectedapps.PolicyAllow,
	}
	ticket, err := fx.effects.Gate(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	var summary string
	if err := fx.Pool.QueryRow(ctx, `SELECT summary FROM effect_event WHERE id = $1`, ticket.EventID).Scan(&summary); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(summary, "sekret-gate-123") {
		t.Fatalf("effect summary kept the credential: %q", summary)
	}
	if !strings.Contains(summary, "send with") {
		t.Fatalf("effect summary lost its non-secret text: %q", summary)
	}
}

// TestGovernanceDetailsRedactCredentials checks the governance sink: every governance event
// passes through the shared policy, so a note with a credential is stored without it.
func TestGovernanceDetailsRedactCredentials(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()
	fx.Cleanup(t, `DELETE FROM governance_event WHERE workspace_id = $1`, fx.WorkspaceID)
	ev := GovernanceEvent{
		WorkspaceID: fx.ws, Kind: GovernanceKindPrincipalDelegationRevert,
		ActorType: GovernanceActorMember, ActorID: fx.user,
		SubjectType: "decision_prediction", Summary: "note access_token=tok-govern-999",
		Details: map[string]any{"note": "api_key=key-govern-999", "decision_kind": "budget"},
	}
	if err := NewGovernanceLog().Record(ctx, fx.q, ev); err != nil {
		t.Fatal(err)
	}
	var summary, details string
	if err := fx.Pool.QueryRow(ctx,
		`SELECT summary, details::text FROM governance_event WHERE workspace_id = $1 ORDER BY created_at DESC LIMIT 1`,
		fx.ws).Scan(&summary, &details); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"tok-govern-999", "key-govern-999"} {
		if strings.Contains(summary+details, secret) {
			t.Fatalf("governance event kept %q: summary=%q details=%s", secret, summary, details)
		}
	}
	if !strings.Contains(details, "budget") {
		t.Fatalf("governance details lost a non-secret field: %s", details)
	}
}

// TestExpireClosesOrphanAwaitingEffect checks the safety net for an awaiting event that
// no settle step closed: once it is older than the orphan threshold, the expiry job closes
// it as failed, so the log has a terminal answer. The clock is the fixture clock.
func TestExpireClosesOrphanAwaitingEffect(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()
	req := connectedapps.EffectRequest{
		WS: fx.ws, TaskID: util.MustParseUUID(fx.task), AgentID: util.MustParseUUID(fx.agent),
		MemberID: fx.user, IssueID: util.MustParseUUID(fx.issue), Source: connectedapps.SourceConnectedApp,
		Target: "gmail/GMAIL_CREATE_DRAFT", Class: connectedapps.EffectWrite,
		Reversibility: connectedapps.ReversibilityReversible, Summary: "Create draft", Prior: connectedapps.PolicyAllow,
	}
	ticket, err := fx.effects.Gate(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	var before string
	if err := fx.Pool.QueryRow(ctx, `SELECT status FROM effect_event WHERE id = $1`, ticket.EventID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if before != "awaiting" {
		t.Fatalf("gated event status = %q, want awaiting", before)
	}
	if _, err := fx.Pool.Exec(ctx, `UPDATE effect_event SET created_at = $2 WHERE id = $1`,
		ticket.EventID, fx.now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.intents.Expire(ctx); err != nil {
		t.Fatalf("Expire: %v", err)
	}
	var status string
	if err := fx.Pool.QueryRow(ctx, `SELECT status FROM effect_event WHERE id = $1`, ticket.EventID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "failed" {
		t.Fatalf("orphan awaiting event status = %q, want failed", status)
	}
}
