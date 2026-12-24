package sdlcaudit

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// labelWords maps a normalised label to the field it almost always means. What is not here
// is left to the agent.
var labelWords = map[string]string{}

func init() {
	for field, words := range map[string]string{
		"product.name":    "tên sản phẩm|sản phẩm|tên hệ thống|hệ thống|tên phần mềm|phần mềm|tên dự án|dự án|product|product name|project|project name|system|system name",
		"product.code":    "mã sản phẩm|mã dự án|product code|project code",
		"product.version": "phiên bản|phiên bản sản phẩm|phiên bản kiểm định|phiên bản phần mềm|phiên bản hệ thống|version|product version",
		"run.date":        "ngày|ngày lập|ngày kiểm định|ngày đánh giá|ngày thực hiện|ngày kiểm tra|ngày lập báo cáo|ngày lập biên bản|date|audit date|review date",
		"run.round":       "lần|lần kiểm định|lần đánh giá|vòng|round",
		"run.started":     "thời gian bắt đầu|ngày bắt đầu|start|started",
		"run.ended":       "thời gian kết thúc|ngày kết thúc|end|ended",
		"environment.url": "địa chỉ|đường dẫn|url|link|địa chỉ hệ thống|link hệ thống",
		"verdict":         "kết luận|kết luận chung|conclusion|verdict",
		"product.site":    "môi trường|môi trường kiểm thử|environment",
		"text.summary":    "tóm tắt|nhận xét chung|summary",
	} {
		for w := range strings.SplitSeq(words, "|") {
			labelWords[w] = field
		}
	}
}

// formWords recognises which built-in form a file of the organisation takes the place of.
// The first match counts.
var formWords = []struct {
	form  string
	words *regexp.Regexp
}{
	{"automation", regexp.MustCompile(`tự động|automation`)},
	{"pages", regexp.MustCompile(`tải trang|page ?load`)},
	{"monitoring", regexp.MustCompile(`giám sát tài nguyên|resource usage`)},
	{"performance", regexp.MustCompile(`(báo cáo|kết quả).*(hiệu năng|chịu tải)|(performance|load).*report`)},
	{"functional", regexp.MustCompile(`(báo cáo|kết quả).*chức năng|functional.*(report|result)`)},
	{"minutes", regexp.MustCompile(`biên bản|minutes`)},
	{"plan", regexp.MustCompile(`phương án|kế hoạch kiểm định|audit plan`)},
	{"findings", regexp.MustCompile(`danh sách (lỗi|phát hiện|tồn tại)|findings?\b`)},
}

var paperLike = regexp.MustCompile(`biên bản|bien ?ban|báo cáo|bao ?cao|phiếu|phieu|phương án|phuong an|kết quả|ket qua|kế hoạch kiểm định|minutes|report`)

var formLike = regexp.MustCompile(`biên bản|báo cáo|phương án|phiếu|kết quả|mẫu|minutes|report|plan|form|template`)

func plainName(file string) string {
	name := strings.TrimSuffix(path.Base(file), path.Ext(file))
	return normalize(strings.NewReplacer("_", " ", "-", " ").Replace(name))
}

func typeOfName(types []DocumentType, names ...string) string {
	for _, name := range names {
		if id := typeOf(Document{Path: name + ".x"}, types); id != "" {
			return id
		}
	}
	return ""
}

// guess fills in what the names and titles of a file make likely. An agent sees every
// guess, and one it leaves alone is used.
func (p *Pack) guess(f *PackFile) {
	if f.Role == "" {
		f.Role, f.State = p.guessRole(f), "guess"
	}
	if f.Role == "form" && f.Name == "" && f.Replaces == nil {
		// The accents of a file name are often gone, those of a title are not.
		for _, w := range formWords {
			if w.words.MatchString(plainName(f.File)) || w.words.MatchString(normalize(f.Title)) {
				f.Replaces = []string{w.form}
				break
			}
		}
	}
	for _, id := range p.listsOf(f) {
		if l := p.Lists[id]; l.State == "" {
			l.Replaces, l.Items = p.guessPlace(l.Name, f)
			l.State = "guess"
			p.Lists[id] = l
		}
	}
	answers := map[string]map[string]bool{} // table -> roles that are taken
	for _, s := range f.Slots {
		if b, ok := bindingOf(f.Bindings, s.ID); ok {
			if b.Use == "answer" {
				if answers[s.Table] == nil {
					answers[s.Table] = map[string]bool{}
				}
				answers[s.Table][b.Target] = true
			}
		}
	}
	for _, s := range f.Slots {
		if _, ok := bindingOf(f.Bindings, s.ID); ok {
			continue
		}
		if answers[s.Table] == nil {
			answers[s.Table] = map[string]bool{}
		}
		if use, target := p.guessSlot(f, s, answers[s.Table]); use != "" {
			state := "guess"
			if use == "keep" || s.Kind == "signature" || use == "answer" && target != "result" {
				state = "ok" // the title of the column says it outright
			}
			f.Bindings = append(f.Bindings, Binding{Slot: s.ID, Use: use, Target: target, By: "tool", State: state})
		}
	}
	for _, id := range f.New {
		if note, ok := p.guessQuestion(f, id); ok {
			p.Questions[id] = note
		}
	}
}

func (p *Pack) guessRole(f *PackFile) string {
	questions, columns, places := 0, 0, 0
	for _, s := range f.Slots {
		switch s.Kind {
		case "question":
			questions++
		case "column":
			columns++
			places++
		case "cell", "label", "placeholder":
			places++
		}
	}
	name := plainName(f.File)
	if f.Unreadable != "" {
		return map[bool]string{true: "form", false: "other"}[formLike.MatchString(name) || strings.Contains(name, "checklist")]
	}
	switch {
	case questions >= 3 && 2*questions >= columns:
		return "checklist"
	case !hasExt(f.Source, ".xlsx", ".xlsm", ".docx"):
		return "rules"
	case regexp.MustCompile(`quy chế|quy định|quy trình|quyết định|regulation|policy`).MatchString(name + " " + normalize(f.Title)):
		return "rules"
	case hasExt(f.Source, ".docx") && !paperLike.MatchString(name) && typeOfName(p.documentTypes(), name) != "":
		return "document_template"
	case places > 0 && formLike.MatchString(name+" "+normalize(f.Title)):
		return "form"
	case hasExt(f.Source, ".docx") && typeOfName(p.documentTypes(), name, f.Title) != "":
		return "document_template"
	case places == 0:
		return "rules"
	}
	return "other"
}

// guessPlace finds the built-in checklists about the same kind of document, or else the
// audit items about it.
func (p *Pack) guessPlace(title string, f *PackFile) (lists, items []string) {
	c := builtinCriteria()
	kind := typeOfName(p.documentTypes(), title, strings.NewReplacer("_", " ").Replace(plainName(f.File)))
	if kind == "" {
		return nil, nil
	}
	for id, list := range builtinListTypes {
		if list == kind {
			lists = append(lists, id)
		}
	}
	if len(lists) > 0 {
		return lists, nil
	}
	for _, i := range c.Items {
		if slices.Contains(i.DocTypes, kind) {
			return nil, []string{i.ID}
		}
	}
	return nil, nil
}

// builtinListTypes is the document type each built-in checklist asks about.
var builtinListTypes = map[string]string{
	"urd": "URD", "srs": "SRS", "prd": "PRD", "sad": "SAD", "lld": "LLD", "um": "UM", "rtm": "RTM", "sizing": "SIZING", "install": "IG", "operate": "OA", "sla": "SLA",
	"testcase": "TESTCASE", "perf-script": "PERF", "uiux": "UIUX",
}

var personWords = regexp.MustCompile(`họ (và )?tên|chức (vụ|danh)|thành viên|thành phần tham gia|đại diện|^người|phê (duyệt|chuẩn)|ý kiến|kiểm soát viên|nhân sự|soạn thảo`)

func (p *Pack) guessSlot(f *PackFile, s Slot, taken map[string]bool) (use, target string) {
	label := normalize(s.Label)
	switch s.Kind {
	case "signature":
		return "human", "Ký tên"
	case "column":
		if !f.asks(s.Table) {
			b, _ := bindingOf(f.Bindings, s.Table)
			if b.Use == "repeat" && headerRole(s.Label) == "number" {
				return "field", ".no"
			}
			return "", ""
		}
		role := headerRole(s.Label)
		switch {
		case slices.Contains([]string{"question", "number", "hint", "required"}, role) || strings.HasPrefix(s.Value, "="):
			return "keep", ""
		case role != "" && !taken[role]:
			taken[role] = true
			return "answer", role
		}
		return "", ""
	case "table":
		if f.asks(s.ID) || f.fixedRows(s.ID) {
			return "", ""
		}
		people := 0
		for _, c := range f.Slots {
			if c.Kind == "column" && c.Table == s.ID && personWords.MatchString(normalize(c.Label)) {
				people++
			}
		}
		if people > 0 {
			return "human", "Danh sách người tham gia"
		}
	case "label", "placeholder", "cell":
		if s.Kind == "cell" && s.Table != "" {
			return p.guessCell(f, s)
		}
		name := strings.TrimSpace(sampleText.ReplaceAllString(s.Label, " "))
		if field := labelWords[normalize(name)]; field != "" {
			return "field", field
		}
		if field := labelWords[strings.Trim(label, " <>")]; field != "" {
			return "field", field
		}
		if personWords.MatchString(label) {
			return "human", clip(s.Label, 80)
		}
	}
	return "", ""
}

// guessCell reads a table with one fixed row per document or audit item.
func (p *Pack) guessCell(f *PackFile, s Slot) (use, target string) {
	title, _, _ := strings.Cut(s.Context, " / ")
	role := headerRole(title)
	about := normalize(title)
	c := builtinCriteria()
	kind := typeOfName(p.documentTypes(), s.Label)
	if about == "có không" || about == "có" && kind != "" {
		if kind != "" {
			return "field", "has doc:" + kind
		}
		return "", ""
	}
	var items []string
	for _, i := range append(slices.Clone(c.Items), p.Items...) {
		if normalize(i.Name) == normalize(s.Label) || kind != "" && len(i.DocTypes) == 1 && i.DocTypes[0] == kind {
			items = append(items, "item:"+i.ID)
		}
	}
	if len(items) == 0 {
		if s.Prefilled {
			return "keep", ""
		}
		return "", ""
	}
	refs := strings.Join(items, ",")
	switch role {
	case "result":
		return "field", "result " + refs
	case "note":
		return "field", "note " + refs
	case "yes":
		return "field", "tick " + refs + " " + StatusPass
	case "no":
		return "field", "tick " + refs + " " + StatusFail
	case "na":
		return "field", "tick " + refs + " " + StatusNotApplicable
	}
	return "", ""
}

// guessQuestion takes over the automatic check of a built-in question that asks the same.
func (p *Pack) guessQuestion(f *PackFile, id string) (QuestionNote, bool) {
	list, _, _ := strings.Cut(id, "/")
	at := slices.IndexFunc(f.Bindings, func(b Binding) bool { return b.Target == id && b.Use == "question" })
	if at < 0 {
		return QuestionNote{}, false
	}
	text := indexSlots(f.Slots)[f.Bindings[at].Slot].Label
	for _, own := range p.Lists[list].Replaces {
		for _, q := range builtinCriteria().Checklists[own].Items {
			if q.Auto == "" || !couldMatch(normalize(text), normalize(q.Text)) || similarity(normalize(text), normalize(q.Text)) < sameWording || !slices.Equal(limits(text), limits(q.Text)) {
				continue
			}
			return QuestionNote{Question: id, Auto: q.Auto, Expect: q.Expect}, true
		}
	}
	return QuestionNote{}, false
}
