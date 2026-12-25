package sdlcaudit

import (
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

func init() { runKinds["load"] = runLoad }

const (
	loadMinutes    = 120 // of all tests together, when the profile gives no limit
	loadMinutesMax = 300 // whatever the profile and the grant say
	busyClientPct  = 80
)

// Replaced in tests.
var (
	errorWindow   = time.Minute // more than half errors for this long ends a test
	loadCPUWindow = 5 * time.Second
	loadNow       = time.Now
)

type LoadOptions struct {
	Grant   *LoadGrant
	Refused string // why there is no grant
	BaseURL string
	Home    string
	Again   bool
}

type loadRunPlan struct {
	LoadPlan
	Levels     []LoadTest          `json:"levels"`
	BaseURL    string              `json:"base_url"`
	JMeter     string              `json:"jmeter"`
	Minutes    int                 `json:"minutes"`
	Grant      *LoadGrant          `json:"grant,omitempty"`
	Refused    map[string]string   `json:"refused"` // test -> why it may not run
	Previous   []TransactionResult `json:"previous,omitempty"`
	DataSHA256 string              `json:"data_sha256,omitempty"`
}

// StartLoad starts the stored plan. One user tries every transaction once; the tests
// themselves need the grant of a member.
func (r *Run) StartLoad(ctx context.Context, o LoadOptions) (RunResult, error) {
	p, host, limit, reason, err := r.loadJob(o, func() (string, string, error) {
		doc, err := Doctor(ctx, DoctorOptions{Home: o.Home})
		if err != nil {
			return "", "", err
		}
		return doc.tool("jmeter").Path, doc.lacks("java", "jmeter"), nil
	})
	if err != nil {
		return RunResult{}, err
	}
	if reason != "" {
		res, err := r.notRun("load", reason, func(res *RunResult) {
			for _, t := range p.Levels {
				res.Transactions = append(res.Transactions, p.notRun(t, reason)...)
			}
		})
		if err != nil {
			return res, err
		}
		return res, r.loadMetrics(res.ID, res.Transactions)
	}
	return r.background("load", p, host, o.Again, limit)
}

// loadJob decides what may run. reason says why nothing runs at all.
func (r *Run) loadJob(o LoadOptions, tool func() (path, missing string, err error)) (p loadRunPlan, host string, limit time.Duration, reason string, err error) {
	if err = readJSON(r.path("plans", loadFile), &p.LoadPlan); errors.Is(err, fs.ErrNotExist) {
		err = errors.New("store the plan first with `delegora audit load build`")
	}
	if err != nil {
		return
	}
	p.Levels = ExpandLevels(p.LoadPlan, r.Criteria.Thresholds, p.situation())
	base, _, reason := r.target(o.BaseURL)
	if reason == "" && r.State.Profile.Product.Site == "production" {
		reason = "môi trường thật: không bắn tải"
	}
	if reason == "" {
		p.JMeter, reason, err = tool()
	}
	if reason != "" || err != nil {
		return p, "", 0, reason, err
	}
	p.BaseURL, p.Grant, host = base.String(), o.Grant, hostPort(base)
	p.Minutes = min(cmp.Or(r.State.Profile.Load.MaxTotalMinutes, loadMinutes), loadMinutesMax)
	p.Refused = map[string]string{}
	for _, t := range p.Levels {
		why := p.refuse(t, host, time.Duration(p.Minutes)*time.Minute)
		if why != "" && p.Grant == nil {
			why = cmp.Or(o.Refused, why)
		}
		if why != "" {
			p.Refused[t.ID()] = why
		}
	}
	if p.Grant != nil {
		p.Minutes = min(p.Minutes, p.Grant.MaxMinutes)
	}
	limit = time.Duration(p.Minutes) * time.Minute
	if p.Grant != nil {
		if left, err := p.Grant.left(loadNow()); err == nil {
			limit = min(limit, left)
		}
	}
	if p.DataFile != "" {
		raw, err := os.ReadFile(r.path("plans", p.DataFile))
		if err != nil {
			return p, host, limit, "", err
		}
		p.DataSHA256 = sha(raw)
	}
	p.Previous, err = r.previousLoad()
	return p, host, limit, "", err
}

// refuse returns why a test may not run now, with left of the time for all tests.
func (p loadRunPlan) refuse(t LoadTest, host string, left time.Duration) string {
	if t.Kind == "smoke" {
		return ""
	}
	if t.duration() > loadMinutesMax*time.Minute || t.duration() > time.Duration(p.Minutes)*time.Minute {
		return fmt.Sprintf("bài cần %s phút, một đợt audit chạy tối đa %d phút", number(round(t.duration().Minutes())), p.Minutes)
	}
	if p.Grant == nil {
		return errNoGrant.Error()
	}
	if err := p.Grant.Allows(host, t, loadNow()); err != nil {
		return err.Error()
	}
	if t.duration() > left {
		return fmt.Sprintf("bài cần %s phút, thời gian của cả đợt chỉ còn %s phút", number(round(t.duration().Minutes())), number(round(left.Minutes())))
	}
	return ""
}

func (p loadRunPlan) notRun(t LoadTest, reason string) []TransactionResult {
	var out []TransactionResult
	for _, tr := range p.Transactions {
		out = append(out, TransactionResult{Name: tr.Name, Class: tr.Class, Test: t.ID(), LevelPct: t.LevelPct, Users: t.Users, Status: CaseNotRun, Reason: reason})
	}
	return out
}

// previousLoad reads the JMeter results of the last release that came with the profile.
func (r *Run) previousLoad() ([]TransactionResult, error) {
	var out []TransactionResult
	root := r.path("inputs", "perf-baseline")
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !e.Type().IsRegular() || !hasExt(p, ".jtl", ".csv") {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		if list, err := ReadJTL(f); err == nil {
			out = append(out, list...)
		}
		return nil
	})
	return out, err
}

func runLoad(ctx context.Context, j *Job) error {
	var p loadRunPlan
	if err := json.Unmarshal(j.Spec.Plan, &p); err != nil {
		return err
	}
	return j.load(ctx, p)
}

func (j *Job) load(ctx context.Context, p loadRunPlan) error {
	base, err := url.Parse(p.BaseURL)
	if err != nil {
		return err
	}
	private, err := os.MkdirTemp("", "audit-load-") // the password of the test account
	if err != nil {
		return err
	}
	defer os.RemoveAll(private)
	if err := os.MkdirAll(filepath.Join(j.Dir, "files"), 0o755); err != nil {
		return err
	}
	res := j.Result
	res.ToolVersions = map[string]string{"jmeter": jmeterVersion}
	res.Conditions = map[string]string{"base_url": p.BaseURL}
	if p.Grant != nil {
		res.Conditions["authorization"] = "comment:" + p.Grant.CommentID
	} else {
		res.Conditions["authorization_template"] = GrantTemplate
	}
	defer func() { _, _ = j.scrub() }()

	smoke := ExpandLevels(LoadPlan{Tests: []LoadTest{{Kind: "smoke", ThinkTimeMs: 100}}}, Thresholds{}, LoadSituation{})[0]
	// The trial is the tool's own, whatever smoke test the plan asks for: with long pauses it
	// would not reach every transaction.
	tests := append([]LoadTest{smoke}, slices.DeleteFunc(slices.Clone(p.Levels), func(t LoadTest) bool { return t.Kind == "smoke" })...)
	for _, t := range tests { // so that a project can run every script itself
		raw, err := BuildJMX(p.LoadPlan, t, base)
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(j.Dir, "files", t.ID()+".jmx"), raw); err != nil {
			return err
		}
	}
	start := loadNow()
	tried, _, err := j.loadTest(ctx, p, smoke, base, private)
	if err != nil {
		return err
	}
	broken := smokeProblems(p, tried)
	res.Conditions["smoke"] = cmp.Or(broken, "đạt")
	limits := j.Run.Criteria.Thresholds
	done := func(err error) error {
		return errors.Join(err, j.Run.loadMetrics(res.ID, res.Transactions))
	}
	stepsOver, busy := false, 0.0
	for i, t := range p.Levels {
		if t.Kind == "smoke" || t.Kind == "step" && stepsOver {
			continue
		}
		why := p.refuse(t, hostPort(base), time.Duration(p.Minutes)*time.Minute-loadNow().Sub(start))
		if why != "" { // the reason known when the run was started says more
			why = cmp.Or(p.Refused[t.ID()], why)
		} else if broken != "" {
			why = "lượt chạy thử 1 người dùng không đạt: " + broken
		}
		if why != "" {
			res.Transactions = append(res.Transactions, p.notRun(t, fmt.Sprintf("%s; script: files/%s.jmx, chạy bằng: jmeter -n -t %[2]s.jmx -l %[2]s.jtl", why, t.ID()))...)
			continue
		}
		list, m, err := j.loadTest(ctx, p, t, base, private)
		if err != nil {
			return done(err)
		}
		list = p.complete(list, t)
		list = JudgeLoad(list, comparable(p.Previous, t.Users), limits)
		if m.stopped {
			for i := range list {
				if list[i].Samples > 0 {
					list[i].Status, list[i].Reason = StatusFail, strings.TrimSuffix("dừng sớm vì hơn nửa số yêu cầu lỗi; "+list[i].Reason, "; ")
				}
			}
		}
		if t.Kind == "step" {
			stepsOver = j.stepResult(t, list)
		}
		if t.Kind == "stress" || t.Kind == "spike" || t.Kind == "step" && i > 0 && p.Levels[i-1].Kind == "step" {
			for i := range list {
				if list[i].Status == StatusFail { // it shows where the product ends, not that it is too slow
					list[i].Status, list[i].Reason = StatusNeedReview, fmt.Sprintf("ở mức thăm dò %d người dùng: %s", t.Users, list[i].Reason)
				}
			}
		}
		if busy = max(busy, m.cpu); m.cpu > busyClientPct {
			unsure(list, fmt.Sprintf("máy bắn tải dùng %.0f%% CPU nên có thể nghẽn ở phía đo", m.cpu))
		}
		res.ClientCPUPct = round(busy)
		res.Transactions = append(res.Transactions, list...)
	}
	return done(nil)
}

// stepResult notes how far the product came and reports whether to stop.
func (j *Job) stepResult(t LoadTest, list []TransactionResult) (failed bool) {
	passed := true
	for _, r := range list {
		failed = failed || r.Status == StatusFail
		passed = passed && r.Status == StatusPass
	}
	switch {
	case failed:
		j.Result.Conditions["first_failing_users"] = strconv.Itoa(t.Users)
	case passed:
		j.Result.Conditions["last_passing_users"] = strconv.Itoa(t.Users)
	}
	return failed
}

// complete gives the results of a test its level and adds the transactions without samples.
func (p loadRunPlan) complete(list []TransactionResult, t LoadTest) []TransactionResult {
	out := p.notRun(t, "")
	for i := range out {
		for _, r := range list {
			if r.Name == out[i].Name {
				r.Class, r.Test, r.LevelPct, r.Users = out[i].Class, out[i].Test, t.LevelPct, t.Users
				out[i] = r
			}
		}
	}
	return out
}

// comparable leaves out results that were measured with a different number of users.
func comparable(prev []TransactionResult, users int) []TransactionResult {
	var out []TransactionResult
	for _, r := range prev {
		if r.Users == 0 || max(r.Users-users, users-r.Users)*10 <= users {
			out = append(out, r)
		}
	}
	return out
}

func smokeProblems(p loadRunPlan, list []TransactionResult) string {
	var bad []string
	for _, r := range p.complete(list, LoadTest{}) {
		if r.Samples == 0 {
			bad = append(bad, r.Name+": không có mẫu nào")
		} else if r.ErrorPct+r.TimeoutPct > 0 {
			bad = append(bad, r.Name+": "+cmp.Or(r.Reason, "lỗi"))
		}
	}
	return strings.Join(bad, "; ")
}

type loadMeasure struct {
	cpu     float64 // of this machine, average
	stopped bool    // because most requests failed
}

const mostlyErrors = stopped("mostly errors")

// loadTest runs one test and returns its results without a conclusion.
func (j *Job) loadTest(ctx context.Context, p loadRunPlan, t LoadTest, base *url.URL, private string) ([]TransactionResult, loadMeasure, error) {
	var m loadMeasure
	file := func(ext string) string { return filepath.Join(j.Dir, "files", t.ID()+ext) }
	props := filepath.Join(private, "run.properties")
	if err := os.WriteFile(props, []byte(j.loadProperties(p, base)), 0o600); err != nil {
		return nil, m, err
	}
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	ended := make(chan float64)
	go func() { ended <- averageCPU(ctx) }()
	go watchErrors(ctx, file(".jtl"), errorWindow, func() { stop(mostlyErrors) })
	err := j.exec(ctx, []string{p.JMeter, "-n", "-t", file(".jmx"), "-l", file(".jtl"), "-j", file(".log"), "-q", props}, nil, nil, nil)
	cause := context.Cause(ctx)
	stop(nil)
	m.cpu = <-ended
	m.stopped = errors.Is(cause, mostlyErrors)
	if cause != nil && !m.stopped {
		return nil, m, cause
	}
	f, openErr := os.Open(file(".jtl"))
	if openErr != nil {
		if err != nil {
			return nil, m, fmt.Errorf("JMeter: %w; see %s", err, outputFile)
		}
		return nil, m, openErr
	}
	defer f.Close()
	list, err := ReadJTL(f)
	if errors.Is(err, errNoSamples) {
		err = nil
	}
	return list, m, err
}

func averageCPU(ctx context.Context) float64 {
	sum, n := 0.0, 0.0
	for ctx.Err() == nil {
		v, err := hostCPU(ctx, loadCPUWindow)
		if err != nil {
			break
		}
		sum, n = sum+v, n+1
	}
	return sum / max(1, n)
}

// loadProperties hands the values of a run to JMeter in a private file, because everyone on
// the machine can read a command line.
func (j *Job) loadProperties(p loadRunPlan, base *url.URL) string {
	var b strings.Builder
	set := func(name, value string) { b.WriteString(name + "=" + propertyValue(value) + "\n") }
	set(propScheme, base.Scheme)
	set(propHost, base.Hostname())
	set(propPort, base.Port())
	if p.DataFile != "" {
		if data, err := filepath.Abs(j.Run.path("plans", p.DataFile)); err == nil {
			set(propData, data)
		}
	}
	login := j.Run.State.Profile.Environment.Login
	for name, value := range map[string]string{propUser: os.Getenv(login.UserEnv), propPassword: os.Getenv(login.PasswordEnv)} {
		set(name, value)
		quoted, _ := json.Marshal(value)
		set(name+inJSON, string(quoted[1:len(quoted)-1]))
		set(name+inForm, url.QueryEscape(value))
	}
	for name, value := range map[string]string{"output_format": "csv", "timestamp_format": "ms", "default_delimiter": ",", "print_field_names": "true", "autoflush": "true",
		"assertion_results_failure_message": "false", "response_code": "true", "response_message": "true", "successful": "true", "label": "true", "time": "true", "latency": "true", "thread_counts": "true"} {
		set("jmeter.save.saveservice."+name, value)
	}
	return b.String()
}

// propertyValue writes a value for a Java properties file.
func propertyValue(s string) string {
	var b strings.Builder
	for i, c := range s {
		switch {
		case c == '\\':
			b.WriteString(`\\`)
		case c == ' ' && i == 0:
			b.WriteString(`\ `)
		case c < ' ' || c > '~':
			for _, u := range utf16.Encode([]rune{c}) {
				fmt.Fprintf(&b, `\u%04x`, u)
			}
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// watchErrors calls stop when more than half of the new samples failed for a whole window.
func watchErrors(ctx context.Context, file string, window time.Duration, stop func()) {
	var at int64
	var bad time.Duration
	tick := window / 6
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(tick):
		}
		all, failed, next := newSamples(file, at)
		at = next
		switch {
		case all == 0: // nothing answered in this time; that alone decides nothing
			if bad > 0 {
				bad += tick
			}
		case 2*failed > all:
			bad += tick
		default:
			bad = 0
		}
		if bad >= window {
			stop()
			return
		}
	}
}

func newSamples(file string, at int64) (all, failed int, next int64) {
	f, err := os.Open(file)
	if err != nil {
		return 0, 0, at
	}
	defer f.Close()
	if _, err := f.Seek(at, io.SeekStart); err != nil {
		return 0, 0, at
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return 0, 0, at
	}
	end := strings.LastIndexByte(string(raw), '\n') + 1
	in := csv.NewReader(strings.NewReader(string(raw[:end])))
	in.FieldsPerRecord, in.LazyQuotes, in.ReuseRecord = -1, true, true
	for {
		rec, err := in.Read()
		if errors.Is(err, io.EOF) {
			return all, failed, at + int64(end)
		}
		if err != nil || len(rec) < 8 || rec[7] != "true" && rec[7] != "false" {
			continue
		}
		all++
		if rec[7] == "false" {
			failed++
		}
	}
}
