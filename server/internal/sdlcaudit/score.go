package sdlcaudit

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// Verdicts of a whole audit.
const (
	VerdictFail       = "FAIL"
	VerdictIncomplete = "INCOMPLETE"
	VerdictPass       = "PASS"
)

// ScoreInput is everything a score depends on. Score reads nothing else.
type ScoreInput struct {
	Criteria       Criteria
	State          State
	Findings       []Finding
	Checks         []Check
	Answers        []Answer
	Metrics        []Metric
	Rejected       map[string]string // by finding id, criterion or question
	Reviewed       map[string]string // what the evidence gate read and accepted
	Broken         []BrokenEvidence
	MissingParts   []string // parts of the audit that handed in nothing
	MissingDocs    []string // required document types the dossier lacks
	UnreadableDocs []string // document types whose only file cannot be read
}

type ScoreReport struct {
	Verdict     string            `json:"verdict"`
	Provisional bool              `json:"provisional"`
	Items       []ItemResult      `json:"items"`
	Checklists  []ItemResult      `json:"checklists"` // the same conclusion for each checklist as a whole
	Rows        []ScoreRow        `json:"rows"`
	Metrics     []MetricRow       `json:"metrics"`
	Disputed    []string          `json:"disputed"` // findings that did not survive the evidence gate or verify
	Doubts      map[string]string `json:"doubts"`   // answer -> why it does not count yet
	ReasonCodes []string          `json:"reason_codes"`
}

type ScoreRow struct {
	Criterion  string   `json:"criterion"`
	Status     string   `json:"status"`
	Method     string   `json:"method,omitempty"` // "tool", "reviewed" or "single"
	Reason     string   `json:"reason,omitempty"`
	Score      *int     `json:"score"` // null when the criterion was not assessed
	FindingIDs []string `json:"finding_ids,omitempty"`
}

type MetricRow struct {
	Name     string      `json:"name"`
	Subject  string      `json:"subject,omitempty"`
	Status   string      `json:"status"`
	Reason   string      `json:"reason,omitempty"`
	Value    float64     `json:"value"`
	Rule     *MetricRule `json:"rule,omitempty"`
	Required bool        `json:"required"`
	Source   string      `json:"source,omitempty"`
}

// severityScore is the score of a criterion whose worst finding has this severity.
var severityScore = map[string]int{"low": 3, "medium": 2, "high": 1, "critical": 0}

type scorer struct {
	in       ScoreInput
	disputed map[string]string // finding id -> why it does not count
	broken   map[string]string // criterion or question -> why its evidence does not hold
	byRef    map[string][]Finding
	findings map[string]Finding
	rules    map[string]MetricRule
	rows     map[string]ScoreRow
	doubts   map[string]string
}

// Score derives the state of every criterion and item, and the verdict. The same input
// gives the same report in any order.
func Score(in ScoreInput) ScoreReport {
	s := scorer{in: in, disputed: map[string]string{}, broken: map[string]string{}, byRef: map[string][]Finding{}, findings: map[string]Finding{}, rules: metricRules(in.Criteria.Thresholds), rows: map[string]ScoreRow{}, doubts: map[string]string{}}
	s.in.Findings = slices.SortedFunc(slices.Values(in.Findings), func(a, b Finding) int { return cmp.Compare(a.ID, b.ID) })
	for _, b := range slices.SortedFunc(slices.Values(in.Broken), func(a, b BrokenEvidence) int {
		return cmp.Or(cmp.Compare(a.FindingID, b.FindingID), cmp.Compare(a.Index, b.Index), cmp.Compare(a.Reason, b.Reason))
	}) {
		if s.broken[b.FindingID] == "" {
			s.broken[b.FindingID] = "bằng chứng không còn đúng: " + b.Reason
		}
	}
	rep := ScoreReport{Provisional: in.State.Provisional || in.Criteria.Provisional, Items: []ItemResult{}, Rows: []ScoreRow{}, Metrics: []MetricRow{}, Disputed: []string{}, ReasonCodes: []string{}}
	for _, f := range s.in.Findings {
		if f.Status == "withdrawn" {
			continue
		}
		why := cmp.Or(s.in.Rejected[f.ID], s.broken[f.ID])
		if why == "" && f.Status == "disputed" {
			why = "đang tranh chấp"
		}
		if why != "" {
			s.disputed[f.ID] = why
			rep.Disputed = append(rep.Disputed, f.ID)
		}
		s.findings[f.ID] = f
		s.byRef[f.Criterion] = append(s.byRef[f.Criterion], f)
	}
	for _, k := range in.Criteria.Criteria {
		row := s.criterion(k)
		s.rows[k.ID] = row
		rep.Rows = append(rep.Rows, row)
	}
	rep.Metrics = s.metricRows()
	required := 0
	verdict := VerdictPass
	for _, i := range in.Criteria.Items {
		res := s.item(i, rep.Metrics)
		rep.Items = append(rep.Items, res)
		if !i.Required || res.Status == StatusNotApplicable {
			continue
		}
		required++
		switch res.Status {
		case StatusFail:
			verdict = VerdictFail
			rep.ReasonCodes = append(rep.ReasonCodes, i.ID+":"+res.Status)
		case StatusNotAssessed, StatusNeedReview:
			if verdict == VerdictPass {
				verdict = VerdictIncomplete
			}
			rep.ReasonCodes = append(rep.ReasonCodes, i.ID+":"+res.Status)
		}
	}
	rep.Checklists = s.checklists(rep.Items)
	rep.Doubts = s.doubts
	if required == 0 {
		verdict = VerdictIncomplete
		rep.ReasonCodes = append(rep.ReasonCodes, "NO_REQUIRED_ITEM")
	}
	rep.Verdict = verdict
	return rep
}

func (s *scorer) criterion(k Criterion) ScoreRow {
	row := ScoreRow{Criterion: k.ID}
	pass := s.in.Criteria.Thresholds.PassScore
	score := 4
	var disputed, unclear []string
	for _, f := range s.byRef[k.ID] {
		row.FindingIDs = append(row.FindingIDs, f.ID)
		switch {
		case s.disputed[f.ID] != "":
			disputed = append(disputed, f.ID)
		case f.Kind == "needs_information":
			unclear = append(unclear, f.ID)
		default:
			score = min(score, severityScore[f.Severity])
		}
	}
	for _, d := range slices.Sorted(slices.Values(s.in.MissingDocs)) {
		if slices.Contains(k.DocTypes, d) {
			score, row.Reason = 0, "thiếu tài liệu "+d
		}
	}
	var checks []Check
	for _, c := range s.in.Checks {
		if c.Criterion == k.ID {
			checks = append(checks, c)
		}
	}
	row.Method = s.method(k.ID, checks)
	set := func(status, reason string) ScoreRow {
		row.Status, row.Reason = status, cmp.Or(row.Reason, reason)
		if status == StatusPass || status == StatusFail {
			row.Score = &score
		} else if len(checks) == 0 {
			row.Method = ""
		}
		return row
	}
	if score < pass {
		return set(StatusFail, "")
	}
	if len(disputed) > 0 {
		return set(StatusNeedReview, "còn tranh chấp: "+strings.Join(disputed, ", "))
	}
	worst, reason := worstCheck(checks)
	if k.Stage == "change" && !s.in.State.HasBaseline() && worst != StatusNotApplicable {
		return set(StatusNotAssessed, "không có phiên bản cũ để so")
	}
	for _, p := range slices.Sorted(slices.Values(s.in.MissingParts)) {
		if partArea(p) == k.Area {
			return set(StatusNotAssessed, "phần "+p+" không nộp kết quả")
		}
	}
	if why := cmp.Or(s.in.Rejected[k.ID], s.broken[k.ID]); why != "" {
		return set(StatusNeedReview, why)
	}
	switch worst {
	case "":
		return set(StatusNotAssessed, "chưa có phần nào kiểm")
	case StatusFail:
		return set(StatusNeedReview, "ghi không đạt nhưng không có phát hiện hợp lệ: "+reason)
	case StatusPass:
		if len(unclear) > 0 {
			return set(StatusNeedReview, "cần thêm thông tin: "+strings.Join(unclear, ", "))
		}
	}
	return set(worst, reason)
}

// partArea is the area of a part such as code-2 or final-code.
func partArea(part string) Area {
	area, _, _ := strings.Cut(strings.TrimPrefix(part, "final-"), "-")
	return Area(area)
}

var checkOrder = []string{StatusFail, StatusNeedReview, StatusNotAssessed, StatusPass, StatusNotApplicable}

func worstCheck(checks []Check) (status, reason string) {
	for _, want := range checkOrder {
		var reasons []string
		for _, c := range checks {
			if c.Status == want {
				status = want
				if c.Reason != "" {
					reasons = append(reasons, c.Reason)
				}
			}
		}
		if status != "" {
			slices.Sort(reasons)
			return status, strings.Join(slices.Compact(reasons), "; ")
		}
	}
	return "", ""
}

func (s *scorer) method(ref string, checks []Check) string {
	tool := len(checks) > 0
	for _, c := range checks {
		tool = tool && len(c.Evidence) > 0 && !slices.ContainsFunc(c.Evidence, func(e Evidence) bool { return e.Type != "run" })
	}
	if tool {
		return "tool"
	}
	if _, ok := s.in.Reviewed[ref]; ok {
		return "reviewed"
	}
	return "single"
}

// metricRules adds the limits that the page and load results are summed up into.
func metricRules(t Thresholds) map[string]MetricRule {
	rules := maps.Clone(t.Metrics)
	if rules == nil {
		rules = map[string]MetricRule{}
	}
	zero := 0.0
	set := func(name string, r MetricRule) {
		if _, own := rules[name]; !own {
			rules[name] = r
		}
	}
	if len(t.Page) > 0 {
		set("page.ok_pct", MetricRule{Min: &t.PageOKPct, Required: true})
		set("page.key_failed", MetricRule{Max: &zero, Required: true})
	}
	if len(t.Load) > 0 {
		set("load.failed_transactions", MetricRule{Max: &zero, Required: true})
	}
	return rules
}

func (r MetricRule) judge(v float64) (ok bool, reason string) {
	if r.Max != nil && (v > *r.Max || r.Exclusive && v == *r.Max) {
		return false, fmt.Sprintf("%s vượt mức tối đa %s", number(v), number(*r.Max))
	}
	if r.Min != nil && (v < *r.Min || r.Exclusive && v == *r.Min) {
		return false, fmt.Sprintf("%s dưới mức tối thiểu %s", number(v), number(*r.Min))
	}
	return true, ""
}

func number(v float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.3f", v), "0"), ".")
}

// metricRows judges the newest value of every metric and subject, and lists the required
// metrics nobody handed in.
func (s *scorer) metricRows() []MetricRow {
	newest := map[string]Metric{}
	for _, m := range s.in.Metrics {
		key := m.Name + "\x00" + m.Subject
		old, ok := newest[key]
		if !ok || cmp.Or(m.At.Compare(old.At), cmp.Compare(m.Source, old.Source), cmp.Compare(m.Value, old.Value)) > 0 {
			newest[key] = m
		}
	}
	rows := []MetricRow{}
	have := map[string]bool{}
	for _, key := range slices.Sorted(maps.Keys(newest)) {
		m := newest[key]
		have[m.Name] = true
		row := MetricRow{Name: m.Name, Subject: m.Subject, Value: m.Value, Source: m.Source, Status: StatusPass}
		rule, ok := s.rules[m.Name]
		switch {
		case !ok:
			row.Status, row.Reason = StatusNeedReview, "không có ngưỡng"
		case m.Unsure != "":
			row.Status, row.Reason = StatusNeedReview, m.Unsure
		default:
			if pass, why := rule.judge(m.Value); !pass {
				row.Status, row.Reason = StatusFail, why
			}
		}
		if ok {
			row.Rule, row.Required = &rule, rule.Required
		}
		rows = append(rows, row)
	}
	for _, name := range slices.Sorted(maps.Keys(s.rules)) {
		if rule := s.rules[name]; rule.Required && !have[name] {
			rows = append(rows, MetricRow{Name: name, Status: StatusNotAssessed, Reason: "chưa có số đo", Rule: &rule, Required: true})
		}
	}
	return rows
}

// item follows the five steps of the spec, section 7.5.
func (s *scorer) item(i AuditItem, metrics []MetricRow) ItemResult {
	res := ItemResult{ID: i.ID}
	if ok, why := s.in.State.Profile.applies(i.When, i.SkipWhen); !ok {
		res.Status, res.Reason = StatusNotApplicable, why
		return res
	}
	if old, ok := s.in.State.Inherited[i.ID]; ok {
		res.Status, res.Reason = StatusInherited, fmt.Sprintf("Kế thừa từ %s, ngày %s", old.RunID, old.Date)
		return res
	}
	reasons := map[string][]string{}
	add := func(status, format string, args ...any) {
		reasons[status] = append(reasons[status], fmt.Sprintf(format, args...))
	}
	findings := map[string]bool{}
	proof := 0
	for _, d := range slices.Sorted(slices.Values(i.DocTypes)) {
		if slices.Contains(s.in.MissingDocs, d) {
			add(StatusFail, "thiếu tài liệu %s", d)
			res.Missing = append(res.Missing, d)
		}
		if slices.Contains(s.in.UnreadableDocs, d) {
			add(StatusNotAssessed, "tài liệu %s không đọc được", d)
		}
	}
	s.answers(i, &res, add, findings)
	proof += res.Pass
	for _, id := range i.Criteria {
		row, ok := s.rows[id]
		if !ok {
			continue
		}
		for _, f := range row.FindingIDs {
			findings[f] = true
		}
		required := slices.ContainsFunc(s.in.Criteria.Criteria, func(k Criterion) bool { return k.ID == id && k.Required })
		switch row.Status {
		case StatusPass:
			proof++
		case StatusNotApplicable:
		default:
			if required {
				add(row.Status, "%s: %s", id, cmp.Or(row.Reason, strings.Join(row.FindingIDs, ", ")))
			}
		}
	}
	mine := func(name string) bool {
		return slices.ContainsFunc(i.Metrics, func(p string) bool { return strings.HasPrefix(name, p) })
	}
	judged, unjudged := false, false
	for _, m := range metrics {
		if !mine(m.Name) {
			continue
		}
		label := strings.TrimSpace(m.Name + " " + m.Subject)
		switch {
		case m.Rule == nil:
			unjudged = true
			continue
		case m.Status == StatusNotAssessed:
			res.Missing = append(res.Missing, m.Name)
		}
		judged = true
		if m.Status == StatusPass {
			proof++
		} else if m.Required {
			add(m.Status, "%s: %s", label, m.Reason)
		}
	}
	if len(i.Metrics) > 0 && !judged {
		if unjudged {
			add(StatusNeedReview, "có số đo nhưng không có ngưỡng")
		} else if i.Kind != "document" && len(i.Criteria) == 0 {
			add(StatusNotAssessed, "chưa có bằng chứng")
			res.Missing = append(res.Missing, i.Metrics...)
		}
	}
	res.FindingIDs = slices.Sorted(maps.Keys(findings))
	for _, status := range []string{StatusFail, StatusNotAssessed, StatusNeedReview} {
		if why := reasons[status]; len(why) > 0 {
			res.Status, res.Reason = status, summarize(why)
			return res
		}
	}
	if proof == 0 {
		res.Status, res.Reason = StatusNotAssessed, "chưa có gì được kiểm"
		return res
	}
	res.Status = StatusPass
	return res
}

// checklists concludes every checklist as if it were an item of its own. A list whose items
// are all out of scope or inherited is too.
func (s *scorer) checklists(items []ItemResult) []ItemResult {
	out := []ItemResult{}
	for _, id := range slices.Sorted(maps.Keys(s.in.Criteria.Checklists)) {
		res := s.item(AuditItem{ID: id, Kind: "document", Checklists: []string{id}}, nil)
		same := map[string]ItemResult{}
		for n, i := range s.in.Criteria.Items {
			if slices.ContainsFunc(i.Checklists, func(ref string) bool { l, _, _ := strings.Cut(ref, "#"); return l == id }) {
				same[items[n].Status] = items[n]
			}
		}
		delete(same, StatusNotApplicable)
		if old, ok := same[StatusInherited]; ok && len(same) == 1 {
			res.Status, res.Reason = old.Status, old.Reason
		} else if len(same) == 0 {
			res.Status, res.Reason = StatusNotApplicable, "không thuộc phạm vi"
		}
		out = append(out, res)
	}
	return out
}

func summarize(list []string) string {
	const most = 5
	if len(list) > most {
		return strings.Join(list[:most], "; ") + fmt.Sprintf("; và %d lý do khác", len(list)-most)
	}
	return strings.Join(list, "; ")
}

func (s *scorer) answers(i AuditItem, res *ItemResult, add func(status, format string, args ...any), findings map[string]bool) {
	asked := map[string]ChecklistItem{}
	for _, ref := range i.Checklists {
		list, questions, _ := s.in.Criteria.Questions(ref)
		for _, q := range questions {
			asked[list.ID+"/"+q.ID] = q
		}
	}
	answers := slices.DeleteFunc(slices.Clone(s.in.Answers), func(a Answer) bool { _, ok := asked[a.Checklist+"/"+a.Item]; return !ok })
	slices.SortFunc(answers, func(a, b Answer) int { return cmp.Compare(a.Ref(), b.Ref()) })
	seen := map[string]bool{}
	var failed, open, review []string
	for _, a := range answers {
		key := a.Checklist + "/" + a.Item
		seen[key] = true
		q := asked[key]
		for _, f := range s.byRef[key] {
			findings[f.ID] = true
		}
		if _, ok := s.findings[a.FindingID]; ok {
			findings[a.FindingID] = true
		}
		doubt := cmp.Or(s.in.Rejected[a.Ref()], s.broken[a.Ref()])
		if a.Status == StatusFail && doubt == "" {
			if f, known := s.findings[a.FindingID]; !known {
				doubt = "không còn phát hiện chống lưng"
			} else {
				doubt = s.disputed[f.ID]
			}
		}
		switch {
		case a.Status == StatusNotApplicable:
			res.NA++
		case a.Status == StatusNotAssessed || a.Status == "":
			res.Open++
			if !q.Optional {
				open = append(open, a.Ref())
			}
		case doubt != "":
			res.Open++
			s.doubts[a.Ref()] = doubt
			if !q.Optional {
				review = append(review, a.Ref())
			}
		case a.Status == StatusFail:
			res.Fail++
			if !q.Optional {
				failed = append(failed, a.Ref())
			}
		default:
			res.Pass++
		}
	}
	for _, key := range slices.Sorted(maps.Keys(asked)) {
		if !seen[key] {
			res.Open++
			if !asked[key].Optional {
				open = append(open, key)
			}
		}
	}
	say := func(status, what string, refs []string) {
		if len(refs) > 0 {
			add(status, "%d câu %s (%s)", len(refs), what, strings.Join(refs[:min(3, len(refs))], ", "))
		}
	}
	say(StatusFail, "không đạt", failed)
	say(StatusNotAssessed, "chưa xét", open)
	say(StatusNeedReview, "còn tranh chấp", review)
}

// SetParts records how an area's work was divided, so that a part that hands in nothing
// is noticed. A single part named "all" is the area itself.
func (r *Run) SetParts(area Area, names []string) error {
	if !slices.Contains(Areas, area) {
		return fmt.Errorf("unknown area %q", area)
	}
	if len(names) == 0 {
		return errors.New("name at least one part")
	}
	for _, n := range names {
		if n != "all" && !partName.MatchString(string(area)+"-"+n) {
			return fmt.Errorf("part %q must be lower-case letters, digits, - or _", n)
		}
	}
	return writeJSON(r.path("parts", string(area)+".json"), names)
}

// MissingParts lists the parts that stored neither a finding, a check nor an answer.
func (r *Run) MissingParts() ([]string, error) {
	have, err := r.partsWithFiles()
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, area := range Areas {
		names := []string{"all"}
		if err := readJSON(r.path("parts", string(area)+".json"), &names); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		for _, n := range names {
			part := string(area)
			if n != "all" {
				part += "-" + n
			}
			if !have[part] {
				out = append(out, part)
			}
		}
	}
	return out, nil
}

// Metrics returns every number stored by runs and handed-in evidence.
func (r *Run) Metrics() ([]Metric, error) { return readJSONL[Metric](r.path("metrics-*.jsonl")) }

// writeMetrics replaces the numbers of one source. Each source has its own file, because
// tasks that run in parallel are merged file by file.
func (r *Run) writeMetrics(source string, list []Metric) error {
	var b strings.Builder
	for _, m := range list {
		raw, err := marshalLine(m)
		if err != nil {
			return err
		}
		b.Write(raw)
	}
	return writeFile(r.path("metrics-"+slug(source)+".jsonl"), []byte(b.String()))
}

// Score gathers the audit's records, scores them and stores score.json.
func (r *Run) Score() (ScoreReport, error) {
	in := ScoreInput{Criteria: r.Criteria, State: r.State}
	var err error
	step := func(f func() error) {
		if err == nil {
			err = f()
		}
	}
	step(func() (e error) { in.Findings, e = r.Findings(); return })
	step(func() (e error) { in.Checks, e = r.Checks(); return })
	step(func() (e error) { in.Answers, e = r.Answers(); return })
	step(func() (e error) { in.Metrics, e = r.Metrics(); return })
	step(func() (e error) { in.Rejected, e = r.Rejected(); return })
	step(func() (e error) { in.Reviewed, e = r.Reviewed(); return })
	step(func() (e error) { in.MissingParts, e = r.MissingParts(); return })
	step(func() error {
		v, e := r.Verify()
		in.Broken = v.Broken
		return e
	})
	step(func() error {
		d, e := r.Dossier()
		if errors.Is(e, fs.ErrNotExist) {
			return errors.New("run `delegora audit ingest` first")
		}
		in.MissingDocs = d.Missing
		readable := map[string]bool{}
		for _, row := range d.Table {
			readable[row.Type] = readable[row.Type] || row.State == "ok"
		}
		for _, row := range d.Table {
			if row.State == "unreadable" && !readable[row.Type] && !slices.Contains(in.UnreadableDocs, row.Type) {
				in.UnreadableDocs = append(in.UnreadableDocs, row.Type)
			}
		}
		return e
	})
	if err != nil {
		return ScoreReport{}, err
	}
	rep := Score(in)
	return rep, writeJSON(r.path("score.json"), rep)
}

func (r *Run) runResults() ([]RunResult, error) {
	files, err := filepath.Glob(r.path("runs", "*", "result.json"))
	if err != nil {
		return nil, err
	}
	out := make([]RunResult, len(files))
	for i, f := range files {
		if err := readJSON(f, &out[i]); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(out, func(a, b RunResult) int {
		return cmp.Or(a.StartedAt.Compare(b.StartedAt), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}
