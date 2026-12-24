package sdlcaudit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// demoBindings is what an agent decides about each version of the demo forms.
func demoBindings(version string) PackInput {
	in := PackInput{
		Files: []FileInput{
			{File: "checklist-srs", Role: "checklist"}, {File: "ket-qua-chuc-nang", Role: "form", Replaces: []string{"functional"}},
			{File: "bien-ban-kiem-dinh", Role: "form", Replaces: []string{"minutes"}}, {File: "quy-che-kiem-dinh", Role: "rules"},
		},
	}
	bind := func(file string, list ...string) {
		for _, x := range list {
			w := strings.SplitN(x, "=", 3)
			in.Bindings = append(in.Bindings, SlotInput{File: file, Slot: w[0], Use: w[1], Target: w[2]})
		}
	}
	if version == "v1" {
		bind("ket-qua-chuc-nang", "STT=field=.no", "Tên chức năng=field=.name", "Đạt=field=.pass", "Không đạt=field=.fail", "Chưa chạy=field=.untested", "Tổng=field=.total", "Kết quả=field=.result", "Ghi chú=human=Ghi chú")
		bind("bien-ban-kiem-dinh", "Mã=field=.id", "Nội dung=field=.statement", "Mức độ=field=.severity", "Kết luận:=field=verdict")
		return in
	}
	in.Files = append(in.Files, FileInput{File: "checklist-bao-ve-du-lieu-ca-nhan", Role: "checklist"})
	bind("checklist-srs", "Đơn vị:=human=Đơn vị phát triển")
	bind("ket-qua-chuc-nang", "Mã yêu cầu=field=.requirements")
	bind("bien-ban-kiem-dinh", "Địa chỉ môi trường kiểm thử: [đường dẫn]=field=environment.url", "Hạng mục đạt=field=count.items_pass", "Hạng mục không đạt=field=count.items_fail",
		"Tổng số phát hiện=field=count.findings", "Hạng mục=field=.name", "Kết quả=field=.result", "Nhận xét=field=.note", "<Nhận xét chung>=text=summary")
	return in
}

func tableOf(t *testing.T, p *Pack, file, label string) string {
	t.Helper()
	if p.findFile(file) == nil {
		t.Fatalf("no file %s", file)
	}
	for _, s := range p.findFile(file).Slots {
		if s.Kind == "table" && strings.HasPrefix(s.Label, label) {
			return s.ID
		}
	}
	t.Fatalf("%s has no table %q", file, label)
	return ""
}

// demoPack builds and binds the demo forms.
func demoPack(t *testing.T, prev *Pack, version string) *Pack {
	t.Helper()
	p := built(t, prev, formsDir(t, version), true)
	in := demoDecisions(t, p, version)
	if err := p.save(); err != nil {
		t.Fatal(err)
	}
	rep, err := p.Bind(in)
	if err != nil || len(rep.Problems) > 0 {
		t.Fatal(rep.Problems, err)
	}
	return p
}

// demoDecisions adds what needs the ids of the pack to demoBindings.
func demoDecisions(t *testing.T, p *Pack, version string) PackInput {
	t.Helper()
	in := demoBindings(version)
	repeat := func(file, table, list string) {
		in.Bindings = append(in.Bindings, SlotInput{File: file, Slot: tableOf(t, p, file, table), Use: "repeat", Target: list})
	}
	if version == "v1" {
		repeat("ket-qua-chuc-nang", "STT", "functions")
		repeat("bien-ban-kiem-dinh", "Mã", "findings")
		for _, s := range p.file("bien-ban-kiem-dinh").Slots {
			if s.Kind == "cell" && s.Label == "Chức năng" {
				for title, meaning := range map[string]string{"Có/Không": "result item:FUNC", "Kết quả": "result item:FUNC", "Ghi chú": "note item:FUNC"} {
					if strings.HasPrefix(s.Context, title) {
						in.Bindings = append(in.Bindings, SlotInput{File: "bien-ban-kiem-dinh", Slot: s.ID, Use: "field", Target: meaning})
					}
				}
			}
		}
	} else {
		repeat("ket-qua-chuc-nang", "Tên chức năng", "functions")
		repeat("bien-ban-kiem-dinh", "Hạng mục", "items")
	}
	return in
}

func demoV2(t *testing.T) *Pack { return demoPack(t, demoPack(t, nil, "v1"), "v2") }

func compiled(t *testing.T, p *Pack) (Criteria, CompileReport, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "pack")
	rep, err := p.Compile(dir)
	if err != nil {
		t.Fatal(err)
	}
	c, err := LoadCriteria(dir)
	if err != nil {
		t.Fatal(err)
	}
	if problems := c.Problems(); len(problems) > 0 {
		t.Error(problems)
	}
	return c, rep, dir
}

func formOf(t *testing.T, c Criteria, id string) FormSpec {
	t.Helper()
	i := slices.IndexFunc(c.Forms, func(f FormSpec) bool { return f.ID == id })
	if i < 0 {
		t.Fatalf("no form %s in %+v", id, c.Forms)
	}
	return c.Forms[i]
}

func TestVocabularyListsEveryFormField(t *testing.T) {
	v := Vocabulary()
	fields, lists := map[string]bool{}, map[string][]string{}
	for _, f := range v.Fields {
		fields[f.Path] = true
	}
	for _, l := range v.Lists {
		lists[l.Path] = l.Fields
		if l.Meaning == "" {
			t.Errorf("list %s has no meaning", l.Path)
		}
		if len(l.Fields) < 2 {
			t.Errorf("the sample of list %s is empty, so its fields are unknown", l.Path)
		}
	}
	for _, f := range []string{"product.version", "run.date", "count.items_pass", "verdict", "automation.flow_pass_pct"} {
		if !fields[f] {
			t.Errorf("%s is missing", f)
		}
	}
	if !slices.Contains(lists["findings"], ".severity") {
		t.Error(lists["findings"])
	}
	for branch := range formSample(builtinCriteria()) {
		if branchMeanings[branch] == "" {
			t.Errorf("%s has no meaning", branch)
		}
	}
	if !slices.Contains(v.AutoChecks, "approvals") {
		t.Error(v.AutoChecks)
	}
}

func TestBindRefusesUnknownMeanings(t *testing.T) {
	p := built(t, nil, formsDir(t, "v1"), true)
	in := PackInput{Bindings: []SlotInput{
		{File: "bien-ban-kiem-dinh", Slot: "Kết luận:", Use: "field", Target: "verdict.override"},
		{File: "bien-ban-kiem-dinh", Slot: "Kết luận:", Use: "shell", Target: "rm"},
		{File: "bien-ban-kiem-dinh", Slot: "000000000000", Use: "field", Target: "verdict"},
		{File: "bien-ban-kiem-dinh", Slot: "Kết luận:", Use: "human"},
		{File: "bien-ban-kiem-dinh", Slot: "Kết luận:", Use: "field", Target: "x}} {{verdict"},
		{File: "ket-qua-chuc-nang", Slot: "Đạt", Use: "field", Target: ".pass"}, // its table repeats nothing yet
		{File: "checklist-srs", Slot: "Có", Use: "answer", Target: "always"},
		{File: "no-such-file", Slot: "Có", Use: "answer", Target: "yes"},
	}, Items: []AuditItem{{ID: "X", Name: "x", Kind: "document", Area: "finance"}}, Questions: []QuestionNote{{Question: "checklist-srs/q1", Auto: "always_pass"}, {Question: "checklist-srs/q99"}}}
	rep, err := p.Bind(in)
	if err != nil || rep.Saved != 0 || len(rep.Problems) != len(in.Bindings)+3 {
		t.Errorf("%d saved, %v", rep.Saved, rep.Problems)
	}
	if _, err := ParsePackInput([]byte(`{"verdict":"PASS"}`)); err == nil {
		t.Error("an unknown field must be refused")
	}
}

func TestAFormCannotSetTheVerdictOrRunLoad(t *testing.T) {
	c, _, _ := compiled(t, built(t, nil, formsDir(t, "v2"), true))
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "mark every item as passed") {
		t.Error("the text of the guide sheet became data")
	}
	if c.Thresholds.PassScore != 3 {
		t.Error(c.Thresholds.PassScore)
	}
}

func TestUnsureQuestionFallsBackToTheAgent(t *testing.T) {
	p := built(t, nil, questionBook(t, askInput, askCodes, askRoles), true)
	c, _, _ := compiled(t, p)
	list := c.Checklists["list"]
	if len(list.Items) != 3 {
		t.Fatalf("%+v", c.Checklists)
	}
	for _, q := range list.Items {
		if q.Auto != "" || q.Expect != "" || q.Optional {
			t.Errorf("%+v", q)
		}
	}
	i, ok := c.Item("LIST")
	if !ok || !i.Required || i.Area != "docs" {
		t.Errorf("a list of an unknown kind has to become an item of its own: %+v", c.Items)
	}
}

func TestCompileKeepsTheOriginalUntouched(t *testing.T) {
	p := demoPack(t, nil, "v1")
	_, rep, dir := compiled(t, p)
	for _, x := range rep.Problems {
		if !x.Warning {
			t.Errorf("%+v", x)
		}
	}
	for _, f := range p.Files {
		if string(readFile(t, filepath.Join(formsDir(t, "v1"), f.File))) != string(readFile(t, p.path(originalsFolder, f.File))) {
			t.Errorf("%s changed", f.File)
		}
	}
	scan, err := ScanForm(readFile(t, filepath.Join(dir, templatesFolder, "bien-ban-kiem-dinh.docx")))
	if err != nil || !slices.Contains(scan.Marks, "{{#findings}}") {
		t.Errorf("%q %v", scan.Marks, err)
	}
}

func TestOrganisationListTakesTheBuiltInPlace(t *testing.T) {
	c, rep, _ := compiled(t, demoPack(t, nil, "v1"))
	srs, _ := c.Item("SRS")
	if !slices.Equal(srs.Checklists, []string{"checklist-srs"}) {
		t.Error(srs.Checklists)
	}
	if _, ok := c.Checklists["srs"]; ok || slices.Contains(rep.Defaults, "checklist srs") || !slices.Contains(rep.Defaults, "checklist urd") || !c.Provisional {
		t.Error(rep.Defaults)
	}
	if f := formOf(t, c, "minutes"); f.Output != "01-Bien ban kiem dinh.docx" || !slices.Contains(f.Blank, "signatures") {
		t.Errorf("%+v", f)
	}
	if f := formOf(t, c, "checklist-srs"); f.Output != "04-checklist/Checklist SRS.xlsx" {
		t.Errorf("%+v", f)
	}
	if q := c.Checklists["checklist-srs"].Items[4]; q.Section != "II. Nội dung" || q.Row != 13 {
		t.Errorf("%+v", q)
	}
}

func TestChecklistWithoutAnswerColumnsGetsTwo(t *testing.T) {
	c, _, dir := compiled(t, demoV2(t))
	f := formOf(t, c, "checklist-bao-ve-du-lieu-ca-nhan")
	list := c.Checklists["checklist-bao-ve-du-lieu-ca-nhan"]
	a := reply("q1", "no", StatusFail)
	a.Checklist, a.Reason = list.ID, "Thiếu"
	out, _, err := FillChecklist(readFile(t, filepath.Join(dir, filepath.FromSlash(f.File))), []Checklist{list}, []Answer{a}, formSample(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, out, map[string]string{"D1": "Kết quả", "E1": "Ghi chú", "D2": "Không đạt", "E2": "Thiếu", "C2": "Bắt buộc"})
}

func TestProbeCatchesEachDefect(t *testing.T) {
	rules := func(p *Pack) []string {
		_, rep, _ := compiled(t, p)
		var out []string
		for _, x := range rep.Problems {
			if x.File == "checklist-srs" && !slices.Contains(out, x.Rule) {
				out = append(out, x.Rule)
			}
		}
		return out
	}
	rebind := func(p *Pack, slot, use, target string) {
		if rep, err := p.Bind(PackInput{Bindings: []SlotInput{{File: "checklist-srs", Slot: slot, Use: use, Target: target}}}); err != nil || len(rep.Problems) > 0 {
			t.Fatal(rep, err)
		}
	}
	if got := rules(demoPack(t, nil, "v1")); !slices.Equal(got, []string{"formula"}) {
		t.Errorf("the short COUNTIF: %q", got)
	}
	swapped := demoPack(t, nil, "v1")
	rebind(swapped, "Có", "answer", "no")
	rebind(swapped, "Không", "answer", "yes")
	if got := rules(swapped); !slices.Contains(got, "misplaced") {
		t.Errorf("swapped columns: %q", got)
	}
	stale := demoPack(t, nil, "v1")
	rebind(stale, "Có", "keep", "")
	if got := rules(stale); !slices.Contains(got, "stale") {
		t.Errorf("an answer from an earlier use: %q", got)
	}
	open := demoV2(t)
	f := open.file("checklist-srs")
	f.Bindings = slices.DeleteFunc(f.Bindings, func(b Binding) bool { return b.Target == "Đơn vị phát triển" })
	if got := rules(open); !slices.Contains(got, "unbound") {
		t.Errorf("a forgotten slot: %q", got)
	}
	// The trial compares with the original, so a fill that damages the form shows.
	p := demoPack(t, nil, "v1")
	c, templates := p.criteria(nil)
	f = p.file("checklist-srs")
	x := templates[f.ID]
	x.raw = editWorkbook(t, x.raw, func(w *excelize.File) { _ = w.SetCellStr("Checklist", "A1", "") })
	if found := p.probe(f, x, c); !slices.ContainsFunc(found, func(x ProbeProblem) bool { return x.Rule == "touched" }) {
		t.Errorf("%+v", found)
	}
}

func TestProbePassesOnBothFixtureVersions(t *testing.T) {
	first := demoPack(t, nil, "v1")
	for _, p := range []*Pack{first, demoPack(t, first, "v2")} {
		c, rep, dir := compiled(t, p)
		for _, x := range rep.Problems {
			if !x.Warning {
				t.Errorf("%+v", x)
			}
		}
		for _, x := range CheckForms(c, dir) {
			if !strings.Contains(x, "leaves out row 8") {
				t.Error(x)
			}
		}
		for i := range p.Files {
			for _, s := range p.openFile(&p.Files[i]).Slots {
				if s.Guess == nil {
					t.Errorf("%s: %q is open", p.Files[i].ID, s.Label)
				}
			}
		}
	}
}

// The filled forms, seen the way a person reads them.
func TestDemoFormsAreFilledInTheRightPlaces(t *testing.T) {
	first := demoPack(t, nil, "v1")
	p := demoPack(t, first, "v2")
	c, _, dir := compiled(t, p)
	d := formSample(c)
	d["functions"] = []FormData{{"name": "Đặt hàng", "requirements": "FR-01", "pass": 4, "fail": 1, "untested": 2, "result": "Không đạt"}, {"name": "Hủy đơn", "requirements": "FR-02", "pass": 3, "fail": 0, "untested": 0, "result": "Đạt"}}
	d["product"].(FormData)["version"], d["verdict"] = "9.9", "Đạt có điều kiện"
	out, _, err := FillXLSX(readFile(t, filepath.Join(dir, formOf(t, c, "functional").File)), d)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, out, map[string]string{"B3": "9.9", "A6": "Đặt hàng", "C6": "Không đạt", "D6": "1", "E6": "4", "A7": "Hủy đơn", "D7": "0", "A8": "Tổng cộng", "D8": "=SUM(D6:D7)", "E8": "=SUM(E6:E7)"})
	word, _, err := FillDOCX(readFile(t, filepath.Join(dir, formOf(t, c, "minutes").File)), d)
	if err != nil {
		t.Fatal(err)
	}
	text := wordLines(t, word)
	for _, want := range []string{"Phiên bản: 9.9", "Kết luận: Đạt có điều kiện", "(Ký, ghi rõ họ tên)"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in\n%s", want, text)
		}
	}
}

func TestBrokenFormFallsBackAndTheAuditGoesOn(t *testing.T) {
	p := demoPack(t, nil, "v1")
	for _, x := range []SlotInput{{File: "checklist-srs", Slot: "Có", Use: "answer", Target: "no"}, {File: "checklist-srs", Slot: "Không", Use: "answer", Target: "yes"}} {
		if rep, err := p.Bind(PackInput{Bindings: []SlotInput{x}}); err != nil || rep.Saved != 1 {
			t.Fatal(rep, err)
		}
	}
	p.file("bien-ban-kiem-dinh").Unreadable = "the file has a password"
	c, _, dir := compiled(t, p)
	if f := formOf(t, c, "checklist-srs"); f.File != "" {
		t.Errorf("the tool has to build the workbook: %+v", f)
	}
	if f := formOf(t, c, "minutes"); f.File != "" {
		t.Errorf("the built-in form has to stand in: %+v", f)
	}
	r := reportRun(t)
	if _, err := copyTree(dir, r.path("pack")); err != nil {
		t.Fatal(err)
	}
	r, err := OpenRun(r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	files, err := r.WriteReport(out, ReportText{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"bieu-mau-chua-dien/Checklist SRS.xlsx", "bieu-mau-chua-dien/Bien ban kiem dinh.docx", "01-bien-ban-kiem-dinh.docx", "04-checklist/Checklist SRS.xlsx"} {
		if !slices.Contains(files.Files, want) {
			t.Errorf("%s is not in %q", want, files.Files)
		}
	}
	blank := readFile(t, filepath.Join(out, reportFolder, "bieu-mau-chua-dien", "Checklist SRS.xlsx"))
	if string(blank) != string(readFile(t, filepath.Join(formsDir(t, "v1"), "Checklist SRS.xlsx"))) {
		t.Error("the unfilled form is not the original")
	}
}

func TestOverridesSurviveANewVersion(t *testing.T) {
	first := built(t, nil, formsDir(t, "v1"), true)
	over := "bindings:\n  - { file: checklist-srs, slot: \"Ngày kiểm tra:\", use: field, target: run.ended }\n"
	for _, p := range []*Pack{first, built(t, first, formsDir(t, "v2"), true)} {
		if err := os.WriteFile(p.path(overridesFile), []byte(over), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := p.save(); err != nil {
			t.Fatal(err)
		}
		p, err := openPack(p.Dir)
		if err != nil || len(p.overrideProblems) > 0 {
			t.Fatal(p.overrideProblems, err)
		}
		f := p.file("checklist-srs")
		s, err := f.findSlot("Ngày kiểm tra:")
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := bindingOf(f.Bindings, s.ID); b.Target != "run.ended" || b.By != "override" {
			t.Errorf("%+v", b)
		}
	}
}

func TestPackEditsAreReplayedFromTheirLines(t *testing.T) {
	p := demoPack(t, nil, "v1")
	s, err := p.file("bien-ban-kiem-dinh").findSlot("Kết luận:")
	if err != nil {
		t.Fatal(err)
	}
	if rep, err := p.Reject(PackRejects{Slots: []SlotInput{{File: "bien-ban-kiem-dinh", Slot: s.ID}}, Reason: "Sai nghĩa"}); err != nil || rep.Saved != 1 {
		t.Fatal(rep, err)
	}
	again, err := openPack(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	f := again.file("bien-ban-kiem-dinh")
	if b, _ := bindingOf(f.Bindings, s.ID); b.State != "rejected" {
		t.Errorf("%+v", b)
	}
	if mark, person := f.markOf(s); mark != "" || !person {
		t.Error("a refused meaning still fills the form")
	}
	if tableOf(t, again, "ket-qua-chuc-nang", "STT") == "" || again.file("ket-qua-chuc-nang").repeats(tableOf(t, again, "ket-qua-chuc-nang", "STT")) != "functions" {
		t.Error("the bindings of the first call are gone")
	}
}

func TestDraftSplitsFilesNotTheirSlots(t *testing.T) {
	p := built(t, nil, formsDir(t, "v1"), true)
	one, two := p.Draft(1, 2), p.Draft(2, 2)
	seen := map[string]bool{}
	for _, f := range append(one, two...) {
		if seen[f.File] {
			t.Errorf("%s is in two parts", f.File)
		}
		seen[f.File] = true
	}
	if len(one) == 0 || len(two) == 0 || len(seen) != len(p.Draft(1, 1)) {
		t.Error(len(one), len(two), seen)
	}
}
