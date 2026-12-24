package sdlcaudit

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// SearchRecord is the proof that something was looked for: where, with which words, and
// what came out.
type SearchRecord struct {
	ID      string      `json:"id"`
	Scope   []string    `json:"scope"`
	Queries []string    `json:"queries"`
	Hits    []SearchHit `json:"hits"`
	Total   int         `json:"total"`
	Read    int         `json:"read"`             // documents and files looked at
	Unread  []string    `json:"unread,omitempty"` // documents in scope whose text cannot be read
}

type SearchHit struct {
	Query   string `json:"query"`
	Path    string `json:"path"`
	Source  string `json:"source,omitempty"`
	Section string `json:"section,omitempty"`
	Line    int    `json:"line,omitempty"`
	Text    string `json:"text"`
}

const maxHitsPerQuery = 30

// Search looks for every query in the scope, ignoring case, spacing and the two ways
// Unicode writes Vietnamese marks. A scope entry is "docs", a document type, a document
// path, "code", "code:<source>" or "code:baseline". The record is kept as evidence.
func (r *Run) Search(scope, queries []string) (SearchRecord, error) {
	rec, err := r.search(scope, queries)
	if err != nil {
		return rec, err
	}
	return rec, appendJSONL(r.path("searches.jsonl"), rec)
}

func (r *Run) search(scope, queries []string) (SearchRecord, error) {
	scope, queries = slices.Clone(scope), slices.Clone(queries)
	slices.Sort(scope)
	slices.Sort(queries)
	rec := SearchRecord{Scope: slices.Compact(scope), Queries: slices.Compact(queries), Hits: []SearchHit{}}
	if len(rec.Scope) == 0 || len(rec.Queries) == 0 {
		return rec, errors.New("a search needs at least one scope and one query")
	}
	// The id follows from the question, so parallel tasks never give two searches one id.
	sum := sha256.Sum256([]byte(strings.Join(rec.Scope, "\x00") + "\x01" + strings.Join(rec.Queries, "\x00")))
	rec.ID = "S-" + hex.EncodeToString(sum[:4])
	wanted := make([]string, len(rec.Queries))
	for i, q := range rec.Queries {
		if wanted[i] = fold(q); len([]rune(wanted[i])) < 2 {
			return rec, fmt.Errorf("query %q is too short", q)
		}
	}
	perQuery := map[string]int{}
	look := func(text string, hit SearchHit) {
		folded := ""
		for i, w := range wanted {
			if folded == "" {
				folded = fold(text)
			}
			n := strings.Count(folded, w)
			if n == 0 {
				continue
			}
			rec.Total += n
			hit.Query = rec.Queries[i]
			for _, h := range locate(text, w, hit) {
				if perQuery[hit.Query]++; perQuery[hit.Query] <= maxHitsPerQuery {
					rec.Hits = append(rec.Hits, h)
				}
			}
		}
	}

	docs, err := r.Documents()
	if err != nil {
		return rec, err
	}
	for _, s := range rec.Scope {
		if s == "code" || strings.HasPrefix(s, "code:") {
			if err := r.searchCode(s, look, &rec.Read); err != nil {
				return rec, err
			}
			continue
		}
		known := s == "docs" || slices.ContainsFunc(r.Criteria.Documents, func(t DocumentType) bool { return t.ID == s })
		for _, d := range docs {
			if s != "docs" && s != d.Type && s != d.Path {
				continue
			}
			known = true
			if d.Unreadable != "" {
				rec.Unread = append(rec.Unread, d.Path)
				continue
			}
			rec.Read++
			for _, sec := range d.Sections {
				look(sec.Heading+"\n"+sec.Text, SearchHit{Path: d.Path, Section: sec.ID})
			}
		}
		if !known {
			return rec, fmt.Errorf("scope %q is not a document type, a document of the dossier, docs or code", s)
		}
	}
	return rec, nil
}

func (r *Run) searchCode(scope string, look func(string, SearchHit), read *int) error {
	which, only := "target", ""
	for part := range strings.SplitSeq(strings.TrimPrefix(strings.TrimPrefix(scope, "code"), ":"), ":") {
		if part == "baseline" || part == "target" {
			which = part
		} else {
			only = part
		}
	}
	found := false
	for _, s := range r.State.Sources {
		if only != "" && s.Name != only {
			continue
		}
		dir := r.SourceDir(s.Name, which)
		if _, err := os.Stat(dir); err != nil {
			return fmt.Errorf("the %s code of %s is not here; restore the audit with --repo %s=<path>", which, s.Name, s.Name)
		}
		found = true
		// Documents of a dossier inside the repository are not code.
		err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.IsDir() {
				if p != dir && skippedDirs[e.Name()] {
					return filepath.SkipDir
				}
				return nil
			}
			info, err := e.Info()
			if err != nil {
				return err
			}
			if !e.Type().IsRegular() || info.Size() > maxSourceBytes || documentReaders[strings.ToLower(filepath.Ext(p))] != nil {
				return nil
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if slices.Contains(raw[:min(len(raw), 8000)], 0) {
				return nil
			}
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			*read++
			hit := SearchHit{Path: filepath.ToSlash(rel), Line: 1}
			if len(r.State.Sources) > 1 {
				hit.Source = s.Name
			}
			look(string(raw), hit)
			return nil
		})
		if err != nil {
			return err
		}
	}
	if !found {
		return fmt.Errorf("scope %q names no source of this audit", scope)
	}
	return nil
}

// fold makes texts comparable: composed marks, lower case, single spaces.
func fold(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(norm.NFC.String(s))), " ")
}

// locate finds the lines a match starts on. A match can run over line breaks.
func locate(text, want string, at SearchHit) []SearchHit {
	lines := strings.Split(text, "\n")
	folded := make([]string, len(lines))
	var joined strings.Builder
	var starts []int
	for i, l := range lines {
		folded[i] = fold(l)
		if folded[i] != "" && joined.Len() > 0 {
			joined.WriteByte(' ')
		}
		starts = append(starts, joined.Len())
		joined.WriteString(folded[i])
	}
	all := joined.String()
	var out []SearchHit
	last := -1
	for from := 0; ; {
		i := strings.Index(all[from:], want)
		if i < 0 {
			return out
		}
		pos := from + i
		from = pos + len(want)
		line, exact := slices.BinarySearch(starts, pos)
		if !exact {
			line--
		}
		for line+1 < len(starts) && starts[line+1] <= pos { // blank lines share a start
			line++
		}
		if line == last {
			continue
		}
		last = line
		h := at
		if h.Line > 0 {
			h.Line = line + 1
		}
		h.Text, _ = MaskSecrets(clip(strings.TrimSpace(lines[line]), 200))
		out = append(out, h)
	}
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
