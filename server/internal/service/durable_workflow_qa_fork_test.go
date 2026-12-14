package service

import (
	"context"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// qaOutcome makes a done outcome for a squad of the given template, whose done
// transition left from fromStatus by actor (an agent id; "" for a member).
func (vf verificationFixture) qaOutcome(t *testing.T, templateKey, fromStatus, actorID string) (string, db.WorkOutcome) {
	t.Helper()
	issue := vf.doneIssue(t, vf.doer)
	o := vf.currentOutcome(t, issue)
	squad := vf.Squad(t, "qa squad", vf.doer, testutil.Cols{"template_key": templateKey})
	vf.Cleanup(t, `DELETE FROM squad WHERE id = $1`, squad)
	vf.Exec(t, `UPDATE work_outcome SET squad_id = $2 WHERE id = $1`, util.UUIDToString(o.ID), squad)
	actorType := "agent"
	if actorID == "" {
		actorType, actorID = "member", vf.UserID
	}
	vf.Exec(t, `UPDATE issue_status_transition SET from_status_key = $2, actor_type = $3, actor_id = $4 WHERE id = $1`,
		util.UUIDToString(o.DoneTransitionID), fromStatus, actorType, actorID)
	return issue, vf.currentOutcome(t, issue)
}

func (vf verificationFixture) qaCriteria(t *testing.T, issue string) {
	t.Helper()
	vf.addCriterion(t, issue, "Judged", "agent_judgment", map[string]any{"rubric": "ok?"})
	vf.addCriterion(t, issue, "Command", "command", map[string]any{"run": "true", "expect_exit": 0})
	vf.addCriterion(t, issue, "Manual", "manual", nil)
}

// qaPassed reports whether any check of the outcome was taken from the QA step.
func (vf verificationFixture) qaPassed(t *testing.T, o db.WorkOutcome) bool {
	t.Helper()
	for _, r := range verificationsOf(t, vf.principalFixture, util.UUIDToString(o.ID)) {
		if strings.HasPrefix(r.Note, "Passed by the squad's QA step") {
			return true
		}
	}
	return false
}

func (vf verificationFixture) schedule(t *testing.T, o db.WorkOutcome) {
	t.Helper()
	if err := vf.checks.Schedule(context.Background(), o); err != nil {
		t.Fatalf("schedule: %v", err)
	}
}

func (vf verificationFixture) taskCount(t *testing.T, o db.WorkOutcome) int {
	t.Helper()
	return vf.Count(t, `SELECT count(*) FROM outcome_check_task WHERE outcome_id = $1`, util.UUIDToString(o.ID))
}

func TestWorkflowQAPassRecordsSystemChecks(t *testing.T) {
	vf := newVerificationFixture(t)
	issue, o := vf.qaOutcome(t, "sdlc_greenfield", "qa", vf.verifier)
	vf.qaCriteria(t, issue)
	vf.schedule(t, o)

	rows := verificationsOf(t, vf.principalFixture, util.UUIDToString(o.ID))
	if len(rows) != 2 {
		t.Fatalf("verifications = %+v, want 2 system passes", rows)
	}
	want := "Passed by the squad's QA step: transition " + util.UUIDToString(o.DoneTransitionID) + " by agent " + vf.verifier + "."
	for _, r := range rows {
		if r.VerifierType != "system" || r.Result != "pass" || r.Note != want {
			t.Fatalf("check = %+v, want system pass with note %q", r, want)
		}
	}
	if n := vf.taskCount(t, o); n != 0 {
		t.Fatalf("%d verification tasks enqueued, want none", n)
	}
}

// The Lead sets done straight from in_review: nobody checked it, so the verifier is still assigned.
func TestWorkflowQASkipsWhenLeadSetsDoneFromReview(t *testing.T) {
	vf := newVerificationFixture(t)
	vf.setVerifierSettings(t, map[string]any{"outcome_verifier_agent_id": vf.verifier})
	issue, o := vf.qaOutcome(t, "sdlc_greenfield", "in_review", vf.verifier)
	vf.qaCriteria(t, issue)
	vf.schedule(t, o)

	if vf.qaPassed(t, o) {
		t.Fatal("QA pass recorded for a done set from in_review")
	}
	if n := vf.taskCount(t, o); n == 0 {
		t.Fatal("no verification task for a done set straight from in_review")
	}
}

func TestWorkflowQASkipsSquadWithoutDeclaration(t *testing.T) {
	vf := newVerificationFixture(t)
	vf.setVerifierSettings(t, map[string]any{"outcome_verifier_agent_id": vf.verifier})
	issue, o := vf.qaOutcome(t, "growth_lab", "qa", vf.verifier)
	vf.qaCriteria(t, issue)
	vf.schedule(t, o)

	if vf.qaPassed(t, o) {
		t.Fatal("QA pass recorded for a squad that does not declare workflow_qa")
	}
	if n := vf.taskCount(t, o); n == 0 {
		t.Fatal("no verification task for a squad without the declaration")
	}
}

// In production the QA agent closes the issue it is assigned, so the outcome's agent is the QA
// agent itself. The pass must hold in that shape; the outcome does not record the doer.
func TestWorkflowQAPassWhenQAAgentIsAssignee(t *testing.T) {
	vf := newVerificationFixture(t)
	issue, o := vf.qaOutcome(t, "sdlc_greenfield", "qa", vf.verifier)
	vf.Exec(t, `UPDATE work_outcome SET agent_id = $2 WHERE id = $1`, util.UUIDToString(o.ID), vf.verifier)
	o = vf.currentOutcome(t, issue)
	vf.qaCriteria(t, issue)
	vf.schedule(t, o)

	if !vf.qaPassed(t, o) {
		t.Fatal("no QA pass when the QA agent closed the issue it is assigned")
	}
	if n := vf.taskCount(t, o); n != 0 {
		t.Fatalf("%d verification tasks enqueued, want none", n)
	}
}

func TestWorkflowQAIsIdempotent(t *testing.T) {
	vf := newVerificationFixture(t)
	issue, o := vf.qaOutcome(t, "sdlc_greenfield", "qa", vf.verifier)
	vf.qaCriteria(t, issue)
	vf.schedule(t, o)
	vf.schedule(t, o)

	if n := len(verificationsOf(t, vf.principalFixture, util.UUIDToString(o.ID))); n != 2 {
		t.Fatalf("%d checks after two runs, want 2", n)
	}
}

// A request a member closes after all its sub-issues closed carries no verifier task: each
// sub-issue already passed its own checks.
func TestWorkflowQAPassWhenSubIssuesAreClosed(t *testing.T) {
	vf := newVerificationFixture(t)
	vf.setVerifierSettings(t, map[string]any{"outcome_verifier_agent_id": vf.verifier})
	issue, o := vf.qaOutcome(t, "sdlc_greenfield", "in_review", "")
	child := outcomeIssue(t, vf.principalFixture, "done")
	verificationCleanup(t, vf.principalFixture, child)
	vf.Exec(t, `UPDATE issue SET parent_issue_id = $2 WHERE id = $1`, child, issue)
	vf.qaCriteria(t, issue)
	vf.schedule(t, o)

	if n := vf.taskCount(t, o); n != 0 {
		t.Fatalf("%d verification tasks enqueued for a request whose sub-issues are all closed, want none", n)
	}
	rows := verificationsOf(t, vf.principalFixture, util.UUIDToString(o.ID))
	if len(rows) != 2 {
		t.Fatalf("verifications = %+v, want 2 system passes", rows)
	}
	for _, r := range rows {
		if r.VerifierType != "system" || r.Result != "pass" {
			t.Fatalf("check = %+v, want a system pass", r)
		}
	}
}

// A member's done on a request with an open sub-issue is still checked by the verifier.
func TestWorkflowQASkipsWhenSubIssueIsOpen(t *testing.T) {
	vf := newVerificationFixture(t)
	vf.setVerifierSettings(t, map[string]any{"outcome_verifier_agent_id": vf.verifier})
	issue, o := vf.qaOutcome(t, "sdlc_greenfield", "in_review", "")
	child := outcomeIssue(t, vf.principalFixture, "todo")
	verificationCleanup(t, vf.principalFixture, child)
	vf.Exec(t, `UPDATE issue SET parent_issue_id = $2 WHERE id = $1`, child, issue)
	vf.qaCriteria(t, issue)
	vf.schedule(t, o)

	if vf.qaPassed(t, o) {
		t.Fatal("pass recorded while a sub-issue is still open")
	}
	if n := vf.taskCount(t, o); n == 0 {
		t.Fatal("no verification task while a sub-issue is still open")
	}
}
