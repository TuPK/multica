package sdlcaudit

import (
	"maps"
	"slices"
	"strings"
)

// PackChange is one difference between the forms of two audits.
type PackChange struct {
	Kind   string `json:"kind"` // "file", "question" or "limit", then _added, _changed or _removed
	File   string `json:"file,omitempty"`
	What   string `json:"what,omitempty"` // question or limit
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	Quote  string `json:"quote,omitempty"`
	Eases  bool   `json:"eases,omitempty"` // a product passes more easily than before
}

// PackChanges compares two packs. What makes the audit easier comes first, because that is
// what a reader must not miss.
func PackChanges(prev, now *Pack) []PackChange {
	out := []PackChange{}
	if prev == nil {
		return out
	}
	for _, c := range changedFiles(prev, now) {
		x := PackChange{Kind: "file_" + c.Change, File: c.File}
		if old := prev.file(c.ID); c.Change == "removed" && old != nil {
			x.Eases = old.Role == "checklist" && old.SupersededBy == ""
		}
		out = append(out, x)
	}
	before, after := prev.asked(), now.asked()
	for _, id := range slices.Sorted(maps.Keys(before)) {
		old := before[id]
		q, still := after[id]
		switch {
		case !still:
			if now.file(old.file) != nil { // else the file says it
				out = append(out, PackChange{Kind: "question_removed", File: old.name, What: id, Before: old.text, Eases: !old.optional})
			}
		case normalize(q.text) != normalize(old.text) || q.optional != old.optional:
			out = append(out, PackChange{Kind: "question_changed", File: q.name, What: id, Before: old.text, After: q.text, Eases: q.optional && !old.optional})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(after)) {
		if q := after[id]; !hasKey(before, id) && prev.file(q.file) != nil {
			out = append(out, PackChange{Kind: "question_added", File: q.name, What: id, After: q.text})
		}
	}
	a, b := prev.thresholds().limits(), now.thresholds().limits()
	for _, target := range slices.Sorted(maps.Keys(a)) {
		old := a[target]
		l, still := b[target]
		switch {
		case !still:
			out = append(out, PackChange{Kind: "limit_removed", What: target, Before: number(old.value), Eases: true})
		case l != old:
			looser := l.value > old.value
			if wantsMore(target) {
				looser = l.value < old.value
			}
			c := now.quoted(PackChange{Kind: "limit_changed", What: target, Before: number(old.value), After: number(l.value), Eases: looser || old.required && !l.required})
			out = append(out, c)
		}
	}
	for _, target := range slices.Sorted(maps.Keys(b)) {
		if !hasKey(a, target) {
			out = append(out, now.quoted(PackChange{Kind: "limit_added", What: target, After: number(b[target].value)}))
		}
	}
	slices.SortStableFunc(out, func(a, b PackChange) int {
		if a.Eases != b.Eases {
			if a.Eases {
				return -1
			}
			return 1
		}
		return strings.Compare(a.group(), b.group())
	})
	return out
}

func hasKey[V any](m map[string]V, k string) bool { _, ok := m[k]; return ok }

// group puts limits before questions before files.
func (c PackChange) group() string {
	kind, _, _ := strings.Cut(c.Kind, "_")
	return map[string]string{"limit": "1", "question": "2", "file": "3"}[kind]
}

func (p *Pack) quoted(c PackChange) PackChange {
	if i := slices.IndexFunc(p.Rules, func(r Rule) bool { return r.Target == c.What }); i >= 0 {
		c.Quote = p.Rules[i].Quote
		if f := p.file(p.Rules[i].File); f != nil {
			c.File = f.File
		}
	}
	return c
}

type askedQuestion struct {
	file, name, text string
	optional         bool
}

// asked are the questions in use, by "<list>/<number>".
func (p *Pack) asked() map[string]askedQuestion {
	out := map[string]askedQuestion{}
	for _, f := range p.Files {
		if f.Role != "checklist" || !f.active() {
			continue
		}
		for _, s := range f.Slots {
			b, ok := bindingOf(f.Bindings, s.ID)
			if s.Kind != "question" || !ok {
				continue
			}
			q := askedQuestion{file: f.ID, name: f.File, text: s.Label, optional: s.Ask != nil && s.Ask.Optional}
			if n, ok := p.Questions[b.Target]; ok && n.Optional != nil {
				q.optional = *n.Optional
			}
			out[b.Target] = q
		}
	}
	return out
}

// Changes compares the forms of this run with those of the approved pack they came from.
func (r *Run) formChanges() ([]PackChange, error) {
	now, err := r.Forms()
	if err != nil {
		return nil, err
	}
	prev, err := now.before()
	if err != nil {
		return nil, err
	}
	return PackChanges(prev, now), nil
}

var changeLabels = map[string]string{
	"file_added": "Thêm biểu mẫu", "file_changed": "Biểu mẫu có bản mới", "file_removed": "Bỏ biểu mẫu", "question_added": "Thêm câu", "question_changed": "Câu đổi lời", "question_removed": "Bỏ câu",
	"limit_added": "Thêm ngưỡng", "limit_changed": "Đổi ngưỡng", "limit_removed": "Bỏ ngưỡng",
}

// formsData is what the conclusion page shows about the forms, or nil without any.
func (r *Run) formsData() (FormData, error) {
	if !r.hasForms() {
		return nil, nil
	}
	p, err := r.Forms()
	if err != nil {
		return nil, err
	}
	changes, err := r.formChanges()
	if err != nil {
		return nil, err
	}
	files, rows := []FormData{}, []FormData{}
	for _, f := range p.Files {
		note := ""
		if newer := p.file(f.SupersededBy); newer != nil {
			note = "Bản cũ, đã thay bằng " + newer.File
		} else if f.Unreadable != "" {
			note = "Không đọc được, gửi kèm bản trống"
		} else if f.Role == "other" || f.Role == "" {
			note = "Không dùng để điền"
		}
		files = append(files, FormData{"name": f.File, "since": f.Since, "note": note})
	}
	for _, c := range changes {
		rows = append(rows, FormData{"label": changeLabels[c.Kind], "file": c.File, "what": c.What, "before": c.Before, "after": c.After, "quote": c.Quote, "eases": c.Eases})
	}
	return FormData{"id": p.ID, "files": files, "changes": rows}, nil
}
