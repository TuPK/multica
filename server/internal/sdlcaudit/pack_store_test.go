package sdlcaudit

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const regulation = "quy-che-kiem-dinh"

// demoRules are the limits of each version of the demo regulation.
func demoRules(version string) []Rule {
	p95, errs := Rule{Target: "load.*.p95_ms", Value: 2000, File: regulation, Quote: "P95 của mỗi giao dịch không quá 2 giây"}, Rule{Target: "load.*.max_error_pct", Value: 1, File: regulation, Quote: "Tỷ lệ lỗi khi chạy tải không quá 1%"}
	if version == "v2" {
		p95.Value, p95.Quote = 1500, "P95 của mỗi giao dịch không quá 1,5 giây"
		errs.Value, errs.Quote = 2, "Tỷ lệ lỗi khi chạy tải không quá 2%"
	}
	return []Rule{p95, errs,
		{Target: "page.LCP", Value: 2500, Required: true, File: regulation, Quote: "Chỉ số LCP của trang chính không quá 2,5 giây."},
		{Target: "inherit_days", Value: 60, File: regulation, Quote: "Kết quả đạt được dùng lại trong 60 ngày."}}
}

func rulesPack(t *testing.T, prev *Pack, version string) *Pack {
	t.Helper()
	p := built(t, prev, formsDir(t, version), true)
	if err := p.save(); err != nil {
		t.Fatal(err)
	}
	if rep, err := p.Bind(PackInput{Files: []FileInput{{File: regulation, Role: "rules"}}, Rules: demoRules(version)}); err != nil || len(rep.Problems) > 0 {
		t.Fatal(rep, err)
	}
	return p
}

func TestRuleNeedsItsQuote(t *testing.T) {
	p := built(t, nil, formsDir(t, "v1"), true)
	good := demoRules("v1")[0]
	for name, edit := range map[string]func(r *Rule){
		"no quote":            func(r *Rule) { r.Quote = "" },
		"not word for word":   func(r *Rule) { r.Quote = "P95 mỗi giao dịch không quá 2 giây" },
		"without the number":  func(r *Rule) { r.Quote = "Thời gian đáp ứng P95 của mỗi giao dịch" },
		"another number":      func(r *Rule) { r.Value = 3000 },
		"seconds taken as ms": func(r *Rule) { r.Value = 2 },
		"another file":        func(r *Rule) { r.File = "checklist-srs" },
		"no such file":        func(r *Rule) { r.File = "x" },
		"unknown target":      func(r *Rule) { r.Target = "verdict" },
		"unknown field":       func(r *Rule) { r.Target = "load.*.p42_ms" },
	} {
		r := good
		edit(&r)
		if err := p.setRule(r); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if err := p.setRule(good); err != nil || len(p.Rules) != 1 {
		t.Errorf("%v %+v", err, p.Rules)
	}
}

func TestRuleReadsLocalNumbersAndUnits(t *testing.T) {
	for _, c := range []struct {
		quote, target string
		value         float64
		want          bool
	}{
		{"không quá 2,5 giây", "page.LCP", 2500, true},
		{"không quá 2.5s", "page.LCP", 2500, true},
		{"không quá 2500 ms", "page.LCP", 2500, true},
		{"không quá 2.500 ms", "page.LCP", 2500, true},
		{"Thời gian (giây): 2,5", "page.LCP", 2500, true},
		{"không quá 2,5 giây", "page.LCP", 2.5, false},
		{"CLS dưới 0,1", "page.CLS", 0.1, true},
		{"chạy liên tục 90 phút", "stability_min_hours", 1.5, true},
		{"trong 3 tháng", "inherit_days", 90, true},
		{"độ phủ từ 80% trở lên", "metric.automation.flow_pass_pct.min", 80, true},
		{"ít nhất 1.200 giao dịch", "load.*.min_tps", 1200, true},
		{"mức 13", "pass_score", 3, false},
	} {
		if got := saysValue(c.quote, c.target, c.value); got != c.want {
			t.Errorf("%q says %v for %s = %v", c.quote, c.value, c.target, got)
		}
	}
}

func TestReplacedRegulationDropsOldLimits(t *testing.T) {
	old := rulesPack(t, nil, "v1")
	p := built(t, old, formsDir(t, "v2"), true)
	limits := p.thresholds().limits()
	if _, ok := limits["load.*.p95_ms"]; ok || limits["page.LCP"].value != 2500 || limits["inherit_days"].value != 60 {
		t.Errorf("%+v", limits)
	}
	// Without the sentence, the default limit does not come back either.
	dir := formsDir(t, "v1")
	next := t.TempDir()
	if _, err := copyTree(dir, next); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(next, "Quy che kiem dinh.docx"), docx(t, wp("QUY CHẾ KIỂM ĐỊNH", "")+wp("Không còn ngưỡng nào.", ""), nil), 0o644); err != nil {
		t.Fatal(err)
	}
	p = built(t, old, next, true)
	if _, ok := p.thresholds().limits()["page.LCP"]; ok || !slices.Contains(p.NoLimit, "page.LCP") {
		t.Errorf("%+v", p.thresholds())
	}
	c, _, _ := compiled(t, p)
	if _, ok := c.Thresholds.Page["LCP"]; ok || c.Thresholds.InheritDays != 90 {
		t.Errorf("%+v", c.Thresholds)
	}
	if f := p.file(regulation); f.State != "guess" {
		t.Error("the new regulation has to be read")
	}
}

func TestLimitsReachTheCriteria(t *testing.T) {
	p := rulesPack(t, nil, "v1")
	c, _, _ := compiled(t, p)
	if l, ok := c.Thresholds.LoadLimitFor("x", ""); !ok || *l.P95Ms != 2000 || *l.MaxErrorPct != 1 || c.Thresholds.InheritDays != 60 || c.Thresholds.PassScore != 3 {
		t.Errorf("%+v", c.Thresholds)
	}
	if _, err := p.Reject(PackRejects{Rules: []string{"page.LCP"}}); err != nil {
		t.Fatal(err)
	}
	again, err := openPack(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := again.thresholds().limits()["page.LCP"]; ok {
		t.Error("a refused limit is still used")
	}
}

// published runs the approval of a pack and returns its archive.
func published(t *testing.T, r *Run) string {
	t.Helper()
	file, _, err := r.PublishForms(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func resolved(t *testing.T, o PackSources) (*Pack, PackState) {
	t.Helper()
	o.Name, o.Date, o.Scratch = DefaultPack, "2026-05-20", t.TempDir()
	if o.Dir == "" {
		o.Dir = filepath.Join(t.TempDir(), "forms")
	}
	p, st, err := ResolvePack(o)
	if err != nil {
		t.Fatal(err)
	}
	return p, st
}

func formsRun(t *testing.T, o InitOptions) *Run {
	t.Helper()
	if o.DossierPath == "" {
		o.DossierPath = packDir(t, map[string]string{"SRS.md": srs})
	}
	return start(t, o)
}

func names0(p *Pack) []string {
	var out []string
	for _, f := range p.Files {
		out = append(out, f.ID)
	}
	return out
}

func TestResolvePackOrder(t *testing.T) {
	latest := published(t, formsRun(t, InitOptions{Forms: []string{formsDir(t, "v1")}}))
	one := packDir(t, nil)
	if _, err := copyFile(filepath.Join(formsDir(t, "v2"), "2026", "Checklist bao ve du lieu ca nhan.xlsx"), filepath.Join(one, "a.xlsx")); err != nil {
		t.Fatal(err)
	}
	if p, _ := resolved(t, PackSources{}); p != nil {
		t.Error("a pack from nowhere")
	}
	if p, st := resolved(t, PackSources{Latest: []string{latest}}); len(p.Files) != 4 || st.Changed || st.Previous != p.ID {
		t.Errorf("%q %+v", names0(p), st)
	}
	if p, st := resolved(t, PackSources{Latest: []string{latest}, Folder: one}); len(p.Files) != 1 || !st.Changed {
		t.Errorf("the folder is the whole set: %q", names0(p))
	}
	if p, _ := resolved(t, PackSources{Latest: []string{latest}, Forms: one}); len(p.Files) != 5 {
		t.Errorf("an attached file is added to the others: %q", names0(p))
	}
	if p, _ := resolved(t, PackSources{Latest: []string{latest}, Forms: one, Folder: formsDir(t, "v1")}); len(p.Files) != 5 {
		t.Errorf("%q", names0(p))
	}
}

func TestPartialUpdateKeepsOtherFiles(t *testing.T) {
	first := formsRun(t, InitOptions{Forms: []string{formsDir(t, "v1")}})
	before, err := first.Forms()
	if err != nil {
		t.Fatal(err)
	}
	r := formsRun(t, InitOptions{Packs: []string{published(t, first)}, Forms: []string{filepath.Join(formsDir(t, "v2"), "2026", "Checklist SRS v2.xlsx")}})
	p, err := r.Forms()
	if err != nil {
		t.Fatal(err)
	}
	prev, err := p.before()
	if err != nil {
		t.Fatal(err)
	}
	if c := changedFiles(prev, p); len(c) != 1 || c[0].ID != "checklist-srs" || c[0].Change != "changed" {
		t.Errorf("%+v", c)
	}
	same := func(a, b Binding) bool { return a.Slot == b.Slot && a.Use == b.Use && a.Target == b.Target }
	if a, b := before.file("bien-ban-kiem-dinh"), p.file("bien-ban-kiem-dinh"); !slices.EqualFunc(a.Bindings, b.Bindings, same) || b.Since != a.Since {
		t.Errorf("%+v\n%+v", a.Bindings, b.Bindings)
	}
	if p.Status().Open == 0 || !r.State.Pack.Changed {
		t.Error("the new file needs a look")
	}
}

func TestDamagedPackFallsBackToTheOneBefore(t *testing.T) {
	good := published(t, formsRun(t, InitOptions{Forms: []string{formsDir(t, "v1")}}))
	dir := t.TempDir()
	if err := extract(good, dir); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{packFile: readFile(t, filepath.Join(dir, packFile))}
	p, err := readPack(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range p.Files {
		files[originalsFolder+"/"+f.File] = []byte("other bytes")
	}
	bad, broken := filepath.Join(t.TempDir(), "bad.tar.gz"), filepath.Join(t.TempDir(), "broken.tar.gz")
	if err := writeArchive(bad, files); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := formsRun(t, InitOptions{Packs: []string{broken, bad, good}})
	if r.State.PackID != p.ID || r.State.Pack.Changed || !assumed(r, "criteria") {
		t.Errorf("%+v", r.State.Pack)
	}
}

func TestUnchangedFormsNeedNoAgent(t *testing.T) {
	first := formsRun(t, InitOptions{Forms: []string{formsDir(t, "v1")}})
	if !first.State.Pack.Changed || first.State.Pack.OpenSlots == 0 {
		t.Errorf("%+v", first.State.Pack)
	}
	archive := published(t, first)
	for name, o := range map[string]InitOptions{"nothing given": {}, "the same files again": {Forms: []string{formsDir(t, "v1")}}} {
		o.Packs = []string{archive}
		r := formsRun(t, o)
		p, err := r.Forms()
		if err != nil {
			t.Fatal(err)
		}
		if r.State.Pack.Changed || len(p.Draft(1, 1)) != 0 || r.State.PackID != first.State.PackID {
			t.Errorf("%s: %+v, %d files open", name, r.State.Pack, len(p.Draft(1, 1)))
		}
	}
}

func TestNewVocabularyReopensOnlyUnboundSlots(t *testing.T) {
	r := formsRun(t, InitOptions{Forms: []string{formsDir(t, "v2")}})
	p, err := r.Forms()
	if err != nil {
		t.Fatal(err)
	}
	unknown := map[string]bool{}
	for _, f := range p.Files {
		for _, s := range f.Slots {
			if _, ok := bindingOf(f.Bindings, s.ID); !ok && f.open(s, vocabulary().Version) {
				unknown[f.ID+s.ID] = true
			}
		}
	}
	p.approve()
	open := map[string]bool{}
	for _, f := range p.Files {
		if n := f.openSlots(); n != 0 {
			t.Errorf("%s has %d open slots after the approval", f.ID, n)
		}
		for _, s := range f.Slots {
			if f.open(s, "a-newer-one") {
				open[f.ID+s.ID] = true
			}
		}
	}
	if len(unknown) == 0 || len(open) != len(unknown) {
		t.Errorf("%d reopened, %d were unknown", len(open), len(unknown))
	}
}

func TestEasedRequirementsComeFirst(t *testing.T) {
	first := rulesPack(t, nil, "v1")
	second := rulesPack(t, first, "v2")
	list := PackChanges(first, second)
	eased := true
	at := func(kind, what string) PackChange {
		i := slices.IndexFunc(list, func(c PackChange) bool { return c.Kind == kind && (what == "" || c.What == what) })
		if i < 0 {
			t.Fatalf("no %s %s in %+v", kind, what, list)
		}
		return list[i]
	}
	for _, c := range list {
		if c.Eases && !eased {
			t.Errorf("%+v is below a change that eases nothing", c)
		}
		eased = c.Eases
	}
	if c := at("limit_changed", "load.*.max_error_pct"); !c.Eases || c.Before != "1" || c.After != "2" || !strings.Contains(c.Quote, "2%") {
		t.Errorf("%+v", c)
	}
	if c := at("limit_changed", "load.*.p95_ms"); c.Eases {
		t.Errorf("a stricter limit eases nothing: %+v", c)
	}
	if c := at("question_removed", ""); !c.Eases {
		t.Errorf("%+v", c)
	}
	at("file_added", "")
	if got := PackChanges(first, first); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestInheritanceReopensOnlyChangedQuestions(t *testing.T) {
	r := auditRun(t)
	ask(r, Checklist{ID: "l", Items: []ChecklistItem{{ID: "Q1", Text: "một"}, {ID: "Q2", Text: "hai, lời mới"}, {ID: "Q3", Text: "ba"}}})
	r.Criteria.Items[0].Inherit = true
	docs, err := r.Documents()
	if err != nil {
		t.Fatal(err)
	}
	prev := Outcome{Date: "2026-05-01", TargetVersion: r.State.TargetVersion, Product: r.State.Profile.Product, Documents: []OutcomeDoc{},
		Items:     []OutcomeItem{{ItemResult: ItemResult{ID: "SRS", Status: StatusPass}, Since: "2026-05-01", Fingerprint: "old"}},
		Questions: map[string]string{"l/Q1": ChecklistItem{Text: "một"}.fingerprint(), "l/Q2": ChecklistItem{Text: "hai"}.fingerprint()},
		Answers:   []Answer{{Checklist: "l", Item: "Q1", Value: "yes", Status: StatusPass}, {Checklist: "l", Item: "Q2", Value: "yes", Status: StatusPass}}}
	for _, d := range docs {
		prev.Documents = append(prev.Documents, OutcomeDoc{Path: d.Path, Type: d.Type, SHA256: d.SHA256})
	}
	by := func(edit func(o *Outcome)) string {
		o := prev
		o.Items, o.Documents = slices.Clone(prev.Items), slices.Clone(prev.Documents)
		edit(&o)
		if err := writeJSON(r.path("inputs", "previous", OutcomeFile), o); err != nil {
			t.Fatal(err)
		}
		return strings.Join([]string{answerOf(t, r, "l/Q1").By, answerOf(t, r, "l/Q2").By, answerOf(t, r, "l/Q3").By}, "|")
	}
	r.State.TargetVersion = "1.0.0"
	prev.TargetVersion = "1.0.0"
	if got := by(func(*Outcome) {}); got != "inherited||" {
		t.Errorf("%q", got)
	}
	for name, edit := range map[string]func(o *Outcome){
		"the document changed": func(o *Outcome) { o.Documents[0].SHA256 = "x" },
		"the item failed":      func(o *Outcome) { o.Items[0].Status = StatusFail },
		"too long ago":         func(o *Outcome) { o.Items[0].Since = "2025-01-01" },
	} {
		if got := by(edit); got != "||" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestPackIsPinnedDuringARun(t *testing.T) {
	folder := t.TempDir()
	if _, err := copyTree(formsDir(t, "v1"), folder); err != nil {
		t.Fatal(err)
	}
	dossier := packDir(t, map[string]string{"SRS.md": srs, "audit-profile.yaml": "criteria: { path: " + folder + " }"})
	r := start(t, InitOptions{DossierPath: dossier})
	id := r.State.PackID
	if err := os.Remove(filepath.Join(folder, "Checklist SRS.xlsx")); err != nil {
		t.Fatal(err)
	}
	r, err := OpenRun(r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.CompileForms(); err != nil {
		t.Fatal(err)
	}
	p, err := r.Forms()
	if err != nil {
		t.Fatal(err)
	}
	if sum, _ := p.sum(); id == "" || sum != id || !hasKey(r.Criteria.Checklists, "checklist-srs") {
		t.Errorf("pack %s, now %s", id, sum)
	}
}

func TestFormsAloneAreEnough(t *testing.T) {
	r := start(t, InitOptions{Forms: []string{formsDir(t, "v1")}})
	if r.State.Stop != "" || r.State.Pack == nil || !r.State.Pack.Only {
		t.Errorf("stop %q, %+v", r.State.Stop, r.State.Pack)
	}
}

// One audit with each version of the forms: other files, other questions, other limits, and
// nothing but the decisions about the forms differs.
func TestAuditSwitchesFormsWithoutCodeChanges(t *testing.T) {
	var packs []string
	for _, version := range []string{"v1", "v2"} {
		r := reportRun(t)
		o := InitOptions{Forms: []string{formsDir(t, version)}, Packs: packs}
		if version == "v2" {
			o.Forms = nil
			r.State.Profile.Criteria.Path = formsDir(t, version)
		}
		if err := r.pinCriteria(o, ""); err != nil {
			t.Fatal(err)
		}
		p, err := r.Forms()
		if err != nil {
			t.Fatal(err)
		}
		in := demoDecisions(t, p, version)
		in.Rules = demoRules(version)
		if rep, err := p.Bind(in); err != nil || len(rep.Problems) > 0 {
			t.Fatal(rep, err)
		}
		if _, err := r.CompileForms(); err != nil {
			t.Fatal(err)
		}
		dir, files := writeReport(t, r, ReportText{Summary: "Tóm tắt"})
		score, err := r.Score()
		if err != nil {
			t.Fatal(err)
		}
		if problems := CheckReport(dir, score); len(problems) > 0 {
			t.Errorf("%s: %q", version, problems)
		}
		want := map[string]string{"v1": "04-checklist/Checklist SRS.xlsx", "v2": "04-checklist/Checklist bao ve du lieu ca nhan.xlsx"}[version]
		if !slices.Contains(files.Files, want) {
			t.Errorf("%s: %q", version, files.Files)
		}
		page := reportFile(t, dir, conclusionFile)
		if !strings.Contains(page, p.ID) || strings.Contains(page, "Thay đổi biểu mẫu") != (version == "v2") || version == "v2" && !strings.Contains(page, "dễ đạt hơn") {
			t.Errorf("%s: the page does not say what changed", version)
		}
		packs = []string{published(t, r)}
	}
}
