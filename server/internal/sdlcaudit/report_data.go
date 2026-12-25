package sdlcaudit

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ReportText is report.json, the only part of the report an agent writes.
type ReportText struct {
	Summary         string            `json:"summary"`
	Conclusion      string            `json:"conclusion"`
	Items           map[string]string `json:"items"` // remark by item id
	Recommendations []string          `json:"recommendations"`
	RootCauses      []Hypothesis      `json:"root_causes"`
	Retest          []string          `json:"retest"`
	Updates         []DocUpdate       `json:"updates"`
}

// Hypothesis is a suspected cause. It says what would prove it wrong.
type Hypothesis struct {
	Area     string `json:"area"`
	Cause    string `json:"cause"`
	Evidence string `json:"evidence"`
	Refuted  string `json:"refuted_by"`
	Retest   string `json:"retest"`
}

// DocUpdate is a proposed addition or change to one section of a document.
type DocUpdate struct {
	DocumentType string   `json:"document_type"`
	Section      string   `json:"section"`
	Change       string   `json:"change"` // "add" or "edit"
	Text         string   `json:"text"`
	FindingIDs   []string `json:"finding_ids"`
}

// ParseReportText reads report.json. An unknown key is an error, so nobody believes that a
// "verdict" written there had an effect.
func ParseReportText(raw []byte) (ReportText, error) {
	var t ReportText
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&t); err != nil {
		return t, fmt.Errorf("report text: %w", err)
	}
	return t, nil
}

var (
	verdictLabels  = map[string]string{VerdictPass: "ĐẠT", VerdictFail: "KHÔNG ĐẠT", VerdictIncomplete: "CHƯA ĐỦ CĂN CỨ"}
	severityLabels = map[string]string{"critical": "Nghiêm trọng", "high": "Cao", "medium": "Trung bình", "low": "Thấp"}
	kindLabels     = map[string]string{"missing": "Thiếu", "incorrect": "Sai", "inconsistent": "Mâu thuẫn", "outdated": "Lỗi thời", "test_failed": "Test không đạt", "threshold_failed": "Vượt ngưỡng", "needs_information": "Cần làm rõ"}
	stateLabels    = map[string]string{"ok": "Có", "missing": "Thiếu", "unreadable": "Không đọc được", "not_applicable": "Không áp dụng"}
	caseLabels     = map[string]string{StatusPass: "Đạt", StatusFail: "Không đạt", "FLAKY": "Không ổn định", "BLOCKED": "Không chạy được", "NOT_RUN": "Chưa chạy", StatusNeedReview: "Chưa xét"}
	weaknessStates = map[string]string{"open": "Còn mở", "fixed": "Đã khắc phục", "accepted": "Đã chấp nhận rủi ro"}
	changeLevels   = map[string]string{"major": "Lớn", "minor": "Nhỏ", "patch": "Vá lỗi"}
)

const restrictedNote = "Chi tiết nằm trong gói hạn chế về an toàn thông tin."

// reportData is everything a report shows, before it is turned into FormData.
type reportData struct {
	criteria  Criteria
	state     State
	score     ScoreReport
	text      ReportText
	dossier   Dossier
	findings  []Finding
	answers   []Answer
	metrics   []MetricRow
	runs      []RunResult
	cases     []WebCase
	masked    map[string]bool // cases that prove a restricted finding; set by restrict
	gone      map[string]bool // earlier findings whose proof is no longer there
	functions MainFunctions
	results   map[string]CaseResult
	evidence  EvidenceReport
	prior     []PriorIssue
	previous  *Outcome
}

func (r *Run) reportData(score ScoreReport, text ReportText) (reportData, error) {
	d := reportData{criteria: r.Criteria, state: r.State, score: score, text: text, metrics: score.Metrics}
	var err error
	step := func(f func() error) {
		if err == nil {
			err = f()
		}
	}
	step(func() (e error) { d.dossier, e = r.Dossier(); return })
	step(func() (e error) { d.findings, e = r.Findings(); return })
	step(func() (e error) { d.answers, e = r.Answers(); return })
	step(func() (e error) { d.runs, e = r.runResults(); return })
	step(func() (e error) { d.cases, d.functions, e = r.webPlan(); return })
	step(func() (e error) { d.results, e = r.caseResults(); return })
	step(func() (e error) { d.evidence, e = r.Evidence(); return })
	step(func() (e error) { d.prior, e = r.PriorIssues(); return })
	step(func() error {
		prev, ok, e := r.Previous()
		if ok {
			d.previous = &prev
		}
		return e
	})
	if err != nil {
		return d, err
	}
	if d.previous != nil {
		d.gone = map[string]bool{}
		for _, f := range d.previous.Findings {
			d.gone[f.ID] = r.proofGone(f, d.results)
		}
	}
	d.findings = slices.DeleteFunc(d.findings, func(f Finding) bool { return f.Status == "withdrawn" })
	for i := range d.findings {
		f := &d.findings[i]
		f.Key = findingKey(*f)
		if slices.Contains(score.Disputed, f.ID) {
			f.Status = "disputed"
		}
	}
	slices.SortStableFunc(d.findings, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(slices.Index(severities, a.Severity), slices.Index(severities, b.Severity)), cmp.Compare(a.ID, b.ID))
	})
	for i := range d.answers {
		if why := score.Doubts[d.answers[i].Ref()]; why != "" {
			d.answers[i].Status, d.answers[i].Reason = StatusNeedReview, why
		}
	}
	return d, nil
}

// Evidence returns what `audit evidence import` stored.
func (r *Run) Evidence() (EvidenceReport, error) {
	var e EvidenceReport
	err := readJSON(r.path("evidence.json"), &e)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return e, err
}

// findingKey names a defect across audits: the same criterion, document and place, whatever
// the line number or run.
func findingKey(f Finding) string {
	at := ""
	if len(f.Evidence) > 0 {
		e := f.Evidence[0]
		e.Line, e.RunID = 0, ""
		at = place(e)
	}
	sum := sha256.Sum256([]byte(f.Criterion + "\x00" + f.DocumentType + "\x00" + at))
	return hex.EncodeToString(sum[:10])
}

// restrict replaces what a reader could use to attack the system. The restricted archive
// holds the full text.
func (d reportData) restrict() reportData {
	hidden := d.hiddenFindings()
	d.masked = d.hiddenCases()
	d.findings = slices.Clone(d.findings)
	for i, f := range d.findings {
		if hidden[f.ID] {
			d.findings[i].Statement, d.findings[i].Recommendation, d.findings[i].Note, d.findings[i].Evidence = restrictedNote, "", "", nil
		}
	}
	masked := func(e Evidence) bool { return d.masked[e.CaseID] }
	for i := range d.findings {
		d.findings[i].Evidence = slices.DeleteFunc(slices.Clone(d.findings[i].Evidence), masked)
	}
	d.results = maps.Clone(d.results)
	for id := range d.masked {
		if res, ok := d.results[id]; ok {
			d.results[id] = res.mask()
		}
	}
	lists := d.hiddenChecklists()
	d.answers = slices.Clone(d.answers)
	for i, a := range d.answers {
		if hidden[a.FindingID] || lists[a.Checklist] && a.Reason != "" {
			d.answers[i].Reason = restrictedNote
		}
		if hidden[a.FindingID] || lists[a.Checklist] {
			d.answers[i].Where, d.answers[i].Evidence = "", nil
		}
		d.answers[i].Evidence = slices.DeleteFunc(slices.Clone(d.answers[i].Evidence), masked)
	}
	d.evidence.Accepted = slices.Clone(d.evidence.Accepted)
	for i, e := range d.evidence.Accepted {
		e.Weaknesses = slices.Clone(e.Weaknesses)
		for j := range e.Weaknesses {
			e.Weaknesses[j].Detail = ""
		}
		d.evidence.Accepted[i] = e
	}
	return d
}

func (d reportData) hiddenFindings() map[string]bool {
	out := map[string]bool{}
	for _, f := range d.findings {
		out[f.ID] = f.Restricted
	}
	for n, res := range d.score.Items {
		if d.criteria.Items[n].Confidential {
			for _, id := range res.FindingIDs {
				out[id] = true
			}
		}
	}
	return out
}

// hiddenCases are the test cases that prove a restricted finding. What such a case does and
// what it saw is a way to repeat the attack.
func (d reportData) hiddenCases() map[string]bool {
	hidden, out := d.hiddenFindings(), map[string]bool{}
	for _, f := range d.findings {
		for _, e := range f.Evidence {
			if hidden[f.ID] && e.CaseID != "" {
				out[e.CaseID] = true
			}
		}
	}
	return out
}

// mask keeps the result of a case, which the totals count, and drops what it saw.
func (c CaseResult) mask() CaseResult {
	c.Reason, c.Files = restrictedNote, nil
	return c
}

func (d reportData) hiddenChecklists() map[string]bool {
	out := map[string]bool{}
	for _, i := range d.criteria.Items {
		if i.Confidential {
			for _, ref := range i.Checklists {
				id, _, _ := strings.Cut(ref, "#")
				out[id] = true
			}
		}
	}
	return out
}

// FormData is the only source of what every form shows. It holds no detail that belongs to
// the restricted archive.
func (r *Run) FormData(score ScoreReport, text ReportText) (FormData, error) {
	d, err := r.reportData(score, text)
	if err != nil {
		return nil, err
	}
	return d.restrict().formData(), nil
}

func pct(num, den int) any {
	if den == 0 {
		return nil
	}
	return round(100 * float64(num) / float64(den))
}

func round(v float64) float64 { return float64(int64(v*100+sign(v)*0.5)) / 100 }

func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}

func strs(list []string) string { return strings.Join(list, ", ") }

func rows[T any](list []T, row func(T) FormData) []FormData {
	out := make([]FormData, 0, len(list))
	for _, v := range list {
		out = append(out, row(v))
	}
	return out
}

func (d reportData) formData() FormData {
	s, p := d.state, d.state.Profile
	env := p.Environment
	conclusion := cmp.Or(d.text.Conclusion, d.standardConclusion())
	items, excluded := d.itemRows()
	functions, totals := d.functionRows()
	auto := Automation(d.functions, d.cases, slices.Collect(maps.Values(d.results)))
	automation := FormData{"flows": functions, "cases": d.caseRows(), "provisional": auto.Provisional, "unexplained": strs(auto.Unexplained)}
	for name, v := range map[string]Ratio{"flow_coverage": auto.FlowCoverage, "case_coverage": auto.CaseCoverage, "flow_pass": auto.FlowPass, "case_pass": auto.CasePass} {
		automation[name+"_num"], automation[name+"_den"], automation[name+"_pct"] = v.Num, v.Den, pct(v.Num, v.Den)
	}
	servers := rows(env.Servers, func(v Server) FormData {
		return FormData{"name": v.Name, "count": max(v.Count, 1), "cpu": v.CPU, "ram": v.RAM, "software": v.Software}
	})
	started, ended, client := d.period()
	findings := d.findingRows()
	data := FormData{
		"product": FormData{"name": p.Product.Name, "code": p.Product.Code, "system": p.Product.System, "version": s.TargetVersion, "baseline": s.BaselineVersion,
			"title": strings.TrimSpace(p.Product.Name + " " + s.TargetVersion), "site": cmp.Or(map[string]string{"production": "Môi trường thật"}[p.Product.Site], "Môi trường kiểm thử")},
		"run": FormData{"id": s.RunID, "date": viDate(s.Date), "round": max(s.Round, 1), "change_level": changeLevels[s.ChangeLevel], "started": started, "ended": ended,
			"provisional": d.score.Provisional, "title": strings.TrimSpace(p.Product.Name+" "+s.TargetVersion) + ", đợt " + s.RunID + ", ngày " + viDate(s.Date), "pack": s.PackID},
		"environment":  FormData{"url": env.BaseURL, "network": env.Network, "test_client": client, "servers": servers},
		"documents":    rows(d.dossier.Table, documentRow),
		"items":        items,
		"excluded":     excluded,
		"checklists":   d.checklistRows(),
		"criteria":     d.criterionRows(),
		"metrics":      rows(d.metrics, d.metricRow),
		"functions":    functions,
		"totals":       totals,
		"automation":   automation,
		"cases":        d.caseRows(),
		"pages":        d.pageRows(),
		"load":         d.loadRows(),
		"servers":      d.serverRows(),
		"weaknesses":   d.weaknessRows(false),
		"backup":       d.backup(),
		"evidence":     rows(d.evidence.Accepted, evidenceRow),
		"refused":      rows(d.evidence.Refused, func(e RefusedEvidence) FormData { return FormData{"file": e.File, "reason": refusals[e.Reason]} }),
		"findings":     findings,
		"top_findings": findings[:min(5, len(findings))],
		"fixed":        d.fixedRows(),
		"prior_issues": rows(d.prior, func(i PriorIssue) FormData {
			return FormData{"id": i.ID, "title": i.Title, "case": strs(i.Cases), "status": i.Status, "result": map[string]string{StatusPass: "Đã khắc phục", StatusFail: "Còn tồn tại"}[i.Status], "note": i.Note}
		}),
		"open":            d.openRows(),
		"assumptions":     append(rows(s.Assumptions, func(a string) FormData { _, text, _ := strings.Cut(a, ": "); return FormData{"text": text} }), rows(d.evidence.Assumptions, func(a string) FormData { return FormData{"text": a} })...),
		"recommendations": rows(d.recommendations(), func(t string) FormData { return FormData{"text": t} }),
		"root_causes": rows(d.text.RootCauses, func(h Hypothesis) FormData {
			return FormData{"area": h.Area, "cause": h.Cause, "evidence": h.Evidence, "refuted_by": h.Refuted, "retest": h.Retest}
		}),
		"retest": rows(d.text.Retest, func(t string) FormData { return FormData{"text": t} }),
		"updates": rows(d.text.Updates, func(u DocUpdate) FormData {
			return FormData{"document": u.DocumentType, "section": u.Section, "text": u.Text, "findings": strs(u.FindingIDs)}
		}),
		"verdict":      d.verdict(),
		"verdict_code": d.score.Verdict,
		"count":        d.counts(),
		"text":         FormData{"summary": cmp.Or(d.text.Summary, d.standardConclusion()), "conclusion": conclusion, "recommendations": strings.Join(d.recommendations(), "\n")},
	}
	return data
}

var refusals = map[string]string{
	"other_system": "Của hệ thống khác", "other_major_version": "Của phiên bản chính khác", "too_old": "Quá hạn", "unreadable": "Không đọc được", "unknown_format": "Định dạng không nhận ra",
}

func viDate(iso string) string {
	if t, err := time.Parse("2006-01-02", iso); err == nil {
		return t.Format("02/01/2006")
	}
	return iso
}

func (d reportData) counts() FormData {
	out := FormData{"findings": len(d.findings)}
	for _, s := range severities {
		out[s] = 0
	}
	for _, f := range d.findings {
		if n, ok := out[f.Severity].(int); ok {
			out[f.Severity] = n + 1
		}
	}
	n := map[string]int{}
	for _, i := range d.score.Items {
		n[i.Status]++
	}
	out["items_pass"], out["items_fail"], out["items_open"] = n[StatusPass]+n[StatusInherited], n[StatusFail], n[StatusNeedReview]+n[StatusNotAssessed]
	out["items_total"] = len(d.score.Items) - n[StatusNotApplicable]
	return out
}

// verdict is the conclusion in words. A form shows it alone, so it says itself when it is not final.
func (d reportData) verdict() string {
	if d.score.Provisional {
		return verdictLabels[d.score.Verdict] + " (tạm tính)"
	}
	return verdictLabels[d.score.Verdict]
}

func (d reportData) standardConclusion() string {
	c := d.counts()
	out := fmt.Sprintf("Kết luận: %s. %d/%d hạng mục đạt, %d không đạt, %d chưa đủ căn cứ. Có %d phát hiện, trong đó %d nghiêm trọng và %d cao.",
		verdictLabels[d.score.Verdict], c["items_pass"], c["items_total"], c["items_fail"], c["items_open"], c["findings"], c["critical"], c["high"])
	if d.score.Provisional {
		out += " Kết luận là tạm tính vì còn dùng tiêu chí mặc định."
	}
	return out
}

func (d reportData) recommendations() []string {
	if len(d.text.Recommendations) > 0 {
		return d.text.Recommendations
	}
	var out []string
	for _, f := range d.findings {
		if f.Recommendation != "" && f.Status != "disputed" && !slices.Contains(out, f.Recommendation) {
			out = append(out, f.Recommendation)
		}
		if len(out) == 10 {
			break
		}
	}
	return out
}

func (d reportData) itemRows() (items, excluded []FormData) {
	items, excluded = []FormData{}, []FormData{}
	for n, res := range d.score.Items {
		i := d.criteria.Items[n]
		note := res.Reason
		if len(res.FindingIDs) > 0 && res.Status != StatusPass {
			note = strings.TrimPrefix(note+". Phát hiện: "+shortList(res.FindingIDs), ". ")
		}
		if calm := d.calmNos(i); calm > 0 {
			note = strings.TrimPrefix(fmt.Sprintf("%s. %d câu trả lời \"Không\" mà vẫn đạt, vì câu chỉ yêu cầu tài liệu nêu rõ", note, calm), ". ")
		}
		if i.Confidential && res.Status == StatusFail {
			note = restrictedNote
		}
		row := FormData{"id": i.ID, "name": i.Name, "kind": map[string]string{"document": "Hồ sơ", "execution": "Chạy thật", "supplied": "Dự án nộp"}[i.Kind],
			"required": i.Required, "status": res.Status, "result": statusLabels[res.Status], "note": note, "remark": d.text.Items[i.ID],
			"pass": res.Pass, "fail": res.Fail, "na": res.NA, "open": res.Open, "findings": strs(res.FindingIDs), "missing": strs(res.Missing)}
		if res.Status == StatusNotApplicable {
			excluded = append(excluded, row)
			continue
		}
		items = append(items, row)
	}
	return items, excluded
}

func shortList(ids []string) string {
	const most = 8
	if len(ids) > most {
		return strs(ids[:most]) + fmt.Sprintf(" và %d phát hiện khác", len(ids)-most)
	}
	return strs(ids)
}

// calmNos counts the questions of an item that were answered "no" and still pass.
func (d reportData) calmNos(i AuditItem) int {
	asked := d.questionsOf(i)
	n := 0
	for _, a := range d.answers {
		if a.Status == StatusPass && a.Value == "no" && asked[a.Checklist+"/"+a.Item] {
			n++
		}
	}
	return n
}

func (d reportData) questionsOf(i AuditItem) map[string]bool {
	out := map[string]bool{}
	for _, ref := range i.Checklists {
		list, questions, _ := d.criteria.Questions(ref)
		for _, q := range questions {
			out[list.ID+"/"+q.ID] = true
		}
	}
	return out
}

func (d reportData) checklistRows() []FormData {
	return rows(d.score.Checklists, func(res ItemResult) FormData {
		list := d.criteria.Checklists[res.ID]
		return FormData{"id": res.ID, "name": cmp.Or(list.Name, res.ID), "status": res.Status, "result": statusLabels[res.Status], "note": res.Reason,
			"pass": res.Pass, "fail": res.Fail, "na": res.NA, "open": res.Open, "total": res.Pass + res.Fail + res.NA + res.Open}
	})
}

func (d reportData) criterionRows() []FormData {
	out := []FormData{}
	for n, row := range d.score.Rows {
		k := d.criteria.Criteria[n]
		var score any
		if row.Score != nil {
			score = *row.Score
		}
		out = append(out, FormData{"id": k.ID, "title": k.Title, "pass_when": k.PassWhen, "status": row.Status, "result": statusLabels[row.Status], "note": row.Reason, "score": score,
			"method": map[string]string{"tool": "Công cụ xác định", "reviewed": "Đã soát chéo", "single": "Một người đọc"}[row.Method], "findings": strs(row.FindingIDs)})
	}
	return out
}

func (r MetricRule) String() string {
	var out []string
	lo, hi := "≥ ", "≤ "
	if r.Exclusive {
		lo, hi = "> ", "< "
	}
	if r.Min != nil {
		out = append(out, lo+number(*r.Min))
	}
	if r.Max != nil {
		out = append(out, hi+number(*r.Max))
	}
	return strings.Join(out, " và ")
}

func (d reportData) metricRow(m MetricRow) FormData {
	limit := ""
	if m.Rule != nil {
		limit = m.Rule.String()
	}
	var value any
	if m.Status != StatusNotAssessed {
		value = round(m.Value)
	}
	return FormData{"name": m.Name, "subject": m.Subject, "value": value, "limit": limit, "status": m.Status, "result": statusLabels[m.Status], "note": m.Reason, "source": m.Source}
}

func documentRow(v DocRow) FormData {
	note := v.Reason
	for _, n := range []struct {
		on   bool
		text string
	}{{v.Outdated, "chưa cập nhật phiên bản"}, {v.Duplicate, "có nhiều bản"}, {len(v.SampleText) > 0, "còn chữ mẫu"}, {len(v.MissingSections) > 0, "thiếu mục " + strs(v.MissingSections)}} {
		if n.on {
			note = strings.TrimPrefix(note+"; "+n.text, "; ")
		}
	}
	return FormData{"type": v.Type, "name": v.Name, "path": v.Path, "version": v.Version, "date": v.Date, "approver": v.Approver, "state": v.State, "state_text": stateLabels[v.State], "must_update": v.MustUpdate, "note": note}
}

// functionRows counts the cases of every main function. Cases of no function are counted
// together, so that the totals cover every planned case.
func (d reportData) functionRows() (list []FormData, totals FormData) {
	type tally struct{ pass, fail, na, untested int }
	row := func(name, reqs string, t tally) FormData {
		total := t.pass + t.fail + t.na + t.untested
		status := StatusPass
		switch {
		case t.fail > 0:
			status = StatusFail
		case t.untested > 0 || t.pass == 0:
			status = StatusNotAssessed
		}
		return FormData{"name": name, "requirements": reqs, "pass": t.pass, "fail": t.fail, "na": t.na, "untested": t.untested, "total": total, "status": status, "result": statusLabels[status],
			"tested_pct": pct(t.pass+t.fail, total), "passed_pct": pct(t.pass, total-t.na)}
	}
	add := func(t *tally, c WebCase) {
		switch d.results[c.ID].Status {
		case StatusPass:
			t.pass++
		case StatusFail:
			t.fail++
		default:
			t.untested++
		}
	}
	list = []FormData{}
	var all, rest tally
	for _, f := range d.functions.Functions {
		var t tally
		for _, c := range d.cases {
			if f.has(c) {
				add(&t, c)
			}
		}
		list = append(list, row(f.Name, strs(f.Requirements), t))
	}
	for _, c := range d.cases {
		add(&all, c)
		if !slices.ContainsFunc(d.functions.Functions, func(f MainFunction) bool { return f.has(c) }) {
			add(&rest, c)
		}
	}
	if rest != (tally{}) {
		list = append(list, row("Ca không thuộc chức năng chính", "", rest))
	}
	totals = row("Tổng", "", all)
	return list, totals
}

func (d reportData) caseRows() []FormData {
	return rows(d.cases, func(c WebCase) FormData {
		res := d.results[c.ID]
		status := cmp.Or(res.Status, "NOT_RUN")
		reason := cmp.Or(res.Reason, c.NotAutomatable)
		var fns []string
		for _, f := range d.functions.Functions {
			if f.has(c) {
				fns = append(fns, f.Name)
			}
		}
		if d.masked[c.ID] {
			c.Title, c.Steps, c.Expected = restrictedNote, nil, nil
		}
		return FormData{"id": c.ID, "auto_id": c.AutoID, "title": c.Title, "requirement": c.Requirement, "function": strs(fns), "main": c.Main || len(fns) > 0, "status": status, "result": caseLabels[status], "note": reason,
			"steps": strings.Join(c.Steps, "\n"), "expected": strings.Join(c.Expected, "\n")}
	})
}

// pageMetrics are the measured numbers of a page, in the order of the report.
var pageMetrics = []string{"FCP", "LCP", "SI", "TTFB", "CLS", "INP", "TTI"}

func (d reportData) pageRows() []FormData {
	last := map[string]PageResult{}
	var order []string
	for _, run := range d.runs {
		for _, p := range run.Pages {
			key := p.ID + "\x00" + p.Mode
			if _, ok := last[key]; !ok {
				order = append(order, key)
			}
			last[key] = p
		}
	}
	return rows(order, func(key string) FormData {
		p := last[key]
		row := FormData{"id": p.ID, "mode": map[string]string{"cold": "Lần đầu", "warm": "Đã lưu cache", "flow": "Có thao tác"}[p.Mode], "status": p.Status, "result": caseLabels[p.Status], "note": p.Reason, "samples": len(p.Samples)}
		for _, m := range pageMetrics {
			name := strings.ToLower(m)
			row[name], row[name+"_limit"] = nil, ""
			if v, ok := p.Value[m]; ok {
				row[name] = round(v)
			}
			if l, ok := d.criteria.Thresholds.Page[m]; ok {
				row[name+"_limit"] = "≤ " + number(l.Max)
			}
		}
		return row
	})
}

func (d reportData) loadRows() []FormData {
	var list []TransactionResult
	for _, run := range d.runs {
		list = append(list, run.Transactions...)
	}
	return rows(list, func(t TransactionResult) FormData {
		var limits []string
		l, _ := d.criteria.Thresholds.LoadLimitFor(t.Name, t.Class)
		for _, v := range []struct {
			name string
			v    *float64
		}{{"TB ≤ ", l.AvgMs}, {"P90 ≤ ", l.P90Ms}, {"P95 ≤ ", l.P95Ms}, {"P99 ≤ ", l.P99Ms}, {"TPS ≥ ", l.MinTPS}, {"lỗi % ≤ ", l.MaxErrorPct}} {
			if v.v != nil {
				limits = append(limits, v.name+number(*v.v))
			}
		}
		var level, users, before any
		if t.LevelPct > 0 {
			level = t.LevelPct
		}
		if t.Users > 0 {
			users = t.Users
		}
		if t.Previous != nil {
			before = round(t.Previous.P95Ms)
		}
		return FormData{"name": t.Name, "class": t.Class, "test": t.Test, "level": level, "users": users, "samples": t.Samples, "tps": round(t.TPS), "avg": round(t.AvgMs), "p90": round(t.P90Ms), "p95": round(t.P95Ms), "p99": round(t.P99Ms),
			"error_pct": round(t.ErrorPct), "timeout_pct": round(t.TimeoutPct), "first_byte_p95": round(t.FirstByteP95Ms), "previous_p95": before, "limit": strings.Join(limits, "; "), "status": t.Status, "result": caseLabels[t.Status], "note": t.Reason}
	})
}

// serverMetrics maps the numbers of a server to the columns of the report.
var serverMetrics = []string{"cpu_avg", "cpu_max", "ram_avg", "ram_max", "disk_max", "network_max"}

func (d reportData) serverRows() []FormData {
	by := map[string]FormData{}
	var hosts []string
	for _, m := range d.metrics {
		name, ok := strings.CutPrefix(m.Name, "server.")
		if !ok || m.Status == StatusNotAssessed {
			continue
		}
		row := by[m.Subject]
		if row == nil {
			row = FormData{"host": m.Subject, "status": StatusPass, "note": ""}
			for _, c := range serverMetrics {
				row[c] = nil
			}
			by[m.Subject] = row
			hosts = append(hosts, m.Subject)
		}
		if slices.Contains(serverMetrics, name) {
			row[name] = round(m.Value)
		}
		if at := slices.Index(worstFirst, m.Status); at < slices.Index(worstFirst, row["status"].(string)) {
			row["status"], row["note"] = m.Status, strings.TrimSpace(name+": "+m.Reason)
		}
	}
	return rows(hosts, func(h string) FormData {
		by[h]["result"] = statusLabels[by[h]["status"].(string)]
		return by[h]
	})
}

func (d reportData) weaknessRows(detail bool) []FormData {
	out := []FormData{}
	for _, e := range d.evidence.Accepted {
		for _, w := range e.Weaknesses {
			row := FormData{"name": w.Name, "severity": cmp.Or(severityLabels[w.Severity], w.Severity), "state": cmp.Or(weaknessStates[w.State], w.State), "source": e.File}
			if detail {
				row["detail"] = w.Detail
			}
			out = append(out, row)
		}
	}
	return out
}

func (d reportData) backup() FormData {
	out := FormData{"by": "", "date": "", "method": "", "status": StatusNotAssessed, "result": statusLabels[StatusNotAssessed]}
	for _, e := range d.evidence.Accepted {
		if e.Kind == "backup" {
			out["by"], out["date"], out["method"] = e.By, e.Date, e.File
		}
	}
	for n, i := range d.criteria.Items {
		if slices.Contains(i.Metrics, "backup.") {
			out["status"], out["result"] = d.score.Items[n].Status, statusLabels[d.score.Items[n].Status]
		}
	}
	return out
}

func evidenceRow(e EvidenceFile) FormData {
	return FormData{"file": e.File, "kind": e.Kind, "system": e.System, "version": e.Version, "date": e.Date, "by": e.By}
}

func (d reportData) title(ref string) string {
	for _, k := range d.criteria.Criteria {
		if k.ID == ref {
			return k.Title
		}
	}
	list, item, _ := strings.Cut(ref, "/")
	q, _ := d.criteria.Checklists[list].Item(item)
	return q.Text
}

func (d reportData) findingRows() []FormData {
	before := map[string]bool{}
	if d.previous != nil {
		for _, f := range d.previous.Findings {
			before[cmp.Or(f.Key, findingKey(f))] = true
		}
	}
	return rows(d.findings, func(f Finding) FormData {
		change := ""
		if d.previous != nil {
			change = "Mới"
			if before[f.Key] {
				change = "Còn tồn tại"
			}
		}
		where, quote := "", ""
		var other []string
		for i, e := range f.Evidence {
			if i == 0 {
				where, quote = whereOf(e), e.Quote
				if e.Type == "absence" {
					where = "Không có trong: " + strs(e.Scope)
				}
				continue
			}
			other = append(other, whereOf(e))
		}
		return FormData{"id": f.ID, "criterion": f.Criterion, "title": d.title(f.Criterion), "document": f.DocumentType, "kind": kindLabels[f.Kind], "severity": severityLabels[f.Severity], "severity_code": f.Severity, "statement": f.Statement, "where": where, "quote": quote,
			"other_places": strings.Join(other, "\n"), "recommendation": f.Recommendation, "status": map[string]string{"disputed": "Đang tranh chấp"}[f.Status], "change": change}
	})
}

// fixedRows lists the earlier findings that were not reported again. Two audits of the same
// product quote different places, so that alone fixes nothing: "fixed" needs the old proof to be
// gone, and a criterion that was not assessed this time says nothing.
func (d reportData) fixedRows() []FormData {
	out := []FormData{}
	if d.previous == nil {
		return out
	}
	now := map[string]bool{}
	for _, f := range d.findings {
		now[f.Key] = true
	}
	assessed := map[string]bool{}
	for _, row := range d.score.Rows {
		assessed[row.Criterion] = row.Status == StatusPass || row.Status == StatusFail
	}
	for _, a := range d.answers {
		ref := a.Checklist + "/" + a.Item
		was, seen := assessed[ref]
		assessed[ref] = (was || !seen) && (a.Status == StatusPass || a.Status == StatusFail)
	}
	for _, f := range d.previous.Findings {
		if now[cmp.Or(f.Key, findingKey(f))] || f.Status == "disputed" {
			continue
		}
		state := "Đã khắc phục"
		switch {
		case !assessed[f.Criterion]:
			state = "Chưa kiểm lại"
		case !d.gone[f.ID]:
			state = "Chưa xác nhận đã sửa"
		}
		out = append(out, FormData{"id": f.ID, "statement": f.Statement, "severity": severityLabels[f.Severity], "state": state})
	}
	return out
}

// openRows says what was not checked and why.
func (d reportData) openRows() []FormData {
	out := []FormData{}
	add := func(name, reason string) { out = append(out, FormData{"name": name, "reason": reason}) }
	for n, res := range d.score.Items {
		if res.Status == StatusNotAssessed || res.Status == StatusNeedReview {
			add(d.criteria.Items[n].Name, res.Reason)
		}
	}
	kinds := map[string]string{"web": "Test web", "page": "Đo tải trang", "load": "Bắn tải", "import": "Kết quả nộp"}
	for n, run := range d.runs {
		later := slices.ContainsFunc(d.runs[n+1:], func(next RunResult) bool { return next.Kind == run.Kind && next.Status == "DONE" })
		if run.Status != "DONE" && !later {
			add(cmp.Or(kinds[run.Kind], run.Kind)+" "+run.ID, cmp.Or(run.Reason, run.Status))
		}
	}
	reasons := map[string][]string{}
	for _, c := range d.cases {
		if res := d.results[c.ID]; res.Status != StatusPass && res.Status != StatusFail {
			why := cmp.Or(res.Reason, c.NotAutomatable, caseLabels[cmp.Or(res.Status, "NOT_RUN")])
			reasons[why] = append(reasons[why], c.ID)
		}
	}
	for _, why := range slices.Sorted(maps.Keys(reasons)) {
		add(fmt.Sprintf("%d ca kiểm thử web (%s)", len(reasons[why]), shortCases(reasons[why])), why)
	}
	return out
}

func shortCases(ids []string) string {
	if len(ids) > 5 {
		return strs(ids[:5]) + "…"
	}
	return strs(ids)
}

func (d reportData) period() (started, ended, client string) {
	var a, b time.Time
	for _, run := range d.runs {
		if !run.StartedAt.IsZero() && (a.IsZero() || run.StartedAt.Before(a)) {
			a = run.StartedAt
		}
		if run.EndedAt.After(b) {
			b = run.EndedAt
		}
		if client == "" {
			var parts []string
			for _, tool := range slices.Sorted(maps.Keys(run.ToolVersions)) {
				parts = append(parts, tool+" "+run.ToolVersions[tool])
			}
			client = strs(parts)
		}
	}
	show := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Format("02/01/2006 15:04")
	}
	return show(a), show(b), client
}

// PriorIssue is a defect or incident of an earlier audit that has to be proven fixed.
type PriorIssue struct {
	ID     string   `json:"id"`
	Title  string   `json:"title"`
	Cases  []string `json:"cases,omitempty"`
	Status string   `json:"status"` // PASS when every case that covers it passed
	Note   string   `json:"note,omitempty"`
	File   string   `json:"file"`
	quote  string
}

var priorHeaders = map[string]string{}

func init() {
	for role, words := range map[string]string{
		"id":    "mã|mã lỗi|mã tồn tại|id|issue|key|stt",
		"title": "nội dung|tồn tại|nội dung tồn tại|mô tả|tên|tiêu đề|sự cố|vấn đề|title|description|summary",
		"case":  "ca kiểm thử|ca test|mã ca|mã ca test|test case|testcase|case",
	} {
		for w := range strings.SplitSeq(words, "|") {
			priorHeaders[w] = role
		}
	}
}

// PriorIssues reads history.prior_issues and looks for the case that proves each one fixed.
func (r *Run) PriorIssues() ([]PriorIssue, error) {
	files, err := filepath.Glob(r.path("inputs", "prior-issues", "*"))
	if err != nil || len(files) == 0 {
		return nil, err
	}
	cases, _, err := r.webPlan()
	if err != nil {
		return nil, err
	}
	results, err := r.caseResults()
	if err != nil {
		return nil, err
	}
	var out []PriorIssue
	for _, f := range files {
		doc, err := ReadDocument(f)
		if err != nil {
			return nil, err
		}
		for _, s := range doc.Sections {
			out = append(out, priorTable(path.Join("inputs", "prior-issues", filepath.Base(f)), s.Text)...)
		}
	}
	for i := range out {
		p := &out[i]
		for _, c := range cases {
			if c.Requirement == p.ID && !slices.Contains(p.Cases, c.ID) {
				p.Cases = append(p.Cases, c.ID)
			}
		}
		p.Status = StatusPass
		var open []string
		for _, c := range p.Cases {
			switch results[c].Status {
			case StatusPass:
			case StatusFail:
				p.Status = StatusFail
				p.Note = "ca " + c + " không đạt"
			default:
				open = append(open, c)
			}
		}
		if p.Status == StatusPass && len(open) > 0 {
			p.Status, p.Note = StatusFail, "chưa có kết quả của ca "+strs(open)
		}
		if len(p.Cases) == 0 {
			p.Status, p.Note = StatusFail, "không có ca kiểm thử chứng minh đã khắc phục"
		}
	}
	return out, nil
}

func priorTable(file, text string) []PriorIssue {
	var out []PriorIssue
	columns := map[string]int{}
	for line := range strings.SplitSeq(text, "\n") {
		cells := strings.Split(line, "\t")
		found := map[string]int{}
		for i, c := range cells {
			if role := priorHeaders[normalize(c)]; role != "" {
				if _, ok := found[role]; !ok {
					found[role] = i
				}
			}
		}
		if _, ok := found["title"]; ok && len(found) > 1 {
			columns = found
			continue
		}
		if len(columns) == 0 {
			continue
		}
		at := func(role string) string {
			if i, ok := columns[role]; ok && i < len(cells) {
				return strings.TrimSpace(cells[i])
			}
			return ""
		}
		title := at("title")
		if title == "" {
			continue
		}
		p := PriorIssue{ID: cmp.Or(at("id"), fmt.Sprint(len(out)+1)), Title: title, File: file, quote: title}
		for _, c := range strings.FieldsFunc(at("case"), func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
			p.Cases = append(p.Cases, c)
		}
		out = append(out, p)
	}
	return out
}

// priorFindings turns every earlier issue without proof into a finding of the first
// criterion about changes in the test area.
func (r *Run) priorFindings() ([]Finding, error) {
	at := slices.IndexFunc(r.Criteria.Criteria, func(k Criterion) bool { return k.Area == "test" && k.Stage == "change" })
	if at < 0 {
		return nil, nil
	}
	list, err := r.PriorIssues()
	var out []Finding
	for _, p := range list {
		if p.Status == StatusPass {
			continue
		}
		out = append(out, Finding{ID: toolPrefix + "PRIOR-" + slug(p.ID), Criterion: r.Criteria.Criteria[at].ID, Kind: "missing", Severity: "medium", Status: "confirmed", Revision: 1,
			Statement: fmt.Sprintf("Tồn tại %s (%s): %s", p.ID, p.Title, p.Note), Recommendation: "Bổ sung và chạy ca kiểm thử chứng minh tồn tại " + p.ID + " đã được khắc phục.",
			Evidence: []Evidence{{Type: "document", Document: p.File, Quote: p.quote}}})
	}
	return out, err
}
