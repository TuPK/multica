package sdlcaudit

import (
	"bytes"
	"cmp"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ImportResults takes over results the project measured itself. The format is found by
// looking into the file: JUnit XML, Playwright JSON, JMeter CSV or Lighthouse JSON.
func ImportResults(r *Run, path string) (RunResult, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return RunResult{}, err
	}
	res := RunResult{Kind: "import", Status: RunDone, Conditions: map[string]string{"file": filepath.Base(path), "measured_by": "project", "file_sha256": fileSum(raw)}}
	if err := r.readResults(&res, raw); err != nil {
		return RunResult{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	id, dir, err := r.newRunDir("import")
	if err != nil {
		return RunResult{}, err
	}
	res.ID = id
	if res.StartedAt.IsZero() {
		res.StartedAt = time.Now().UTC()
		res.EndedAt = res.StartedAt
	}
	if err := writeFile(filepath.Join(dir, "source"+strings.ToLower(filepath.Ext(path))), raw); err != nil {
		return RunResult{}, err
	}
	if len(res.Transactions) > 0 {
		if err := r.loadMetrics(id, res.Transactions); err != nil {
			return RunResult{}, err
		}
	}
	return res, writeJSON(filepath.Join(dir, runFile), res)
}

func (r *Run) readResults(res *RunResult, raw []byte) error {
	cases, _, err := r.webPlan()
	if err != nil {
		return err
	}
	text := bytes.TrimPrefix(bytes.TrimSpace(raw), []byte("\ufeff"))
	switch {
	case bytes.HasPrefix(text, []byte("<")):
		res.Conditions["format"] = "junit"
		res.Cases, err = readJUnit(text, cases)
	case bytes.HasPrefix(text, []byte("{")):
		var probe struct {
			Lighthouse string            `json:"lighthouseVersion"`
			Suites     []json.RawMessage `json:"suites"`
			Audits     map[string]struct {
				Value *float64 `json:"numericValue"`
			} `json:"audits"`
			URL      string `json:"finalDisplayedUrl"`
			FinalURL string `json:"finalUrl"`
		}
		if err := json.Unmarshal(text, &probe); err != nil {
			return err
		}
		switch {
		case probe.Lighthouse != "":
			res.Conditions["format"], res.ToolVersions = "lighthouse", map[string]string{"lighthouse": probe.Lighthouse}
			p := PageResult{ID: cmp.Or(probe.URL, probe.FinalURL), Mode: "cold", Samples: []map[string]float64{{}}}
			for name, id := range map[string]string{"FCP": "first-contentful-paint", "LCP": "largest-contentful-paint", "SI": "speed-index", "CLS": "cumulative-layout-shift", "TTI": "interactive", "TTFB": "server-response-time"} {
				if v := probe.Audits[id].Value; v != nil {
					p.Samples[0][name] = *v
				}
			}
			p.Reason = "dự án chỉ nộp 1 lần đo, cần ít nhất 3"
			res.Pages = []PageResult{JudgePage(p, PageCase{Mode: "cold"}, r.Criteria.Thresholds)}
		case probe.Suites != nil:
			res.Conditions["format"] = "playwright"
			res.Cases, err = readPlaywrightOf(text, cases)
		default:
			return errors.New("unknown JSON; expected a Playwright or Lighthouse report")
		}
	case bytes.Contains(text[:min(len(text), 2000)], []byte("elapsed")) && bytes.Contains(text[:min(len(text), 2000)], []byte("timeStamp")):
		res.Conditions["format"] = "jtl"
		var list []TransactionResult
		var during window
		if list, during, err = readJTL(bytes.NewReader(text)); err == nil {
			res.StartedAt, res.EndedAt = during.from, during.to
			r.classify(list)
			res.Transactions = JudgeLoad(list, nil, r.Criteria.Thresholds)
		}
	default:
		return errors.New("unknown format; expected JUnit XML, Playwright JSON, JMeter CSV or Lighthouse JSON")
	}
	return err
}

// classify gives the transactions of a foreign file the classes of the load plan.
func (r *Run) classify(list []TransactionResult) {
	var p LoadPlan
	if readJSON(r.path("plans", loadFile), &p) != nil {
		return
	}
	for i := range list {
		for _, t := range p.Transactions {
			if t.Name == list[i].Name {
				list[i].Class = t.Class
			}
		}
	}
}

// readPlaywrightOf reads a report of the project's own scripts. Titles without a case keep
// their title as id.
func readPlaywrightOf(raw []byte, cases []WebCase) ([]CaseResult, error) {
	var rep playReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		return nil, err
	}
	var named []WebCase
	rep.each(func(s playSpec) {
		i := caseOf(cases, s.Title)
		c := WebCase{ID: s.Title, AutoID: s.Title}
		if i >= 0 {
			c = cases[i]
		}
		if !slices.ContainsFunc(named, func(o WebCase) bool { return o.ID == c.ID }) {
			named = append(named, c)
		}
	})
	return parseSpecs(rep, named, func(title string) int {
		if i := caseOf(named, title); i >= 0 {
			return i
		}
		return slices.IndexFunc(named, func(c WebCase) bool { return c.ID == title })
	})
}

type junitCase struct {
	Name    string    `xml:"name,attr"`
	Class   string    `xml:"classname,attr"`
	Failure *junitWhy `xml:"failure"`
	Error   *junitWhy `xml:"error"`
	Skipped *junitWhy `xml:"skipped"`
}

type junitWhy struct {
	Message string `xml:"message,attr"`
	Text    string `xml:",chardata"`
}

func (w *junitWhy) say() string {
	return clip(strings.Join(strings.Fields(cmp.Or(w.Message, w.Text)), " "), 400)
}

type junitSuite struct {
	XMLName xml.Name
	Cases   []junitCase  `xml:"testcase"`
	Suites  []junitSuite `xml:"testsuite"`
}

// readJUnit keeps a wrong result (failure) apart from a test that broke (error).
func readJUnit(raw []byte, cases []WebCase) ([]CaseResult, error) {
	var root junitSuite
	if err := xml.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	if n := root.XMLName.Local; n != "testsuite" && n != "testsuites" {
		return nil, fmt.Errorf("unknown XML <%s>; expected a JUnit report", n)
	}
	out := []CaseResult{}
	var walk func(junitSuite)
	walk = func(s junitSuite) {
		for _, c := range s.Cases {
			res := CaseResult{ID: strings.TrimPrefix(c.Class+"."+c.Name, "."), Status: CasePass, Attempts: 1}
			if i := caseOf(cases, c.Name); i >= 0 {
				res.ID = cases[i].ID
			}
			switch {
			case c.Failure != nil:
				res.Status, res.Reason = CaseFail, c.Failure.say()
			case c.Error != nil:
				res.Status, res.Reason = CaseBlocked, c.Error.say()
			case c.Skipped != nil:
				res.Status, res.Reason, res.Attempts = CaseNotRun, cmp.Or(c.Skipped.say(), "bộ test bỏ qua ca này"), 0
			}
			i := slices.IndexFunc(out, func(o CaseResult) bool { return o.ID == res.ID })
			if i < 0 {
				out = append(out, res)
			} else if slices.Index(caseRank, res.Status) < slices.Index(caseRank, out[i].Status) {
				out[i] = res
			}
		}
		for _, k := range s.Suites {
			walk(k)
		}
	}
	walk(root)
	if len(out) == 0 {
		return nil, errors.New("the report has no test cases")
	}
	return out, nil
}

// loadMetrics stores how many transactions missed their limits.
func (r *Run) loadMetrics(id string, list []TransactionResult) error {
	failed, open := 0, 0
	for _, t := range list {
		switch t.Status {
		case StatusFail:
			failed++
		case StatusPass:
		default:
			open++
		}
	}
	m := Metric{Name: "load.failed_transactions", Source: "run:" + id, Value: float64(failed), At: time.Now().UTC()}
	if failed == 0 && open > 0 {
		m.Unsure = fmt.Sprintf("%d giao dịch chưa kết luận được", open)
	}
	return r.writeMetrics(m.Source, []Metric{m})
}
