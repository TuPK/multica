package sdlcaudit

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// Ref names an answer as "<checklist>/<question id>", with "@<subject>" when it has one.
func (a Answer) Ref() string { return questionRef(a.Checklist, a.Item, a.Subject) }

func questionRef(checklist, item, subject string) string {
	ref := checklist + "/" + item
	if subject != "" {
		ref += "@" + subject
	}
	return ref
}

// Draft is what an agent gets to answer a checklist.
type Draft struct {
	Checklist string     `json:"checklist"`
	Reason    string     `json:"reason,omitempty"` // why there is nothing to answer
	Answered  []Answer   `json:"answered"`
	Open      []OpenItem `json:"open"`
}

type OpenItem struct {
	Item     string    `json:"item"`
	Subject  string    `json:"subject,omitempty"`
	Section  string    `json:"section,omitempty"`
	Text     string    `json:"text"`
	Hint     string    `json:"hint,omitempty"`
	Expect   string    `json:"expect,omitempty"`
	Rejected string    `json:"rejected,omitempty"` // why the evidence gate did not accept the last answer
	Passages []Passage `json:"passages,omitempty"`
}

type Passage struct {
	Document string `json:"document"`
	Section  string `json:"section"`
	Quote    string `json:"quote"`
}

type FillReport struct {
	Saved    int      `json:"saved"`
	Problems []string `json:"problems"`
}

// JudgeAnswer turns an answer into a status. others holds the values of the questions this
// one can depend on.
func JudgeAnswer(i ChecklistItem, value string, others map[string]string) string {
	for id, want := range i.WhenAnswer {
		switch have := others[id]; {
		case have == "" && value == "":
			return StatusNotAssessed
		case have != "" && have != want:
			return StatusNotApplicable
		}
	}
	switch value {
	case "yes":
		return StatusPass
	case "no":
		if i.Expect == "mentioned" {
			return StatusPass
		}
		return StatusFail
	case "na":
		return StatusNotApplicable
	}
	return StatusNotAssessed
}

// judge also applies the conditions on the project itself.
func (r *Run) judge(i ChecklistItem, a Answer, others map[string]string) (status, reason string) {
	if ok, why := r.State.Profile.applies(i.When, nil); !ok {
		return StatusNotApplicable, why
	}
	if a.Value == "" && a.Status == StatusFail && i.Expect == "mentioned" {
		return StatusFail, a.Reason
	}
	status = JudgeAnswer(i, a.Value, others)
	if status == StatusNotApplicable && a.Value != "na" {
		return status, "applies only when " + strings.Join(sortedPairs(i.WhenAnswer), ", ")
	}
	return status, a.Reason
}

func sortedPairs(m map[string]string) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, k+" is "+m[k])
	}
	return out
}

// itemsOf returns the audit items that a question decides.
func (r *Run) itemsOf(checklist, question string) []AuditItem {
	var out []AuditItem
	for _, i := range r.Criteria.Items {
		for _, ref := range i.Checklists {
			if id, _, _ := strings.Cut(ref, "#"); id != checklist {
				continue
			}
			_, qs, _ := r.Criteria.Questions(ref)
			if slices.ContainsFunc(qs, func(q ChecklistItem) bool { return q.ID == question }) {
				out = append(out, i)
				break
			}
		}
	}
	return out
}

// closed reports whether every item that a question decides is out of scope or inherited.
func (r *Run) closed(checklist, question string) bool {
	items := r.itemsOf(checklist, question)
	for _, i := range items {
		_, inherited := r.State.Inherited[i.ID]
		if ok, _ := r.State.Profile.applies(i.When, i.SkipWhen); ok && !inherited {
			return false
		}
	}
	return len(items) > 0
}

// Subjects lists what a checklist is answered for: the result columns of its form, the
// captured screens, or whatever was answered so far. A list without subjects gives [""].
func (r *Run) Subjects(checklist string) ([]string, error) {
	list := r.Criteria.Checklists[checklist]
	seen := map[string]bool{}
	for col := range list.Form.Columns {
		if _, subject, ok := strings.Cut(col, "@"); ok {
			seen[subject] = true
		}
	}
	if len(seen) == 0 {
		if r.perSubject(checklist) {
			files, err := filepath.Glob(r.path("screens", "*.json"))
			if err != nil {
				return nil, err
			}
			for _, f := range files {
				if filepath.Base(f) != excludedFile {
					seen[strings.TrimSuffix(filepath.Base(f), ".json")] = true
				}
			}
		}
		stored, err := r.storedAnswers()
		if err != nil {
			return nil, err
		}
		for _, a := range stored {
			if a.Checklist == checklist && a.Subject != "" {
				seen[a.Subject] = true
			}
		}
	}
	if len(seen) == 0 {
		return []string{""}, nil
	}
	return slices.Sorted(maps.Keys(seen)), nil
}

func (r *Run) perSubject(checklist string) bool {
	return slices.ContainsFunc(r.Criteria.Forms, func(f FormSpec) bool {
		return f.Each == "subject" && slices.Contains(f.Checklists, checklist)
	})
}

// storedAnswers returns the newest answer agents gave to every question.
func (r *Run) storedAnswers() (map[string]Answer, error) {
	lines, err := readJSONL[Answer](r.path("answers-*.jsonl"))
	out := map[string]Answer{}
	for _, a := range lines {
		if old, ok := out[a.Ref()]; !ok || a.Revision > old.Revision {
			out[a.Ref()] = a
		}
	}
	return out, err
}

// Answers returns one entry for every question of every checklist and subject, answered or
// not. An agent's answer wins over an inherited one, and that over the tool's, except that
// the tool's own look at this version wins over an inherited answer.
func (r *Run) Answers() ([]Answer, error) {
	stored, err := r.storedAnswers()
	if err != nil {
		return nil, err
	}
	old, err := r.inheritedAnswers()
	if err != nil {
		return nil, err
	}
	out := []Answer{}
	for _, id := range slices.Sorted(maps.Keys(r.Criteria.Checklists)) {
		subjects, err := r.Subjects(id)
		if err != nil {
			return nil, err
		}
		out = append(out, r.answersOf(r.Criteria.Checklists[id], subjects, stored, old)...)
	}
	return out, nil
}

func (r *Run) answersOf(list Checklist, subjects []string, stored, old map[string]Answer) []Answer {
	var out []Answer
	system := map[string]string{}
	ask := func(subject string, questions []ChecklistItem) {
		auto := map[string]Answer{}
		for _, a := range r.AutoAnswers(list.ID, subject) {
			auto[a.Item] = a
		}
		values := maps.Clone(system)
		first := len(out)
		for _, q := range questions {
			ref := questionRef(list.ID, q.ID, subject)
			a, ok := stored[ref]
			if !ok {
				a, ok = auto[q.ID]
			}
			if !ok {
				a, ok = old[ref]
			}
			if !ok {
				a = Answer{Checklist: list.ID, Item: q.ID, Subject: subject}
			}
			if values[q.ID] = a.Value; subject == "" {
				system[q.ID] = a.Value
			}
			out = append(out, a)
		}
		for i := range out[first:] {
			a := &out[first+i]
			a.Status, a.Reason = r.judge(questions[i], *a, values)
		}
	}
	if slices.Equal(subjects, []string{""}) {
		ask("", list.Items)
		return out
	}
	var once, each []ChecklistItem
	for _, q := range list.Items {
		if q.PerSystem {
			once = append(once, q)
		} else {
			each = append(each, q)
		}
	}
	ask("", once)
	for _, s := range subjects {
		ask(s, each)
	}
	return out
}

// inheritedAnswers are the previous audit's answers that may be used again.
func (r *Run) inheritedAnswers() (map[string]Answer, error) {
	out := map[string]Answer{}
	days := r.Criteria.Thresholds.InheritAnswerDays
	prev, ok, err := r.Previous()
	if !ok || err != nil || prev.Product.System != r.State.Profile.Product.System {
		return out, err
	}
	again, err := r.reopened(prev)
	if err != nil {
		return nil, err
	}
	for _, a := range prev.Answers {
		q, ok := r.Criteria.Checklists[a.Checklist].Item(a.Item)
		since := cmp.Or(a.Since, prev.Date)
		if !ok || a.Status != StatusPass && a.Status != StatusNotApplicable || !again[a.Checklist+"/"+a.Item] && !(q.Inherit && within(since, r.State.Date, days)) {
			continue
		}
		a.By, a.Since, a.Evidence, a.FindingID = "inherited", since, nil, ""
		out[a.Ref()] = a
	}
	return out, nil
}

// DraftAnswers returns what is still open, with the passages that look related. A rejected
// answer is open again.
func (r *Run) DraftAnswers(checklist string, subjects []string) (Draft, error) {
	d := Draft{Checklist: checklist, Answered: []Answer{}, Open: []OpenItem{}}
	list, ok := r.Criteria.Checklists[checklist]
	if !ok {
		return d, fmt.Errorf("there is no checklist %q", checklist)
	}
	var err error
	if len(subjects) == 0 {
		if subjects, err = r.Subjects(checklist); err != nil {
			return d, err
		}
	}
	docs, types, err := r.checklistDocuments(checklist)
	if err != nil {
		return d, err
	}
	if len(types) > 0 && len(docs) == 0 {
		d.Reason = "the dossier has no document of type " + strings.Join(types, ", ") + "; there is nothing to answer from"
		return d, nil
	}
	stored, err := r.storedAnswers()
	if err != nil {
		return d, err
	}
	old, err := r.inheritedAnswers()
	if err != nil {
		return d, err
	}
	rejected, err := r.Rejected()
	if err != nil {
		return d, err
	}
	lines := passageLines(docs)
	for _, a := range r.answersOf(list, subjects, stored, old) {
		if r.closed(checklist, a.Item) {
			continue
		}
		why, reopened := rejected[a.Ref()]
		if a.Status != StatusNotAssessed && !reopened {
			d.Answered = append(d.Answered, a)
			continue
		}
		q, _ := list.Item(a.Item)
		d.Open = append(d.Open, OpenItem{Item: q.ID, Subject: a.Subject, Section: q.Section, Text: q.Text, Hint: q.Hint, Expect: q.Expect,
			Rejected: why, Passages: passagesFor(q, lines)})
	}
	if len(d.Open)+len(d.Answered) == 0 {
		d.Reason = "every item this checklist decides is out of scope or inherited"
	}
	return d, nil
}

// FillAnswers stores a batch. Good lines are saved even when others are refused.
func (r *Run) FillAnswers(part string, in []Answer) (FillReport, error) {
	rep := FillReport{Problems: []string{}}
	if !partName.MatchString(part) {
		return rep, fmt.Errorf("part %q must look like docs, docs-2 or final-docs", part)
	}
	stored, err := r.storedAnswers()
	if err != nil {
		return rep, err
	}
	findings, err := r.allFindings()
	if err != nil {
		return rep, err
	}
	auto := map[string]map[string]Answer{}
	var save []any
	for n, a := range in {
		if err := r.checkAnswer(&a, stored, findings, auto); err != nil {
			rep.Problems = append(rep.Problems, fmt.Sprintf("line %d, %s: %v", n+1, a.Ref(), err))
			continue
		}
		a.Revision = max(stored[a.Ref()].Revision, 1) + 1 // 1 is the tool's answer
		a.By, a.Status = "agent", keepSilence(a)
		stored[a.Ref()] = a
		save = append(save, a)
	}
	if len(save) == 0 {
		return rep, nil
	}
	rep.Saved = len(save)
	return rep, appendJSONL(r.path("answers-"+part+".jsonl"), save...)
}

// keepSilence keeps the only status an agent sets itself: the document does not mention
// what it had to mention.
func keepSilence(a Answer) string {
	if a.Value == "" && a.Status == StatusFail {
		return StatusFail
	}
	return ""
}

func (r *Run) checkAnswer(a *Answer, stored map[string]Answer, findings map[string]Finding, auto map[string]map[string]Answer) error {
	list, ok := r.Criteria.Checklists[a.Checklist]
	if !ok {
		return fmt.Errorf("there is no checklist %q", a.Checklist)
	}
	q, ok := list.Item(a.Item)
	if !ok {
		return fmt.Errorf("checklist %s has no question %q", a.Checklist, a.Item)
	}
	if q.PerSystem {
		a.Subject = ""
	}
	if r.closed(a.Checklist, a.Item) {
		return errors.New("its item is out of scope or inherited, so there is nothing to answer")
	}
	if err := oneOf("value", a.Value, []string{"yes", "no", "na", ""}); err != nil {
		return err
	}
	a.Reason, _ = MaskSecrets(a.Reason)
	silent := a.Value == "" && a.Status == StatusFail
	if silent && q.Expect != "mentioned" {
		return errors.New(`only a question with expect "mentioned" can fail without an answer; use value "no"`)
	}
	switch {
	case a.Value == "yes" && len(a.Evidence) == 0:
		return errors.New(`"yes" needs one piece of evidence`)
	case silent || a.Value == "no" && q.Expect != "mentioned":
		if f, ok := findings[a.FindingID]; !ok || f.Status == "withdrawn" {
			return fmt.Errorf("it fails the question, so it needs finding_id of a recorded finding (got %q)", a.FindingID)
		}
	case a.Value == "no" && strings.TrimSpace(a.Reason) == "" && len(a.Evidence) == 0:
		return errors.New(`"no" needs a reason or evidence`)
	case (a.Value == "na" || a.Value == "") && strings.TrimSpace(a.Reason) == "":
		return errors.New("say in reason why it does not apply or cannot be answered")
	}
	if _, answered := stored[a.Ref()]; !answered && q.Auto != "" {
		key := a.Checklist + "\x00" + a.Subject
		if auto[key] == nil {
			auto[key] = map[string]Answer{}
			for _, t := range r.AutoAnswers(a.Checklist, a.Subject) {
				auto[key][t.Item] = t
			}
		}
		if t, ok := auto[key][a.Item]; ok && t.Value != a.Value && (len(a.Evidence) == 0 || strings.TrimSpace(a.Reason) == "") {
			return fmt.Errorf("the tool answered %q (%s); changing that needs evidence and a reason", t.Value, cmp.Or(t.Reason, t.Where))
		}
	}
	if err := r.settleEvidence(a.Evidence); err != nil {
		return err
	}
	if a.Where == "" && len(a.Evidence) > 0 {
		a.Where = whereOf(a.Evidence[0])
	}
	return nil
}

func whereOf(e Evidence) string {
	switch e.Type {
	case "code":
		return fmt.Sprintf("%s:%d", strings.TrimPrefix(e.Source+"/"+e.Path, "/"), e.Line)
	case "document":
		return strings.TrimSuffix(e.Document+", "+e.Section, ", ")
	case "run":
		return strings.TrimSpace(e.RunID + " " + cmp.Or(e.CaseID, e.Path))
	}
	return ""
}

// ChecklistStatus counts the answers of one checklist.
type ChecklistStatus struct {
	Checklist string `json:"checklist"`
	Name      string `json:"name,omitempty"`
	Area      Area   `json:"area,omitempty"`
	Total     int    `json:"total"`
	Pass      int    `json:"pass"`
	Fail      int    `json:"fail"`
	NA        int    `json:"na"`
	Open      int    `json:"open"`
	Tool      int    `json:"tool"` // answered by the tool
	Closed    int    `json:"closed,omitempty"`
}

func (r *Run) ChecklistStatus() ([]ChecklistStatus, error) {
	answers, err := r.Answers()
	if err != nil {
		return nil, err
	}
	by := map[string]*ChecklistStatus{}
	for _, a := range answers {
		s := by[a.Checklist]
		if s == nil {
			area, _ := r.areaOf(a.Checklist + "/" + a.Item)
			s = &ChecklistStatus{Checklist: a.Checklist, Name: r.Criteria.Checklists[a.Checklist].Name, Area: area}
			by[a.Checklist] = s
		}
		s.Total++
		if r.closed(a.Checklist, a.Item) {
			s.Closed++
			continue
		}
		if a.By == "tool" {
			s.Tool++
		}
		switch a.Status {
		case StatusPass:
			s.Pass++
		case StatusFail:
			s.Fail++
		case StatusNotApplicable:
			s.NA++
		default:
			s.Open++
		}
	}
	out := []ChecklistStatus{}
	for _, id := range slices.Sorted(maps.Keys(by)) {
		out = append(out, *by[id])
	}
	return out, nil
}

// checklistDocuments returns the documents a checklist is about. No type means the whole dossier.
func (r *Run) checklistDocuments(checklist string) (docs []Document, types []string, err error) {
	for _, i := range r.Criteria.Items {
		for _, ref := range i.Checklists {
			if id, _, _ := strings.Cut(ref, "#"); id == checklist {
				types = append(types, i.DocTypes...)
			}
		}
	}
	slices.Sort(types)
	types = slices.Compact(types)
	docs, err = r.documentsOf(types)
	return docs, types, err
}

func (r *Run) documentsOf(types []string) ([]Document, error) {
	docs, err := r.Documents()
	if err != nil || len(types) == 0 {
		return docs, err
	}
	return slices.DeleteFunc(slices.Clone(docs), func(d Document) bool { return !slices.Contains(types, d.Type) }), nil
}

type passageLine struct {
	Passage
	words map[string]bool
}

func passageLines(docs []Document) []passageLine {
	var out []passageLine
	for _, d := range docs {
		for _, s := range d.Sections {
			heading := wordSet(s.Heading)
			for l := range strings.SplitSeq(s.Text, "\n") {
				l = strings.TrimSpace(l)
				if len([]rune(l)) < 8 {
					continue
				}
				words := wordSet(l)
				maps.Copy(words, heading)
				masked, _ := MaskSecrets(clip(l, 240))
				out = append(out, passageLine{Passage{d.Path, s.ID, strings.TrimSuffix(masked, "…")}, words})
			}
		}
	}
	return out
}

// passagesFor returns the three lines that share the most words with the question. Words
// that are in most lines say little, so rare ones weigh more.
func passagesFor(q ChecklistItem, lines []passageLine) []Passage {
	want := slices.Collect(maps.Keys(wordSet(q.Text)))
	weight := map[string]float64{}
	for _, w := range want {
		n := 0
		for _, l := range lines {
			if l.words[w] {
				n++
			}
		}
		if n > 0 {
			weight[w] = 1 / float64(n)
		}
	}
	type scored struct {
		at    int
		words int
		score float64
	}
	var best []scored
	for i, l := range lines {
		s := scored{at: i}
		for _, w := range want {
			if l.words[w] {
				s.words++
				s.score += weight[w]
			}
		}
		if s.words >= 2 {
			best = append(best, s)
		}
	}
	slices.SortFunc(best, func(a, b scored) int {
		return cmp.Or(cmp.Compare(b.words, a.words), cmp.Compare(b.score, a.score), cmp.Compare(a.at, b.at))
	})
	var out []Passage
	for _, s := range best[:min(3, len(best))] {
		out = append(out, lines[s.at].Passage)
	}
	return out
}

// commonWords carry no meaning in a checklist question.
var commonWords = map[string]bool{"có": true, "các": true, "của": true, "và": true, "cho": true, "được": true, "với": true, "mỗi": true, "mọi": true, "không": true, "đủ": true, "là": true, "trong": true, "theo": true, "từng": true, "khi": true, "đã": true, "hay": true, "hoặc": true, "the": true, "and": true, "are": true, "for": true, "each": true, "every": true, "with": true, "does": true, "has": true, "is": true}

func wordSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(fold(s), func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsDigit(c) }) {
		if len([]rune(w)) > 1 && !commonWords[w] {
			out[w] = true
		}
	}
	return out
}
