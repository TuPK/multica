package sdlcaudit

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

type VerifyReport struct {
	OK     []string         `json:"ok"`
	Broken []BrokenEvidence `json:"broken"`
}

// BrokenEvidence is evidence that does not hold when it is opened again.
type BrokenEvidence struct {
	FindingID string `json:"finding_id"` // or a criterion, or a question
	Index     int    `json:"index"`
	Reason    string `json:"reason"`
}

// Verify opens the evidence of every finding, check and agent's answer again.
func (r *Run) Verify() (VerifyReport, error) {
	rep := VerifyReport{OK: []string{}, Broken: []BrokenEvidence{}}
	findings, err := r.Findings()
	if err != nil {
		return rep, err
	}
	checks, err := r.Checks()
	if err != nil {
		return rep, err
	}
	answers, err := r.Answers()
	if err != nil {
		return rep, err
	}
	var absent []Evidence
	for _, f := range findings {
		absent = append(absent, f.Evidence...)
	}
	for _, c := range checks {
		absent = append(absent, c.Evidence...)
	}
	found := r.searchTogether(absent)
	look := func(ref string, list []Evidence) {
		ok := true
		for i, e := range list {
			err := error(nil)
			if one, done := found[strings.Join(e.Scope, "\x00")]; e.Type == "absence" && done {
				err = one.proves(e)
			} else {
				err = r.holds(e)
			}
			if err != nil {
				ok = false
				rep.Broken = append(rep.Broken, BrokenEvidence{ref, i, err.Error()})
			}
		}
		if ok {
			rep.OK = append(rep.OK, ref)
		}
	}
	for _, f := range findings {
		if f.Status != "withdrawn" && !strings.HasPrefix(f.ID, toolPrefix) {
			look(f.ID, f.Evidence)
		}
	}
	for _, c := range checks {
		if len(c.Evidence) > 0 {
			look(c.Criterion, c.Evidence)
		}
	}
	for _, a := range answers {
		if a.By == "agent" && len(a.Evidence) > 0 {
			look(a.Ref(), a.Evidence)
		}
	}
	return rep, nil
}

// searchTogether runs the queries of all absence evidence once per scope, because each
// search reads the whole code again.
func (r *Run) searchTogether(list []Evidence) map[string]SearchRecord {
	queries, scopes := map[string][]string{}, map[string][]string{}
	for _, e := range list {
		if e.Type == "absence" {
			key := strings.Join(e.Scope, "\x00")
			scopes[key] = e.Scope
			queries[key] = append(queries[key], e.Queries...)
		}
	}
	out := map[string]SearchRecord{}
	for key, scope := range scopes {
		if rec, err := r.search(scope, queries[key]); err == nil {
			out[key] = rec
		}
	}
	return out
}

// proves returns why the search does not show that the queries of e are absent.
func (rec SearchRecord) proves(e Evidence) error {
	if len(e.Queries) == 0 {
		return errors.New("evidence of type absence needs a search_id, or a scope and queries")
	}
	for _, h := range rec.Hits {
		if slices.Contains(e.Queries, h.Query) {
			return fmt.Errorf("%q is found in %s", h.Query, strings.TrimSpace(h.Path+" "+h.Section))
		}
	}
	switch {
	case len(rec.Unread) > 0:
		return fmt.Errorf("%s cannot be read, so nothing is proved absent", strings.Join(rec.Unread, ", "))
	case rec.Read == 0:
		return fmt.Errorf("the scope %s holds nothing to search", strings.Join(e.Scope, ", "))
	}
	return nil
}

// settle fills in what follows from the audit (commit, a moved line, the words of a
// search), hides secrets, and returns why the evidence does not hold.
func (r *Run) settle(e *Evidence) error {
	switch e.Type {
	case "code":
		if e.Commit == "" {
			s, err := r.sourceOf(e.Source)
			if err != nil {
				return err
			}
			e.Source, e.Commit = s.Name, s.TargetSHA
		}
		if lines, err := r.findQuote(*e); err == nil && len(lines) == 1 {
			e.Line = lines[0]
		}
	case "document":
		if d, err := r.document(e.Document); err == nil {
			if in := sectionsWith(d, e.Quote); len(in) == 1 {
				e.Section = in[0]
			}
		}
	case "absence":
		if e.SearchID != "" && len(e.Queries) == 0 {
			all, err := readJSONL[SearchRecord](r.path("searches.jsonl"))
			if err != nil {
				return err
			}
			i := slices.IndexFunc(all, func(s SearchRecord) bool { return s.ID == e.SearchID })
			if i < 0 {
				return fmt.Errorf("there is no search %s", e.SearchID)
			}
			e.Scope, e.Queries = all[i].Scope, all[i].Queries
		}
	}
	if err := r.holds(*e); err != nil {
		return err
	}
	e.Quote, _ = MaskSecrets(e.Quote)
	return nil
}

func (r *Run) holds(e Evidence) error {
	switch e.Type {
	case "code":
		lines, err := r.findQuote(e)
		if err != nil {
			return err
		}
		if !slices.Contains(lines, e.Line) {
			return fmt.Errorf("the quote is on line %s of %s, not on line %d", joinInts(lines), e.Path, e.Line)
		}
		return nil
	case "document":
		d, err := r.document(e.Document)
		if err != nil {
			return err
		}
		if d.Unreadable != "" {
			return fmt.Errorf("%s cannot be read: %s", d.Path, d.Unreadable)
		}
		if e.Section != "" && !slices.ContainsFunc(d.Sections, func(s Section) bool { return s.ID == e.Section }) {
			return fmt.Errorf("%s has no section %s", d.Path, e.Section)
		}
		if err := longEnough(e.Quote); err != nil {
			return err
		}
		in := sectionsWith(d, e.Quote)
		switch {
		case len(in) == 0:
			return fmt.Errorf("the quote is not in %s", d.Path)
		case e.Section != "" && !slices.Contains(in, e.Section):
			return fmt.Errorf("the quote is in section %s of %s, not in %s", strings.Join(in, ", "), d.Path, e.Section)
		}
		return nil
	case "run":
		return r.runHolds(e)
	case "absence":
		rec, err := r.search(e.Scope, e.Queries)
		if err != nil {
			return err
		}
		return rec.proves(e)
	}
	return oneOf("evidence type", e.Type, []string{"code", "document", "run", "absence"})
}

func (r *Run) runHolds(e Evidence) error {
	var res RunResult
	if e.RunID == "" || e.RunID != filepath.Base(e.RunID) {
		return errors.New("evidence of type run needs a run_id")
	}
	if err := readJSON(r.path("runs", e.RunID, "result.json"), &res); err != nil {
		return fmt.Errorf("there is no run %s", e.RunID)
	}
	if e.CaseID != "" && !slices.ContainsFunc(res.Cases, func(c CaseResult) bool { return c.ID == e.CaseID }) &&
		!slices.ContainsFunc(res.Pages, func(p PageResult) bool { return p.ID == e.CaseID }) &&
		!slices.ContainsFunc(res.Transactions, func(t TransactionResult) bool { return t.Name == e.CaseID }) {
		return fmt.Errorf("run %s has no case %s", e.RunID, e.CaseID)
	}
	if e.Path != "" {
		file := r.path("runs", e.RunID, filepath.FromSlash(path.Clean("/"+e.Path)))
		if res.Kind == "capture" { // its pictures are kept in one folder, whichever run took them
			file = r.path("screens", filepath.Base(e.Path))
		}
		if _, err := os.Stat(file); err != nil {
			return fmt.Errorf("run %s has no file %s", e.RunID, e.Path)
		}
	}
	return nil
}

func (r *Run) sourceOf(name string) (Source, error) {
	if name == "" && len(r.State.Sources) == 1 {
		return r.State.Sources[0], nil
	}
	names := []string{}
	for _, s := range r.State.Sources {
		if s.Name == name {
			return s, nil
		}
		names = append(names, s.Name)
	}
	return Source{}, fmt.Errorf("source %q is not one of %s", name, strings.Join(names, ", "))
}

// findQuote returns the lines of the pinned file on which the quote starts.
func (r *Run) findQuote(e Evidence) ([]int, error) {
	s, err := r.sourceOf(e.Source)
	if err != nil {
		return nil, err
	}
	which := ""
	switch e.Commit {
	case s.TargetSHA:
		which = "target"
	case s.BaselineSHA:
		which = "baseline"
	default:
		return nil, fmt.Errorf("commit %s is neither the target nor the baseline of this audit", e.Commit)
	}
	if err := longEnough(e.Quote); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(r.SourceDir(s.Name, which), filepath.FromSlash(path.Clean("/"+e.Path))))
	if err != nil {
		return nil, fmt.Errorf("the %s version has no file %s", which, e.Path)
	}
	text := string(raw)
	lines := quoteLines(text, e.Quote)
	if len(lines) == 0 {
		masked, _ := MaskSecrets(text)
		lines = quoteLines(masked, e.Quote)
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("the quote is not in %s", e.Path)
	}
	return lines, nil
}

// document finds a document of the dossier, of the older dossier (as "baseline:<path>") or
// a file handed in with the audit (as "inputs/...").
func (r *Run) document(name string) (Document, error) {
	if strings.HasPrefix(name, "inputs/") {
		d, err := ReadDocument(r.path(filepath.FromSlash(path.Clean("/" + name))))
		d.Path = name
		return d, err
	}
	read, want := r.Documents, name
	if rest, ok := strings.CutPrefix(name, "baseline:"); ok {
		read, want = r.BaselineDocuments, rest
	}
	docs, err := read()
	if err != nil {
		return Document{}, err
	}
	i := slices.IndexFunc(docs, func(d Document) bool { return d.Path == want })
	if i < 0 {
		return Document{}, fmt.Errorf("the dossier has no document %q; give its path", name)
	}
	return docs[i], nil
}

func sectionsWith(d Document, quote string) []string {
	want := plain(quote)
	var out []string
	for _, s := range d.Sections {
		text := s.Heading + "\n" + s.Text
		if strings.Contains(plain(text), want) {
			out = append(out, s.ID)
			continue
		}
		if masked, _ := MaskSecrets(text); strings.Contains(plain(masked), want) {
			out = append(out, s.ID)
		}
	}
	return out
}

func longEnough(quote string) error {
	if len([]rune(plain(quote))) < 3 {
		return errors.New("the quote is empty or too short to prove anything")
	}
	return nil
}

// plain ignores how text is spaced and composed. Case and every other character count.
func plain(s string) string { return strings.Join(strings.Fields(norm.NFC.String(s)), " ") }

func quoteLines(text, quote string) []int {
	want := plain(quote)
	var joined strings.Builder
	var starts, numbers []int
	n := 0
	for l := range strings.SplitSeq(text, "\n") {
		n++
		p := plain(l)
		if p == "" {
			continue
		}
		if joined.Len() > 0 {
			joined.WriteByte(' ')
		}
		starts, numbers = append(starts, joined.Len()), append(numbers, n)
		joined.WriteString(p)
	}
	all := joined.String()
	var out []int
	for from := 0; ; {
		i := strings.Index(all[from:], want)
		if i < 0 || want == "" {
			return out
		}
		at, exact := slices.BinarySearch(starts, from+i)
		if !exact {
			at--
		}
		if line := numbers[at]; !slices.Contains(out, line) {
			out = append(out, line)
		}
		from += i + len(want)
	}
}

func joinInts(list []int) string {
	parts := make([]string, len(list))
	for i, n := range list {
		parts[i] = fmt.Sprint(n)
	}
	return strings.Join(parts, ", ")
}
