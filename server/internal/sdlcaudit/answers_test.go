package sdlcaudit

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestJudgeAnswerTable(t *testing.T) {
	when := map[string]string{"Q1": "yes"}
	for _, c := range []struct {
		name string
		item ChecklistItem
		q1   string
		want [4]string // yes, no, na, blank
	}{
		{"expect yes", ChecklistItem{}, "", [4]string{StatusPass, StatusFail, StatusNotApplicable, StatusNotAssessed}},
		{"mentioned", ChecklistItem{Expect: "mentioned"}, "", [4]string{StatusPass, StatusPass, StatusNotApplicable, StatusNotAssessed}},
		{"condition holds", ChecklistItem{WhenAnswer: when}, "yes", [4]string{StatusPass, StatusFail, StatusNotApplicable, StatusNotAssessed}},
		{"condition fails", ChecklistItem{WhenAnswer: when}, "no", [4]string{StatusNotApplicable, StatusNotApplicable, StatusNotApplicable, StatusNotApplicable}},
		{"condition open", ChecklistItem{WhenAnswer: when}, "", [4]string{StatusPass, StatusFail, StatusNotApplicable, StatusNotAssessed}},
	} {
		for i, value := range []string{"yes", "no", "na", ""} {
			if got := JudgeAnswer(c.item, value, map[string]string{"Q1": c.q1}); got != c.want[i] {
				t.Errorf("%s, %q: %s, want %s", c.name, value, got, c.want[i])
			}
		}
	}
}

// ask gives the run one checklist, attached to one item over the SRS.
func ask(r *Run, list Checklist) {
	r.Criteria.Checklists = map[string]Checklist{list.ID: list}
	r.Criteria.Items = []AuditItem{{ID: "SRS", Name: "SRS", Kind: "document", Area: "docs", DocTypes: []string{"SRS"}, Checklists: []string{list.ID}, Required: true}}
	r.Criteria.Forms = nil
}

func answer(item, value string) Answer {
	a := Answer{Checklist: "l", Item: item, Value: value}
	if value == "yes" {
		a.Evidence = []Evidence{{Type: "document", Document: "SRS.md", Quote: "FR-02 Hủy đơn"}}
	} else {
		a.Reason = "because"
	}
	return a
}

func fill(t *testing.T, r *Run, in ...Answer) FillReport {
	t.Helper()
	rep, err := r.FillAnswers("docs", in)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func answerOf(t *testing.T, r *Run, ref string) Answer {
	t.Helper()
	all, err := r.Answers()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(a Answer) bool { return a.Ref() == ref })
	if i < 0 {
		t.Fatalf("no answer %s in %+v", ref, all)
	}
	return all[i]
}

func TestFillTakesTwoHundredAnswersAtOnce(t *testing.T) {
	r := auditRun(t)
	list := Checklist{ID: "l"}
	var in []Answer
	for i := range 200 {
		id := fmt.Sprintf("Q%d", i+1)
		list.Items = append(list.Items, ChecklistItem{ID: id, Text: "Có hủy đơn?"})
		in = append(in, answer(id, "yes"))
	}
	ask(r, list)
	in[4].Evidence = nil
	in[50].Value = "maybe"
	in[199].Item = "Q999"
	rep := fill(t, r, in...)
	if rep.Saved != 197 || len(rep.Problems) != 3 || !strings.HasPrefix(rep.Problems[0], "line 5, l/Q5:") {
		t.Errorf("%+v", rep)
	}
	if a := answerOf(t, r, "l/Q1"); a.Status != StatusPass || a.By != "agent" || a.Where == "" {
		t.Errorf("%+v", a)
	}
}

func TestDraftOffersOnlyWhatToolsCannotAnswer(t *testing.T) {
	r := auditRun(t)
	ask(r, Checklist{ID: "l", Items: []ChecklistItem{
		{ID: "Q1", Text: "Có người duyệt?", Auto: "approvals"}, {ID: "Q2", Text: "Mô tả việc hủy đơn hàng?"}, {ID: "Q3", Text: "x", Auto: "axe:label"},
	}})
	d, err := r.DraftAnswers("l", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Open) != 2 || d.Open[0].Item != "Q2" || len(d.Answered) != 1 || d.Answered[0].By != "tool" {
		t.Fatalf("%+v", d)
	}
	if p := d.Open[0].Passages; len(p) == 0 || p[0].Quote != "FR-02 Hủy đơn" {
		t.Errorf("%+v", p)
	}
	// A passage can be handed back as evidence without a change.
	if rep := fill(t, r, Answer{Checklist: "l", Item: "Q2", Value: "yes", Evidence: []Evidence{{Type: "document", Document: d.Open[0].Passages[0].Document, Section: d.Open[0].Passages[0].Section, Quote: d.Open[0].Passages[0].Quote}}}); rep.Saved != 1 {
		t.Error(rep)
	}
}

func TestDraftWithoutTheDocumentAsksNothing(t *testing.T) {
	r := auditRun(t)
	ask(r, Checklist{ID: "l", Items: []ChecklistItem{{ID: "Q1", Text: "x"}}})
	r.Criteria.Items[0].DocTypes = []string{"OA"}
	if d, err := r.DraftAnswers("l", nil); err != nil || len(d.Open) != 0 || !strings.Contains(d.Reason, "OA") {
		t.Errorf("%+v %v", d, err)
	}
}

func TestAutoAnswerOnAnUnreadableDocumentStaysOpen(t *testing.T) {
	r := auditRun(t)
	docs, _ := r.Documents()
	docs[0].Sections, docs[0].Unreadable = nil, "no text layer"
	if err := r.writeDocuments("docs", docs); err != nil {
		t.Fatal(err)
	}
	ask(r, Checklist{ID: "l", Items: []ChecklistItem{{ID: "Q1", Text: "x", Auto: "approvals"}}})
	if a := answerOf(t, r, "l/Q1"); a.Value != "" || a.Status != StatusNotAssessed {
		t.Errorf("%+v", a)
	}
}

func TestInheritedAnswerExpires(t *testing.T) {
	r := auditRun(t)
	ask(r, Checklist{ID: "l", Items: []ChecklistItem{{ID: "Q1", Text: "x", Inherit: true}, {ID: "Q2", Text: "x"}}})
	for _, c := range []struct {
		since string
		days  int
		want  string
	}{{"2025-11-22", 180, "inherited"}, {"2025-11-20", 180, ""}, {"2026-05-19", 0, ""}} {
		r.Criteria.Thresholds.InheritAnswerDays = c.days
		if err := writeJSON(r.path("inputs", "previous", OutcomeFile), Outcome{Date: "2026-05-01", Product: r.State.Profile.Product, Answers: []Answer{
			{Checklist: "l", Item: "Q1", Value: "yes", Status: StatusPass, Since: c.since}, {Checklist: "l", Item: "Q2", Value: "yes", Status: StatusPass, Since: c.since},
		}}); err != nil {
			t.Fatal(err)
		}
		if a := answerOf(t, r, "l/Q1"); a.By != c.want {
			t.Errorf("%+v: %+v", c, a)
		}
		if a := answerOf(t, r, "l/Q2"); a.By != "" {
			t.Errorf("a question that may not be inherited was: %+v", a)
		}
	}
}

func dossierDocument(p, typ, text string) Document {
	return Document{Path: p, SHA256: p, Type: typ, Sections: []Section{{ID: "1", Heading: "Bìa", Text: text}}}
}

func TestAutoNameVersionNamesTheDifferingDocument(t *testing.T) {
	r := auditRun(t)
	if err := r.writeDocuments("docs", []Document{
		dossierDocument("a.md", "URD", "Product: Demo Shop"), dossierDocument("b.md", "SRS", "Product: Demo Shop"), dossierDocument("c.md", "SAD", "Product: Demo Store"),
	}); err != nil {
		t.Fatal(err)
	}
	ask(r, Checklist{ID: "l", Items: []ChecklistItem{{ID: "Q1", Text: "x", Auto: "name_version"}}})
	r.Criteria.Items[0].DocTypes = nil
	a := answerOf(t, r, "l/Q1")
	if a.Status != StatusFail || !strings.Contains(a.Reason, "c.md") || !strings.Contains(a.Reason, "Demo Store") || strings.Contains(a.Reason, "a.md") || a.FindingID != "TOOL-NAME-VERSION-SAD" {
		t.Fatalf("%+v", a)
	}
	findings, err := r.Findings()
	if err != nil || len(findings) != 1 || findings[0].ID != a.FindingID || findings[0].DocumentType != "SAD" || findings[0].Severity != "medium" {
		t.Errorf("%+v %v", findings, err)
	}
}

func TestOneFormalDefectIsOneFinding(t *testing.T) {
	r := auditRun(t)
	ask(r, Checklist{ID: "l", Items: []ChecklistItem{{ID: "Q1", Text: "x", Auto: "history"}, {ID: "Q2", Text: "y", Auto: "history"}}})
	findings, err := r.Findings()
	if err != nil || len(findings) != 1 {
		t.Fatalf("%+v %v", findings, err)
	}
	if rep, _ := r.Verify(); len(rep.Broken) != 0 {
		t.Error(rep)
	}
	// The gate can reject the tool's finding, and its owner can withdraw it.
	if err := r.Reject("docs", findings[0].ID, "x"); err != nil {
		t.Error(err)
	}
	if _, err := r.ReviseFinding("docs", Finding{ID: findings[0].ID, Status: "withdrawn", Note: "x"}); err != nil {
		t.Error(err)
	}
	if findings, _ = r.Findings(); findings[0].Status != "withdrawn" {
		t.Error(findings)
	}
}

func TestAgentOverridesAToolAnswerOnlyWithEvidence(t *testing.T) {
	r := auditRun(t)
	ask(r, Checklist{ID: "l", Items: []ChecklistItem{{ID: "Q1", Text: "x", Auto: "history"}}})
	a := answer("Q1", "yes")
	if rep := fill(t, r, a); rep.Saved != 0 || !strings.Contains(rep.Problems[0], "evidence and a reason") {
		t.Fatal(rep)
	}
	a.Reason = "it is in the appendix"
	if rep := fill(t, r, a); rep.Saved != 1 {
		t.Fatal(rep)
	}
	if got := answerOf(t, r, "l/Q1"); got.Status != StatusPass || got.By != "agent" {
		t.Errorf("%+v", got)
	}
	if findings, _ := r.Findings(); len(findings) != 0 {
		t.Errorf("the tool's finding outlived its answer: %+v", findings)
	}
}

func TestSystemItemsAreAskedOnce(t *testing.T) {
	r := auditRun(t)
	ask(r, Checklist{ID: "l", Items: []ChecklistItem{{ID: "Q1", Text: "a", PerSystem: true}, {ID: "Q2", Text: "b", WhenAnswer: map[string]string{"Q1": "yes"}}}})
	d, err := r.DraftAnswers("l", []string{"S1", "S2", "S3"})
	if err != nil || len(d.Open) != 4 {
		t.Fatalf("%+v %v", d.Open, err)
	}
	system, screen := answer("Q1", "yes"), answer("Q2", "yes")
	system.Subject, screen.Subject = "S2", "S2" // an answer for one screen counts for the system
	if rep := fill(t, r, system, screen); rep.Saved != 2 {
		t.Fatal(rep)
	}
	if a := answerOf(t, r, "l/Q1"); a.Status != StatusPass {
		t.Errorf("%+v", a)
	}
	if a := answerOf(t, r, "l/Q2@S2"); a.Status != StatusPass {
		t.Errorf("%+v", a)
	}
}

func TestSilenceOnAMentionedItemNeedsAFinding(t *testing.T) {
	r := auditRun(t)
	ask(r, Checklist{ID: "l", Items: []ChecklistItem{{ID: "Q1", Text: "a", Expect: "mentioned"}, {ID: "Q2", Text: "b"}}})
	silent := Answer{Checklist: "l", Item: "Q1", Status: StatusFail, Reason: "not mentioned"}
	if rep := fill(t, r, silent); rep.Saved != 0 {
		t.Fatal(rep)
	}
	f := addFinding(t, r, "docs", Finding{Criterion: "l/Q1", Kind: "missing", Severity: "medium", Statement: "x", Evidence: []Evidence{{Type: "absence", Scope: []string{"SRS"}, Queries: []string{"cân bằng tải"}}}})
	silent.FindingID = f.ID
	if rep := fill(t, r, silent); rep.Saved != 1 {
		t.Fatal(rep)
	}
	if a := answerOf(t, r, "l/Q1"); a.Status != StatusFail {
		t.Errorf("%+v", a)
	}
	if rep := fill(t, r, answer("Q1", "no")); rep.Saved != 1 {
		t.Error("the document may say no", rep)
	}
	silent.Item = "Q2"
	if rep := fill(t, r, silent, answer("Q2", "no")); rep.Saved != 0 || len(rep.Problems) != 2 {
		t.Error(rep)
	}
}

func TestVerifyBreaksAnAnswerWithAWrongQuote(t *testing.T) {
	r := auditRun(t)
	ask(r, Checklist{ID: "l", Items: []ChecklistItem{{ID: "Q1", Text: "a"}}})
	a := answer("Q1", "yes")
	a.By, a.Evidence[0].Quote = "agent", "FR-02 Huỷ đơn hàng"
	if err := appendJSONL(r.path("answers-docs.jsonl"), a); err != nil {
		t.Fatal(err)
	}
	if got := brokenReasons(t, r); !strings.HasPrefix(got, "l/Q1: the quote is not in SRS.md") {
		t.Error(got)
	}
}

func TestRejectedAnswerIsOpenAgain(t *testing.T) {
	r := auditRun(t)
	ask(r, Checklist{ID: "l", Items: []ChecklistItem{{ID: "Q1", Text: "a"}, {ID: "Q2", Text: "b"}}})
	fill(t, r, answer("Q1", "yes"), answer("Q2", "yes"))
	if s, err := r.GateSample("docs"); err != nil || !slices.Equal(s.Answers, []string{"l/Q1", "l/Q2"}) {
		t.Error(s, err)
	}
	if err := r.Reject("docs", "l/Q1", "the quote is about something else"); err != nil {
		t.Fatal(err)
	}
	d, _ := r.DraftAnswers("l", nil)
	if len(d.Open) != 1 || d.Open[0].Item != "Q1" || d.Open[0].Rejected == "" {
		t.Errorf("%+v", d)
	}
	fill(t, r, answer("Q1", "yes"))
	if d, _ = r.DraftAnswers("l", nil); len(d.Open) != 0 {
		t.Errorf("%+v", d)
	}
}

func TestInheritedItemOpensNoQuestion(t *testing.T) {
	r := auditRun(t)
	ask(r, Checklist{ID: "l", Items: []ChecklistItem{{ID: "Q1", Text: "a"}}})
	r.State.Inherited = map[string]InheritedItem{"SRS": {Status: StatusPass}}
	if d, _ := r.DraftAnswers("l", nil); len(d.Open) != 0 || d.Reason == "" {
		t.Errorf("%+v", d)
	}
	if rep := fill(t, r, answer("Q1", "yes")); rep.Saved != 0 {
		t.Error(rep)
	}
}
