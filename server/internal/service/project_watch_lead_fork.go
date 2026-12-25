package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
	"github.com/TuPK/multica/server/pkg/protocol"
)

// SystemRuleProjectWatch marks the rule and the runs the project watch wakes a lead with.
// The rule never fires by itself: it has no schedule and no events.
const SystemRuleProjectWatch = "project_watch"

// watchEvidenceIssues bounds the issues one run is told about; the CLI lists the rest.
const watchEvidenceIssues = 14

func watchOnlineSince(now time.Time) pgtype.Timestamptz {
	return watchTime(now.Add(-time.Duration(RuntimeClaimFreshnessSeconds * float64(time.Second))))
}

// resolveLeads finds who answers for each finding and whether they can be woken now. It
// sets SquadID on the findings to the squad it chose; without one, the project's lead
// agent answers, or nobody.
func (s *ProjectWatchService) resolveLeads(ctx context.Context, q *db.Queries, project db.Project, snap watchSnapshot, findings []watchFinding) (map[pgtype.UUID]watchLead, error) {
	leads := map[pgtype.UUID]watchLead{}
	if len(findings) == 0 {
		return leads, nil
	}
	now := s.now()
	ids := make([]pgtype.UUID, 0, len(snap.InProject))
	for id := range snap.InProject {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, compareWatchIDs)
	requests, err := q.ListWatchRequestLeads(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("load the requests' leads: %w", err)
	}
	// A lead that answers for a request is the one who knows the plan.
	squads := []pgtype.UUID{}
	for _, f := range findings {
		squads = append(squads, f.SquadID)
	}
	for _, r := range requests {
		squads = append(squads, r.SquadID)
	}
	squads = slices.DeleteFunc(squads, func(id pgtype.UUID) bool { return !id.Valid })
	rows, err := q.ListWatchLeads(ctx, db.ListWatchLeadsParams{
		WorkspaceID: project.WorkspaceID, SquadIds: squads, ProjectID: project.ID, OnlineSince: watchOnlineSince(now),
	})
	if err != nil {
		return nil, fmt.Errorf("load leads: %w", err)
	}
	usable := map[pgtype.UUID]db.ListWatchLeadsRow{}
	agents := []pgtype.UUID{}
	for _, r := range rows {
		usable[r.SquadID] = r
		agents = append(agents, r.AgentID)
	}
	runs, err := q.ListWatchLeadRuns(ctx, db.ListWatchLeadRunsParams{ProjectID: project.ID, AgentIds: agents, Since: watchTime(now.Add(-24 * time.Hour))})
	if err != nil {
		return nil, fmt.Errorf("load the leads' runs: %w", err)
	}

	for i := range findings {
		f := &findings[i]
		if _, ok := usable[f.SquadID]; !ok || !f.SquadID.Valid {
			f.SquadID = pgtype.UUID{}
			for _, r := range requests {
				if _, ok := usable[r.SquadID]; ok && r.SquadID.Valid {
					f.SquadID = r.SquadID
					break
				}
			}
		}
		row, ok := usable[f.SquadID]
		if !ok {
			continue
		}
		lead, known := leads[f.SquadID]
		if !known {
			lead = watchLead{AgentID: row.AgentID, SquadID: row.SquadID}
			for _, r := range requests {
				if r.SquadID == row.SquadID && (r.SquadID.Valid || r.AgentID == row.AgentID) && watchCarriesRun(snap, r.IssueID) {
					lead.AnchorIssueID = r.IssueID
				}
			}
		}
		if !lead.AnchorIssueID.Valid && watchCarriesRun(snap, f.IssueID) {
			lead.AnchorIssueID = f.IssueID
		}
		leads[f.SquadID] = lead
	}
	for key, lead := range leads {
		if leads[key], err = s.leadState(ctx, q, lead, usable[key], runs, now); err != nil {
			return nil, err
		}
	}
	return leads, nil
}

// watchCarriesRun reports whether a run can be started on the issue: parked work and work
// with an open blocker holds every run.
func watchCarriesRun(snap watchSnapshot, id pgtype.UUID) bool {
	issue, open := snap.Issues[id]
	return open && !issue.Backlog && len(issue.BlockedBy) == 0
}

func (s *ProjectWatchService) leadState(ctx context.Context, q *db.Queries, lead watchLead, row db.ListWatchLeadsRow, runs []db.ListWatchLeadRunsRow, now time.Time) (watchLead, error) {
	held := false
	for _, r := range runs {
		if r.AgentID != lead.AgentID {
			continue
		}
		if r.FromWatch && r.SquadID == lead.SquadID {
			lead.WakesLastDay++
			if r.CreatedAt.Time.After(lead.LastWake) {
				lead.LastWake = r.CreatedAt.Time
			}
		}
		if r.Unfinished && (r.FromWatch || r.IssueID == lead.AnchorIssueID) {
			lead.Pending = true
			held = held || r.BudgetHeld
			if !r.Begun && (lead.PendingSince.IsZero() || r.CreatedAt.Time.Before(lead.PendingSince)) {
				lead.PendingSince = r.CreatedAt.Time
			}
		}
	}
	if !lead.AnchorIssueID.Valid || !row.RuntimeOnline || held || row.AutonomyLevel <= AutonomyLevelSuggest {
		return lead, nil
	}
	issue, err := q.GetIssue(ctx, lead.AnchorIssueID)
	if err != nil {
		return lead, fmt.Errorf("load the lead's issue: %w", err)
	}
	agent, err := q.GetAgent(ctx, lead.AgentID)
	if err != nil {
		return lead, fmt.Errorf("load the lead: %w", err)
	}
	as, err := (&IssueWakeupService{Tasks: s.Tasks}).childDoneRunAs(ctx, issue, agent)
	if err != nil {
		return lead, err
	}
	err = s.Tasks.guardRunProjectAccess(ctx, issue, agent, as.UserID, as.AccountableUserID)
	if err != nil && !errors.Is(err, ErrProjectAccessDenied) {
		return lead, err
	}
	lead.Runnable = err == nil
	return lead, nil
}

// wakeLead starts one run of a lead for every finding of the action that still holds.
func (s *ProjectWatchService) wakeLead(ctx context.Context, project db.Project, action watchAction) (bool, error) {
	wakeups := &IssueWakeupService{Tasks: s.Tasks}
	queries := s.Tasks.Queries
	agent, err := queries.GetAgent(ctx, action.Lead.AgentID)
	if err != nil {
		return false, fmt.Errorf("load the lead: %w", err)
	}
	anchor, err := queries.GetIssue(ctx, action.Lead.AnchorIssueID)
	if err != nil {
		return false, fmt.Errorf("load the lead's issue: %w", err)
	}
	as, err := wakeups.childDoneRunAs(ctx, anchor, agent)
	if err != nil {
		return false, err
	}
	overlay, err := s.Tasks.buildRuntimeMCPOverlay(ctx, as.UserID, agent)
	if err != nil {
		return false, err
	}
	headSHA := s.Tasks.ResolveIssueReviewSHAParam(ctx, anchor.ID)

	var task db.AgentTaskQueue
	var activity wakeupActivity
	did, err := s.inAction(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := lockTaskOwners(ctx, tx, agent, anchor.ID); err != nil {
			return err
		}
		issue, err := q.LockWakeupIssue(ctx, anchor.ID)
		if err != nil {
			return fmt.Errorf("lock the lead's issue: %w", err)
		}
		snap, results, err := s.recheck(ctx, tx, q, project.WorkspaceID, project.ID)
		if err != nil {
			return err
		}
		if verdict, err := CompanyVerdict(ctx, q, project.WorkspaceID, RunClassRoutine, s.now()); err != nil {
			return err
		} else if !verdict.Admit {
			return errWatchChanged
		}
		rows, err := q.ListWatchFindingsByID(ctx, action.Findings)
		if err != nil {
			return fmt.Errorf("load findings: %w", err)
		}
		rows = slices.DeleteFunc(rows, func(f db.ProjectWatchFinding) bool {
			r := results[f.IssueID]
			return !snap.InProject[f.IssueID] || r.State != watchStalled || string(r.Kind) != f.Kind
		})
		if len(rows) == 0 || !watchCarriesRun(snap, issue.ID) {
			return errWatchChanged
		}
		now := s.now()
		leads, err := q.ListWatchLeads(ctx, db.ListWatchLeadsParams{WorkspaceID: project.WorkspaceID, SquadIds: []pgtype.UUID{action.Lead.SquadID}, ProjectID: project.ID, OnlineSince: watchOnlineSince(now)})
		if err != nil {
			return fmt.Errorf("load the lead: %w", err)
		}
		i := slices.IndexFunc(leads, func(r db.ListWatchLeadsRow) bool { return r.SquadID == action.Lead.SquadID && r.AgentID == agent.ID })
		if i < 0 {
			return errWatchChanged
		}
		runs, err := q.ListWatchLeadRuns(ctx, db.ListWatchLeadRunsParams{ProjectID: project.ID, AgentIds: []pgtype.UUID{agent.ID}, Since: watchTime(now.Add(-24 * time.Hour))})
		if err != nil {
			return fmt.Errorf("load the lead's runs: %w", err)
		}
		lead, err := s.leadState(ctx, q, watchLead{AgentID: agent.ID, SquadID: action.Lead.SquadID, AnchorIssueID: issue.ID}, leads[i], runs, now)
		if err != nil {
			return err
		}
		if !lead.Runnable || lead.Pending || lead.WakesLastDay >= watchMaxLeadPerDay {
			return errWatchChanged
		}

		rule, err := ensureProjectWatchRule(ctx, q, issue)
		if err != nil {
			return err
		}
		note, err := s.leadNote(ctx, q, project, rows, snap, results)
		if err != nil {
			return err
		}
		usage := lead.SquadID
		if !usage.Valid {
			usage = resolveIssueOriginSquadID(ctx, q, issue, agent.ID)
		}
		source, delegatedFrom, _, _ := attributionCreateParams(as)
		contextJSON, _ := json.Marshal(map[string]any{"wakeup_id": util.UUIDToString(rule.ID), "wakeup_revision": rule.Revision, "wakeup_system": SystemRuleProjectWatch})
		task, err = q.CreateWakeupTask(ctx, db.CreateWakeupTaskParams{
			ID: dbid.NewV7(), AgentID: agent.ID, RuntimeID: agent.RuntimeID, IssueID: issue.ID, Priority: priorityToInt(issue.Priority),
			TriggerSummary: pgtype.Text{String: systemTriggerSummary(rule), Valid: true}, HandoffNote: pgtype.Text{String: note, Valid: true},
			IsLeaderTask: pgtype.Bool{Bool: true, Valid: true}, SquadID: lead.SquadID, UsageSquadID: usage,
			OriginatorUserID: as.UserID, AccountableUserID: as.AccountableUserID, OriginatorSource: source, DelegatedFromTaskID: delegatedFrom,
			RuleVersionID: as.RuleVersionID, TriggerEvidenceKind: pgtype.Text{String: "issue_wakeup", Valid: true}, TriggerEvidenceRefID: rule.ID,
			HeadSha: headSHA, WakeupContext: contextJSON, RuntimeMcpOverlay: overlay.Overlay, RuntimeConnectedApps: overlay.ConnectedApps,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return errWatchChanged
		}
		if err != nil {
			return fmt.Errorf("create the lead's run: %w", err)
		}
		for _, f := range rows {
			if err := changedOne(q.ClaimWatchLeadWake(ctx, db.ClaimWatchLeadWakeParams{ID: f.ID, Expected: f.LeadWakes, LeadWakes: f.LeadWakes + 1, Now: watchTime(now), TaskID: task.ID})); err != nil {
				return err
			}
		}
		if err := linkRequestReplySession(ctx, q, issue, task, as.UserID); err != nil {
			return err
		}
		if err := q.AdvanceIssueWakeup(ctx, db.AdvanceIssueWakeupParams{ID: rule.ID, Enabled: true, LastTaskID: task.ID}); err != nil {
			return err
		}
		if err := q.CountWakeupFires(ctx, rule.ID); err != nil {
			return err
		}
		activity, err = recordWakeupActivity(ctx, q, rule, wakeupActivityTriggered, "system", pgtype.UUID{},
			map[string]any{"rule": SystemRuleProjectWatch, "outcome": "woke", "task_id": util.UUIDToString(task.ID), "total": len(rows),
				"target_type": "agent", "target_id": util.UUIDToString(agent.ID)})
		return err
	})
	if !did || err != nil {
		return false, err
	}
	wakeups.publishWakeupActivities(activity)
	s.Tasks.broadcastTaskEvent(ctx, protocol.EventTaskQueued, task)
	s.Tasks.NotifyTaskEnqueued(ctx, task)
	return true, nil
}

func ensureProjectWatchRule(ctx context.Context, q *db.Queries, issue db.Issue) (db.IssueWakeup, error) {
	rule, err := q.GetSystemWakeup(ctx, db.GetSystemWakeupParams{IssueID: issue.ID, SystemRule: systemRuleText(SystemRuleProjectWatch)})
	if errors.Is(err, pgx.ErrNoRows) {
		rule, err = q.CreateSystemWakeup(ctx, db.CreateSystemWakeupParams{
			ID: dbid.NewV7(), WorkspaceID: issue.WorkspaceID, IssueID: issue.ID, EventTypes: []string{}, Enabled: true, SystemRule: systemRuleText(SystemRuleProjectWatch),
		})
	}
	if err != nil {
		return rule, fmt.Errorf("load the project watch rule: %w", err)
	}
	return rule, nil
}

func (s *ProjectWatchService) leadNote(ctx context.Context, q *db.Queries, project db.Project, findings []db.ProjectWatchFinding, snap watchSnapshot, results map[pgtype.UUID]watchResult) (string, error) {
	ids := make([]pgtype.UUID, len(findings))
	for i, f := range findings {
		ids[i] = f.IssueID
	}
	facts, err := q.ListWatchFacts(ctx, db.ListWatchFactsParams{WorkspaceID: project.WorkspaceID, Ids: ids})
	if err != nil {
		return "", fmt.Errorf("load issues: %w", err)
	}
	parked := 0
	for id := range snap.InProject {
		if results[id].State == watchParked {
			parked++
		}
	}
	lines := []watchEvidenceLine{}
	for _, f := range findings {
		for _, fact := range facts {
			if fact.ID == f.IssueID {
				lines = append(lines, watchEvidenceLine{Identifier: fact.IssuePrefix + "-" + strconv.Itoa(int(fact.Number)), Status: fact.Status,
					Kind: results[f.IssueID].Kind, Behind: results[f.IssueID].Behind})
			}
		}
	}
	return watchEvidence(util.UUIDToString(project.ID), lines, parked), nil
}

type watchEvidenceLine struct {
	Identifier, Status string
	Kind               watchKind
	Behind             int
}

var watchKindText = map[watchKind]string{
	watchRunFailedInfra: "the last run failed on the platform or the provider, and running it again did not help",
	watchReleaseMissed:  "what it waited for is done, but no run began",
	watchRunFailed:      "the last run failed",
	watchRunEndedOpen:   "the last run ended and the issue is still open",
	watchHeadNotStarted: "nobody has started it",
	watchWaitCycle:      "it waits for issues that wait for it",
	watchWakeDead:       "the wakeup it waits for can no longer fire",
	watchNoRunner:       "it has no assignee that can run",
	watchRequestOpen:    "all other work of the project is over and this request is still open",
}

// watchEvidence is what the lead's run is told. The lead starts from the causes, so it
// does not spend its run on finding them.
func watchEvidence(projectID string, lines []watchEvidenceLine, parked int) string {
	var b strings.Builder
	b.WriteString("The platform found work in this project that has no run and nothing it is waiting for. It already checked the whole project; do not scan it again.\n\n")
	for i, l := range lines {
		if i == watchEvidenceIssues {
			fmt.Fprintf(&b, "…and %d more: `delegora project watch %s`.\n", len(lines)-i, projectID)
			break
		}
		text := watchKindText[l.Kind]
		if text == "" {
			text = "nothing explains why it stands still"
		}
		fmt.Fprintf(&b, "- %s (%s): %s.", l.Identifier, l.Status, text)
		if l.Behind == 1 {
			b.WriteString(" 1 issue waits behind it.")
		} else if l.Behind > 1 {
			fmt.Fprintf(&b, " %d issues wait behind it.", l.Behind)
		}
		if l.Kind == watchRequestOpen && parked > 0 {
			fmt.Fprintf(&b, " Issues in the backlog that were never started: %d.", parked)
		}
		b.WriteString("\n")
	}
	b.WriteString("\nFor each issue, end with one of these: start or queue its next run; record what it waits for (a blocker, a queue position or a wakeup with a deadline); or assign it to a person or file a proposal when only a person can decide. Close a request whose work is over with its final report. A comment alone leaves the issue stalled.\n")
	return b.String()
}
