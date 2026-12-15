package handler

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// Agent evolution over HTTP: how one agent's settled work has gone, week by week and project
// by project, so a person can see whether the agent is getting better. The pass rate counts a
// pass as 1, a partial as one half and a fail as 0; it is null while nothing has settled.

// evolutionWeekCount is how many weeks, the current one included, the endpoint covers.
const evolutionWeekCount = 12

// evolutionRecurringLimit caps the kinds of failure the evolution response lists.
const evolutionRecurringLimit = 10

// evolutionWorksLimit caps the settled works the evolution response lists, newest first.
const evolutionWorksLimit = 25

// AgentEvolutionTotals sums the settled outcomes over the window.
type AgentEvolutionTotals struct {
	Settled    int64    `json:"settled"`
	Pass       int64    `json:"pass"`
	Partial    int64    `json:"partial"`
	Fail       int64    `json:"fail"`
	Unverified int64    `json:"unverified"`
	PassRate   *float64 `json:"pass_rate"`
}

// AgentEvolutionWeek is one week of the window. A week with no settled work is absent.
type AgentEvolutionWeek struct {
	WeekStart     string   `json:"week_start"`
	Settled       int64    `json:"settled"`
	Pass          int64    `json:"pass"`
	Partial       int64    `json:"partial"`
	Fail          int64    `json:"fail"`
	Unverified    int64    `json:"unverified"`
	PassRate      *float64 `json:"pass_rate"`
	AvgCostMicros float64  `json:"avg_cost_micros"`
}

// AgentEvolutionProject is one project the agent settled work in.
type AgentEvolutionProject struct {
	ProjectID      *string  `json:"project_id"`
	Title          string   `json:"title"`
	Settled        int64    `json:"settled"`
	Pass           int64    `json:"pass"`
	Partial        int64    `json:"partial"`
	Fail           int64    `json:"fail"`
	Unverified     int64    `json:"unverified"`
	PassRate       *float64 `json:"pass_rate"`
	FirstSettledAt string   `json:"first_settled_at"`
	LastSettledAt  string   `json:"last_settled_at"`
}

// AgentEvolutionResponse is the evolution of one agent over the window.
type AgentEvolutionResponse struct {
	AgentID  string                  `json:"agent_id"`
	Since    string                  `json:"since"`
	Weeks    int                     `json:"weeks"`
	Totals   AgentEvolutionTotals    `json:"totals"`
	Series   []AgentEvolutionWeek    `json:"series"`
	Projects []AgentEvolutionProject `json:"projects"`
	// Recurring lists the kinds of failure the agent has, the most repeated first.
	Recurring []AgentRecurringFailure `json:"recurring"`
	// Works lists the newest settled works, one row each.
	Works []AgentEvolutionWork `json:"works"`
	// Steps summarises the agent's work steps: first-attempt pass rate, loops, cost and reasons.
	Steps AgentEvolutionSteps `json:"steps"`
}

// AgentEvolutionWork is one settled work of the agent: its issue, verdict and cost.
type AgentEvolutionWork struct {
	OutcomeID  string `json:"outcome_id"`
	IssueID    string `json:"issue_id"`
	IssueTitle string `json:"issue_title"`
	Verdict    string `json:"verdict"`
	CostMicros int64  `json:"cost_micros"`
	SettledAt  string `json:"settled_at"`
}

// AgentRecurringFailure is one kind of failure and how many times it has happened.
type AgentRecurringFailure struct {
	Title        string   `json:"title"`
	WorkClass    string   `json:"work_class"`
	Verdict      string   `json:"verdict"`
	FailCause    string   `json:"fail_cause"`
	FailedChecks []string `json:"failed_checks"`
	Occurrences  int32    `json:"occurrences"`
	FirstSeenAt  string   `json:"first_seen_at"`
	LastSeenAt   string   `json:"last_seen_at"`
}

// passRateOf is (pass + half the partials) over the verdicts that were checked, or nil when none was.
func passRateOf(pass, partial, fail int64) *float64 {
	n := pass + partial + fail
	if n == 0 {
		return nil
	}
	rate := (float64(pass) + 0.5*float64(partial)) / float64(n)
	return &rate
}

// evolutionSince is the Monday that starts the oldest week of the window.
func evolutionSince(now time.Time) time.Time {
	now = now.UTC().Truncate(24 * time.Hour)
	offset := (int(now.Weekday()) + 6) % 7
	monday := now.AddDate(0, 0, -offset)
	return monday.AddDate(0, 0, -7*(evolutionWeekCount-1))
}

// GetAgentEvolution returns the settled outcomes of one agent by week and by project. It is an
// owner-or-member read like the other outcome reads, and it answers 404 while durable_outcomes
// is off, so the surface does not exist for a company that has not turned it on.
func (h *Handler) GetAgentEvolution(w http.ResponseWriter, r *http.Request) {
	if !featureflags.DurableOutcomesEnabled(r.Context(), h.FeatureFlags) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	agent, ok := h.loadAgentForUser(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	since := evolutionSince(time.Now())
	sinceTS := pgtype.Timestamptz{Time: since, Valid: true}

	weeks, err := h.Queries.ListAgentEvolutionWeeks(r.Context(), db.ListAgentEvolutionWeeksParams{
		WorkspaceID: agent.WorkspaceID, AgentID: agent.ID, Since: sinceTS,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load evolution")
		return
	}
	projects, err := h.Queries.ListAgentEvolutionProjects(r.Context(), db.ListAgentEvolutionProjectsParams{
		WorkspaceID: agent.WorkspaceID, AgentID: agent.ID, Since: sinceTS,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load evolution")
		return
	}

	resp := AgentEvolutionResponse{
		AgentID:  util.UUIDToString(agent.ID),
		Since:    since.Format(time.RFC3339),
		Weeks:    evolutionWeekCount,
		Series:   []AgentEvolutionWeek{},
		Projects: []AgentEvolutionProject{},
	}
	for _, wk := range weeks {
		row := AgentEvolutionWeek{
			WeekStart:     timestampToString(wk.WeekStart),
			Settled:       wk.Settled,
			Pass:          wk.NPass,
			Partial:       wk.NPartial,
			Fail:          wk.NFail,
			Unverified:    wk.NUnverified,
			PassRate:      passRateOf(wk.NPass, wk.NPartial, wk.NFail),
			AvgCostMicros: wk.AvgCostMicros,
		}
		resp.Series = append(resp.Series, row)
		resp.Totals.Settled += row.Settled
		resp.Totals.Pass += row.Pass
		resp.Totals.Partial += row.Partial
		resp.Totals.Fail += row.Fail
		resp.Totals.Unverified += row.Unverified
	}
	resp.Totals.PassRate = passRateOf(resp.Totals.Pass, resp.Totals.Partial, resp.Totals.Fail)

	lessons, err := h.Queries.ListAgentLessons(r.Context(), db.ListAgentLessonsParams{
		WorkspaceID: agent.WorkspaceID, AgentID: agent.ID, RowLimit: evolutionRecurringLimit,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load evolution")
		return
	}
	works, err := h.Queries.ListAgentEvolutionWorks(r.Context(), db.ListAgentEvolutionWorksParams{
		WorkspaceID: agent.WorkspaceID, AgentID: agent.ID, Since: sinceTS, RowLimit: evolutionWorksLimit,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load evolution")
		return
	}
	for _, wk := range works {
		resp.Works = append(resp.Works, AgentEvolutionWork{
			OutcomeID:  util.UUIDToString(wk.OutcomeID),
			IssueID:    util.UUIDToString(wk.IssueID),
			IssueTitle: wk.IssueTitle,
			Verdict:    wk.Verdict,
			CostMicros: wk.CostMicros,
			SettledAt:  timestampToString(wk.SettledAt),
		})
	}

	for _, l := range lessons {
		resp.Recurring = append(resp.Recurring, AgentRecurringFailure{
			Title:        l.Title,
			WorkClass:    l.WorkClass,
			Verdict:      l.Verdict,
			FailCause:    l.FailCause,
			FailedChecks: l.FailedChecks,
			Occurrences:  l.Occurrences,
			FirstSeenAt:  timestampToString(l.FirstSeenAt),
			LastSeenAt:   timestampToString(l.LastSeenAt),
		})
	}

	steps, err := h.Queries.ListAgentWorkSteps(r.Context(), db.ListAgentWorkStepsParams{
		WorkspaceID: agent.WorkspaceID, AgentID: agent.ID, Since: sinceTS,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load evolution")
		return
	}
	resp.Steps = summarizeEvolutionSteps(evolutionStepsFromRows(steps))

	for _, p := range projects {
		var projectID *string
		if p.ProjectID.Valid {
			id := util.UUIDToString(p.ProjectID)
			projectID = &id
		}
		resp.Projects = append(resp.Projects, AgentEvolutionProject{
			ProjectID:      projectID,
			Title:          p.ProjectTitle,
			Settled:        p.Settled,
			Pass:           p.NPass,
			Partial:        p.NPartial,
			Fail:           p.NFail,
			Unverified:     p.NUnverified,
			PassRate:       passRateOf(p.NPass, p.NPartial, p.NFail),
			FirstSettledAt: timestampToString(p.FirstSettledAt),
			LastSettledAt:  timestampToString(p.LastSettledAt),
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// evolutionStepsFromRows reads the work-step rows of one agent into the summary's input.
func evolutionStepsFromRows(rows []db.ListAgentWorkStepsRow) []evolutionStep {
	steps := make([]evolutionStep, 0, len(rows))
	for _, r := range rows {
		var projectID *string
		if r.ProjectID.Valid {
			id := util.UUIDToString(r.ProjectID)
			projectID = &id
		}
		steps = append(steps, evolutionStep{
			IssueID:      util.UUIDToString(r.IssueID),
			ProjectID:    projectID,
			ProjectTitle: r.ProjectTitle,
			Verdict:      r.Verdict,
			ReasonCodes:  r.ReasonCodes,
			Tokens:       r.TokensIn + r.TokensOut,
			CompletedAt:  r.CompletedAt.Time,
		})
	}
	return steps
}
