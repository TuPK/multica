package sdlcaudit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// inherit reads the previous outcome and decides which items keep their old result.
func (r *Run) inherit(previousDir string) error {
	if previousDir == "" {
		if r.State.Profile.History.PreviousRun != "" {
			r.assume("history", "không tải được kết quả của đợt trước, không kế thừa hạng mục nào")
		}
		return nil
	}
	var prev Outcome
	if err := readJSON(filepath.Join(previousDir, OutcomeFile), &prev); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			r.assume("history", "đợt trước không có %s, không kế thừa hạng mục nào", OutcomeFile)
			return nil
		}
		return err
	}
	if err := writeJSON(r.path("inputs", "previous", OutcomeFile), prev); err != nil {
		return err
	}
	return r.applyPrevious(prev)
}

// proofGone reports whether something an earlier finding rested on is no longer there: a quote
// left a file that still exists, a search for a missing thing now finds it, or its case passes.
// Whatever cannot be looked at, a renamed file for one, proves nothing.
func (r *Run) proofGone(f Finding, results map[string]CaseResult) bool {
	for _, e := range f.Evidence {
		switch e.Type {
		case "code":
			s, err := r.sourceOf(e.Source)
			if err != nil {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(r.SourceDir(s.Name, "target"), filepath.FromSlash(path.Clean("/"+e.Path))))
			if err != nil || longEnough(e.Quote) != nil {
				continue
			}
			masked, _ := MaskSecrets(string(raw))
			if len(quoteLines(string(raw), e.Quote)) == 0 && len(quoteLines(masked, e.Quote)) == 0 {
				return true
			}
		case "document":
			d, err := r.document(e.Document)
			if err == nil && d.Unreadable == "" && longEnough(e.Quote) == nil && len(sectionsWith(d, e.Quote)) == 0 {
				return true
			}
		case "absence":
			if rec, err := r.search(e.Scope, e.Queries); err == nil && rec.proves(e) != nil {
				return true
			}
		case "run":
			if results[e.CaseID].Status == StatusPass {
				return true
			}
		}
	}
	return false
}

// Previous returns the outcome of the audit this one follows.
func (r *Run) Previous() (Outcome, bool, error) {
	var o Outcome
	err := readJSON(r.path("inputs", "previous", OutcomeFile), &o)
	if errors.Is(err, fs.ErrNotExist) {
		return o, false, nil
	}
	return o, err == nil, err
}

func (r *Run) applyPrevious(prev Outcome) error {
	docs, err := r.Documents()
	if err != nil {
		return err
	}
	if prev.TargetVersion != "" && prev.TargetVersion == r.State.TargetVersion {
		r.State.Round = prev.Round + 1
	}
	r.State.Inherited = map[string]InheritedItem{}
	if r.State.Round > r.Criteria.Thresholds.RoundsMax {
		r.assume("history", "vòng %d vượt số vòng cho phép (%d), phải kiểm định lại từ đầu", r.State.Round, r.Criteria.Thresholds.RoundsMax)
		return nil
	}
	if prev.Product.System != r.State.Profile.Product.System {
		r.assume("history", "đợt trước là của hệ thống %q, không kế thừa", prev.Product.System)
		return nil
	}
	if !sameMajor(prev.TargetVersion, r.State.TargetVersion) {
		r.assume("history", "phiên bản chính đã đổi hoặc không xác định được, không kế thừa")
		return nil
	}
	items, _ := r.Criteria.ApplicableItems(r.State.Profile)
	for _, i := range items {
		at := slices.IndexFunc(prev.Items, func(o OutcomeItem) bool { return o.ID == i.ID })
		if !i.Inherit || at < 0 {
			continue
		}
		old := prev.Items[at]
		if old.Status != StatusPass && old.Status != StatusInherited || !within(old.Since, r.State.Date, r.Criteria.Thresholds.InheritDays) {
			continue
		}
		if old.Fingerprint != r.Criteria.fingerprint(i) || i.Kind == "document" && !sameDocuments(i, prev.Documents, docs) {
			continue
		}
		r.State.Inherited[i.ID] = InheritedItem{RunID: prev.RunID, Date: old.Since, Status: StatusPass}
	}
	return nil
}

func sameMajor(a, b string) bool {
	x, y := versionParts(a), versionParts(b)
	return x != nil && y != nil && x[0] == y[0]
}

// within reports whether date is at most days before today. No limit means never.
func within(date, today string, days int) bool {
	a, err1 := time.Parse("2006-01-02", date)
	b, err2 := time.Parse("2006-01-02", today)
	return err1 == nil && err2 == nil && days > 0 && b.Sub(a) <= time.Duration(days)*24*time.Hour
}

func sameDocuments(i AuditItem, before []OutcomeDoc, now []Document) bool {
	var a, b []string
	for _, d := range before {
		if slices.Contains(i.DocTypes, d.Type) {
			a = append(a, d.SHA256)
		}
	}
	for _, d := range now {
		if slices.Contains(i.DocTypes, d.Type) {
			b = append(b, d.SHA256)
		}
	}
	slices.Sort(a)
	slices.Sort(b)
	return len(a) > 0 && slices.Equal(a, b)
}

// fingerprint changes when the questions, criteria or limits that decide an item change.
func (c Criteria) fingerprint(i AuditItem) string {
	type decides struct {
		Questions [][]string
		Criteria  []Criterion
		Metrics   map[string]MetricRule
	}
	d := decides{Metrics: map[string]MetricRule{}}
	for _, ref := range i.Checklists {
		_, items, _ := c.Questions(ref)
		for _, q := range items {
			d.Questions = append(d.Questions, []string{normalize(q.Text), q.Expect})
		}
	}
	for _, k := range c.Criteria {
		if slices.Contains(i.Criteria, k.ID) {
			d.Criteria = append(d.Criteria, k)
		}
	}
	for name, rule := range c.Thresholds.Metrics {
		if slices.ContainsFunc(i.Metrics, func(p string) bool { return strings.HasPrefix(name, p) }) {
			d.Metrics[name] = rule
		}
	}
	raw, _ := json.Marshal(d)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// fingerprint changes when a question means something else.
func (q ChecklistItem) fingerprint() string {
	sum := sha256.Sum256([]byte(normalize(q.Text) + "\x00" + q.Expect))
	return hex.EncodeToString(sum[:8])
}

// reopened are the questions whose old answer still counts although their item is open
// again: the item passed, its documents are the same, and only other questions, criteria or
// limits of it changed.
func (r *Run) reopened(prev Outcome) (map[string]bool, error) {
	out := map[string]bool{}
	c := r.Criteria
	if r.State.Round > c.Thresholds.RoundsMax || prev.Product.System != r.State.Profile.Product.System || !sameMajor(prev.TargetVersion, r.State.TargetVersion) {
		return out, nil
	}
	docs, err := r.Documents()
	if err != nil {
		return nil, err
	}
	items, _ := c.ApplicableItems(r.State.Profile)
	for _, i := range items {
		at := slices.IndexFunc(prev.Items, func(o OutcomeItem) bool { return o.ID == i.ID })
		if _, whole := r.State.Inherited[i.ID]; whole || at < 0 || !i.Inherit || i.Kind != "document" {
			continue
		}
		old := prev.Items[at]
		if old.Status != StatusPass && old.Status != StatusInherited || !within(old.Since, r.State.Date, c.Thresholds.InheritDays) || !sameDocuments(i, prev.Documents, docs) {
			continue
		}
		for _, ref := range i.Checklists {
			list, questions, _ := c.Questions(ref)
			for _, q := range questions {
				if prev.Questions[list.ID+"/"+q.ID] == q.fingerprint() {
					out[list.ID+"/"+q.ID] = true
				}
			}
		}
	}
	return out, nil
}
