package sdlcaudit

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Dossier is dossier.json: the state of every document type the audit expects.
type Dossier struct {
	DocReport
	Table []DocRow `json:"table"`
}

type DocRow struct {
	Type            string   `json:"type"`
	Name            string   `json:"name"`
	Path            string   `json:"path,omitempty"`
	Version         string   `json:"version,omitempty"`
	Date            string   `json:"date,omitempty"`
	Approver        string   `json:"approver,omitempty"`
	State           string   `json:"state"`       // "ok", "missing", "unreadable" or "not_applicable"
	MustUpdate      bool     `json:"must_update"` // at this change level
	Outdated        bool     `json:"outdated"`    // it had to be updated and kept its old version
	Duplicate       bool     `json:"duplicate,omitempty"`
	SampleText      []Hit    `json:"sample_text,omitempty"`
	MissingSections []string `json:"missing_sections,omitempty"`
	Reason          string   `json:"reason,omitempty"`
}

// Dossier returns the stored state of the documents.
func (r *Run) Dossier() (Dossier, error) {
	var d Dossier
	return d, readJSON(r.path("dossier.json"), &d)
}

func (r *Run) dossier(docs, old []Document, report DocReport) Dossier {
	d := Dossier{DocReport: report, Table: []DocRow{}}
	d.Missing = []string{}
	before := map[string]string{}
	for _, o := range old {
		if o.Unreadable == "" {
			before[o.Path] = Facts(o).Version
		}
	}
	for _, t := range r.Criteria.Documents {
		applies, reason := r.State.Profile.applies(t.When, t.SkipWhen)
		must := r.mustUpdate(t)
		n := 0
		for _, doc := range docs {
			if doc.Type != t.ID {
				continue
			}
			n++
			f := report.Facts[doc.Path]
			row := DocRow{Type: t.ID, Name: t.Name, Path: doc.Path, Version: f.Version, Date: f.Date, State: "ok", MustUpdate: must,
				Duplicate: len(report.Duplicates[t.ID]) > 1, SampleText: f.Placeholders, MissingSections: report.MissingSections[doc.Path]}
			for _, a := range f.Approvals {
				if a.Role == "approver" {
					row.Approver = a.Name
				}
			}
			if doc.Unreadable != "" {
				row.State, row.Reason = "unreadable", doc.Unreadable
			}
			row.Outdated = must && f.Version != "" && (f.Version == before[doc.Path] || sameVersion(f.Version, r.State.BaselineVersion)) && !sameVersion(f.Version, r.State.TargetVersion)
			d.Table = append(d.Table, row)
		}
		if n > 0 {
			continue
		}
		switch {
		case !applies:
			d.Table = append(d.Table, DocRow{Type: t.ID, Name: t.Name, State: "not_applicable", Reason: reason})
		case t.Required:
			d.Missing = append(d.Missing, t.ID)
			d.Table = append(d.Table, DocRow{Type: t.ID, Name: t.Name, State: "missing", MustUpdate: must})
		}
	}
	return d
}

func (r *Run) mustUpdate(t DocumentType) bool {
	when := t.UpdateWhen[r.State.ChangeLevel]
	if r.State.ChangeLevel == "" || when == "" {
		return false
	}
	if when == "always" {
		return true
	}
	ok, _ := r.State.Profile.Matches([]string{when})
	return ok
}

func sameVersion(a, b string) bool {
	x, y := versionParts(a), versionParts(b)
	return x != nil && slices.Equal(x, y)
}

// DocRef is a section of a document.
type DocRef struct {
	Path    string `json:"path"`
	Section string `json:"section,omitempty"`
}

type DocDiff struct {
	Added   []DocRef `json:"added"`
	Removed []DocRef `json:"removed"`
	Changed []DocRef `json:"changed"`
}

// DiffDocuments compares two dossiers section by section. A document that moved to another
// folder is matched by its file name.
func DiffDocuments(base, target []Document) DocDiff {
	d := DocDiff{Added: []DocRef{}, Removed: []DocRef{}, Changed: []DocRef{}}
	used := map[string]bool{}
	find := func(p string) *Document {
		for _, same := range []func(string) bool{func(o string) bool { return o == p }, func(o string) bool { return path.Base(o) == path.Base(p) }} {
			for i := range base {
				if !used[base[i].Path] && same(base[i].Path) {
					return &base[i]
				}
			}
		}
		return nil
	}
	for _, t := range target {
		old := find(t.Path)
		if old == nil {
			d.Added = append(d.Added, DocRef{Path: t.Path})
			continue
		}
		used[old.Path] = true
		if old.SHA256 == t.SHA256 {
			continue
		}
		if old.Unreadable != "" || t.Unreadable != "" {
			d.Changed = append(d.Changed, DocRef{Path: t.Path})
			continue
		}
		before := map[string]string{}
		for _, s := range old.Sections {
			before[sectionKey(s)] = s.Text
		}
		for _, s := range t.Sections {
			text, known := before[sectionKey(s)]
			delete(before, sectionKey(s))
			if !known {
				d.Added = append(d.Added, DocRef{t.Path, s.ID})
			} else if normalize(text) != normalize(s.Text) {
				d.Changed = append(d.Changed, DocRef{t.Path, s.ID})
			}
		}
		for _, s := range old.Sections {
			if _, gone := before[sectionKey(s)]; gone {
				d.Removed = append(d.Removed, DocRef{t.Path, s.ID})
			}
		}
	}
	for _, o := range base {
		if !used[o.Path] {
			d.Removed = append(d.Removed, DocRef{Path: o.Path})
		}
	}
	return d
}

func sectionKey(s Section) string {
	if s.Heading == "" {
		return s.ID
	}
	_, repeat, _ := strings.Cut(s.ID, "#")
	return bareHeading(s.Heading) + "#" + repeat
}

// sectionsFromTemplates takes the headings of the organisation's own document template as
// the expected sections of a type that lists none.
func (c *Criteria) sectionsFromTemplates() error {
	if c.Dir == "" {
		return nil
	}
	dir := filepath.Join(c.Dir, "originals")
	if _, err := os.Stat(dir); err != nil {
		return nil
	}
	templates, err := ReadDossier(dir)
	if err != nil {
		return err
	}
	for i := range c.Documents {
		t := &c.Documents[i]
		if len(t.Sections) > 0 {
			continue
		}
		for _, d := range templates {
			if d.Unreadable != "" || !hasExt(d.Path, ".docx", ".md") || typeOf(d, c.Documents) != t.ID {
				continue
			}
			for _, s := range d.Sections {
				if h := bareHeading(s.Heading); s.Level == 1 && h != "" && !slices.Contains(t.Sections, h) {
					t.Sections = append(t.Sections, h)
				}
			}
			break
		}
	}
	return nil
}
