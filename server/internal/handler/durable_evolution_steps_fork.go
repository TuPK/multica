package handler

import (
	"sort"
	"time"
)

// The steps block of the evolution response reads the agent's work steps (one per completed
// task) rather than the settled outcomes. A step is settled when it carries a pass, partial or
// fail verdict; unverified steps are counted nowhere here.
//
// Definitions:
//   - first_pass_rate: of the issues whose first work step settled, the share whose first step passed.
//   - loops_per_story: extra work steps per issue, that is (steps − 1) summed over issues, divided by issues.
//   - tokens_per_accepted_story: input and output tokens of all the agent's work steps divided by
//     the issues with at least one passing step; null while none has passed.
//   - status: "insufficient" until evolutionStepsMinSettled steps have settled; then "good" when
//     first_pass_rate ≥ evolutionGoodFirstPass and loops_per_story ≤ evolutionGoodLoops; else "watch".
const (
	evolutionStepsMinSettled = 5
	evolutionGoodFirstPass   = 0.7
	evolutionGoodLoops       = 1.0
	evolutionTopCodesLimit   = 3
)

// AgentEvolutionSteps is the steps block of the evolution response.
type AgentEvolutionSteps struct {
	Status                 string                      `json:"status"`
	Settled                int64                       `json:"settled"`
	FirstPassRate          *float64                    `json:"first_pass_rate"`
	LoopsPerStory          *float64                    `json:"loops_per_story"`
	TokensPerAcceptedStory *float64                    `json:"tokens_per_accepted_story"`
	Projects               []AgentEvolutionStepProject `json:"projects"`
	TopCodes               []AgentEvolutionCode        `json:"top_codes"`
}

// AgentEvolutionStepProject is one project's settled steps, oldest project first.
type AgentEvolutionStepProject struct {
	ProjectID      *string  `json:"project_id"`
	Title          string   `json:"title"`
	Settled        int64    `json:"settled"`
	Pass           int64    `json:"pass"`
	Partial        int64    `json:"partial"`
	Fail           int64    `json:"fail"`
	PassRate       *float64 `json:"pass_rate"`
	FirstSettledAt string   `json:"first_settled_at"`
	LastSettledAt  string   `json:"last_settled_at"`
}

// AgentEvolutionCode is one reason code a Reviewer or QA gave, with how many steps carried it.
type AgentEvolutionCode struct {
	Code  string `json:"code"`
	Count int64  `json:"count"`
}

// evolutionStep is one work step as the summary reads it.
type evolutionStep struct {
	IssueID      string
	ProjectID    *string
	ProjectTitle string
	Verdict      string
	ReasonCodes  []string
	Tokens       int64
	CompletedAt  time.Time
}

func isSettledStepVerdict(verdict string) bool {
	return verdict == "pass" || verdict == "partial" || verdict == "fail"
}

// summarizeEvolutionSteps turns the agent's work steps, oldest first, into the steps block.
func summarizeEvolutionSteps(steps []evolutionStep) AgentEvolutionSteps {
	type issueState struct {
		steps        int64
		firstVerdict string
		accepted     bool
	}
	type projectState struct {
		line        AgentEvolutionStepProject
		first, last time.Time
	}

	issues := map[string]*issueState{}
	projects := map[string]*projectState{}
	codes := map[string]int64{}
	var settled, tokens int64

	for _, s := range steps {
		tokens += s.Tokens
		st := issues[s.IssueID]
		if st == nil {
			st = &issueState{}
			issues[s.IssueID] = st
		}
		st.steps++
		if st.steps == 1 {
			st.firstVerdict = s.Verdict
		}
		if s.Verdict == "pass" {
			st.accepted = true
		}
		if !isSettledStepVerdict(s.Verdict) {
			continue
		}

		settled++
		key := ""
		if s.ProjectID != nil {
			key = *s.ProjectID
		}
		p := projects[key]
		if p == nil {
			id := s.ProjectID
			p = &projectState{line: AgentEvolutionStepProject{ProjectID: id, Title: s.ProjectTitle}, first: s.CompletedAt, last: s.CompletedAt}
			projects[key] = p
		}
		p.line.Settled++
		switch s.Verdict {
		case "pass":
			p.line.Pass++
		case "partial":
			p.line.Partial++
		case "fail":
			p.line.Fail++
		}
		if s.CompletedAt.Before(p.first) {
			p.first = s.CompletedAt
		}
		if s.CompletedAt.After(p.last) {
			p.last = s.CompletedAt
		}
		if s.Verdict == "fail" || s.Verdict == "partial" {
			for _, c := range s.ReasonCodes {
				codes[c]++
			}
		}
	}

	out := AgentEvolutionSteps{
		Status:   "insufficient",
		Settled:  settled,
		Projects: []AgentEvolutionStepProject{},
		TopCodes: []AgentEvolutionCode{},
	}

	var firstSettled, firstPassed, accepted, extraSteps int64
	for _, st := range issues {
		extraSteps += st.steps - 1
		if st.accepted {
			accepted++
		}
		if isSettledStepVerdict(st.firstVerdict) {
			firstSettled++
			if st.firstVerdict == "pass" {
				firstPassed++
			}
		}
	}
	if firstSettled > 0 {
		rate := float64(firstPassed) / float64(firstSettled)
		out.FirstPassRate = &rate
	}
	if len(issues) > 0 {
		loops := float64(extraSteps) / float64(len(issues))
		out.LoopsPerStory = &loops
	}
	if accepted > 0 {
		perStory := float64(tokens) / float64(accepted)
		out.TokensPerAcceptedStory = &perStory
	}

	if settled >= evolutionStepsMinSettled && out.FirstPassRate != nil {
		if *out.FirstPassRate >= evolutionGoodFirstPass && out.LoopsPerStory != nil && *out.LoopsPerStory <= evolutionGoodLoops {
			out.Status = "good"
		} else {
			out.Status = "watch"
		}
	}

	ordered := make([]*projectState, 0, len(projects))
	for _, p := range projects {
		p.line.PassRate = passRateOf(p.line.Pass, p.line.Partial, p.line.Fail)
		p.line.FirstSettledAt = p.first.UTC().Format(time.RFC3339)
		p.line.LastSettledAt = p.last.UTC().Format(time.RFC3339)
		ordered = append(ordered, p)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].first.Before(ordered[j].first) })
	for _, p := range ordered {
		out.Projects = append(out.Projects, p.line)
	}

	for code, n := range codes {
		out.TopCodes = append(out.TopCodes, AgentEvolutionCode{Code: code, Count: n})
	}
	sort.Slice(out.TopCodes, func(i, j int) bool {
		if out.TopCodes[i].Count != out.TopCodes[j].Count {
			return out.TopCodes[i].Count > out.TopCodes[j].Count
		}
		return out.TopCodes[i].Code < out.TopCodes[j].Code
	})
	if len(out.TopCodes) > evolutionTopCodesLimit {
		out.TopCodes = out.TopCodes[:evolutionTopCodesLimit]
	}
	return out
}
