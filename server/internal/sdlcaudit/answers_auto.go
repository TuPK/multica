package sdlcaudit

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// AutoAnswers returns what the tool can answer itself for one subject of a checklist.
func (r *Run) AutoAnswers(checklist, subject string) []Answer {
	var out []Answer
	for _, q := range r.Criteria.Checklists[checklist].Items {
		source, ok := autoSource(q.Auto)
		if q.Auto == "" || !ok || q.PerSystem && subject != "" {
			continue
		}
		a, ok := source(r, r.scoped(checklist, q), subject)
		if !ok {
			continue
		}
		a.Checklist, a.Item, a.Subject, a.By, a.Revision = checklist, q.ID, subject, "tool", 1
		if a.Value == "no" {
			a.FindingID = toolFindingID(q.Auto, a, r)
		}
		out = append(out, a)
	}
	return out
}

// scoped gives the question the document types of its item when it names none.
func (r *Run) scoped(checklist string, q ChecklistItem) ChecklistItem {
	if len(q.DocTypes) == 0 {
		for _, i := range r.itemsOf(checklist, q.ID) {
			q.DocTypes = append(q.DocTypes, i.DocTypes...)
		}
	}
	return q
}

func init() {
	fact := func(name string, has func(DocFacts) (string, bool)) {
		RegisterAuto(name, func(r *Run, q ChecklistItem, _ string) (Answer, bool) {
			return r.everyDocument(q, func(d Document, f DocFacts) (string, string, bool, bool) {
				missing, ok := has(f)
				return f.Where[name], missing, ok, true
			})
		})
	}
	fact("history", func(f DocFacts) (string, bool) { return "không có lịch sử thay đổi", f.HasHistory })
	fact("glossary", func(f DocFacts) (string, bool) { return "không có bảng thuật ngữ", f.HasGlossary })
	fact("references", func(f DocFacts) (string, bool) { return "không có tài liệu tham khảo", f.HasReferences })
	fact("approvals", func(f DocFacts) (string, bool) { return "chưa có người phê duyệt", f.Approved() })
	RegisterAuto("cover", func(r *Run, q ChecklistItem, _ string) (Answer, bool) {
		return r.everyDocument(q, func(_ Document, f DocFacts) (string, string, bool, bool) {
			var missing []string
			for _, p := range [][2]string{{"tên sản phẩm", f.Name}, {"phiên bản", f.Version}, {"ngày", f.Date}} {
				if p[1] == "" {
					missing = append(missing, p[0])
				}
			}
			return cmp.Or(f.Where["version"], f.Where["name"]), "trang bìa thiếu " + strings.Join(missing, ", "), len(missing) == 0, true
		})
	})
	RegisterAuto("placeholders", func(r *Run, q ChecklistItem, _ string) (Answer, bool) {
		return r.everyDocument(q, func(_ Document, f DocFacts) (string, string, bool, bool) {
			if len(f.Placeholders) == 0 {
				return "", "", true, true
			}
			p := f.Placeholders[0]
			return p.Section, fmt.Sprintf("còn %d chữ mẫu, ví dụ %s", len(f.Placeholders), p.Text), false, true
		})
	})
	RegisterAuto("sections", func(r *Run, q ChecklistItem, _ string) (Answer, bool) {
		return r.everyDocument(q, func(d Document, _ DocFacts) (string, string, bool, bool) {
			i := slices.IndexFunc(r.Criteria.Documents, func(t DocumentType) bool { return t.ID == d.Type })
			if i < 0 || len(r.Criteria.Documents[i].Sections) == 0 {
				return "", "", false, false
			}
			missing := missingSections(d, r.Criteria.Documents[i].Sections)
			return "", "thiếu mục " + strings.Join(missing, ", "), len(missing) == 0, true
		})
	})
	RegisterAuto("name_version", autoNameVersion)
	RegisterAuto("ids", autoIDs)
}

// everyDocument answers yes when every document of the question's types passes. One that
// cannot be read, or that the check cannot judge, leaves the question to the agent.
func (r *Run) everyDocument(q ChecklistItem, look func(Document, DocFacts) (section, problem string, ok, known bool)) (Answer, bool) {
	docs, err := r.documentsOf(q.DocTypes)
	if err != nil {
		return Answer{}, false
	}
	a := Answer{Value: "yes"}
	var places, problems []string
	for _, d := range docs {
		if d.Type == "" { // an unclassified file is not part of the dossier's forms
			continue
		}
		if d.Unreadable != "" {
			return Answer{}, false
		}
		section, problem, ok, known := look(d, r.facts(d))
		if !known {
			return Answer{}, false
		}
		e := Evidence{Type: "document", Document: d.Path, Section: section}
		if ok {
			places = append(places, whereOf(e))
			continue
		}
		if a.Value == "yes" {
			a.Value, a.Evidence = "no", nil
		}
		a.Evidence = append(a.Evidence, e)
		problems = append(problems, path.Base(d.Path)+": "+problem)
	}
	if len(places)+len(problems) == 0 {
		return Answer{}, false
	}
	a.Reason = strings.Join(problems, "; ")
	a.Where = strings.Join(places[:min(3, len(places))], "; ")
	if a.Value == "no" {
		a.Where = whereOf(a.Evidence[0])
	}
	return a, true
}

func (r *Run) facts(d Document) DocFacts {
	if r.cache.facts == nil {
		r.cache.facts = map[string]DocFacts{}
	}
	f, ok := r.cache.facts[d.Path]
	if !ok {
		f = Facts(d)
		r.cache.facts[d.Path] = f
	}
	return f
}

// autoNameVersion compares the product name and code with what most documents say, and
// names a document that kept an old version.
func autoNameVersion(r *Run, q ChecklistItem, _ string) (Answer, bool) {
	all, err := r.Documents()
	if err != nil {
		return Answer{}, false
	}
	names, codes := map[string]int{}, map[string]int{}
	for _, d := range all {
		if d.Type == "" || d.Unreadable != "" {
			continue
		}
		f := r.facts(d)
		if f.Name != "" {
			names[normalize(f.Name)]++
		}
		if f.Code != "" {
			codes[normalize(f.Code)]++
		}
	}
	if len(names) == 0 {
		return Answer{}, false
	}
	usual := func(m map[string]int) string {
		best := ""
		for _, k := range slices.Sorted(maps.Keys(m)) {
			if best == "" || m[k] > m[best] {
				best = k
			}
		}
		return best
	}
	name, code := usual(names), usual(codes)
	outdated := map[string]string{}
	if dossier, err := r.Dossier(); err == nil {
		for _, row := range dossier.Table {
			if row.Outdated {
				outdated[row.Path] = row.Version
			}
		}
	}
	return r.everyDocument(q, func(d Document, f DocFacts) (string, string, bool, bool) {
		switch {
		case f.Name != "" && normalize(f.Name) != name:
			return f.Where["name"], fmt.Sprintf("tên sản phẩm là %q, các tài liệu khác ghi %q", f.Name, name), false, true
		case f.Code != "" && normalize(f.Code) != code:
			return f.Where["code"], fmt.Sprintf("mã sản phẩm là %q, các tài liệu khác ghi %q", f.Code, code), false, true
		case outdated[d.Path] != "":
			return f.Where["version"], fmt.Sprintf("vẫn ghi phiên bản %s, sản phẩm là %s", outdated[d.Path], r.State.TargetVersion), false, true
		}
		return cmp.Or(f.Where["name"], f.Where["version"]), "", true, true
	})
}

func autoIDs(r *Run, q ChecklistItem, _ string) (Answer, bool) {
	t, err := r.trace()
	if err != nil || len(t.Rows) == 0 {
		return Answer{}, false
	}
	return r.everyDocument(q, func(d Document, _ DocFacts) (string, string, bool, bool) {
		var missing []string
		for _, o := range t.Orphans {
			if o.Type == d.Type && (o.Kind == "gap" || o.Kind == "unlinked") {
				missing = append(missing, o.ID)
			}
		}
		mentions := slices.ContainsFunc(t.Rows, func(row TraceRow) bool { return len(row.In[d.Type]) > 0 })
		if len(missing) == 0 && !mentions {
			return "", "", false, false
		}
		return "", "thiếu " + strings.Join(missing[:min(20, len(missing))], ", "), len(missing) == 0, true
	})
}

const toolPrefix = "TOOL-"

func toolFindingID(auto string, a Answer, r *Run) string {
	what := a.Subject
	if len(a.Evidence) > 0 && a.Evidence[0].Document != "" {
		what = r.shortName(a.Evidence[0].Document)
	}
	return toolPrefix + slug(auto+"-"+what)
}

// shortName is the document's type, or its file name when several share the type.
func (r *Run) shortName(file string) string {
	docs, _ := r.Documents()
	typ, n := "", 0
	for _, d := range docs {
		if d.Path == file {
			typ = d.Type
		}
	}
	for _, d := range docs {
		if d.Type == typ {
			n++
		}
	}
	if typ == "" || n > 1 {
		return strings.TrimSuffix(path.Base(file), path.Ext(file))
	}
	return typ
}

func slug(s string) string {
	s = strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			return c
		}
		return '-'
	}, unmark(strings.ToLower(s)))
	return strings.ToUpper(strings.Join(strings.FieldsFunc(s, func(c rune) bool { return c == '-' }), "-"))
}

// seriousAuto are the checks whose failure is more than a matter of form.
var seriousAuto = []string{"approvals", "name_version", "ids", "axe", "jmx"}

// toolFindings turns the tool's "no" answers into findings, one per check and document, so
// that one defect asked about in several checklists stays one finding.
func (r *Run) toolFindings() (map[string]Finding, error) {
	answers, err := r.Answers()
	if err != nil {
		return nil, err
	}
	out := map[string]Finding{}
	for _, a := range answers {
		if a.By != "tool" || a.Status != StatusFail || r.closed(a.Checklist, a.Item) {
			continue
		}
		q, _ := r.Criteria.Checklists[a.Checklist].Item(a.Item)
		kind, _, _ := strings.Cut(q.Auto, ":")
		severity := "low"
		if slices.Contains(seriousAuto, kind) {
			severity = "medium"
		}
		parts := []Answer{a}
		if len(a.Evidence) > 0 && a.Evidence[0].Type == "document" {
			parts = nil
			reasons := strings.Split(a.Reason, "; ")
			for i, e := range a.Evidence {
				one := a
				one.Evidence = []Evidence{e}
				if len(reasons) == len(a.Evidence) {
					one.Reason = reasons[i]
				}
				parts = append(parts, one)
			}
		}
		for _, p := range parts {
			id := toolFindingID(q.Auto, p, r)
			if _, ok := out[id]; ok {
				continue
			}
			f := Finding{ID: id, Criterion: a.Checklist + "/" + a.Item, Kind: "incorrect", Severity: severity, Status: "confirmed", Revision: 1,
				Statement: cmp.Or(p.Reason, q.Text), Evidence: p.Evidence}
			if len(p.Evidence) > 0 {
				if d, err := r.document(p.Evidence[0].Document); err == nil {
					f.DocumentType = d.Type
				}
			}
			out[id] = f
		}
	}
	prior, err := r.priorFindings()
	for _, f := range prior {
		out[f.ID] = f
	}
	return out, err
}

// unmark writes Vietnamese text without marks, for ids and file names.
func unmark(s string) string {
	s = strings.Map(func(c rune) rune {
		if unicode.Is(unicode.Mn, c) {
			return -1
		}
		return c
	}, norm.NFD.String(s))
	return strings.NewReplacer("đ", "d", "Đ", "D").Replace(s)
}
