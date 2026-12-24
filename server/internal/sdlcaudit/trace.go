package sdlcaudit

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Trace is trace.json: where every requirement id is mentioned and which links are missing.
type Trace struct {
	Pattern string     `json:"pattern"`
	Rows    []TraceRow `json:"rows"`
	Orphans []Orphan   `json:"orphans"`
}

type TraceRow struct {
	ID   string              `json:"id"`
	Home string              `json:"home"` // the document type that defines ids with this prefix
	In   map[string][]DocRef `json:"in"`   // by document type
}

// Orphan is a broken link. Kind "undefined": an id is used but its home document lacks it.
// "gap": a document type covers other ids of this kind and not this one. "unlinked": a
// document type that should refer to the ids mentions none; ID is then the prefix.
type Orphan struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Type string `json:"type"`
	DocRef
	Line string `json:"line,omitempty"`
}

// DefaultRequirementID needs a separator after SRS and REQ, because "SRS 1.0" is a version.
var DefaultRequirementID = regexp.MustCompile(`\b(?:(?:UR|FR|NFR|UC|BR)[-_ ]?|(?:SRS|REQ)[-_])\d+(?:\.\d+)*\b`)

var idSeparator = regexp.MustCompile(`[-_ ]+`)

func requirementID(s string) string {
	s = idSeparator.ReplaceAllString(strings.ToUpper(strings.TrimSpace(s)), "-")
	if !strings.Contains(s, "-") {
		if i := strings.IndexAny(s, "0123456789"); i > 0 {
			s = s[:i] + "-" + s[i:]
		}
	}
	return s
}

func idPrefix(id string) string {
	return strings.TrimRight(id[:strings.IndexAny(id+"0", "0123456789")], "-")
}

// BuildTrace links the documents by the requirement ids they mention.
func BuildTrace(docs []Document, types []DocumentType, pattern *regexp.Regexp) Trace {
	if pattern == nil {
		pattern = DefaultRequirementID
	}
	t := Trace{Pattern: pattern.String(), Rows: []TraceRow{}, Orphans: []Orphan{}}
	in := map[string]map[string][]DocRef{}
	lines := map[string]string{}
	present := map[string]bool{}
	for _, d := range docs {
		if d.Type == "" || d.Unreadable != "" {
			continue
		}
		present[d.Type] = true
		for _, s := range d.Sections {
			for line := range strings.SplitSeq(s.Heading+"\n"+s.Text, "\n") {
				for _, m := range pattern.FindAllString(line, -1) {
					id := requirementID(m)
					if in[id] == nil {
						in[id] = map[string][]DocRef{}
					}
					ref := DocRef{d.Path, s.ID}
					if !slices.Contains(in[id][d.Type], ref) {
						in[id][d.Type] = append(in[id][d.Type], ref)
						lines[id+"\x00"+d.Path+"\x00"+s.ID] = strings.TrimSpace(line)
					}
				}
			}
		}
	}

	depth := typeDepths(types)
	home := map[string]string{}
	for id, byType := range in {
		p := idPrefix(id)
		for typ := range byType {
			if h, ok := home[p]; !ok || cmp.Or(cmp.Compare(depth[typ], depth[h]), cmp.Compare(typ, h)) < 0 {
				home[p] = typ
			}
		}
	}
	defined := map[string][]string{} // prefix -> ids its home document has
	ids := slices.SortedFunc(maps.Keys(in), compareIDs)
	for _, id := range ids {
		p := idPrefix(id)
		t.Rows = append(t.Rows, TraceRow{ID: id, Home: home[p], In: in[id]})
		if len(in[id][home[p]]) > 0 {
			defined[p] = append(defined[p], id)
			continue
		}
		for _, typ := range slices.Sorted(maps.Keys(in[id])) {
			ref := in[id][typ][0]
			t.Orphans = append(t.Orphans, Orphan{ID: id, Kind: "undefined", Type: typ, DocRef: ref, Line: lines[id+"\x00"+ref.Path+"\x00"+ref.Section]})
		}
	}
	for _, p := range slices.Sorted(maps.Keys(defined)) {
		for _, typ := range types {
			if typ.ID == home[p] || !present[typ.ID] {
				continue
			}
			var gaps []string
			for _, id := range defined[p] {
				if len(in[id][typ.ID]) == 0 {
					gaps = append(gaps, id)
				}
			}
			covered := len(defined[p]) - len(gaps)
			switch {
			case covered == 0 && slices.Contains(typ.LinksTo, home[p]):
				t.Orphans = append(t.Orphans, Orphan{ID: p, Kind: "unlinked", Type: typ.ID})
			case covered*3 >= len(defined[p]): // fewer looks like a passing mention, not coverage
				for _, id := range gaps {
					t.Orphans = append(t.Orphans, Orphan{ID: id, Kind: "gap", Type: typ.ID})
				}
			}
		}
	}
	return t
}

// typeDepths counts the links from each type up to a type that links to nothing.
func typeDepths(types []DocumentType) map[string]int {
	links := map[string][]string{}
	for _, t := range types {
		links[t.ID] = t.LinksTo
	}
	depth := map[string]int{}
	var walk func(id string, open map[string]bool) int
	walk = func(id string, open map[string]bool) int {
		if d, ok := depth[id]; ok {
			return d
		}
		if open[id] {
			return 0
		}
		open[id] = true
		d := 0
		for _, up := range links[id] {
			d = max(d, walk(up, open)+1)
		}
		depth[id] = d
		return d
	}
	for _, t := range types {
		walk(t.ID, map[string]bool{})
	}
	return depth
}

// compareIDs orders FR-2 before FR-10.
func compareIDs(a, b string) int {
	if c := cmp.Compare(idPrefix(a), idPrefix(b)); c != 0 {
		return c
	}
	x, y := versionNumber.FindString(a), versionNumber.FindString(b)
	xs, ys := strings.Split(x, "."), strings.Split(y, ".")
	for i := range min(len(xs), len(ys)) {
		p, q := strings.TrimLeft(xs[i], "0"), strings.TrimLeft(ys[i], "0")
		if c := cmp.Or(cmp.Compare(len(p), len(q)), cmp.Compare(p, q)); c != 0 {
			return c
		}
	}
	return cmp.Or(cmp.Compare(len(xs), len(ys)), cmp.Compare(a, b))
}

// Trace builds and stores the trace of this run.
func (r *Run) Trace() (Trace, error) {
	t, err := r.trace()
	if err != nil {
		return t, err
	}
	return t, writeJSON(r.path("trace.json"), t)
}

func (r *Run) trace() (Trace, error) {
	if r.cache.trace != nil {
		return *r.cache.trace, nil
	}
	docs, err := r.Documents()
	if err != nil {
		return Trace{}, err
	}
	var pattern *regexp.Regexp
	if p := r.State.Profile.RequirementID; p != "" {
		if pattern, err = regexp.Compile(p); err != nil {
			return Trace{}, err
		}
	}
	t := BuildTrace(docs, r.Criteria.Documents, pattern)
	r.cache.trace = &t
	return t, nil
}
