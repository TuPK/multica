package sdlcaudit

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

type Checklist struct {
	ID    string          `yaml:"id" json:"id"`
	Name  string          `yaml:"name,omitempty" json:"name,omitempty"`
	Form  ChecklistForm   `yaml:"form,omitempty" json:"form"`
	Items []ChecklistItem `yaml:"items" json:"items"`
}

// ChecklistForm says where the answers go in the original workbook.
type ChecklistForm struct {
	Sheet     string            `yaml:"sheet,omitempty" json:"sheet,omitempty"`
	HeaderRow int               `yaml:"header_row,omitempty" json:"header_row,omitempty"`
	Columns   map[string]string `yaml:"columns,omitempty" json:"columns,omitempty"` // see ColumnRoles; "result@<subject>" for one of several result columns
	Labels    map[string]string `yaml:"labels,omitempty" json:"labels,omitempty"`   // text of the result column by status
}

type ChecklistItem struct {
	ID         string            `yaml:"id" json:"id"`
	Section    string            `yaml:"section,omitempty" json:"section,omitempty"`
	Text       string            `yaml:"text" json:"text"`
	Hint       string            `yaml:"hint,omitempty" json:"hint,omitempty"`
	Auto       string            `yaml:"auto,omitempty" json:"auto,omitempty"`
	Expect     string            `yaml:"expect,omitempty" json:"expect,omitempty"` // "" and "yes" are the same; or "mentioned"
	WhenAnswer map[string]string `yaml:"when_answer,omitempty" json:"when_answer,omitempty"`
	When       []string          `yaml:"when,omitempty" json:"when,omitempty"`
	DocTypes   []string          `yaml:"doc_types,omitempty" json:"doc_types,omitempty"`
	Inherit    bool              `yaml:"inherit,omitempty" json:"inherit,omitempty"`
	PerSystem  bool              `yaml:"per_system,omitempty" json:"per_system,omitempty"`
	Optional   bool              `yaml:"optional,omitempty" json:"optional,omitempty"`
	Row        int               `yaml:"row,omitempty" json:"row,omitempty"`
}

// ColumnRoles is what an answer column of a form can hold.
var ColumnRoles = []string{"yes", "no", "na", "pending", "result", "note", "where", "bug"}

func (l Checklist) Item(id string) (ChecklistItem, bool) {
	i := slices.IndexFunc(l.Items, func(i ChecklistItem) bool { return i.ID == id })
	if i < 0 {
		return ChecklistItem{}, false
	}
	return l.Items[i], true
}

func (l Checklist) problems() []string {
	var out []string
	say := func(format string, args ...any) {
		out = append(out, "checklist "+l.ID+": "+fmt.Sprintf(format, args...))
	}
	ids := map[string]bool{}
	for _, i := range l.Items {
		ids[i.ID] = true
	}
	if len(ids) != len(l.Items) {
		say("two questions share an id")
	}
	rows := map[int]string{}
	for _, i := range l.Items {
		if i.ID == "" || strings.TrimSpace(i.Text) == "" {
			say("a question has no id or no text (row %d)", i.Row)
		}
		if i.Row > 0 {
			if other, taken := rows[i.Row]; taken {
				say("%s and %s are both on row %d", other, i.ID, i.Row)
			}
			rows[i.Row] = i.ID
		}
		if i.Expect != "" && i.Expect != "yes" && i.Expect != "mentioned" {
			say("%s: expect is %q; use yes or mentioned", i.ID, i.Expect)
		}
		for other, value := range i.WhenAnswer {
			if !ids[other] {
				say("%s depends on the unknown question %s", i.ID, other)
			}
			if value != "yes" && value != "no" {
				say("%s: when_answer must be yes or no", i.ID)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(l.Form.Columns)) {
		kind, _, _ := strings.Cut(name, "@")
		if !slices.Contains(ColumnRoles, kind) {
			say("unknown column role %q", name)
		}
		if !columnRef.MatchString(l.Form.Columns[name]) {
			say("column %q is not a column letter", l.Form.Columns[name])
		}
	}
	return out
}
