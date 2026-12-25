package sdlcaudit

import (
	"archive/zip"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Folders and files of a report set. The names are part of what people receive.
const (
	reportFolder      = "bo-bao-cao"
	restrictedFolder  = "bo-bao-cao-attt"
	restrictedOutcome = "ket-qua-attt.json"
	conclusionFile    = "00-ket-luan.html"
	evidenceFolder    = "11-bang-chung"
	updatesFolder     = "10-de-xuat-cap-nhat"
)

// maxArchiveBytes keeps an attachment under the 100 MiB upload limit. Tests lower it.
var maxArchiveBytes int64 = 95 << 20

type ReportFiles struct {
	Dir        string        `json:"dir"`
	Verdict    string        `json:"verdict"`
	Files      []string      `json:"files"`      // inside the main archive
	Restricted []string      `json:"restricted"` // inside the restricted archive
	Archives   []string      `json:"archives"`
	Warnings   []FormWarning `json:"warnings"`
}

type reportWriter struct {
	r        *Run
	d        reportData
	public   FormData
	secret   FormData
	out      string
	files    map[bool][]ReportFile // by "restricted"
	warnings []FormWarning
	blanks   []FormData
}

// WriteReport scores the audit and writes the whole report set into outDir. A form that
// cannot be filled is replaced by the default one and named in the warnings.
func (r *Run) WriteReport(outDir string, text ReportText) (ReportFiles, error) {
	score, err := r.Score()
	if err != nil {
		return ReportFiles{}, err
	}
	d, err := r.reportData(score, text)
	if err != nil {
		return ReportFiles{}, err
	}
	if err := r.checkText(d); err != nil {
		return ReportFiles{}, err
	}
	if err := clearReport(outDir); err != nil {
		return ReportFiles{}, err
	}
	w := &reportWriter{r: r, d: d, out: outDir, files: map[bool][]ReportFile{}, warnings: []FormWarning{}}
	w.public = d.restrict().formData()
	w.secret = d.formData()
	w.secret["restricted"] = d.restrictedData(w.secret)
	for _, step := range []func() error{w.forms, w.uncovered, w.updates, w.evidence, w.conclusion, w.outcome} {
		if err := step(); err != nil {
			return ReportFiles{}, err
		}
	}
	rep := ReportFiles{Dir: outDir, Verdict: score.Verdict, Files: names(w.files[false]), Restricted: names(w.files[true]), Warnings: w.warnings}
	rep.Archives, err = w.archives()
	rep.Warnings = w.warnings
	return rep, err
}

func names(list []ReportFile) []string {
	out := []string{}
	for _, f := range list {
		out = append(out, f.Path)
	}
	slices.Sort(out)
	return out
}

// clearReport removes what an earlier call wrote, and nothing else.
func clearReport(outDir string) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	for _, dir := range []string{reportFolder, restrictedFolder} {
		if err := os.RemoveAll(filepath.Join(outDir, dir)); err != nil {
			return err
		}
		old, _ := filepath.Glob(filepath.Join(outDir, dir+"*.zip"))
		for _, f := range old {
			if err := os.Remove(f); err != nil {
				return err
			}
		}
	}
	return nil
}

// restrictedData is the branch only confidential forms can read.
func (d reportData) restrictedData(all FormData) FormData {
	hidden := d.hiddenFindings()
	keep := func(list []FormData, ok func(id string) bool) []FormData {
		out := []FormData{}
		for _, e := range list {
			if ok(e["id"].(string)) {
				out = append(out, e)
			}
		}
		return out
	}
	return FormData{
		"weaknesses": d.weaknessRows(true),
		"findings":   keep(all.list("findings"), func(id string) bool { return hidden[id] }),
		"items": keep(all.list("items"), func(id string) bool {
			i, _ := d.criteria.Item(id)
			return i.Confidential
		}),
	}
}

func (r *Run) checkText(d reportData) error {
	for _, id := range slices.Sorted(maps.Keys(d.text.Items)) {
		if _, ok := r.Criteria.Item(id); !ok {
			return fmt.Errorf("report text: there is no item %q", id)
		}
	}
	docs, err := r.Documents()
	if err != nil {
		return err
	}
	for n, u := range d.text.Updates {
		fail := func(format string, args ...any) error {
			return fmt.Errorf("report text: update %d: %s", n+1, fmt.Sprintf(format, args...))
		}
		at := slices.IndexFunc(r.Criteria.Documents, func(t DocumentType) bool { return t.ID == u.DocumentType })
		if at < 0 {
			return fail("there is no document type %q", u.DocumentType)
		}
		if strings.TrimSpace(u.Text) == "" || strings.TrimSpace(u.Section) == "" {
			return fail("it needs a section and a text")
		}
		if err := oneOf("change", u.Change, []string{"add", "edit"}); err != nil {
			return fail("%s", err)
		}
		sections := slices.Clone(r.Criteria.Documents[at].Sections)
		for _, doc := range docs {
			if doc.Type == u.DocumentType {
				for _, s := range doc.Sections {
					sections = append(sections, s.Heading)
				}
			}
		}
		if len(sections) > 0 && !slices.ContainsFunc(sections, func(s string) bool { return bareHeading(s) == bareHeading(u.Section) }) {
			return fail("%s has no section %q; use one of: %s", u.DocumentType, u.Section, strings.Join(sections, "; "))
		}
		for _, id := range u.FindingIDs {
			if !slices.ContainsFunc(d.findings, func(f Finding) bool { return f.ID == id }) {
				return fail("there is no finding %q", id)
			}
		}
	}
	return nil
}

func (w *reportWriter) write(restricted bool, name string, raw []byte, items ...string) error {
	dir := reportFolder
	if restricted {
		dir = restrictedFolder
	}
	if !fs.ValidPath(name) {
		return fmt.Errorf("%q is not a path inside the report", name)
	}
	if slices.ContainsFunc(w.files[restricted], func(f ReportFile) bool { return strings.EqualFold(f.Path, name) }) {
		return fmt.Errorf("two forms write %s", name)
	}
	if err := writeFile(filepath.Join(w.out, dir, filepath.FromSlash(name)), raw); err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	w.files[restricted] = append(w.files[restricted], ReportFile{Path: name, SHA256: hex.EncodeToString(sum[:]), Items: items})
	return nil
}

// itemsOfForm returns the applicable items a form reports. about is false for a form about
// the whole audit.
func (c Criteria) itemsOfForm(f FormSpec, applicable []AuditItem) (items []string, about bool) {
	for _, i := range applicable {
		if slices.Contains(f.Items, i.ID) || slices.ContainsFunc(i.Checklists, func(ref string) bool { id, _, _ := strings.Cut(ref, "#"); return slices.Contains(f.Checklists, id) }) {
			items = append(items, i.ID)
		}
	}
	return items, len(f.Items)+len(f.Checklists) > 0
}

func (w *reportWriter) forms() error {
	applicable, _ := w.r.Criteria.ApplicableItems(w.r.State.Profile)
	for _, f := range w.r.Criteria.Forms {
		if ok, _ := w.r.State.Profile.applies(f.When, nil); !ok {
			continue
		}
		items, about := w.r.Criteria.itemsOfForm(f, applicable)
		if about && len(items) == 0 {
			continue
		}
		subjects := []string{""}
		if f.Each == "subject" && len(f.Checklists) > 0 {
			var err error
			if subjects, err = w.r.Subjects(f.Checklists[0]); err != nil {
				return err
			}
		}
		for _, s := range subjects {
			raw, err := w.fill(f, s)
			if err != nil {
				return fmt.Errorf("form %s: %w", f.ID, err)
			}
			name := strings.ReplaceAll(f.Output, "{subject}", cmp.Or(strings.ToLower(slug(s)), "chua-co-man-hinh"))
			if err := w.write(f.Confidential, name, raw, items...); err != nil {
				return err
			}
		}
		for _, b := range f.Blank {
			w.blanks = append(w.blanks, FormData{"form": f.Output, "what": cmp.Or(blankLabels[b], b)})
		}
	}
	return nil
}

var blankLabels = map[string]string{"members": "Thành viên tổ kiểm định", "signatures": "Chữ ký", "confirmation": "Xác nhận"}

// fill fills the organisation's form, or the default one when that fails.
func (w *reportWriter) fill(f FormSpec, subject string) ([]byte, error) {
	data := maps.Clone(w.public)
	answers := w.d.restrict().answers
	if f.Confidential {
		data, answers = maps.Clone(w.secret), w.d.answers
	}
	answers = w.answersFor(f, subject, answers)
	data["subject"] = w.subject(subject)
	data["checklist"] = tally(answers)
	var lists []Checklist
	for _, id := range f.Checklists {
		lists = append(lists, w.r.Criteria.Checklists[id])
	}
	if f.Kind == "blank" {
		return os.ReadFile(filepath.Join(w.r.Criteria.Dir, filepath.FromSlash(path.Clean("/"+f.File))))
	}
	try := func(tpl []byte) ([]byte, []FormWarning, error) {
		switch f.Kind {
		case "checklist":
			return FillChecklist(tpl, lists, answers, data, f.Header)
		case "xlsx":
			return FillXLSX(tpl, data)
		}
		out, warnings, err := FillDOCX(tpl, data)
		if err == nil && f.ID == "minutes" {
			out, err = w.appendix(tpl, out)
		}
		return out, warnings, err
	}
	if f.File != "" {
		tpl, err := os.ReadFile(filepath.Join(w.r.Criteria.Dir, filepath.FromSlash(path.Clean("/"+f.File))))
		if err == nil {
			var out []byte
			var warnings []FormWarning
			if out, warnings, err = try(tpl); err == nil {
				for _, x := range warnings {
					x.Form = f.ID
					w.warnings = append(w.warnings, x)
				}
				return out, nil
			}
		}
		if errors.Is(err, fs.ErrNotExist) {
			err = fmt.Errorf("the pack has no file %s", f.File)
		}
		w.warnings = append(w.warnings, FormWarning{Form: f.ID, Place: f.File, Message: "the default form was used: " + err.Error()})
	}
	var tpl []byte
	if f.Kind != "checklist" {
		var err error
		if tpl, err = builtinForm(f); err != nil {
			return nil, err
		}
	}
	out, _, err := try(tpl)
	return out, err
}

// answersFor picks the answers a form shows. One written per screen gets the answers of
// that screen and those given once for the whole system.
func (w *reportWriter) answersFor(f FormSpec, subject string, all []Answer) []Answer {
	var out []Answer
	for _, a := range all {
		if !slices.Contains(f.Checklists, a.Checklist) {
			continue
		}
		if f.Each == "subject" {
			if a.Subject != subject && a.Subject != "" {
				continue
			}
			a.Subject = ""
		}
		out = append(out, a)
	}
	return out
}

func tally(answers []Answer) FormData {
	n := map[string]int{}
	for _, a := range answers {
		switch a.Status {
		case StatusPass, StatusInherited:
			n["pass"]++
		case StatusFail:
			n["fail"]++
		case StatusNotApplicable:
			n["na"]++
		default:
			n["open"]++
		}
	}
	return FormData{"pass": n["pass"], "fail": n["fail"], "na": n["na"], "open": n["open"], "total": len(answers)}
}

func (w *reportWriter) subject(id string) FormData {
	var s struct {
		Title string `json:"title"`
		Path  string `json:"path"`
		Role  string `json:"role"`
	}
	_ = readJSON(w.r.path("screens", id+".json"), &s) // the answers name the screen even without a capture
	url := s.Path
	if base := w.r.State.Profile.Environment.BaseURL; base != "" && url != "" {
		url = strings.TrimRight(base, "/") + "/" + strings.TrimLeft(url, "/")
	}
	return FormData{"id": id, "title": cmp.Or(s.Title, id), "url": url, "role": s.Role}
}

// appendix adds the items the organisation's minutes have no row for, so that no result is
// lost.
func (w *reportWriter) appendix(tpl, filled []byte) ([]byte, error) {
	scan, err := ScanForm(tpl)
	if err != nil {
		return nil, err
	}
	named := map[string]bool{}
	for _, m := range scan.Marks {
		if strings.Contains(m, "#items") {
			return filled, nil
		}
		for _, word := range strings.FieldsFunc(strings.Trim(m, "{}"), func(c rune) bool { return c == ' ' || c == ',' }) {
			named[word] = true
		}
	}
	left := []FormData{}
	for _, i := range w.public.list("items") {
		id := i["id"].(string)
		item, _ := w.r.Criteria.Item(id)
		lists := len(item.Checklists) > 0 && !slices.ContainsFunc(item.Checklists, func(ref string) bool { l, _, _ := strings.Cut(ref, "#"); return !named["checklist:"+l] })
		if !named["item:"+id] && !lists {
			left = append(left, i)
		}
	}
	if len(left) == 0 {
		return filled, nil
	}
	var more word
	more.paragraph("Heading1", "Phụ lục: hạng mục không có dòng trong biên bản")
	more.table("items", []column{{"Hạng mục", 28, "{{.name}}"}, {"Kết quả", 14, "{{.result}}"}, {"Căn cứ", 58, "{{.note}}"}})
	return editDOCX(filled, func(part string, root *xmlNode) error {
		if part != "word/document.xml" {
			return nil
		}
		extra, err := parseXML([]byte(`<w:body xmlns:w="` + wordNS + `">` + more.body.String() + `</w:body>`))
		if err != nil {
			return err
		}
		if err := extra.expand(FormData{"items": left}); err != nil {
			return err
		}
		added := extra.kids[0].kids
		for _, k := range added { // the document may use another prefix for the same namespace
			if end := bytes.IndexAny(k.open, " >/"); end > 0 && k.name != "" {
				k.open = slices.Concat(k.open[:end], []byte(` xmlns:w="`+wordNS+`"`), k.open[end:])
			}
		}
		done := false
		root.walk(func(n *xmlNode) bool {
			if n.name != "body" || done {
				return !done
			}
			at := len(n.kids)
			for i, k := range n.kids {
				if k.name == "sectPr" {
					at = i
				}
			}
			n.kids, done = slices.Insert(n.kids, at, added...), true
			return false
		})
		if !done {
			return errors.New("the document has no body")
		}
		return nil
	})
}

// uncovered writes a plain file for every applicable item that no form reports.
func (w *reportWriter) uncovered() error {
	applicable, _ := w.r.Criteria.ApplicableItems(w.r.State.Profile)
	have := map[string]bool{}
	for _, list := range w.files {
		for _, f := range list {
			for _, id := range f.Items {
				have[id] = true
			}
		}
	}
	for _, i := range applicable {
		if have[i.ID] {
			continue
		}
		data, answers := maps.Clone(w.public), w.d.restrict().answers
		if i.Confidential {
			data, answers = maps.Clone(w.secret), w.d.answers
		}
		only := func(list string, ok func(e FormData) bool) {
			out := []FormData{}
			for _, e := range data.list(list) {
				if ok(e) {
					out = append(out, e)
				}
			}
			data[list] = out
		}
		only("items", func(e FormData) bool { return e["id"] == i.ID })
		only("criteria", func(e FormData) bool { return slices.Contains(i.Criteria, e["id"].(string)) })
		only("metrics", func(e FormData) bool {
			return slices.ContainsFunc(i.Metrics, func(p string) bool { return strings.HasPrefix(e["name"].(string), p) })
		})
		name := "04-checklist/" + strings.ToLower(slug(i.ID))
		tpl, err := builtinForm(FormSpec{ID: "item", Kind: "xlsx"})
		if err != nil {
			return err
		}
		raw, _, err := FillXLSX(tpl, data)
		if err != nil {
			return err
		}
		if err := w.write(i.Confidential, name+".xlsx", raw, i.ID); err != nil {
			return err
		}
		if len(i.Checklists) == 0 {
			continue
		}
		var lists []Checklist
		for _, ref := range i.Checklists {
			list, questions, _ := w.r.Criteria.Questions(ref)
			list.Items = questions
			lists = append(lists, list)
		}
		if raw, _, err = FillChecklist(nil, lists, answers, data, nil); err != nil {
			return err
		}
		if err := w.write(i.Confidential, name+"-cau-hoi.xlsx", raw, i.ID); err != nil {
			return err
		}
	}
	return nil
}

func (w *reportWriter) updates() error {
	by := map[string][]DocUpdate{}
	for _, u := range w.d.text.Updates {
		by[u.DocumentType] = append(by[u.DocumentType], u)
	}
	for _, typ := range slices.Sorted(maps.Keys(by)) {
		var b strings.Builder
		fmt.Fprintf(&b, "# Đề xuất cập nhật: %s\n\nBản nháp do SDLC-Audit lập. Người phụ trách tài liệu rà soát trước khi đưa vào.\n", typ)
		for _, u := range by[typ] {
			fmt.Fprintf(&b, "\n## %s\n\n%s", u.Section, map[string]string{"add": "**Thêm**", "edit": "**Sửa**"}[u.Change])
			if len(u.FindingIDs) > 0 {
				fmt.Fprintf(&b, " (xử lý %s)", strs(u.FindingIDs))
			}
			text, _ := MaskSecrets(u.Text)
			fmt.Fprintf(&b, "\n\n%s\n", strings.TrimSpace(text))
		}
		if err := w.write(false, updatesFolder+"/"+strings.ToLower(slug(typ))+".md", []byte(b.String())); err != nil {
			return err
		}
	}
	return nil
}

// evidenceTypes are the files of a run that go into the report. Raw samples and logs stay out,
// and so do the traces of a browser: they hold the session of the test account.
var evidenceTypes = []string{".png", ".jpg", ".jpeg", ".webp", ".json", ".html", ".jmx"}

const excludedFile = "excluded.json"

// Exclusion keeps one file of a run out of the report, for example a picture with personal data.
type Exclusion struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

// evidence copies the files of the runs. What a case that proves a restricted finding left
// behind goes into the restricted archive, and so does the plan of its run, which holds its steps.
func (w *reportWriter) evidence() error {
	secret, masked, runs := map[string]bool{}, w.d.hiddenCases(), map[string]RunResult{}
	for _, run := range w.d.runs {
		folder := w.r.path("runs", run.ID)
		for n, c := range run.Cases {
			if !masked[c.ID] {
				continue
			}
			for _, f := range c.Files {
				secret[filepath.Join(folder, filepath.FromSlash(f))] = true
			}
			if _, ok := runs[folder]; !ok {
				run.Cases = slices.Clone(run.Cases)
			}
			run.Cases[n] = c.mask()
			runs[folder] = run
			secret[filepath.Join(folder, "spec.json")], secret[filepath.Join(folder, "result.json")] = true, true
		}
	}
	hidden := w.d.hiddenFindings()
	for _, f := range w.d.findings {
		for _, e := range f.Evidence {
			if hidden[f.ID] && e.RunID != "" && e.Path != "" {
				secret[w.r.path("runs", e.RunID, filepath.FromSlash(e.Path))] = true
			}
		}
	}
	for _, folder := range []string{"runs", "screens"} {
		root := w.r.path(folder)
		out := map[string]bool{}
		lists, _ := filepath.Glob(filepath.Join(root, "*", excludedFile))
		if folder == "screens" {
			lists = []string{filepath.Join(root, excludedFile)}
		}
		for _, f := range lists {
			var ex []Exclusion
			if err := readJSON(f, &ex); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			for _, e := range ex {
				out[filepath.Join(filepath.Dir(f), filepath.FromSlash(path.Clean("/"+e.File)))] = true
			}
		}
		err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil || !e.Type().IsRegular() || out[p] || e.Name() == excludedFile || !hasExt(p, evidenceTypes...) {
				return err
			}
			rel, err := filepath.Rel(w.r.Dir, p)
			if err != nil {
				return err
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			name := evidenceFolder + "/" + strings.TrimPrefix(filepath.ToSlash(rel), "runs/")
			if err := w.write(secret[p], name, raw); err != nil || !secret[p] {
				return err
			}
			if run, ok := runs[filepath.Dir(p)]; ok && e.Name() == "result.json" {
				if raw, err = marshal(run); err != nil {
					return err
				}
				return w.write(false, name, raw)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *reportWriter) conclusion() error {
	pack, err := w.r.formsData()
	if err != nil {
		return err
	}
	raw, err := conclusionHTML(w.public, pack, w.files[false], len(w.files[true]) > 0, w.blanks, w.warnings)
	if err != nil {
		return err
	}
	return w.write(false, conclusionFile, raw)
}

// outcome writes the data of the report last, because it lists the other files.
func (w *reportWriter) outcome() error {
	s := w.r.State
	o := Outcome{Version: 1, RunID: s.RunID, Date: s.Date, Product: s.Profile.Product, TargetVersion: s.TargetVersion, Round: max(s.Round, 1), PackID: s.PackID,
		Provisional: w.d.score.Provisional, Verdict: w.d.score.Verdict, Items: []OutcomeItem{}, Documents: []OutcomeDoc{}, Totals: map[string]int{}, Questions: map[string]string{}}
	for n, res := range w.d.score.Items {
		since := s.Date
		if old, ok := s.Inherited[res.ID]; ok {
			since = old.Date
		}
		if w.r.Criteria.Items[n].Confidential && res.Status == StatusFail {
			res.Reason = restrictedNote
		}
		o.Items = append(o.Items, OutcomeItem{ItemResult: res, Since: since, Fingerprint: w.r.Criteria.fingerprint(w.r.Criteria.Items[n])})
	}
	docs, err := w.r.Documents()
	if err != nil {
		return err
	}
	for _, doc := range docs {
		o.Documents = append(o.Documents, OutcomeDoc{Path: doc.Path, Type: doc.Type, SHA256: doc.SHA256})
	}
	for _, k := range []string{"pass", "fail", "na", "untested", "total"} {
		o.Totals[k] = w.public["totals"].(FormData)[k].(int)
	}
	public := w.d.restrict()
	for _, a := range public.answers {
		if q, ok := w.r.Criteria.Checklists[a.Checklist].Item(a.Item); ok {
			o.Questions[a.Checklist+"/"+a.Item] = q.fingerprint()
		}
	}
	o.Answers, o.Findings, o.Files = public.answers, public.findings, w.files[false]
	raw, err := marshal(o)
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(w.out, reportFolder, OutcomeFile), raw); err != nil {
		return err
	}
	w.files[false] = append(w.files[false], ReportFile{Path: OutcomeFile})
	if len(w.files[true]) == 0 {
		return nil
	}
	hidden, lists := w.d.hiddenFindings(), w.d.hiddenChecklists()
	secret := Outcome{Version: 1, RunID: s.RunID, Date: s.Date, Product: s.Profile.Product, Verdict: w.d.score.Verdict, Items: []OutcomeItem{}, Documents: []OutcomeDoc{}, Files: w.files[true],
		Findings: slices.DeleteFunc(slices.Clone(w.d.findings), func(f Finding) bool { return !hidden[f.ID] }),
		Answers:  slices.DeleteFunc(slices.Clone(w.d.answers), func(a Answer) bool { return !lists[a.Checklist] && !hidden[a.FindingID] })}
	if raw, err = marshal(secret); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(w.out, restrictedFolder, restrictedOutcome), raw); err != nil {
		return err
	}
	w.files[true] = append(w.files[true], ReportFile{Path: restrictedOutcome})
	return nil
}

func (w *reportWriter) archives() ([]string, error) {
	out := []string{}
	add := func(folder, label string, files []string) error {
		parts, err := w.split(folder, files)
		if err != nil {
			return err
		}
		for i, part := range parts {
			name := folder + label
			if i > 0 || label != "" && len(parts) > 1 {
				name = fmt.Sprintf("%s-%d", name, i+1)
			}
			if err := zipFiles(filepath.Join(w.out, name+".zip"), filepath.Join(w.out, folder), part); err != nil {
				return err
			}
			out = append(out, name+".zip")
		}
		return nil
	}
	all := names(w.files[false])
	size, err := w.size(reportFolder, all)
	if err != nil {
		return nil, err
	}
	if size > maxArchiveBytes { // the evidence moves out first, so the main archive stays readable alone
		var main, proof []string
		for _, f := range all {
			if strings.HasPrefix(f, evidenceFolder+"/") {
				proof = append(proof, f)
			} else {
				main = append(main, f)
			}
		}
		if err := add(reportFolder, "", main); err != nil {
			return nil, err
		}
		if err := add(reportFolder, "-bang-chung", proof); err != nil {
			return nil, err
		}
	} else if err := add(reportFolder, "", all); err != nil {
		return nil, err
	}
	if len(w.files[true]) > 0 {
		if err := add(restrictedFolder, "", names(w.files[true])); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (w *reportWriter) size(folder string, files []string) (int64, error) {
	var n int64
	for _, f := range files {
		st, err := os.Stat(filepath.Join(w.out, folder, filepath.FromSlash(f)))
		if err != nil {
			return 0, err
		}
		n += st.Size()
	}
	return n, nil
}

// split divides files into archives by their size before compression, so none is too large.
func (w *reportWriter) split(folder string, files []string) ([][]string, error) {
	var parts [][]string
	var sum int64
	for _, f := range files {
		n, err := w.size(folder, []string{f})
		if err != nil {
			return nil, err
		}
		if n > maxArchiveBytes {
			w.warnings = append(w.warnings, FormWarning{Place: f, Message: "too large to attach; it stays in the report folder only"})
			continue
		}
		if len(parts) == 0 || sum+n > maxArchiveBytes {
			parts, sum = append(parts, nil), 0
		}
		sum += n
		parts[len(parts)-1] = append(parts[len(parts)-1], f)
	}
	return parts, nil
}

func zipFiles(file, root string, names []string) error {
	out, err := os.Create(file)
	if err != nil {
		return err
	}
	defer out.Close()
	z := zip.NewWriter(out)
	for _, name := range names {
		if err := zipOne(z, filepath.Join(root, filepath.FromSlash(name)), name); err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	return out.Close()
}

func zipOne(z *zip.Writer, file, name string) error {
	in, err := os.Open(file)
	if err != nil {
		return err
	}
	defer in.Close()
	to, err := z.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, in)
	return err
}

// readOutcome reads ket-qua.json of a report folder.
func readOutcome(file string) (Outcome, error) {
	var o Outcome
	raw, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(raw, &o)
	}
	return o, err
}
