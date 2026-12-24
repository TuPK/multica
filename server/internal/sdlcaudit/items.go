package sdlcaudit

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// AuditItem is one line of the audit's conclusion: it gathers the checklists, criteria
// and metrics that decide it.
type AuditItem struct {
	ID           string   `yaml:"id" json:"id"`
	Name         string   `yaml:"name" json:"name"`
	Kind         string   `yaml:"kind" json:"kind"` // "document", "execution" or "supplied"
	Area         Area     `yaml:"area" json:"area"`
	DocTypes     []string `yaml:"doc_types,omitempty" json:"doc_types,omitempty"`
	Criteria     []string `yaml:"criteria,omitempty" json:"criteria,omitempty"`
	Checklists   []string `yaml:"checklists,omitempty" json:"checklists,omitempty"` // "ig" or "ig#<section>"
	Metrics      []string `yaml:"metrics,omitempty" json:"metrics,omitempty"`       // name prefixes, for example "quality."
	When         []string `yaml:"when,omitempty" json:"when,omitempty"`
	SkipWhen     []string `yaml:"skip_when,omitempty" json:"skip_when,omitempty"`
	Required     bool     `yaml:"required,omitempty" json:"required"`
	Inherit      bool     `yaml:"inherit,omitempty" json:"inherit,omitempty"`
	Confidential bool     `yaml:"confidential,omitempty" json:"confidential,omitempty"`
}

// ApplicableItems splits the items by the profile's scope. excluded maps an item id to
// the condition that left it out.
func (c Criteria) ApplicableItems(p Profile) (applicable []AuditItem, excluded map[string]string) {
	excluded = map[string]string{}
	for _, i := range c.Items {
		if ok, reason := p.applies(i.When, i.SkipWhen); !ok {
			excluded[i.ID] = reason
			continue
		}
		applicable = append(applicable, i)
	}
	return applicable, excluded
}

// Item returns the item with the given id.
func (c Criteria) Item(id string) (AuditItem, bool) {
	i := slices.IndexFunc(c.Items, func(i AuditItem) bool { return i.ID == id })
	if i < 0 {
		return AuditItem{}, false
	}
	return c.Items[i], true
}

// Questions resolves a reference such as "ig" or "ig#II". A section matches by its
// leading number or by its full title.
func (c Criteria) Questions(ref string) (Checklist, []ChecklistItem, bool) {
	id, section, narrowed := strings.Cut(ref, "#")
	list, ok := c.Checklists[id]
	if !ok {
		return Checklist{}, nil, false
	}
	if !narrowed {
		return list, list.Items, true
	}
	var out []ChecklistItem
	for _, i := range list.Items {
		if i.Section == section || sectionNumber(i.Section) == section {
			out = append(out, i)
		}
	}
	return list, out, len(out) > 0
}

var leadingNumber = regexp.MustCompile(`^([IVXLC]+|[A-Z]|\d+(?:\.\d+)*)[.)]?\s`)

func sectionNumber(section string) string {
	if m := leadingNumber.FindStringSubmatch(section + " "); m != nil {
		return m[1]
	}
	return ""
}

var cellRef = regexp.MustCompile(`^[A-Z]{1,3}[1-9]\d{0,6}$`)
var columnRef = regexp.MustCompile(`^[A-Z]{1,3}$`)

func (c Criteria) itemProblems(criteria, docs map[string]bool) []string {
	var out []string
	say := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	seen := map[string]bool{}
	used := map[string]bool{}
	for _, i := range c.Items {
		if i.ID == "" || seen[i.ID] {
			say("item %q is missing an id or listed twice", i.ID)
		}
		seen[i.ID] = true
		if !slices.Contains([]string{"document", "execution", "supplied"}, i.Kind) {
			say("item %s: kind is %q; use document, execution or supplied", i.ID, i.Kind)
		}
		if !slices.Contains(Areas, i.Area) {
			say("item %s: unknown area %q", i.ID, i.Area)
		}
		for _, d := range i.DocTypes {
			if !docs[d] {
				say("item %s names the unknown document type %s", i.ID, d)
			}
		}
		for _, k := range i.Criteria {
			if !criteria[k] {
				say("item %s names the unknown criterion %s", i.ID, k)
			}
			used[k] = true
		}
		for _, ref := range i.Checklists {
			if _, _, ok := c.Questions(ref); !ok {
				say("item %s names the unknown checklist %s", i.ID, ref)
			}
		}
	}
	for _, k := range c.Criteria {
		if k.ID != "" && !used[k.ID] {
			say("criterion %s belongs to no item, so it would never count", k.ID)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(c.Checklists)) {
		out = append(out, c.Checklists[id].problems()...)
	}
	forms := map[string]bool{}
	for _, f := range c.Forms {
		if f.ID == "" || forms[f.ID] {
			say("form %q is missing an id or listed twice", f.ID)
		}
		forms[f.ID] = true
		if !slices.Contains([]string{"checklist", "xlsx", "docx", "blank"}, f.Kind) {
			say("form %s: kind is %q; use checklist, xlsx, docx or blank", f.ID, f.Kind)
		}
		if f.Output == "" || strings.Contains(f.Output, "..") || strings.HasPrefix(f.Output, "/") {
			say("form %s: output %q must be a path inside the report", f.ID, f.Output)
		}
		if f.Each == "subject" && !strings.Contains(f.Output, "{subject}") {
			say("form %s is written per subject, so its output needs {subject}", f.ID)
		}
		for _, l := range f.Checklists {
			if _, ok := c.Checklists[l]; !ok {
				say("form %s names the unknown checklist %s", f.ID, l)
			}
		}
		for _, cell := range slices.Sorted(maps.Keys(f.Header)) {
			if !cellRef.MatchString(cell) {
				say("form %s: %s is not a cell", f.ID, cell)
			}
		}
	}
	return out
}
