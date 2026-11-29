package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/featureflags"
	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/dbid"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

// delegationTest is a principalTest with the delegation service over the same fixture.
type delegationTest struct {
	principalTest
}

func newDelegationTest(t *testing.T) delegationTest {
	t.Helper()
	pt := newPrincipalTest(t, true)
	pt.enable(t)
	return delegationTest{pt}
}

func (dt delegationTest) del() *DelegationService {
	return &DelegationService{Queries: dt.q, Flags: dt.svc.Flags, Predictions: dt.pred()}
}

// seedResolved inserts resolved predictions of one kind for the owner, newest first: one minute
// apart, the first starting `ago` minutes back. A true match is a decision of "approve".
func (dt delegationTest) seedResolved(t *testing.T, kind string, ago int, matches []bool) {
	t.Helper()
	for i, m := range matches {
		actual := "reject"
		if m {
			actual = "approve"
		}
		dt.Insert(t, "decision_prediction", testutil.Cols{
			"workspace_id": dt.WorkspaceID, "member_id": util.UUIDToString(dt.owner.ID),
			"subject_type": "proposal", "subject_id": util.UUIDToString(dbid.NewV7()),
			"decision_kind": kind, "predicted": "approve", "confidence": 0.9,
			"actual": actual, "matched": m,
			"resolved_at": time.Now().Add(-time.Duration(ago+i) * time.Minute),
		})
	}
}

// decideEnv is a workspace where the boss has an active profile, the Secretary is the workspace's
// agent, and the boss has delegated proposal:general on 25 resolved predictions. Proposals filed in it
// wait for a decision (autonomy level 1), so a delegated approval is the only one made.
type decideEnv struct {
	*policyEnv
	member pgtype.UUID // the boss's user ID, which the predictions and the delegation name
}

func newDecideEnv(t *testing.T) decideEnv {
	t.Helper()
	ctx := context.Background()
	e := newPolicyEnv(t)
	e.props.Principal = &PredictionService{Queries: e.q, TxStarter: sharedTestPool(t), Flags: flagsWith(true), Proposals: e.props}
	d := decideEnv{policyEnv: e, member: e.owner}
	e.fx.Exec(t, `UPDATE workspace SET secretary_agent_id = $2 WHERE id = $1`, e.wsID, e.agent)
	e.fx.Exec(t, `INSERT INTO principal_profile (workspace_id, member_id, status, consent_at, share_with_owners) VALUES ($1, $2, 'active', now(), false)`, e.wsID, d.member)
	e.fx.Cleanup(t, `DELETE FROM principal_delegation WHERE workspace_id = $1`, e.wsID)
	e.fx.Cleanup(t, `DELETE FROM decision_prediction WHERE workspace_id = $1`, e.wsID)
	e.fx.Cleanup(t, `DELETE FROM principal_profile WHERE workspace_id = $1`, e.wsID)
	e.fx.Cleanup(t, `DELETE FROM governance_event WHERE workspace_id = $1`, e.wsID)
	d.seedResolved(t, "proposal:general", 1, trueN(25))
	if err := d.props.Principal.delegation().Enable(ctx, PrincipalActor{Type: GovernanceActorMember, ID: d.member}, e.ws, d.member, "proposal:general", 0.9); err != nil {
		t.Fatalf("enable: %v", err)
	}
	return d
}

// seedResolved inserts resolved predictions of one kind for the boss, newest first: one minute apart,
// the first starting `ago` minutes back. A true match is a decision of "approve".
func (d decideEnv) seedResolved(t *testing.T, kind string, ago int, matches []bool) {
	t.Helper()
	for i, m := range matches {
		actual := "reject"
		if m {
			actual = "approve"
		}
		d.fx.Insert(t, "decision_prediction", testutil.Cols{
			"workspace_id": d.wsID, "member_id": util.UUIDToString(d.member),
			"subject_type": "proposal", "subject_id": util.UUIDToString(dbid.NewV7()),
			"decision_kind": kind, "predicted": "approve", "confidence": 0.9,
			"actual": actual, "matched": m,
			"resolved_at": time.Now().Add(-time.Duration(ago+i) * time.Minute),
		})
	}
}

// predicted files a proposal the boss must decide and has the Secretary predict its decision. The
// prediction is open until the proposal is decided.
func (d decideEnv) predicted(t *testing.T, decision, kind string, confidence float64) (pgtype.UUID, db.DecisionPrediction) {
	t.Helper()
	ctx := context.Background()
	squad := d.squad("Delegated "+util.UUIDToString(dbid.NewV7()), AutonomyLevelWork)
	// The proposal's own kind must be the predicted kind: a prediction is recorded only for a
	// decision that exists under that kind (spec 6.2).
	fileKind := ""
	if strings.HasPrefix(kind, "proposal:") && kind != "proposal:general" {
		fileKind = strings.TrimPrefix(kind, "proposal:")
	}
	payload := "{}"
	if fileKind == "goal" {
		payload = `{"title":"Ship the seat","period_start":"2026-12-01","period_end":"2026-12-31"}`
	}
	proposal := d.file(squad, fileKind, payload, false).Proposal.ID
	if err := d.props.Principal.Request(ctx, AskInput{WorkspaceID: d.ws, SubjectType: "proposal", SubjectID: proposal}); err != nil {
		t.Fatalf("request: %v", err)
	}
	pred, err := d.props.Principal.Record(ctx, PrincipalActor{Type: GovernanceActorAgent, ID: d.agent}, PredictionInput{
		WorkspaceID: d.ws, MemberID: d.member, SubjectType: "proposal", SubjectID: proposal,
		DecisionKind: kind, Predicted: decision, Confidence: confidence,
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	return proposal, pred
}

// delegatedApproval seeds a historical delegated approval for undo tests.
func (d decideEnv) delegatedApproval(t *testing.T) db.DecisionPrediction {
	t.Helper()
	proposal, pred := d.predicted(t, ProposalDecisionApprove, "proposal:general", 0.95)
	if _, err := d.props.Decide(context.Background(), ProposalDecideParams{
		WorkspaceID: d.ws, ProposalID: proposal, DeciderID: d.owner, Decision: ProposalDecisionApprove,
	}); err != nil {
		t.Fatalf("delegated approve: %v", err)
	}
	d.fx.Exec(t, `UPDATE decision_prediction SET applied_by_delegation = true WHERE id = $1 AND workspace_id = $2`, pred.ID, d.ws)
	return pred
}

// delegatedRejection seeds a historical delegated rejection for undo tests.
func (d decideEnv) delegatedRejection(t *testing.T) db.DecisionPrediction {
	t.Helper()
	proposal, pred := d.predicted(t, ProposalDecisionReject, "proposal:general", 0.95)
	if _, err := d.props.Decide(context.Background(), ProposalDecideParams{
		WorkspaceID: d.ws, ProposalID: proposal, DeciderID: d.owner, Decision: ProposalDecisionReject,
	}); err != nil {
		t.Fatalf("delegated reject: %v", err)
	}
	d.fx.Exec(t, `UPDATE decision_prediction SET applied_by_delegation = true WHERE id = $1 AND workspace_id = $2`, pred.ID, d.ws)
	return pred
}

func TestEnableRequires20And85(t *testing.T) {
	dt := newDelegationTest(t)
	ctx := context.Background()
	const kind = "proposal:hire"

	dt.seedResolved(t, kind, 1, trueN(19))
	if err := dt.del().Enable(ctx, dt.owner, dt.ws, dt.owner.ID, kind, 0.9); !errors.Is(err, ErrDelegationNotEligible) {
		t.Fatalf("19 resolved: err = %v, want ErrDelegationNotEligible", err)
	}
	dt.seedResolved(t, kind, 100, []bool{true})
	if err := dt.del().Enable(ctx, dt.owner, dt.ws, dt.owner.ID, kind, 0.9); err != nil {
		t.Fatalf("20 resolved, all matched: %v", err)
	}
	if n := dt.Count(t, `SELECT COUNT(*) FROM principal_delegation WHERE workspace_id = $1 AND disabled_at IS NULL`, dt.WorkspaceID); n != 1 {
		t.Fatalf("active delegations = %d, want 1", n)
	}

	const other = "proposal:promote"
	dt.seedResolved(t, other, 1, append(trueN(16), falseN(4)...)) // 80%
	if err := dt.del().Enable(ctx, dt.owner, dt.ws, dt.owner.ID, other, 0.9); !errors.Is(err, ErrDelegationNotEligible) {
		t.Fatalf("80%% matched: err = %v, want ErrDelegationNotEligible", err)
	}
}

func TestForbiddenKindsNeverDelegated(t *testing.T) {
	plain := AskInput{SubjectType: "proposal"}
	cases := []struct {
		name string
		kind string
		ask  AskInput
		want bool
	}{
		{"org change", "proposal:org_change", plain, true},
		{"launch gate", "proposal:launch", plain, true},
		{"stage gate", "proposal:stage_gate", plain, true},
		{"spend effect", "effect:spend", AskInput{SubjectType: "effect_intent"}, true},
		{"share effect", "effect:share", AskInput{SubjectType: "effect_intent"}, true},
		{"budget", "proposal:budget", plain, true},
		{"autonomy", "proposal:autonomy", plain, true},
		{"envelope", "proposal:envelope", plain, true},
		{"policy", "proposal:policy", plain, true},
		{"profile", "proposal:profile", plain, true},
		{"irreversible intent", "effect:write", AskInput{SubjectType: "effect_intent", Irreversible: true}, true},
		{"urgent question", "proposal:hire", AskInput{SubjectType: "proposal", Urgent: true}, true},
		{"ordinary hiring", "proposal:hire", plain, false},
		{"reversible write", "effect:write", AskInput{SubjectType: "effect_intent"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ForbiddenDelegationKind(c.kind, c.ask); got != c.want {
				t.Fatalf("ForbiddenDelegationKind(%q) = %v, want %v", c.kind, got, c.want)
			}
		})
	}
}

func TestDelegationKindMustBeAllowed(t *testing.T) {
	dt := newDelegationTest(t)
	dt.seedResolved(t, "proposal:budget", 1, trueN(25))
	err := dt.del().Enable(context.Background(), dt.owner, dt.ws, dt.owner.ID, "proposal:budget", 0.9)
	if !errors.Is(err, ErrDelegationForbiddenKind) {
		t.Fatalf("enabling budget: err = %v, want ErrDelegationForbiddenKind", err)
	}
}

func TestOnlyProfileOwnerEnables(t *testing.T) {
	dt := newDelegationTest(t)
	const kind = "proposal:hire"
	dt.seedResolved(t, kind, 1, trueN(25))
	ctx := context.Background()
	if err := dt.del().Enable(ctx, dt.other, dt.ws, dt.owner.ID, kind, 0.9); !errors.Is(err, ErrPrincipalForbidden) {
		t.Fatalf("another member enabling: err = %v, want ErrPrincipalForbidden", err)
	}
	if err := dt.del().Enable(ctx, dt.secretary, dt.ws, dt.owner.ID, kind, 0.9); !errors.Is(err, ErrPrincipalForbidden) {
		t.Fatalf("the Secretary enabling: err = %v, want ErrPrincipalForbidden", err)
	}
}

func TestDelegatedProposalDecisionRefused(t *testing.T) {
	d := newDecideEnv(t)
	for _, decision := range []string{ProposalDecisionApprove, ProposalDecisionReject} {
		proposal, pred := d.predicted(t, decision, "proposal:general", 0.95)
		_, err := d.props.Decide(context.Background(), ProposalDecideParams{WorkspaceID: d.ws, ProposalID: proposal, DeciderID: d.owner, Decision: decision, Delegated: &DelegatedDecision{PredictionID: pred.ID}})
		if !errors.Is(err, ErrDelegationNotEligible) {
			t.Fatalf("%s: %v", decision, err)
		}
		if n := d.fx.Count(t, `SELECT count(*) FROM proposal WHERE workspace_id=$1 AND id=$2 AND state='pending'`, d.ws, proposal); n != 1 {
			t.Fatalf("%s changed proposal", decision)
		}
	}
}

// Eligibility requires the predicted decision, sufficient confidence, an enabled kind, and its owner.
func TestDelegatedDecisionRefusedWhenIneligible(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name     string
		decision string
		kind     string
		conf     float64
		decider  func(d decideEnv) pgtype.UUID
		wantErr  error
	}{
		{"eligible", ProposalDecisionApprove, "proposal:general", 0.95, nil, nil},
		{"a different decision", ProposalDecisionReject, "proposal:general", 0.95, nil, ErrDelegationNotEligible},
		{"a low confidence", ProposalDecisionApprove, "proposal:general", 0.5, nil, ErrDelegationNotEligible},
		{"a kind never delegated", ProposalDecisionApprove, "proposal:goal", 0.95, nil, ErrDelegationNotEligible},
		{"a decider who is not the boss", ProposalDecisionApprove, "proposal:general", 0.95,
			func(d decideEnv) pgtype.UUID { return dbid.NewV7() }, ErrPrincipalForbidden},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := newDecideEnv(t)
			proposal, pred := d.predicted(t, ProposalDecisionApprove, c.kind, c.conf)
			decider := d.owner
			if c.decider != nil {
				decider = c.decider(d)
			}
			del := d.props.Principal.delegation()
			ask := AskInput{SubjectType: "proposal"}
			got, err := del.eligible(ctx, d.ws, pred.ID, proposal, "proposal", decider, c.decision, ask)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("eligible: err = %v, want %v", err, c.wantErr)
			}
			if c.wantErr == nil && got.ID != pred.ID {
				t.Fatalf("eligible: prediction ID = %v, want %v", got.ID, pred.ID)
			}
			decided := false
			err = del.Settle(ctx, d.ws, &DelegatedDecision{PredictionID: pred.ID}, "proposal", proposal, decider, c.decision, ask, func() error {
				decided = true
				return nil
			})
			if !errors.Is(err, ErrDelegationNotEligible) || decided {
				t.Fatalf("Settle: err = %v, decide called = %v; want refusal without deciding", err, decided)
			}
			if n := d.fx.Count(t, `SELECT COUNT(*) FROM proposal WHERE workspace_id = $1 AND id = $2 AND state = 'pending'`, d.ws, proposal); n != 1 {
				t.Fatalf("the refused proposal is no longer pending")
			}
			if n := d.fx.Count(t, `SELECT COUNT(*) FROM decision_prediction WHERE workspace_id = $1 AND id = $2 AND applied_by_delegation = false AND resolved_at IS NULL`, d.ws, pred.ID); n != 1 {
				t.Fatalf("the refused prediction was resolved or applied")
			}
		})
	}
}

func TestAutoDisableOnTwoReverts(t *testing.T) {
	d := newDecideEnv(t)
	ctx := context.Background()
	del := d.props.Principal.delegation()
	first := d.delegatedRejection(t)
	second := d.delegatedRejection(t)

	if err := del.OnReverted(ctx, d.ws, PrincipalActor{Type: GovernanceActorMember, ID: d.member}, first.ID); err != nil {
		t.Fatalf("first revert: %v", err)
	}
	if n := d.fx.Count(t, `SELECT COUNT(*) FROM principal_delegation WHERE workspace_id = $1 AND disabled_at IS NULL`, d.wsID); n != 1 {
		t.Fatalf("after one revert the delegation is off")
	}
	if err := del.OnReverted(ctx, d.ws, PrincipalActor{Type: GovernanceActorMember, ID: d.member}, second.ID); err != nil {
		t.Fatalf("second revert: %v", err)
	}
	if n := d.fx.Count(t, `SELECT COUNT(*) FROM principal_delegation WHERE workspace_id = $1 AND disabled_at IS NULL`, d.wsID); n != 0 {
		t.Fatalf("after two reverts the delegation is still on")
	}
	if n := d.fx.Count(t, `SELECT COUNT(*) FROM principal_delegation WHERE workspace_id = $1 AND disabled_reason <> ''`, d.wsID); n != 1 {
		t.Fatalf("the disable has no reason")
	}
	if n := d.fx.Count(t, `SELECT COUNT(*) FROM governance_event WHERE workspace_id = $1 AND kind = 'principal_delegation_disabled'`, d.wsID); n != 1 {
		t.Fatalf("%d disabled events, want 1", n)
	}
}

// A delegated decision can be undone within 72 hours, and only by the person it was made for.
func TestRevertWindowAndActor(t *testing.T) {
	d := newDecideEnv(t)
	ctx := context.Background()
	del := d.props.Principal.delegation()
	pred := d.delegatedApproval(t)
	if err := del.OnReverted(ctx, d.ws, PrincipalActor{Type: GovernanceActorMember, ID: dbid.NewV7()}, pred.ID); !errors.Is(err, ErrPrincipalForbidden) {
		t.Fatalf("another member reverting: err = %v, want ErrPrincipalForbidden", err)
	}
	d.fx.Exec(t, `UPDATE decision_prediction SET resolved_at = now() - interval '73 hours' WHERE id = $1`, pred.ID)
	if err := del.OnReverted(ctx, d.ws, PrincipalActor{Type: GovernanceActorMember, ID: d.member}, pred.ID); !errors.Is(err, ErrDelegationRevertWindow) {
		t.Fatalf("revert after 73 hours: err = %v, want ErrDelegationRevertWindow", err)
	}
}

func TestAutoDisableBelow80(t *testing.T) {
	dt := newDelegationTest(t)
	const kind = "proposal:hire"
	dt.seedResolved(t, kind, 100, trueN(20))
	ctx := context.Background()
	if err := dt.del().Enable(ctx, dt.owner, dt.ws, dt.owner.ID, kind, 0.9); err != nil {
		t.Fatalf("enable: %v", err)
	}
	// Forty newer predictions, half missed, then the window's tail of matched ones: 30 of 50.
	newer := make([]bool, 0, 40)
	for i := 0; i < 40; i++ {
		newer = append(newer, i%2 == 0)
	}
	dt.seedResolved(t, kind, 1, newer)
	if err := dt.del().ReviewAccuracy(ctx, dt.ws, dt.owner.ID, kind); err != nil {
		t.Fatalf("review: %v", err)
	}
	if n := dt.Count(t, `SELECT COUNT(*) FROM principal_delegation WHERE workspace_id = $1 AND disabled_at IS NULL`, dt.WorkspaceID); n != 0 {
		t.Fatalf("with 60%% matched over the window the delegation is still on")
	}
}

func trueN(n int) []bool {
	out := make([]bool, n)
	for i := range out {
		out[i] = true
	}
	return out
}

func falseN(n int) []bool {
	return make([]bool, n)
}

// Deleting a profile removes its delegations (spec 6.6).
func TestDeleteRemovesDelegations(t *testing.T) {
	dt := newDelegationTest(t)
	const kind = "proposal:hire"
	dt.seedResolved(t, kind, 1, trueN(25))
	if err := dt.del().Enable(context.Background(), dt.owner, dt.ws, dt.owner.ID, kind, 0.9); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if err := dt.svc.Delete(context.Background(), dt.owner, dt.ws, dt.owner.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if n := dt.Count(t, `SELECT COUNT(*) FROM principal_delegation WHERE workspace_id = $1`, dt.WorkspaceID); n != 0 {
		t.Fatalf("%d delegation rows left after delete", n)
	}
}

// Delegated checks stay open until their verification can be reverted safely.
func TestDelegatedManualCheckRefused(t *testing.T) {
	vf := newVerificationFixture(t)
	ctx := context.Background()
	boss, err := vf.q.GetMemberByUserAndWorkspace(ctx, db.GetMemberByUserAndWorkspaceParams{UserID: vf.member.ID, WorkspaceID: vf.ws})
	if err != nil {
		t.Fatalf("boss member: %v", err)
	}
	vf.Exec(t, `UPDATE workspace SET secretary_agent_id = $2 WHERE id = $1`, vf.WorkspaceID, util.MustParseUUID(vf.verifier))
	vf.Exec(t, `INSERT INTO principal_profile (workspace_id, member_id, status, consent_at, share_with_owners) VALUES ($1, $2, 'active', now(), false)`, vf.WorkspaceID, boss.ID)
	for i := 0; i < 25; i++ {
		vf.Insert(t, "decision_prediction", testutil.Cols{
			"workspace_id": vf.WorkspaceID, "member_id": util.UUIDToString(boss.ID),
			"subject_type": "outcome_check", "subject_id": util.UUIDToString(dbid.NewV7()),
			"decision_kind": "outcome", "predicted": "pass", "confidence": 0.9,
			"actual": "pass", "matched": true, "resolved_at": time.Now().Add(-time.Duration(i+1) * time.Minute),
		})
	}
	// Criteria are written only while durable_outcomes is on (VerificationService).
	p := featureflag.NewStaticProvider()
	p.Set(featureflags.DurablePrincipal, featureflag.Rule{Default: true})
	p.Set(featureflags.DurableOutcomes, featureflag.Rule{Default: true})
	flags := featureflag.NewService(p)
	vf.checks.Flags = flags
	predictions := &PredictionService{Queries: vf.q, TxStarter: sharedTestPool(t), Flags: flags}
	if err := predictions.delegation().Enable(ctx, PrincipalActor{Type: GovernanceActorMember, ID: boss.ID}, vf.ws, boss.ID, "outcome", 0.9); err != nil {
		t.Fatalf("enable: %v", err)
	}

	issue := vf.doneIssue(t, vf.doer)
	c := vf.addCriterion(t, issue, "The page loads.", "manual", map[string]any{})
	outcome := vf.currentOutcome(t, issue)
	pred, err := predictions.Record(ctx, PrincipalActor{Type: GovernanceActorAgent, ID: util.MustParseUUID(vf.verifier)}, PredictionInput{
		WorkspaceID: vf.ws, MemberID: boss.ID, SubjectType: "outcome_check", SubjectID: outcome.ID,
		DecisionKind: "outcome", Predicted: "pass", Confidence: 0.95,
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if _, err := vf.checks.RecordAsPrincipal(ctx, vf.ws, vf.member.ID, outcome.ID,
		VerificationInput{CriterionID: c.ID, Result: "pass"}, DelegatedDecision{PredictionID: pred.ID}); !errors.Is(err, ErrDelegationNotEligible) {
		t.Fatalf("delegated check: %v", err)
	}
	if n := vf.Count(t, `SELECT COUNT(*) FROM outcome_verification WHERE workspace_id=$1 AND outcome_id=$2`, vf.ws, outcome.ID); n != 0 {
		t.Fatalf("verifications = %d", n)
	}
}

// TestDelegatedDecisionLogged: a decision applied by delegation writes exactly one
// principal_delegated_decision governance event, carrying the 72-hour undo window. The undo works
// inside that window and is refused after it (spec 6.5). The decisions go through Proposals.Decide,
// the path a delegated decision takes.
func TestDelegatedDecisionLogged(t *testing.T) {
	d := newDecideEnv(t)
	ctx := context.Background()
	actor := PrincipalActor{Type: GovernanceActorMember, ID: d.member}
	decide := func(decision string) (pgtype.UUID, db.DecisionPrediction) {
		t.Helper()
		proposal, pred := d.predicted(t, decision, "proposal:general", 0.95)
		if _, err := d.props.Decide(ctx, ProposalDecideParams{
			WorkspaceID: d.ws, ProposalID: proposal, DeciderID: d.owner, Decision: decision,
			Delegated: &DelegatedDecision{PredictionID: pred.ID},
		}); err != nil {
			t.Fatalf("delegated %s: %v", decision, err)
		}
		return proposal, pred
	}
	loggedOnce := func(t *testing.T, subject pgtype.UUID) {
		t.Helper()
		if n := d.fx.Count(t, `SELECT COUNT(*) FROM governance_event WHERE workspace_id = $1 AND kind = 'principal_delegated_decision' AND subject_id = $2`, d.ws, subject); n != 1 {
			t.Fatalf("delegated decision logged %d times, want exactly 1", n)
		}
	}

	proposal, approved := decide(ProposalDecisionApprove)
	loggedOnce(t, approved.ID)
	if n := d.fx.Count(t, `SELECT COUNT(*) FROM governance_event WHERE workspace_id = $1 AND kind = 'principal_delegated_decision' AND subject_id = $2
		AND details->>'revert_window_hours' = '72' AND details->>'acting_as' = 'principal' AND details->>'decision_kind' = 'proposal:general'`, d.ws, approved.ID); n != 1 {
		t.Fatalf("delegated decision event details: %d matching rows, want 1 with a 72-hour window acting as the principal", n)
	}

	// The same prediction cannot apply twice, and the refused attempt logs nothing more.
	if _, err := d.props.Decide(ctx, ProposalDecideParams{
		WorkspaceID: d.ws, ProposalID: proposal, DeciderID: d.owner, Decision: ProposalDecisionApprove,
		Delegated: &DelegatedDecision{PredictionID: approved.ID},
	}); !errors.Is(err, ErrDelegationNotEligible) {
		t.Fatalf("second delegated approval: err = %v, want ErrDelegationNotEligible", err)
	}
	loggedOnce(t, approved.ID)

	// Inside the window the person can undo a delegated rejection; the undo is logged once and the proposal is pending again.
	rejectedProposal, rejected := decide(ProposalDecisionReject)
	loggedOnce(t, rejected.ID)
	if err := d.props.Principal.delegation().OnReverted(ctx, d.ws, actor, rejected.ID); err != nil {
		t.Fatalf("undo within 72 hours: %v", err)
	}
	if n := d.fx.Count(t, `SELECT COUNT(*) FROM governance_event WHERE workspace_id = $1 AND kind = 'principal_delegation_reverted' AND subject_id = $2`, d.ws, rejected.ID); n != 1 {
		t.Fatalf("undo logged %d times, want exactly 1", n)
	}
	if n := d.fx.Count(t, `SELECT COUNT(*) FROM proposal WHERE workspace_id = $1 AND id = $2 AND state = 'pending'`, d.ws, rejectedProposal); n != 1 {
		t.Fatalf("undone proposal is not pending again")
	}

	// After 72 hours the undo is refused and nothing is logged for it.
	_, late := decide(ProposalDecisionReject)
	d.fx.Exec(t, `UPDATE decision_prediction SET resolved_at = $3 WHERE id = $1 AND workspace_id = $2`, late.ID, d.ws, time.Now().Add(-73*time.Hour))
	if err := d.props.Principal.delegation().OnReverted(ctx, d.ws, actor, late.ID); !errors.Is(err, ErrDelegationRevertWindow) {
		t.Fatalf("undo after 72 hours: err = %v, want ErrDelegationRevertWindow", err)
	}
	if n := d.fx.Count(t, `SELECT COUNT(*) FROM governance_event WHERE workspace_id = $1 AND kind = 'principal_delegation_reverted' AND subject_id = $2`, d.ws, late.ID); n != 0 {
		t.Fatalf("refused undo logged %d times, want 0", n)
	}
}
