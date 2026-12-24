package sdlcaudit

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// DocReport is what the dossier looks like before anyone reads it.
type DocReport struct {
	Missing         []string            `json:"missing"`
	Duplicates      map[string][]string `json:"duplicates"`
	Unclassified    []string            `json:"unclassified"`
	Unreadable      []string            `json:"unreadable"`
	MissingSections map[string][]string `json:"missing_sections"` // by path
	Facts           map[string]DocFacts `json:"facts"`            // by path
}

type DocFacts struct {
	Name          string            `json:"name,omitempty"`
	Code          string            `json:"code,omitempty"`
	Version       string            `json:"version,omitempty"`
	Date          string            `json:"date,omitempty"`
	Approvals     []Approval        `json:"approvals,omitempty"`
	HasHistory    bool              `json:"has_history"`
	HasGlossary   bool              `json:"has_glossary"`
	HasReferences bool              `json:"has_references"`
	Placeholders  []Hit             `json:"placeholders,omitempty"`
	Where         map[string]string `json:"where,omitempty"` // fact -> section id
}

type Approval struct {
	Role string `json:"role"` // "author", "reviewer", "appraiser" or "approver"
	Name string `json:"name"`
	Date string `json:"date,omitempty"`
}

type Hit struct {
	Section string `json:"section"`
	Text    string `json:"text"`
}

// Approved reports whether a named person approved the document.
func (f DocFacts) Approved() bool {
	return slices.ContainsFunc(f.Approvals, func(a Approval) bool { return a.Role == "approver" && a.Name != "" })
}

// Classify gives each document its type and reports what is missing or duplicated. A type
// whose only file cannot be read is unreadable, not missing.
func Classify(docs []Document, types []DocumentType) ([]Document, DocReport) {
	r := DocReport{Missing: []string{}, Unclassified: []string{}, Unreadable: []string{}, Duplicates: map[string][]string{}, MissingSections: map[string][]string{}, Facts: map[string]DocFacts{}}
	out := slices.Clone(docs)
	byType := map[string][]string{}
	for i := range out {
		d := &out[i]
		if d.Type == "" {
			d.Type = typeOf(*d, types)
		}
		if d.Unreadable != "" {
			r.Unreadable = append(r.Unreadable, d.Path)
		} else {
			r.Facts[d.Path] = Facts(*d)
		}
		if d.Type == "" {
			r.Unclassified = append(r.Unclassified, d.Path)
			continue
		}
		byType[d.Type] = append(byType[d.Type], d.Path)
	}
	for _, t := range types {
		paths := byType[t.ID]
		if len(paths) == 0 && t.Required {
			r.Missing = append(r.Missing, t.ID)
		}
		if len(paths) > 1 {
			r.Duplicates[t.ID] = paths
		}
		for _, d := range out {
			if d.Type != t.ID || d.Unreadable != "" {
				continue
			}
			if missing := missingSections(d, t.Sections); len(missing) > 0 {
				r.MissingSections[d.Path] = missing
			}
		}
	}
	return out, r
}

func typeOf(d Document, types []DocumentType) string {
	name := strings.TrimSuffix(path.Base(d.Path), path.Ext(d.Path))
	name = strings.NewReplacer("_", " ", "-", " ", ".", " ").Replace(name)
	head := ""
	if len(d.Sections) > 0 {
		s := d.Sections[0]
		first, _, _ := strings.Cut(s.Text, "\n")
		head = s.Heading + "\n" + first
	}
	for _, text := range []string{name, head} {
		for _, t := range types {
			for _, m := range t.Match {
				if re, err := regexp.Compile(m); err == nil && re.MatchString(text) {
					return t.ID
				}
			}
		}
	}
	return ""
}

func missingSections(d Document, want []string) []string {
	if len(want) == 0 {
		return nil
	}
	have := map[string]bool{}
	for _, s := range d.Sections {
		have[bareHeading(s.Heading)] = true
		// A PDF keeps no heading style, so any line that equals the heading counts.
		for line := range strings.SplitSeq(s.Text, "\n") {
			if len(line) < 120 {
				have[bareHeading(line)] = true
			}
		}
	}
	var out []string
	for _, w := range want {
		if !have[bareHeading(w)] {
			out = append(out, w)
		}
	}
	return out
}

func bareHeading(s string) string {
	s = strings.TrimSpace(s)
	return normalize(headingNumber.ReplaceAllString(s, ""))
}

var factLabels = map[string]string{
	"tên sản phẩm": "name", "tên dự án": "name", "tên hệ thống": "name", "product": "name", "product name": "name", "project": "name", "sản phẩm": "name",
	"mã sản phẩm": "code", "mã dự án": "code", "mã hiệu": "code", "product code": "code", "project code": "code", "mã tài liệu": "",
	"phiên bản": "version", "version": "version", "phiên bản tài liệu": "version", "document version": "version",
	"ngày": "date", "date": "date", "ngày ban hành": "date", "ngày hiệu lực": "date", "ngày phát hành": "date", "release date": "date",
}

var (
	dateText    = regexp.MustCompile(`\b(\d{1,2}[/.-]\d{1,2}[/.-]\d{4}|\d{4}-\d{2}-\d{2})\b`)
	versionText = regexp.MustCompile(`(?i)^v?\.?\s?\d+(?:\.\d+)*[a-z0-9.-]*$`)
	placeholder = regexp.MustCompile(`<([^<>\n]{3,100})>|\[([^\[\]\n]{3,100})\](\()?`)
	htmlTag     = regexp.MustCompile(`^/?(?:!|[a-zA-Z][a-zA-Z0-9-]*(?:\s+[a-zA-Z-:]+\s*=|\s*/?$))`)
	fencedCode  = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`")
)

func approvalRole(cell string) string {
	n := normalize(cell)
	if len([]rune(n)) > 40 {
		return ""
	}
	for _, r := range [][2]string{
		{"phê duyệt", "approver"}, {"approved", "approver"}, {"approver", "approver"}, {"người duyệt", "approver"},
		{"thẩm định", "appraiser"}, {"xem xét", "reviewer"}, {"kiểm tra", "reviewer"}, {"review", "reviewer"},
		{"người soạn", "author"}, {"soạn thảo", "author"}, {"người lập", "author"}, {"người viết", "author"}, {"author", "author"}, {"prepared by", "author"},
	} {
		if strings.Contains(n, r[0]) {
			return r[1]
		}
	}
	return ""
}

const coverLines = 80

// Facts reads the cover, the approval table and a few structural signs from the text.
func Facts(d Document) DocFacts {
	f := DocFacts{Where: map[string]string{}}
	seen := 0
	var columns []string // roles of an approval table that has one person per column
	for _, s := range d.Sections {
		f.structure(s.Heading, s.ID)
		for line := range strings.SplitSeq(s.Text, "\n") {
			seen++
			if len(line) < 80 {
				f.structure(line, s.ID)
			}
			if seen > coverLines {
				continue
			}
			cells := strings.Split(line, "\t")
			if len(cells) == 1 {
				if label, value, ok := strings.Cut(line, ":"); ok {
					cells = []string{label, value}
				}
			}
			for i := range cells {
				cells[i] = strings.TrimSpace(cells[i])
			}
			f.pairs(cells, s.ID)
			columns = f.approvals(cells, columns, s.ID)
		}
		text := fencedCode.ReplaceAllString(s.Heading+"\n"+s.Text, " ")
		for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
			inner := m[1]
			if inner == "" {
				inner = m[2]
				if m[3] != "" { // a Markdown link
					continue
				}
			}
			if len(strings.Fields(inner)) < 2 || (m[1] != "" && htmlTag.MatchString(inner)) || strings.ContainsAny(inner, "={};") {
				continue
			}
			f.Placeholders = append(f.Placeholders, Hit{Section: s.ID, Text: strings.TrimSuffix(m[0], "(")})
		}
	}
	return f
}

func (f *DocFacts) structure(line, section string) {
	n := bareHeading(line)
	for _, k := range []struct {
		words []string
		fact  string
		have  *bool
	}{
		{[]string{"lịch sử thay đổi", "lịch sử sửa đổi", "lịch sử phiên bản", "theo dõi sửa đổi", "bảng ghi nhận thay đổi", "nhật ký thay đổi", "revision history", "change history", "document history"}, "history", &f.HasHistory},
		{[]string{"thuật ngữ", "từ viết tắt", "glossary", "definitions", "abbreviations"}, "glossary", &f.HasGlossary},
		{[]string{"tài liệu tham khảo", "tài liệu tham chiếu", "tài liệu liên quan", "references", "related documents"}, "references", &f.HasReferences},
	} {
		if *k.have {
			continue
		}
		for _, w := range k.words {
			if strings.Contains(n, w) {
				*k.have = true
				f.Where[k.fact] = section
			}
		}
	}
}

func (f *DocFacts) pairs(cells []string, section string) {
	for i := 0; i+1 < len(cells); i++ {
		fact := factLabels[normalize(cells[i])]
		value := cells[i+1]
		if fact == "" || value == "" || strings.HasPrefix(value, "<") || factLabels[normalize(value)] != "" {
			continue
		}
		var to *string
		switch fact {
		case "name":
			to = &f.Name
		case "code":
			to = &f.Code
		case "version":
			if !versionText.MatchString(value) {
				continue
			}
			to = &f.Version
		case "date":
			if value = dateText.FindString(value); value == "" {
				continue
			}
			to = &f.Date
		}
		if *to == "" {
			*to = value
			f.Where[fact] = section
		}
	}
}

func (f *DocFacts) approvals(cells, columns []string, section string) []string {
	roles := make([]string, len(cells))
	found := 0
	for i, c := range cells {
		if roles[i] = approvalRole(c); roles[i] != "" {
			found++
		}
	}
	add := func(role, name, date string) {
		for _, a := range f.Approvals {
			if a.Role == role && a.Name == name {
				return
			}
		}
		f.Approvals = append(f.Approvals, Approval{Role: role, Name: name, Date: date})
		f.Where["approvals"] = section
	}
	if found >= 2 {
		return roles
	}
	if columns != nil {
		for i, role := range columns {
			if role != "" {
				name := ""
				if i < len(cells) {
					name = dateText.ReplaceAllString(cells[i], "")
				}
				add(role, strings.TrimSpace(name), "")
			}
		}
		return nil
	}
	if found == 1 && len(cells) == 1 { // the name and date cells of the row are empty
		add(roles[0], "", "")
	}
	if found == 1 && roles[0] != "" && len(cells) > 1 {
		date := ""
		for _, c := range cells[1:] {
			if m := dateText.FindString(c); m != "" {
				date = m
			}
		}
		name := cells[1]
		if name == date {
			name = ""
		}
		add(roles[0], name, date)
	}
	return nil
}
