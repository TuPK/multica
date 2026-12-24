package sdlcaudit

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	findingKinds    = []string{"missing", "incorrect", "inconsistent", "outdated", "test_failed", "threshold_failed", "needs_information"}
	severities      = []string{"critical", "high", "medium", "low"} // worst first
	findingStatuses = []string{"open", "confirmed", "withdrawn", "disputed"}
	checkStatuses   = []string{StatusPass, StatusFail, StatusNeedReview, StatusNotAssessed, StatusNotApplicable}
	partName        = regexp.MustCompile(`^[a-z][a-z0-9_]*(-[a-z0-9_-]+)?$`)
)

// Check is what one part of the audit concluded about one criterion.
type Check struct {
	Criterion    string     `json:"criterion"`
	DocumentType string     `json:"document_type,omitempty"`
	Status       string     `json:"status"`
	Reason       string     `json:"reason,omitempty"`
	Part         string     `json:"part,omitempty"`
	Revision     int        `json:"revision,omitempty"`
	Evidence     []Evidence `json:"evidence,omitempty"`
}

// AreaOf returns the area that owns a criterion or a question, or "".
func (r *Run) AreaOf(ref string) Area { a, _ := r.areaOf(ref); return a }

// areaOf returns the area that owns a criterion id or a question reference "<checklist>/<item>".
func (r *Run) areaOf(ref string) (Area, bool) {
	for _, k := range r.Criteria.Criteria {
		if k.ID == ref {
			return k.Area, true
		}
	}
	list, item, isQuestion := strings.Cut(ref, "/")
	if !isQuestion {
		return "", false
	}
	item, _, _ = strings.Cut(item, "@")
	for _, i := range r.Criteria.Items {
		for _, l := range i.Checklists {
			if id, _, _ := strings.Cut(l, "#"); id != list {
				continue
			}
			_, questions, _ := r.Criteria.Questions(l)
			if slices.ContainsFunc(questions, func(q ChecklistItem) bool { return q.ID == item }) {
				return i.Area, true
			}
		}
	}
	return "", false
}

func oneOf(field, value string, allowed []string) error {
	if slices.Contains(allowed, value) {
		return nil
	}
	return fmt.Errorf("%s is %q; use one of %s", field, value, strings.Join(allowed, ", "))
}

func (r *Run) checkFinding(f *Finding) error {
	f.Status = cmp.Or(f.Status, "open")
	if _, ok := r.areaOf(f.Criterion); !ok {
		return fmt.Errorf("criterion %q is neither a criterion of this audit nor a question written as <checklist>/<question id>", f.Criterion)
	}
	if err := errors.Join(oneOf("kind", f.Kind, findingKinds), oneOf("severity", f.Severity, severities), oneOf("status", f.Status, findingStatuses)); err != nil {
		return err
	}
	if strings.TrimSpace(f.Statement) == "" {
		return errors.New("the finding has no statement")
	}
	if len(f.Evidence) == 0 {
		return errors.New("a finding needs at least one piece of evidence")
	}
	if f.Kind == "missing" && !slices.ContainsFunc(f.Evidence, func(e Evidence) bool { return e.Type == "absence" }) {
		return errors.New(`a "missing" finding needs evidence of type absence: run "audit search" and give its search_id`)
	}
	f.Statement, _ = MaskSecrets(f.Statement)
	f.Recommendation, _ = MaskSecrets(f.Recommendation)
	return r.settleEvidence(f.Evidence)
}

// settleEvidence completes the evidence and refuses what does not hold.
func (r *Run) settleEvidence(list []Evidence) error {
	for i := range list {
		if err := r.settle(&list[i]); err != nil {
			return fmt.Errorf("evidence %d: %w", i+1, err)
		}
	}
	return nil
}

// AddFinding checks the finding and its evidence, gives it an id and stores it.
func (r *Run) AddFinding(part string, f Finding) (Finding, error) {
	if !partName.MatchString(part) {
		return f, fmt.Errorf("part %q must look like code, code-2 or ops-install", part)
	}
	if err := r.checkFinding(&f); err != nil {
		return f, err
	}
	file := r.path("findings-" + part + ".jsonl")
	mine, err := readJSONL[Finding](file)
	if err != nil {
		return f, err
	}
	prefix, last := strings.ToUpper(part)+"-", 0
	for _, m := range mine {
		var n int
		if rest, ok := strings.CutPrefix(m.ID, prefix); ok {
			if _, err := fmt.Sscanf(rest, "%d", &n); err == nil {
				last = max(last, n)
			}
		}
	}
	f.ID, f.Revision = fmt.Sprintf("%s%03d", prefix, last+1), 1
	return f, appendJSONL(file, f)
}

// ReviseFinding stores a newer revision. Fields left empty keep their value.
func (r *Run) ReviseFinding(area Area, f Finding) (Finding, error) {
	if !slices.Contains(Areas, area) {
		return f, fmt.Errorf("unknown area %q", area)
	}
	all, err := r.allFindings()
	if err != nil {
		return f, err
	}
	old, ok := all[f.ID]
	if !ok {
		return f, fmt.Errorf("there is no finding %q", f.ID)
	}
	next := old
	next.Criterion = cmp.Or(f.Criterion, old.Criterion)
	next.DocumentType = cmp.Or(f.DocumentType, old.DocumentType)
	next.Kind = cmp.Or(f.Kind, old.Kind)
	next.Severity = cmp.Or(f.Severity, old.Severity)
	next.Statement = cmp.Or(f.Statement, old.Statement)
	next.Recommendation = cmp.Or(f.Recommendation, old.Recommendation)
	next.Status = cmp.Or(f.Status, old.Status)
	next.Note = cmp.Or(f.Note, old.Note)
	next.Restricted = f.Restricted || old.Restricted
	if len(f.Evidence) > 0 {
		next.Evidence = f.Evidence
	}
	next.Revision = old.Revision + 1
	if next.Status == "withdrawn" {
		if strings.TrimSpace(next.Note) == "" {
			return f, errors.New("say in note why the finding is withdrawn")
		}
	} else if err := r.checkFinding(&next); err != nil {
		return f, err
	}
	return next, appendJSONL(r.path("findings-final-"+string(area)+".jsonl"), next)
}

func (r *Run) allFindings() (map[string]Finding, error) {
	lines, err := readJSONL[Finding](r.path("findings-*.jsonl"))
	if err != nil {
		return nil, err
	}
	out, err := r.toolFindings()
	for _, f := range lines {
		if old, ok := out[f.ID]; !ok || f.Revision > old.Revision {
			out[f.ID] = f
		}
	}
	return out, err
}

// Findings returns the newest revision of every finding, without duplicates that parallel
// parts reported at the same place, ordered by id.
func (r *Run) Findings() ([]Finding, error) {
	all, err := r.allFindings()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []Finding{}
	for _, id := range slices.Sorted(maps.Keys(all)) {
		f := all[id]
		if f.Status != "withdrawn" && len(f.Evidence) > 0 {
			key := f.Criterion + "\x00" + f.Kind + "\x00" + place(f.Evidence[0])
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		out = append(out, f)
	}
	return out, nil
}

func place(e Evidence) string {
	return strings.Join([]string{e.Type, e.Source, e.Path, fmt.Sprint(e.Line), e.Document, e.Section, fold(e.Quote), e.RunID, e.CaseID, strings.Join(e.Scope, ","), strings.Join(e.Queries, ",")}, "\x00")
}

// AddCheck stores the conclusion of one part about one criterion.
func (r *Run) AddCheck(part string, c Check) (Check, error) {
	if !partName.MatchString(part) {
		return c, fmt.Errorf("part %q must look like code, code-2 or final-code", part)
	}
	if !slices.ContainsFunc(r.Criteria.Criteria, func(k Criterion) bool { return k.ID == c.Criterion }) {
		return c, fmt.Errorf("there is no criterion %q", c.Criterion)
	}
	if err := oneOf("status", c.Status, checkStatuses); err != nil {
		return c, err
	}
	switch {
	case c.Status == StatusPass && len(c.Evidence) == 0:
		return c, errors.New("PASS needs evidence of what was looked at")
	case c.Status != StatusPass && strings.TrimSpace(c.Reason) == "":
		return c, fmt.Errorf("%s needs a reason", c.Status)
	}
	if err := r.settleEvidence(c.Evidence); err != nil {
		return c, err
	}
	all, err := readJSONL[Check](r.path("checks-*.jsonl"))
	if err != nil {
		return c, err
	}
	c.Revision = 1
	for _, o := range all {
		if o.Criterion == c.Criterion {
			c.Revision = max(c.Revision, o.Revision+1)
		}
	}
	c.Part = part
	return c, appendJSONL(r.path("checks-"+part+".jsonl"), c)
}

// Checks returns the last word of every part about every criterion. Once an area's final
// task has checked a criterion, only that check counts.
func (r *Run) Checks() ([]Check, error) {
	lines, err := readJSONL[Check](r.path("checks-*.jsonl"))
	if err != nil {
		return nil, err
	}
	last := map[string]Check{}
	final := map[string]bool{}
	for _, c := range lines {
		key := c.Criterion + "\x00" + c.DocumentType + "\x00" + c.Part
		if old, ok := last[key]; !ok || c.Revision >= old.Revision {
			last[key] = c
		}
		if strings.HasPrefix(c.Part, "final-") {
			final[c.Criterion] = true
		}
	}
	out := []Check{}
	for _, key := range slices.Sorted(maps.Keys(last)) {
		if c := last[key]; !final[c.Criterion] || strings.HasPrefix(c.Part, "final-") {
			out = append(out, c)
		}
	}
	return out, nil
}

// CriterionState is a criterion with what was concluded about it so far.
type CriterionState struct {
	Criterion
	Checks   []Check  `json:"checks"`
	Findings []string `json:"findings"`           // ids of those that count
	Rejected string   `json:"rejected,omitempty"` // why the evidence gate did not accept the check
}

// CriteriaOf lists the criteria of an area, or all without one.
func (r *Run) CriteriaOf(area Area) ([]CriterionState, error) {
	if area != "" && !slices.Contains(Areas, area) {
		return nil, fmt.Errorf("unknown area %q", area)
	}
	checks, err := r.Checks()
	if err != nil {
		return nil, err
	}
	findings, err := r.Findings()
	if err != nil {
		return nil, err
	}
	rejected, err := r.Rejected()
	if err != nil {
		return nil, err
	}
	out := []CriterionState{}
	for _, k := range r.Criteria.Criteria {
		if area != "" && k.Area != area {
			continue
		}
		s := CriterionState{Criterion: k, Checks: []Check{}, Findings: []string{}, Rejected: rejected[k.ID]}
		for _, c := range checks {
			if c.Criterion == k.ID {
				s.Checks = append(s.Checks, c)
			}
		}
		for _, f := range findings {
			if f.Criterion == k.ID && f.Status != "withdrawn" {
				s.Findings = append(s.Findings, f.ID)
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// GateEntry is one decision of the evidence gate about a finding id, a criterion or an answer.
type GateEntry struct {
	Ref      string `json:"ref"`
	Revision int    `json:"revision"` // what the gate read; a newer revision is not affected
	Accepted bool   `json:"accepted,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// revisions maps everything the gate can decide on to its current revision and area.
func (r *Run) revisions() (map[string]int, error) {
	out := map[string]int{}
	findings, err := r.allFindings()
	if err != nil {
		return nil, err
	}
	for id, f := range findings {
		out[id] = f.Revision
	}
	checks, err := r.Checks()
	if err != nil {
		return nil, err
	}
	for _, c := range checks {
		out[c.Criterion] = max(out[c.Criterion], c.Revision)
	}
	answers, err := r.Answers()
	if err != nil {
		return nil, err
	}
	for _, a := range answers {
		out[a.Ref()] = a.Revision
	}
	return out, nil
}

// Reject records why the gate does not accept a finding, a criterion's check or an answer.
func (r *Run) Reject(area Area, ref, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return errors.New("a rejection needs a reason the author can act on")
	}
	return r.decide(area, []string{ref}, GateEntry{Reason: reason})
}

// Accept records that the gate read these and agrees.
func (r *Run) Accept(area Area, refs []string) error {
	return r.decide(area, refs, GateEntry{Accepted: true})
}

func (r *Run) decide(area Area, refs []string, e GateEntry) error {
	if !slices.Contains(Areas, area) {
		return fmt.Errorf("unknown area %q", area)
	}
	now, err := r.revisions()
	if err != nil {
		return err
	}
	var lines []any
	for _, ref := range refs {
		rev, ok := now[ref]
		if !ok {
			return fmt.Errorf("%q is not a finding, a checked criterion or an answered question", ref)
		}
		e.Ref, e.Revision = ref, rev
		lines = append(lines, e)
	}
	return appendJSONL(r.path("gate-"+string(area)+".jsonl"), lines...)
}

func (r *Run) decisions() (map[string]GateEntry, error) {
	lines, err := readJSONL[GateEntry](r.path("gate-*.jsonl"))
	if err != nil {
		return nil, err
	}
	now, err := r.revisions()
	if err != nil {
		return nil, err
	}
	out := map[string]GateEntry{}
	for _, e := range lines {
		if now[e.Ref] == e.Revision {
			out[e.Ref] = e
		}
	}
	return out, nil
}

// Rejected returns the reasons still in force, by finding id, criterion or question.
func (r *Run) Rejected() (map[string]string, error) { return r.decided(false) }

// Reviewed returns what the gate read and accepted.
func (r *Run) Reviewed() (map[string]string, error) { return r.decided(true) }

func (r *Run) decided(accepted bool) (map[string]string, error) {
	all, err := r.decisions()
	out := map[string]string{}
	for ref, e := range all {
		if e.Accepted == accepted {
			out[ref] = e.Reason
		}
	}
	return out, err
}

// Sample is what the evidence gate has to read itself.
type Sample struct {
	Findings []string `json:"findings"`
	Checks   []string `json:"checks"`
	Answers  []string `json:"answers"`
}

// GateSample picks every serious finding of the area and a share of the rest. The choice
// follows from the audit's seed, so a second look gets the same list.
func (r *Run) GateSample(area Area) (Sample, error) {
	s := Sample{Findings: []string{}, Checks: []string{}, Answers: []string{}}
	if !slices.Contains(Areas, area) {
		return s, fmt.Errorf("unknown area %q", area)
	}
	mine := func(ref string) bool { a, _ := r.areaOf(ref); return a == area }
	findings, err := r.Findings()
	if err != nil {
		return s, err
	}
	var rest []string
	for _, f := range findings {
		switch {
		case f.Status == "withdrawn" || !mine(f.Criterion):
		case f.Severity == "critical" || f.Severity == "high":
			s.Findings = append(s.Findings, f.ID)
		default:
			rest = append(rest, f.ID)
		}
	}
	s.Findings = append(s.Findings, r.pick(area, "findings", rest, 20, 5)...)
	checks, err := r.Checks()
	if err != nil {
		return s, err
	}
	var passed []string
	for _, c := range checks {
		if c.Status == StatusPass && mine(c.Criterion) && !slices.Contains(passed, c.Criterion) {
			passed = append(passed, c.Criterion)
		}
	}
	s.Checks = r.pick(area, "checks", passed, 20, 2)
	answers, err := r.Answers()
	if err != nil {
		return s, err
	}
	var yes []string
	for _, a := range answers {
		if a.By == "agent" && a.Status == StatusPass && mine(a.Checklist+"/"+a.Item) {
			yes = append(yes, a.Ref())
		}
	}
	s.Answers = r.pick(area, "answers", yes, 10, 5)
	return s, nil
}

func (r *Run) pick(area Area, what string, from []string, pct, atLeast int) []string {
	from = slices.Clone(from)
	slices.Sort(from)
	n := min(len(from), max(atLeast, (len(from)*pct+99)/100))
	var salt uint64
	for _, b := range []byte(string(area) + what) {
		salt = salt*131 + uint64(b)
	}
	rnd := rand.New(rand.NewPCG(uint64(r.State.Seed), salt))
	rnd.Shuffle(len(from), func(i, j int) { from[i], from[j] = from[j], from[i] })
	out := append([]string{}, from[:n]...)
	slices.Sort(out)
	return out
}

// partsWithFiles lists the parts that stored anything.
func (r *Run) partsWithFiles() (map[string]bool, error) {
	out := map[string]bool{}
	for _, kind := range []string{"findings", "checks", "answers"} {
		files, err := filepath.Glob(r.path(kind + "-*.jsonl"))
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			out[strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), kind+"-"), ".jsonl")] = true
		}
	}
	return out, nil
}
