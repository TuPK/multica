package sdlcaudit

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

// scoreCase is one required item over one criterion, one checklist and one metric prefix.
func scoreCase() ScoreInput {
	return ScoreInput{
		Criteria: Criteria{
			Thresholds: Thresholds{PassScore: 3},
			Criteria:   []Criterion{{ID: "K", Area: "docs", Stage: "baseline", Required: true}},
			Items:      []AuditItem{{ID: "I", Kind: "document", Area: "docs", Criteria: []string{"K"}, Required: true}},
			Checklists: map[string]Checklist{},
		},
		State:  State{Sources: []Source{{BaselineSHA: "b"}}},
		Checks: []Check{{Criterion: "K", Status: StatusPass}},
	}
}

func bug(id, severity string) Finding {
	return Finding{ID: id, Criterion: "K", Kind: "incorrect", Severity: severity, Status: "open"}
}

func withQuestions(in *ScoreInput, items ...ChecklistItem) {
	in.Criteria.Checklists["l"] = Checklist{ID: "l", Items: items}
	in.Criteria.Items[0].Checklists = []string{"l"}
}

func TestScoreTable(t *testing.T) {
	for _, c := range []struct {
		name   string
		change func(*ScoreInput)
		score  int // -1: none
		status string
	}{
		{"nothing found", func(*ScoreInput) {}, 4, StatusPass},
		{"low", func(in *ScoreInput) { in.Findings = []Finding{bug("A", "low")} }, 3, StatusPass},
		{"medium", func(in *ScoreInput) { in.Findings = []Finding{bug("A", "low"), bug("B", "medium")} }, 2, StatusFail},
		{"high", func(in *ScoreInput) { in.Findings = []Finding{bug("A", "high")} }, 1, StatusFail},
		{"critical", func(in *ScoreInput) { in.Findings = []Finding{bug("A", "critical")} }, 0, StatusFail},
		{"missing document", func(in *ScoreInput) {
			in.Criteria.Criteria[0].DocTypes, in.MissingDocs = []string{"SRS"}, []string{"SRS"}
		}, 0, StatusFail},
		{"withdrawn", func(in *ScoreInput) {
			f := bug("A", "critical")
			f.Status = "withdrawn"
			in.Findings = []Finding{f}
		}, 4, StatusPass},
		{"rejected", func(in *ScoreInput) {
			in.Findings, in.Rejected = []Finding{bug("A", "critical")}, map[string]string{"A": "x"}
		}, -1, StatusNeedReview},
		{"broken evidence", func(in *ScoreInput) {
			in.Findings, in.Broken = []Finding{bug("A", "critical")}, []BrokenEvidence{{FindingID: "A"}}
		}, -1, StatusNeedReview},
		{"disputed beside a confirmed one", func(in *ScoreInput) {
			in.Findings, in.Rejected = []Finding{bug("A", "critical"), bug("B", "high")}, map[string]string{"A": "x"}
		}, 1, StatusFail},
		{"asks for information", func(in *ScoreInput) {
			f := bug("A", "high")
			f.Kind = "needs_information"
			in.Findings = []Finding{f}
		}, -1, StatusNeedReview},
		{"no check", func(in *ScoreInput) { in.Checks = nil }, -1, StatusNotAssessed},
		{"failed without a finding", func(in *ScoreInput) { in.Checks[0].Status = StatusFail }, -1, StatusNeedReview},
		{"one part did not finish", func(in *ScoreInput) { in.Checks = append(in.Checks, Check{Criterion: "K", Status: StatusNotAssessed}) }, -1, StatusNotAssessed},
		{"a part handed in nothing", func(in *ScoreInput) { in.MissingParts = []string{"docs-2"} }, -1, StatusNotAssessed},
		{"a part of another area", func(in *ScoreInput) { in.MissingParts = []string{"code"} }, 4, StatusPass},
		{"change without a baseline", func(in *ScoreInput) { in.Criteria.Criteria[0].Stage, in.State.Sources = "change", nil }, -1, StatusNotAssessed},
		{"rejected check", func(in *ScoreInput) { in.Rejected = map[string]string{"K": "x"} }, -1, StatusNeedReview},
	} {
		in := scoreCase()
		c.change(&in)
		row := Score(in).Rows[0]
		got := -1
		if row.Score != nil {
			got = *row.Score
		}
		if got != c.score || row.Status != c.status {
			t.Errorf("%s: %d %s, want %d %s (%s)", c.name, got, row.Status, c.score, c.status, row.Reason)
		}
	}
}

func TestVerdict(t *testing.T) {
	two := func(in *ScoreInput, required bool) {
		in.Criteria.Criteria = append(in.Criteria.Criteria, Criterion{ID: "K2", Area: "perf", Stage: "baseline", Required: true})
		in.Criteria.Items = append(in.Criteria.Items, AuditItem{ID: "I2", Kind: "execution", Area: "perf", Criteria: []string{"K2"}, Required: required})
	}
	for _, c := range []struct {
		name   string
		change func(*ScoreInput)
		want   string
	}{
		{"pass", func(*ScoreInput) {}, VerdictPass},
		{"a required item was not run", func(in *ScoreInput) { two(in, true) }, VerdictIncomplete},
		{"an optional item was not run", func(in *ScoreInput) { two(in, false) }, VerdictPass},
		{"an optional item fails", func(in *ScoreInput) {
			two(in, false)
			f := bug("A", "critical")
			f.Criterion = "K2"
			in.Findings = []Finding{f}
		}, VerdictPass},
		{"fail wins over incomplete", func(in *ScoreInput) { two(in, true); in.Findings = []Finding{bug("A", "high")} }, VerdictFail},
		{"broken evidence never fails", func(in *ScoreInput) {
			in.Findings, in.Broken = []Finding{bug("A", "critical")}, []BrokenEvidence{{FindingID: "A"}}
		}, VerdictIncomplete},
		{"nothing is required", func(in *ScoreInput) { in.Criteria.Items[0].Required = false }, VerdictIncomplete},
		{"inherited", func(in *ScoreInput) { in.Checks, in.State.Inherited = nil, map[string]InheritedItem{"I": {RunID: "R"}} }, VerdictPass},
	} {
		in := scoreCase()
		c.change(&in)
		if rep := Score(in); rep.Verdict != c.want {
			t.Errorf("%s: %s, want %s: %+v", c.name, rep.Verdict, c.want, rep.Items)
		}
	}
}

func TestItemStatusTable(t *testing.T) {
	yes := Answer{Checklist: "l", Item: "Q1", Value: "yes", Status: StatusPass}
	limit := 80.0
	for _, c := range []struct {
		name   string
		change func(*ScoreInput)
		want   string
		says   string
	}{
		{"out of scope", func(in *ScoreInput) { in.Criteria.Items[0].When = []string{"deployment=on_premise"} }, StatusNotApplicable, "deployment"},
		{"inherited", func(in *ScoreInput) {
			in.State.Inherited = map[string]InheritedItem{"I": {RunID: "R7", Date: "2026-01-02"}}
		}, StatusInherited, "R7"},
		{"missing document", func(in *ScoreInput) {
			in.Criteria.Items[0].DocTypes, in.MissingDocs = []string{"SRS"}, []string{"SRS"}
		}, StatusFail, "SRS"},
		{"unreadable document", func(in *ScoreInput) {
			in.Criteria.Items[0].DocTypes, in.UnreadableDocs = []string{"SRS"}, []string{"SRS"}
		}, StatusNotAssessed, "SRS"},
		{"failed question", func(in *ScoreInput) {
			withQuestions(in, ChecklistItem{ID: "Q1"})
			in.Findings = []Finding{{ID: "A", Criterion: "l/Q1", Severity: "low", Status: "open"}}
			in.Answers = []Answer{{Checklist: "l", Item: "Q1", Status: StatusFail, FindingID: "A"}}
		}, StatusFail, "l/Q1"},
		{"failed question whose finding was rejected", func(in *ScoreInput) {
			withQuestions(in, ChecklistItem{ID: "Q1"})
			in.Findings, in.Rejected = []Finding{{ID: "A", Criterion: "l/Q1", Severity: "low", Status: "open"}}, map[string]string{"A": "x"}
			in.Answers = []Answer{{Checklist: "l", Item: "Q1", Status: StatusFail, FindingID: "A"}}
		}, StatusNeedReview, "tranh chấp"},
		{"question nobody answered", func(in *ScoreInput) { withQuestions(in, ChecklistItem{ID: "Q1"}) }, StatusNotAssessed, "l/Q1"},
		{"optional question nobody answered", func(in *ScoreInput) {
			withQuestions(in, ChecklistItem{ID: "Q1"}, ChecklistItem{ID: "Q2", Optional: true})
			in.Answers = []Answer{yes}
		}, StatusPass, ""},
		{"rejected answer", func(in *ScoreInput) {
			withQuestions(in, ChecklistItem{ID: "Q1"})
			in.Answers, in.Rejected = []Answer{yes}, map[string]string{"l/Q1": "x"}
		}, StatusNeedReview, "l/Q1"},
		{"metric over its limit", func(in *ScoreInput) {
			in.Criteria.Items[0].Metrics, in.Criteria.Thresholds.Metrics = []string{"server."}, map[string]MetricRule{"server.cpu": {Max: &limit, Required: true}}
			in.Metrics = []Metric{{Name: "server.cpu", Subject: "a", Value: 60}, {Name: "server.cpu", Subject: "b", Value: 91}}
		}, StatusFail, "server.cpu b: 91"},
		{"required metric nobody handed in", func(in *ScoreInput) {
			in.Criteria.Items[0].Metrics, in.Criteria.Thresholds.Metrics = []string{"server."}, map[string]MetricRule{"server.cpu": {Max: &limit, Required: true}}
		}, StatusNotAssessed, "server.cpu"},
		{"advisory metric over its limit", func(in *ScoreInput) {
			in.Criteria.Items[0].Metrics, in.Criteria.Thresholds.Metrics = []string{"server."}, map[string]MetricRule{"server.cpu": {Max: &limit}}
			in.Metrics = []Metric{{Name: "server.cpu", Value: 91}}
		}, StatusPass, ""},
		{"metric without a limit", func(in *ScoreInput) {
			in.Criteria.Items[0].Metrics, in.Metrics = []string{"server."}, []Metric{{Name: "server.cpu", Value: 1}}
		}, StatusNeedReview, "ngưỡng"},
		{"unstable measurement", func(in *ScoreInput) {
			in.Criteria.Items[0].Metrics, in.Criteria.Thresholds.Metrics = []string{"server."}, map[string]MetricRule{"server.cpu": {Max: &limit, Required: true}}
			in.Metrics = []Metric{{Name: "server.cpu", Value: 1, Unsure: "host busy"}}
		}, StatusNeedReview, "host busy"},
		{"supplied item without evidence", func(in *ScoreInput) {
			in.Criteria.Items[0] = AuditItem{ID: "I", Kind: "supplied", Metrics: []string{"pentest."}, Required: true}
		}, StatusNotAssessed, "bằng chứng"},
		{"item that decides on nothing", func(in *ScoreInput) { in.Criteria.Items[0].Criteria = nil }, StatusNotAssessed, ""},
	} {
		in := scoreCase()
		c.change(&in)
		if got := Score(in).Items[0]; got.Status != c.want || !strings.Contains(got.Reason, c.says) {
			t.Errorf("%s: %+v, want %s", c.name, got, c.want)
		}
	}
}

func TestOneOpenRequiredAnswerKeepsTheItemOpen(t *testing.T) {
	in := scoreCase()
	var questions []ChecklistItem
	for i := range 50 {
		q := ChecklistItem{ID: "Q" + number(float64(i))}
		questions = append(questions, q)
		if i > 0 {
			in.Answers = append(in.Answers, Answer{Checklist: "l", Item: q.ID, Status: StatusPass})
		}
	}
	withQuestions(&in, questions...)
	if got := Score(in).Items[0]; got.Status != StatusNotAssessed || got.Pass != 49 || got.Open != 1 {
		t.Errorf("%+v", got)
	}
}

func TestMetricRuleBounds(t *testing.T) {
	eighty := 80.0
	for _, c := range []struct {
		rule MetricRule
		v    float64
		want bool
	}{
		{MetricRule{Max: &eighty}, 80, true}, {MetricRule{Max: &eighty}, 80.1, false},
		{MetricRule{Min: &eighty}, 80, true}, {MetricRule{Min: &eighty, Exclusive: true}, 80, false}, {MetricRule{Min: &eighty, Exclusive: true}, 80.1, true},
		{MetricRule{Max: &eighty, Exclusive: true}, 80, false}, {MetricRule{}, 5, true},
	} {
		if got, why := c.rule.judge(c.v); got != c.want || got == (why != "") {
			t.Errorf("%+v %v: %v %q", c.rule, c.v, got, why)
		}
	}
}

func TestNewestMetricCounts(t *testing.T) {
	in := scoreCase()
	limit := 0.0
	in.Criteria.Items[0].Metrics, in.Criteria.Thresholds.Metrics = []string{"q."}, map[string]MetricRule{"q.blocker": {Max: &limit, Required: true}}
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	in.Metrics = []Metric{{Name: "q.blocker", Value: 0, At: old.AddDate(0, 1, 0)}, {Name: "q.blocker", Value: 5, At: old}}
	if rep := Score(in); rep.Items[0].Status != StatusPass || len(rep.Metrics) != 1 {
		t.Errorf("%+v", rep)
	}
}

func TestScoreIsIndependentOfInputOrder(t *testing.T) {
	in := scoreCase()
	limit := 1.0
	withQuestions(&in, ChecklistItem{ID: "Q1"}, ChecklistItem{ID: "Q2"}, ChecklistItem{ID: "Q3"})
	in.Criteria.Items[0].Metrics, in.Criteria.Thresholds.Metrics = []string{"q."}, map[string]MetricRule{"q.a": {Max: &limit, Required: true}, "q.b": {Max: &limit, Required: true}}
	in.Findings = []Finding{bug("A", "low"), bug("B", "medium"), bug("C", "high"), bug("D", "critical")}
	in.Rejected = map[string]string{"D": "x", "l/Q1": "y"}
	in.Checks = append(in.Checks, Check{Criterion: "K", Status: StatusNotAssessed, Reason: "b"}, Check{Criterion: "K", Status: StatusNotAssessed, Reason: "a"})
	in.Answers = []Answer{{Checklist: "l", Item: "Q1", Status: StatusPass}, {Checklist: "l", Item: "Q2", Status: StatusFail, FindingID: "A"}, {Checklist: "l", Item: "Q3"}}
	in.Metrics = []Metric{{Name: "q.a", Subject: "x", Value: 2}, {Name: "q.a", Subject: "y", Value: 3}, {Name: "q.a", Subject: "y", Value: 4}, {Name: "q.z"}}
	in.Broken = []BrokenEvidence{{"C", 0, "p"}, {"C", 1, "q"}}
	in.MissingParts, in.MissingDocs = []string{"docs-2", "docs-1"}, []string{"SRS", "URD"}
	want, _ := json.Marshal(Score(in))
	for range 100 {
		shuffle(in.Findings)
		shuffle(in.Checks)
		shuffle(in.Answers)
		shuffle(in.Metrics)
		shuffle(in.Broken)
		shuffle(in.MissingParts)
		shuffle(in.MissingDocs)
		if got, _ := json.Marshal(Score(in)); string(got) != string(want) {
			t.Fatalf("%s\n%s", got, want)
		}
	}
}

func shuffle[T any](s []T) {
	rand.Shuffle(len(s), func(i, j int) { s[i], s[j] = s[j], s[i] })
}

func TestDefaultCriteriaMarkTheVerdictProvisional(t *testing.T) {
	r := auditRun(t)
	rep, err := r.Score()
	if err != nil || !rep.Provisional || rep.Verdict != VerdictFail {
		t.Fatalf("%+v %v", rep, err)
	}
}

func TestPartsThatHandInNothingAreNoticed(t *testing.T) {
	r := auditRun(t)
	if err := r.SetParts("code", []string{"1", "2"}); err != nil {
		t.Fatal(err)
	}
	addFinding(t, r, "code-1", goodFinding())
	got, err := r.MissingParts()
	if err != nil || !slices.Contains(got, "code-2") || slices.Contains(got, "code-1") || slices.Contains(got, "code") || !slices.Contains(got, "docs") {
		t.Errorf("%v %v", got, err)
	}
}

func TestMetricsOfOneSourceAreReplaced(t *testing.T) {
	r := auditRun(t)
	for _, v := range []float64{1, 2} {
		if err := r.writeMetrics("run:R1", []Metric{{Name: "a", Value: v}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.writeMetrics("run:R2", []Metric{{Name: "a", Value: 3}}); err != nil {
		t.Fatal(err)
	}
	if got, err := r.Metrics(); err != nil || len(got) != 2 || got[0].Value != 2 {
		t.Errorf("%+v %v", got, err)
	}
}
