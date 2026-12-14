package service

import (
	"context"
	"testing"
	"time"
)

// An issue assigned to a squad is done by the agent of its latest completed task (spec 1.1).
// The outcome must keep that agent, so the agent's track record and verification mode apply.
func TestSquadAssignedOutcomeKeepsLatestCompletedAgent(t *testing.T) {
	f, _ := companyWorkspace(t)
	svc, _ := outcomeService(t, f, true)
	ctx := context.Background()

	agent := f.Agent(t, "squad doer", "")
	squad := f.Squad(t, "doer squad", agent)
	issue := outcomeIssue(t, f, "todo")
	f.Task(t, agent, map[string]any{"issue_id": issue, "status": "completed", "completed_at": time.Now().UTC().Format(time.RFC3339)})
	f.Exec(t, `UPDATE issue SET assignee_type = 'squad', assignee_id = $1, status = 'done' WHERE id = $2`, squad, issue)
	runOutcomeJob(t, svc)

	var gotAgent, gotSquad string
	if err := f.Pool.QueryRow(ctx,
		`SELECT coalesce(agent_id::text, ''), coalesce(squad_id::text, '') FROM work_outcome WHERE issue_id = $1 AND superseded_by IS NULL`,
		issue,
	).Scan(&gotAgent, &gotSquad); err != nil {
		t.Fatal(err)
	}
	if gotAgent != agent {
		t.Fatalf("outcome agent = %q, want %q (the agent of the latest completed task)", gotAgent, agent)
	}
	if gotSquad != squad {
		t.Fatalf("outcome squad = %q, want the issue's squad %q", gotSquad, squad)
	}
}
