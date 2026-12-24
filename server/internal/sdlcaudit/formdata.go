package sdlcaudit

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// FormData is the tree of values that every form is filled from. Values are strings,
// numbers, booleans, FormData or []FormData.
type FormData map[string]any

type FormWarning struct {
	Form    string `json:"form,omitempty"`
	Place   string `json:"place,omitempty"`
	Message string `json:"message"`
}

// A mark is {{...}} in a form. The words are described in docs/engineering/sdlc-audit-runbook.md.
var formMark = regexp.MustCompile(`\{\{([^{}]*)\}\}`)

var statusLabels = map[string]string{
	StatusPass: "Đạt", StatusInherited: "Đạt", StatusFail: "Không đạt", StatusNotApplicable: "N/A", StatusNeedReview: "Chưa xét", StatusNotAssessed: "Chưa xét",
}

// worstFirst orders statuses for a result that covers several items.
var worstFirst = []string{StatusFail, StatusNeedReview, StatusNotAssessed, StatusPass, StatusInherited, StatusNotApplicable}

const (
	nothing   = "—"        // a known field without a value
	emptyList = "Không có" // the only row of an empty list
)

// valueOf resolves one mark. Inside a repeated row, row is the element and fields start
// with a dot.
func (d FormData) valueOf(mark string, row FormData) (any, error) {
	words := strings.Fields(mark)
	if len(words) == 0 {
		return nil, fmt.Errorf("the mark {{%s}} is empty", mark)
	}
	if len(words) == 1 {
		switch words[0] {
		case "blank":
			return "", nil
		case "masked": // a field for a password of a test account
			return "Không ghi vào báo cáo", nil
		}
		v, err := d.field(words[0], row)
		if v == "" {
			v = nil
		}
		return v, err
	}
	verb, rest := words[0], words[1:]
	switch verb {
	case "result":
		s, _, err := d.subject(strings.Join(rest, ""), row)
		return statusLabels[s], err
	case "note":
		_, note, err := d.subject(strings.Join(rest, ""), row)
		return note, err
	case "tick": // {{tick item:URD PASS}} or {{tick .status FAIL|NEED_REVIEW}}
		if len(rest) != 2 {
			break
		}
		s, _, err := d.subject(rest[0], row)
		if err != nil {
			return nil, err
		}
		for want := range strings.SplitSeq(rest[1], "|") {
			if !slices.Contains(worstFirst, want) {
				return nil, fmt.Errorf("{{%s}}: %q is not a status", mark, want)
			}
			if s == want || s == StatusInherited && want == StatusPass {
				return "x", nil
			}
		}
		return "", nil
	case "has":
		id, ok := strings.CutPrefix(rest[0], "doc:")
		if !ok {
			break
		}
		for _, doc := range d.list("documents") {
			if doc["type"] == id && doc["state"] != "missing" && doc["state"] != "not_applicable" {
				return "Có", nil
			}
		}
		return "Không", nil
	case "text":
		text, _ := d["text"].(FormData)
		if v, ok := text[rest[0]]; ok {
			return v, nil
		}
		return nil, fmt.Errorf("there is no text %q", rest[0])
	case "blank":
		return "", nil
	}
	return nil, fmt.Errorf("the mark {{%s}} is not understood", mark)
}

// numbered adds the row number, {{.no}}, to an element of a list.
func numbered(e FormData, i int) FormData {
	out := maps.Clone(e)
	if out == nil {
		out = FormData{}
	}
	out["no"] = i + 1
	return out
}

func (d FormData) list(name string) []FormData {
	v, _ := d[name].([]FormData)
	return v
}

func (d FormData) field(path string, row FormData) (any, error) {
	at, rest := d, path
	if inner, ok := strings.CutPrefix(path, "."); ok {
		if row == nil {
			return nil, fmt.Errorf("{{%s}} is outside a repeated row", path)
		}
		at, rest = row, inner
	}
	for {
		name, tail, deeper := strings.Cut(rest, ".")
		v, ok := at[name]
		if !ok {
			return nil, fmt.Errorf("there is no field %q", path)
		}
		if !deeper {
			if _, ok := v.([]FormData); ok {
				return nil, fmt.Errorf("%q is a list; repeat a row with {{#%s}}", path, path)
			}
			return v, nil
		}
		if at, ok = v.(FormData); !ok {
			return nil, fmt.Errorf("there is no field %q", path)
		}
		rest = tail
	}
}

// elements returns the list a repeated row runs over.
func (d FormData) elements(path string) ([]FormData, error) {
	at := d
	for {
		name, tail, deeper := strings.Cut(path, ".")
		v, ok := at[name]
		if !ok {
			return nil, fmt.Errorf("there is no list %q", path)
		}
		if !deeper {
			list, ok := v.([]FormData)
			if !ok {
				return nil, fmt.Errorf("%q is not a list", path)
			}
			return list, nil
		}
		if at, ok = v.(FormData); !ok {
			return nil, fmt.Errorf("there is no list %q", path)
		}
		path = tail
	}
}

// subject returns the worst status among references such as "item:URD,checklist:ig" and
// the notes of those that did not simply pass.
func (d FormData) subject(refs string, row FormData) (status, note string, err error) {
	var notes []string
	worst := len(worstFirst)
	for ref := range strings.SplitSeq(refs, ",") {
		s, n := "", ""
		if strings.HasPrefix(ref, ".") {
			v, err := d.field(ref, row)
			if err != nil {
				return "", "", err
			}
			s = fmt.Sprint(v)
		} else {
			kind, id, _ := strings.Cut(ref, ":")
			list, ok := map[string]string{"item": "items", "checklist": "checklists", "criterion": "criteria"}[kind]
			if !ok {
				return "", "", fmt.Errorf("%q is not an item, a checklist or a criterion", ref)
			}
			known := d.list(list)
			if kind == "item" {
				known = append(slices.Clone(known), d.list("excluded")...)
			}
			i := slices.IndexFunc(known, func(e FormData) bool { return e["id"] == id })
			if i < 0 {
				return "", "", fmt.Errorf("there is no %s %q", kind, id)
			}
			e := known[i]
			s, n = fmt.Sprint(e["status"]), fmt.Sprint(e["note"])
		}
		at := slices.Index(worstFirst, s)
		if at < 0 {
			return "", "", fmt.Errorf("%q has no status", ref)
		}
		worst = min(worst, at)
		if n != "" && n != "<nil>" && !slices.Contains(notes, n) {
			notes = append(notes, n)
		}
	}
	return worstFirst[worst], strings.Join(notes, "\n"), nil
}

// textOf writes a value the way a person reads it.
func textOf(v any) string {
	switch v := v.(type) {
	case nil:
		return nothing
	case bool:
		if v {
			return "Có"
		}
		return "Không"
	case float64:
		return number(v)
	case int:
		return strconv.Itoa(v)
	}
	return cleanText(fmt.Sprint(v))
}

// cleanText drops the control characters that would make an Office file unreadable.
func cleanText(s string) string {
	return strings.Map(func(c rune) rune {
		if c < 0x20 && c != '\n' && c != '\t' || c == 0xFFFE || c == 0xFFFF {
			return -1
		}
		return c
	}, strings.ToValidUTF8(strings.ReplaceAll(s, "\r\n", "\n"), ""))
}

// render replaces every mark of a text. The value itself is never read for marks.
func (d FormData) render(text string, row FormData) (string, error) {
	var out strings.Builder
	last := 0
	for _, m := range formMark.FindAllStringSubmatchIndex(text, -1) {
		v, err := d.valueOf(text[m[2]:m[3]], row)
		if err != nil {
			return "", err
		}
		out.WriteString(text[last:m[0]])
		out.WriteString(textOf(v))
		last = m[1]
	}
	out.WriteString(text[last:])
	return out.String(), nil
}

// repeatMark returns the list of a {{#list}} mark and the text without it.
func repeatMark(text string) (list, rest string, ok bool) {
	m := formMark.FindStringSubmatchIndex(text)
	for m != nil {
		if inner := text[m[2]:m[3]]; strings.HasPrefix(inner, "#") {
			return strings.TrimSpace(inner[1:]), strings.TrimSpace(text[:m[0]] + text[m[1]:]), true
		}
		next := formMark.FindStringSubmatchIndex(text[m[1]:])
		if next == nil {
			return "", text, false
		}
		for i := range next {
			next[i] += m[1]
		}
		m = next
	}
	return "", text, false
}
