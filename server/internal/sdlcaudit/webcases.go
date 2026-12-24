package sdlcaudit

import (
	"errors"
	"io/fs"
	"slices"
)

// WebCase is one planned web test.
type WebCase struct {
	ID             string   `json:"id" yaml:"id"`
	AutoID         string   `json:"auto_id,omitempty" yaml:"auto_id"` // the script that runs it
	Requirement    string   `json:"requirement" yaml:"requirement"`
	Title          string   `json:"title" yaml:"title"`
	Functions      []string `json:"functions,omitempty" yaml:"functions"`
	Main           bool     `json:"main,omitempty" yaml:"main"`
	NotAutomatable string   `json:"not_automatable,omitempty" yaml:"not_automatable"` // the reason
	Preconditions  []string `json:"preconditions,omitempty" yaml:"preconditions"`
	Data           []string `json:"data,omitempty" yaml:"data"`
	Steps          []string `json:"steps" yaml:"steps"`
	Expected       []string `json:"expected" yaml:"expected"`
	Mutates        bool     `json:"mutates,omitempty" yaml:"mutates"`
	Destructive    bool     `json:"destructive,omitempty" yaml:"destructive"`
}

// MainFunctions is the list the automation ratios are computed over.
type MainFunctions struct {
	Approved  bool           `json:"approved" yaml:"approved"`
	Functions []MainFunction `json:"functions" yaml:"functions"`
}

type MainFunction struct {
	Name           string   `json:"name" yaml:"name"`
	Requirements   []string `json:"requirements,omitempty" yaml:"requirements"`
	NotAutomatable string   `json:"not_automatable,omitempty" yaml:"not_automatable"` // the reason
}

// Ratio keeps its parts. Pct is nil when there is nothing to divide by.
type Ratio struct {
	Num int      `json:"num"`
	Den int      `json:"den"`
	Pct *float64 `json:"pct"`
}

func ratio(num, den int) Ratio {
	r := Ratio{Num: num, Den: den}
	if den > 0 {
		pct := 100 * float64(num) / float64(den)
		r.Pct = &pct
	}
	return r
}

type AutomationReport struct {
	FlowCoverage Ratio    `json:"flow_coverage"`
	CaseCoverage Ratio    `json:"case_coverage"`
	FlowPass     Ratio    `json:"flow_pass"`
	CasePass     Ratio    `json:"case_pass"`
	Provisional  bool     `json:"provisional"` // nobody approved the list of main functions
	Unexplained  []string `json:"unexplained"` // main cases without a script and without a reason
}

func (f MainFunction) has(c WebCase) bool {
	return slices.Contains(c.Functions, f.Name) || slices.Contains(f.Requirements, c.Requirement)
}

// Automation computes the four ratios of the spec, section 8.2. A case that was skipped,
// flaky or run by hand has a script at most, never a pass.
func Automation(f MainFunctions, cases []WebCase, results []CaseResult) AutomationReport {
	rep := AutomationReport{Provisional: !f.Approved, Unexplained: []string{}}
	passed := map[string]bool{}
	for _, c := range results {
		passed[c.ID] = c.Status == StatusPass
	}
	var flows, scriptedFlows, passedFlows, able, scripted, passedCases int
	seen := map[string]bool{}
	count := func(c WebCase) {
		if seen[c.ID] {
			return
		}
		seen[c.ID] = true
		if c.AutoID == "" && c.NotAutomatable != "" {
			return
		}
		able++
		if c.AutoID == "" {
			rep.Unexplained = append(rep.Unexplained, c.ID)
			return
		}
		scripted++
		if passed[c.ID] {
			passedCases++
		}
	}
	for _, fn := range f.Functions {
		has, all := false, true
		for _, c := range cases {
			if !fn.has(c) {
				continue
			}
			count(c)
			if c.AutoID != "" {
				has, all = true, all && passed[c.ID]
			}
		}
		if fn.NotAutomatable != "" && !has {
			continue
		}
		flows++
		if has {
			scriptedFlows++
			if all {
				passedFlows++
			}
		}
	}
	for _, c := range cases {
		if c.Main {
			count(c)
		}
	}
	rep.FlowCoverage, rep.CaseCoverage = ratio(scriptedFlows, flows), ratio(scripted, able)
	rep.FlowPass, rep.CasePass = ratio(passedFlows, scriptedFlows), ratio(passedCases, scripted)
	return rep
}

const (
	webCasesFile  = "web-cases.json"
	functionsFile = "functions.json"
)

// webPlan returns the checked web cases and main functions. Both are empty before
// `audit web check` stored them.
func (r *Run) webPlan() (cases []WebCase, main MainFunctions, err error) {
	for file, into := range map[string]any{webCasesFile: &cases, functionsFile: &main} {
		if e := readJSON(r.path("plans", file), into); e != nil && !errors.Is(e, fs.ErrNotExist) {
			err = e
		}
	}
	return cases, main, err
}

// caseResults returns the newest result of every test case.
func (r *Run) caseResults() (map[string]CaseResult, error) {
	runs, err := r.runResults()
	out := map[string]CaseResult{}
	for _, run := range runs {
		if run.Kind == "capture" { // its cases are screens
			continue
		}
		for _, c := range run.Cases {
			out[c.ID] = newer(out[c.ID], c)
		}
	}
	return out, err
}

// newer is the result that counts: the later one, unless the case only did not run again.
func newer(old, c CaseResult) CaseResult {
	if old.ID != "" && c.Status == CaseNotRun && old.Status != CaseNotRun {
		return old
	}
	return c
}
