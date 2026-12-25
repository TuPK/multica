package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// newSquad adds a squad with its own leader and machine.
func (c actClock) newSquad(t *testing.T, name string) (squad, leader, runtime string) {
	t.Helper()
	runtime = c.Runtime(t, name+" machine", testutil.Cols{"status": "online", "last_seen_at": testutil.Raw("now()+interval '1 year'")})
	leader = c.Agent(t, name+" lead", runtime)
	return c.Squad(t, name, leader), leader, runtime
}

func (c actClock) projectRow(t *testing.T) db.Project {
	t.Helper()
	p, err := c.q.GetProjectInWorkspace(context.Background(), db.GetProjectInWorkspaceParams{ID: parseTestUUID(t, c.project), WorkspaceID: parseTestUUID(t, c.WorkspaceID)})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// leads resolves the lead of each issue, which all stand still.
func (c actClock) leads(t *testing.T, issues ...string) ([]watchFinding, map[pgtype.UUID]watchLead) {
	t.Helper()
	ids := []pgtype.UUID{}
	for _, id := range issues {
		ids = append(ids, parseTestUUID(t, id))
	}
	facts, err := c.q.ListWatchFacts(context.Background(), db.ListWatchFactsParams{WorkspaceID: parseTestUUID(t, c.WorkspaceID), Ids: ids})
	if err != nil {
		t.Fatal(err)
	}
	findings := []watchFinding{}
	for _, id := range ids {
		for _, f := range facts {
			if f.ID == id {
				findings = append(findings, watchFinding{ID: id, IssueID: id, Kind: watchRunEndedOpen, SquadID: f.SquadID})
			}
		}
	}
	leads, err := c.s.resolveLeads(context.Background(), c.q, c.projectRow(t), c.snapshot(t, c.project), findings)
	if err != nil {
		t.Fatal(err)
	}
	return findings, leads
}

// wake wakes the lead of the project's confirmed findings.
func (c actClock) wake(t *testing.T) (bool, []db.ProjectWatchFinding) {
	t.Helper()
	rows := c.findings(t)
	issues, action := []string{}, watchAction{Kind: actWakeLead}
	for _, f := range rows {
		issues = append(issues, util.UUIDToString(f.IssueID))
		action.Findings = append(action.Findings, f.ID)
	}
	findings, leads := c.leads(t, issues...)
	action.Lead = leads[findings[0].SquadID]
	c.Cleanup(t, "DELETE FROM agent_task_queue WHERE agent_id=$1", util.UUIDToString(action.Lead.AgentID))
	did, err := c.s.wakeLead(context.Background(), c.projectRow(t), action)
	if err != nil {
		t.Fatal(err)
	}
	return did, c.findings(t)
}

// squadStall is an issue of a squad whose work ended, confirmed as stalled.
func (c actClock) squadStall(t *testing.T, squad string, n int) []string {
	t.Helper()
	issues := []string{}
	for range n {
		issue := c.issue(t, "squad work", testutil.Cols{"assignee_type": "squad", "assignee_id": squad})
		c.watchFixture.run(t, issue, "completed")
		issues = append(issues, issue)
	}
	c.look(t)
	c.pass(t, 20*time.Minute)
	return issues
}

func TestResolveLeadOrder(t *testing.T) {
	c := newActClock(t)
	owner, ownerLead, _ := c.newSquad(t, "owner")
	home, homeLead, _ := c.newSquad(t, "home")
	asker, askerLead, _ := c.newSquad(t, "asker")
	member := c.Agent(t, "home member", c.runtime, testutil.Cols{"home_squad_id": home})

	bySquad := c.issue(t, "of a squad", testutil.Cols{"assignee_type": "squad", "assignee_id": owner})
	byHome := c.issue(t, "of a squad's agent", testutil.Cols{"assignee_id": member})
	alone := c.issue(t, "of an agent without a squad")
	check := func(name, issue, squad, agent, anchor string) {
		t.Helper()
		findings, leads := c.leads(t, issue)
		lead := leads[findings[0].SquadID]
		if util.UUIDToString(lead.SquadID) != squad || util.UUIDToString(lead.AgentID) != agent || util.UUIDToString(lead.AnchorIssueID) != anchor || lead.Runnable != (agent != "") {
			t.Errorf("%s: lead %+v, want squad %s, agent %s on %s", name, lead, squad, agent, anchor)
		}
	}
	check("nobody", alone, "", "", "")
	c.Exec(t, "UPDATE project SET lead_type='agent', lead_id=$2 WHERE id=$1", c.project, c.agent)
	check("the project's lead", alone, "", c.agent, alone)
	request := c.issue(t, "request", testutil.Cols{"assignee_type": "squad", "assignee_id": asker})
	c.watchFixture.run(t, request, "completed", testutil.Cols{"agent_id": askerLead, "is_leader_task": true, "squad_id": asker})
	check("the squad of the request", alone, asker, askerLead, request)
	check("the squad of the assigned agent", byHome, home, homeLead, byHome)
	check("the assigned squad", bySquad, owner, ownerLead, bySquad)
	c.Exec(t, "UPDATE squad SET archived_at=now() WHERE id=$1", owner)
	check("an archived squad is passed over", bySquad, asker, askerLead, request)
	c.Exec(t, "UPDATE issue SET status='backlog' WHERE id=$1", request)
	check("a parked request holds runs", alone, asker, askerLead, alone)
}

func TestWakeLeadCoversAllFindingsInOneRun(t *testing.T) {
	c := newActClock(t)
	squad, leader, _ := c.newSquad(t, "squad")
	c.squadStall(t, squad, 3)
	did, findings := c.wake(t)
	if !did {
		t.Fatal("the lead was not woken")
	}
	var tasks []db.AgentTaskQueue
	for _, f := range findings {
		if f.LeadWakes != 1 || f.LastTaskID != findings[0].LastTaskID || !f.LastTaskID.Valid {
			t.Errorf("finding: %d wakes, run %v", f.LeadWakes, f.LastTaskID)
		}
		tasks = append(tasks, c.runs(t, util.UUIDToString(f.IssueID))...)
	}
	woken := 0
	for _, task := range tasks {
		if task.Status != "queued" {
			continue
		}
		woken++
		note := task.HandoffNote.String
		if util.UUIDToString(task.AgentID) != leader || !task.IsLeaderTask || util.UUIDToString(task.SquadID) != squad ||
			strings.Count(note, "the last run ended and the issue is still open") != 3 {
			t.Errorf("run of %v (leader %v, squad %v):\n%s", task.AgentID, task.IsLeaderTask, task.SquadID, note)
		}
	}
	if woken != 1 {
		t.Errorf("%d runs, want 1", woken)
	}
	if again, _ := c.wake(t); again {
		t.Error("the lead was woken again while its run waits")
	}
}

func TestWakeLeadRespectsPauseQuietBudgetAndAutonomy(t *testing.T) {
	for name, tc := range map[string]struct {
		change   string
		runnable bool
	}{
		"company paused":  {"UPDATE workspace SET company_state='paused' WHERE id=$1", true},
		"project paused":  {"UPDATE project SET status='paused' WHERE workspace_id=$1", true},
		"quiet hours":     {"UPDATE workspace SET quiet_enabled=true, quiet_start='00:00', quiet_end='23:59', quiet_timezone='UTC' WHERE id=$1", true},
		"suggest only":    {"UPDATE squad SET autonomy_level=0 WHERE workspace_id=$1", false},
		"machine offline": {"UPDATE agent_runtime SET status='offline' WHERE workspace_id=$1", false},
	} {
		t.Run(name, func(t *testing.T) {
			c := newActClock(t)
			squad, _, _ := c.newSquad(t, "squad")
			issues := c.squadStall(t, squad, 1)
			c.Exec(t, tc.change, c.WorkspaceID)
			if did, findings := c.wake(t); did || findings[0].LeadWakes != 0 {
				t.Error("the lead was woken")
			}
			findings, leads := c.leads(t, issues...)
			if lead := leads[findings[0].SquadID]; lead.Runnable != tc.runnable {
				t.Errorf("runnable = %v, want %v", lead.Runnable, tc.runnable)
			}
		})
	}
}

func TestLeadHeldByBudgetIsNotRunnable(t *testing.T) {
	c := newActClock(t)
	squad, _, _ := c.newSquad(t, "squad")
	issues := c.squadStall(t, squad, 1)
	if did, _ := c.wake(t); !did {
		t.Fatal("the lead was not woken")
	}
	findings, leads := c.leads(t, issues...)
	if lead := leads[findings[0].SquadID]; !lead.Pending || lead.PendingSince.IsZero() || !lead.Runnable || lead.WakesLastDay != 1 {
		t.Fatalf("a waiting run reads as %+v", lead)
	}
	run := c.findings(t)[0].LastTaskID
	c.InsertNoID(t, "budget_hold", testutil.Cols{"workspace_id": c.WorkspaceID, "budget_id": testutil.Raw("gen_random_uuid()"), "task_id": run, "run_class": "delegated"}, "task_id=$1", run)
	findings, leads = c.leads(t, issues...)
	if leads[findings[0].SquadID].Runnable {
		t.Error("a lead without budget reads as runnable")
	}
}

func TestWatchRuleNeverFiresByItself(t *testing.T) {
	c := newActClock(t)
	squad, _, _ := c.newSquad(t, "squad")
	issue := c.squadStall(t, squad, 1)[0]
	if did, _ := c.wake(t); !did {
		t.Fatal("the lead was not woken")
	}
	c.Exec(t, "UPDATE agent_task_queue SET status='completed', completed_at=now() WHERE issue_id=$1 AND status='queued'", issue)
	before := len(c.runs(t, issue))
	c.Exec(t, "UPDATE issue SET status='in_review' WHERE id=$1", issue)
	rule, err := c.q.GetSystemWakeup(context.Background(), db.GetSystemWakeupParams{IssueID: parseTestUUID(t, issue), SystemRule: systemRuleText(SystemRuleProjectWatch)})
	if err != nil {
		t.Fatal(err)
	}
	var due int
	if err := c.Pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM issue_wakeup WHERE id=$1 AND (next_fire_at IS NOT NULL OR expires_at IS NOT NULL))
		+ (SELECT count(*) FROM issue_wakeup_receipt WHERE wakeup_id=$1)`, rule.ID).Scan(&due); err != nil || due != 0 {
		t.Errorf("the rule has a schedule or inputs: %d (%v)", due, err)
	}
	if after := len(c.runs(t, issue)); after != before {
		t.Errorf("the rule started %d runs by itself", after-before)
	}
}

func TestWakeLeadRunIsClaimable(t *testing.T) {
	c := newActClock(t)
	squad, leader, runtime := c.newSquad(t, "squad")
	c.squadStall(t, squad, 1)
	did, findings := c.wake(t)
	if !did {
		t.Fatal("the lead was not woken")
	}
	task, err := c.svc.TaskSvc.ClaimTask(context.Background(), parseTestUUID(t, leader))
	if err != nil || task == nil || task.ID != findings[0].LastTaskID || util.UUIDToString(task.RuntimeID) != runtime {
		t.Fatalf("claimed %+v (%v), want the lead's run", task, err)
	}
	if err := (&IssueWakeupService{Tasks: c.svc.TaskSvc}).CheckClaim(context.Background(), *task); err != nil {
		t.Errorf("the claim is refused: %v", err)
	}
}

func TestWatchEvidenceIsBounded(t *testing.T) {
	lines := []watchEvidenceLine{{Identifier: "ABC-1", Status: "in_progress", Kind: watchRunEndedOpen, Behind: 3}, {Identifier: "ABC-2", Status: "todo", Kind: "new_kind", Behind: 1}}
	for range 60 {
		lines = append(lines, watchEvidenceLine{Identifier: "ABCDEFGHIJ-123456", Status: "in_progress", Kind: watchRunFailedInfra, Behind: 200})
	}
	text := watchEvidence("06cb1f4b-cf8f-4d22-8e21-dca4e6061f3b", lines, 0)
	for _, want := range []string{
		"- ABC-1 (in_progress): the last run ended and the issue is still open. 3 issues wait behind it.\n",
		"- ABC-2 (todo): nothing explains why it stands still. 1 issue waits behind it.\n",
		"…and 48 more: `delegora project watch 06cb1f4b-cf8f-4d22-8e21-dca4e6061f3b`.\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if n := strings.Count(text, "\n"); n > 20 || len(text) > 4000 {
		t.Errorf("%d lines, %d bytes; want at most 20 and 4000", n, len(text))
	}
	text = watchEvidence("p", []watchEvidenceLine{{Identifier: "ABC-1", Status: "in_progress", Kind: watchRequestOpen}}, 4)
	if !strings.Contains(text, "never started: 4.") {
		t.Errorf("the parked issues are not named:\n%s", text)
	}
}
