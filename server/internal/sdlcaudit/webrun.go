package sdlcaudit

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/TuPK/multica/server/internal/daemon/processtree"
)

func init() { runKinds["web"] = runWeb }

// Results of a test case.
const (
	CasePass    = StatusPass
	CaseFail    = StatusFail
	CaseFlaky   = "FLAKY"
	CaseBlocked = "BLOCKED"
	CaseNotRun  = "NOT_RUN"
)

type WebOptions struct {
	Scripts     string // the folder with the scripts of the agent
	BaseURL     string // instead of the address in the profile
	Home        string
	Again       bool // even when the same scripts already ran
	MaxDuration time.Duration
}

// webPlanJob is what the supervisor needs to do a web run. It holds no secret.
type webPlanJob struct {
	BaseURL string            `json:"base_url"`
	Hosts   []string          `json:"hosts"`
	Browser string            `json:"browser"`
	Node    string            `json:"node"`
	Scripts map[string]string `json:"scripts"`
	Cases   []WebCase         `json:"cases"`
	Skipped []CaseResult      `json:"skipped"`
}

// toolJob is the file the scripts in tools/ read.
type toolJob struct {
	BaseURL     string   `json:"baseURL"`
	Hosts       []string `json:"hosts"`
	Browser     string   `json:"browser"`
	UserEnv     string   `json:"userEnv,omitempty"`
	PasswordEnv string   `json:"passwordEnv,omitempty"`
	Login       string   `json:"login,omitempty"` // a script of the agent that signs in
	Out         string   `json:"out"`
	Report      string   `json:"report,omitempty"`
	Session     string   `json:"session"`
	Titles      []string `json:"titles,omitempty"`
	List        bool     `json:"list,omitempty"`
	Plan        any      `json:"plan,omitempty"`
}

// holdBack says why a case may not run in this environment, or "".
func (r *Run) holdBack(c WebCase) string {
	p := r.State.Profile
	switch {
	case p.Product.Site == "production" && (c.Mutates || c.Destructive):
		return "môi trường thật: chỉ chạy ca đọc"
	case c.Destructive && !p.Environment.Disposable:
		return "ca phá hủy dữ liệu hoặc gửi ra ngoài; hồ sơ chưa ghi environment.disposable: true"
	case c.AutoID == "" && c.NotAutomatable != "":
		return "không tự động hóa được: " + c.NotAutomatable
	case c.AutoID == "":
		return "chưa có script"
	}
	return ""
}

func skipAll(cases []WebCase, reason string) func(*RunResult) {
	return func(res *RunResult) {
		for _, c := range cases {
			res.Cases = append(res.Cases, CaseResult{ID: c.ID, Status: CaseNotRun, Reason: reason})
		}
	}
}

// StartWeb starts the web cases in the background. A missing condition is a stored result
// NOT_RUN and not an error; a script that cannot work is an error.
func (r *Run) StartWeb(ctx context.Context, o WebOptions) (RunResult, error) {
	cases, _, err := r.webPlan()
	if err != nil {
		return RunResult{}, err
	}
	if len(cases) == 0 {
		return RunResult{}, errors.New("store the cases first with `delegora audit web check`")
	}
	base, hosts, reason := r.target(o.BaseURL)
	if reason != "" {
		return r.notRun("web", reason, skipAll(cases, reason))
	}
	doc, err := Doctor(ctx, DoctorOptions{Home: o.Home})
	if err != nil {
		return RunResult{}, err
	}
	if reason := doc.lacks("node", "packages", "browser"); reason != "" {
		return r.notRun("web", reason, skipAll(cases, reason))
	}
	plan := webPlanJob{BaseURL: base.String(), Hosts: hosts, Browser: doc.tool("browser").Path, Node: doc.tool("node").Path}
	if plan.Scripts, err = readScripts(o.Scripts, hosts); err != nil {
		return RunResult{}, err
	}
	titles, err := r.listTests(ctx, o.Home, plan)
	if err != nil {
		return RunResult{}, err
	}
	if err := linkScripts(cases, titles); err != nil {
		return RunResult{}, err
	}
	if err := writeJSON(r.path("plans", webCasesFile), cases); err != nil {
		return RunResult{}, err
	}
	for _, c := range cases {
		if why := r.holdBack(c); why != "" {
			plan.Skipped = append(plan.Skipped, CaseResult{ID: c.ID, Status: CaseNotRun, Reason: why})
			continue
		}
		plan.Cases = append(plan.Cases, c)
	}
	if len(plan.Cases) == 0 {
		return r.notRun("web", "không có ca nào chạy được trong môi trường này", func(res *RunResult) { res.Cases = plan.Skipped })
	}
	return r.background("web", plan, hostPort(base), o.Again, cmp.Or(o.MaxDuration, 45*time.Minute))
}

// background starts a run of a kind with its plan.
func (r *Run) background(kind string, plan any, host string, again bool, limit time.Duration) (RunResult, error) {
	raw, err := json.Marshal(plan)
	if err != nil {
		return RunResult{}, err
	}
	id, err := StartRun(r, RunSpec{Kind: kind, Plan: raw, PlanSHA256: sha(raw, []byte(filepath.Base(toolsDir("")))), Host: host, Again: again, MaxDuration: limit})
	if err != nil {
		return RunResult{}, err
	}
	return RunStatus(r, id)
}

var (
	scriptImport = regexp.MustCompile(`(?:\bfrom\s*|\bimport\s*\(?\s*|\brequire\s*\(\s*)["'` + "`" + `]([^"'` + "`" + `]+)["'` + "`" + `]`)
	scriptURL    = regexp.MustCompile(`\b(?:https?|wss?)://[^\s"'` + "`" + `<>)$]+`)
	specFileName = regexp.MustCompile(`\.(spec|test)\.[cm]?[jt]s$`)
)

// readScripts reads the scripts and refuses what a test has no use for: other modules, such
// as the ones that start programs, and other hosts.
func readScripts(dir string, hosts []string) (map[string]string, error) {
	out := map[string]string{}
	specs := 0
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() || !hasExt(p, ".js", ".mjs", ".cjs", ".ts", ".mts", ".cts", ".json", ".txt", ".csv", ".png", ".jpg", ".pdf") {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[rel] = string(raw)
		if !hasExt(p, ".js", ".mjs", ".cjs", ".ts", ".mts", ".cts") {
			return nil
		}
		if err := checkScript(rel, out[rel], hosts); err != nil {
			return err
		}
		if specFileName.MatchString(rel) {
			specs++
			if !strings.Contains(out[rel], "expect") {
				return fmt.Errorf("%s compares nothing with an expected result; use expect", rel)
			}
		}
		return nil
	})
	if err == nil && specs == 0 {
		err = fmt.Errorf("%s has no script named *.spec.mjs", dir)
	}
	return out, err
}

func checkScript(name, text string, hosts []string) error {
	for _, m := range scriptImport.FindAllStringSubmatch(text, -1) {
		if m[1] != "audit-web" && !strings.HasPrefix(m[1], "./") && !strings.HasPrefix(m[1], "../") {
			return fmt.Errorf("%s imports %q; a script may import only \"audit-web\" and its own files", name, m[1])
		}
	}
	for _, m := range scriptURL.FindAllString(text, -1) {
		if u, err := url.Parse(m); err != nil || !slices.Contains(hosts, strings.ToLower(u.Host)) {
			return fmt.Errorf("%s calls %s, which is not an allowed host; use a path such as page.goto(\"/orders\")", name, m)
		}
	}
	return nil
}

// linkScripts finds the case each script runs by the start of its title.
func linkScripts(cases []WebCase, titles []string) error {
	seen := map[int]bool{}
	for _, t := range titles {
		i := caseOf(cases, t)
		if i < 0 {
			return fmt.Errorf("script %q names no case; its title must start with the id of a case, for example \"%s: …\"", t, cases[0].ID)
		}
		seen[i] = true
	}
	for i := range cases {
		switch {
		case seen[i]:
			cases[i].AutoID = cmp.Or(cases[i].AutoID, cases[i].ID)
		case cases[i].AutoID != "" && cases[i].AutoID != cases[i].ID:
			return fmt.Errorf("case %s names script %s and no script has that title", cases[i].ID, cases[i].AutoID)
		default:
			cases[i].AutoID = ""
		}
	}
	return nil
}

func caseOf(cases []WebCase, title string) int {
	id, _, ok := strings.Cut(title, ":")
	if id = strings.TrimSpace(id); !ok || id == "" {
		return -1
	}
	return slices.IndexFunc(cases, func(c WebCase) bool { return cmp.Or(c.AutoID, c.ID) == id })
}

// workspace is a private folder below the installed packages, so that the scripts find
// them. It holds the session of the test account and is removed after the run.
func workspace(home string, files map[string]string) (string, error) {
	tools := toolsDir(home)
	from, err := scripts(tools)
	if err != nil {
		return "", err
	}
	root := filepath.Join(tools, "work")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	if old, err := os.ReadDir(root); err == nil {
		for _, e := range old { // left by a supervisor that was killed
			if st, err := e.Info(); err == nil && time.Since(st.ModTime()) > 24*time.Hour {
				_ = os.RemoveAll(filepath.Join(root, e.Name()))
			}
		}
	}
	dir, err := os.MkdirTemp(root, "run-")
	if err != nil {
		return "", err
	}
	mods, err := os.ReadDir(from)
	if err != nil {
		return dir, err
	}
	pkg := filepath.Join(dir, "node_modules", "audit-web")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		return dir, err
	}
	for _, m := range mods {
		if err := copyAll(filepath.Join(from, m.Name()), filepath.Join(pkg, m.Name())); err != nil {
			return dir, err
		}
	}
	all := map[string]string{
		"node_modules/audit-web/package.json": `{"name":"audit-web","type":"module","exports":{".":"./audit-web-fixture.mjs","./*":"./*"}}`,
		"package.json":                        `{"private":true,"type":"module"}`,
	}
	for name, text := range files {
		all["scripts/"+name] = text
	}
	for name, text := range all {
		if err := writeFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(text)); err != nil {
			return dir, err
		}
	}
	return dir, nil
}

// playwright gives the command of one Playwright call in a workspace.
func (r *Run) playwright(home, work string, p webPlanJob, j toolJob, args ...string) (command, env []string, err error) {
	j.BaseURL, j.Hosts, j.Browser = p.BaseURL, p.Hosts, p.Browser
	r.fillLogin(&j, work, p.Scripts)
	file := filepath.Join(work, "job.json")
	if err := writeJSON(file, j); err != nil {
		return nil, nil, err
	}
	config := filepath.Join(work, "playwright.config.mjs")
	if err := writeFile(config, []byte(`export { default } from "audit-web/audit-web.config.mjs";`)); err != nil {
		return nil, nil, err
	}
	cli := filepath.Join(toolsDir(home), "node_modules", "@playwright", "test", "cli.js")
	return append([]string{p.Node, cli, "test", "--config", config}, args...), []string{"AUDIT_JOB=" + file, "CI=1", "NO_COLOR=1", "FORCE_COLOR=0"}, nil
}

func (r *Run) fillLogin(j *toolJob, work string, files map[string]string) {
	l := r.State.Profile.Environment.Login
	j.UserEnv, j.PasswordEnv, j.Session = l.UserEnv, l.PasswordEnv, filepath.Join(work, "session.json")
	if _, ok := files["login.mjs"]; ok {
		j.Login = (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(filepath.Join(work, "scripts", "login.mjs")), "/")}).String()
	}
}

func (r *Run) listTests(ctx context.Context, home string, p webPlanJob) ([]string, error) {
	work, err := workspace(home, p.Scripts)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	report := filepath.Join(work, "list.json")
	command, env, err := r.playwright(home, work, p, toolJob{List: true, Out: filepath.Join(work, "out"), Report: report}, "--list")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir, cmd.Env = work, append(os.Environ(), env...)
	raw, runErr := processtree.CombinedOutput(ctx, cmd, waitDelay)
	var rep playReport
	if err := readJSON(report, &rep); err != nil {
		return nil, fmt.Errorf("the scripts cannot be read: %w: %s", cmp.Or(runErr, err), clip(string(raw), 800))
	}
	if len(rep.Errors) > 0 {
		return nil, fmt.Errorf("the scripts cannot be read: %s", clip(noColor(rep.Errors[0].Message), 800))
	}
	var titles []string
	rep.each(func(s playSpec) { titles = append(titles, s.Title) })
	return titles, nil
}

type playReport struct {
	Suites []playSuite `json:"suites"`
	Errors []playError `json:"errors"`
}
type playSuite struct {
	Specs  []playSpec  `json:"specs"`
	Suites []playSuite `json:"suites"`
}
type playSpec struct {
	Title string     `json:"title"`
	Tests []playTest `json:"tests"`
}
type playTest struct {
	Expected    string           `json:"expectedStatus"`
	Status      string           `json:"status"` // expected, unexpected, flaky, skipped
	Annotations []playAnnotation `json:"annotations"`
	Results     []struct {
		Status      string           `json:"status"`
		Errors      []playError      `json:"errors"`
		Annotations []playAnnotation `json:"annotations"`
		Attachments []struct {
			Path string `json:"path"`
		} `json:"attachments"`
	} `json:"results"`
}
type playError struct {
	Message string `json:"message"`
}
type playAnnotation struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

func (p playReport) each(f func(playSpec)) {
	var walk func([]playSuite)
	walk = func(list []playSuite) {
		for _, s := range list {
			for _, spec := range s.Specs {
				f(spec)
			}
			walk(s.Suites)
		}
	}
	walk(p.Suites)
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;]*m")

func noColor(s string) string { return strings.TrimSpace(ansi.ReplaceAllString(s, "")) }

// caseRank puts the result that says least good first.
var caseRank = []string{CaseFail, CaseBlocked, CaseNotRun, CaseFlaky, CasePass}

// ParsePlaywrightJSON gives one result for each case. Several scripts of one case count as
// their worst result.
func ParsePlaywrightJSON(raw []byte, cases []WebCase) ([]CaseResult, error) {
	var rep playReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		return nil, fmt.Errorf("Playwright report: %w", err)
	}
	return parseSpecs(rep, cases, func(title string) int { return caseOf(cases, title) })
}

func parseSpecs(rep playReport, cases []WebCase, find func(title string) int) ([]CaseResult, error) {
	found := map[int]CaseResult{}
	var err error
	rep.each(func(s playSpec) {
		i := find(s.Title)
		if i < 0 {
			err = cmp.Or(err, fmt.Errorf("script %q names no case", s.Title))
			return
		}
		for _, t := range s.Tests {
			res := t.result()
			res.ID = cases[i].ID
			old, ok := found[i]
			if !ok {
				found[i] = res
				continue
			}
			files, attempts := append(old.Files, res.Files...), max(old.Attempts, res.Attempts)
			if slices.Index(caseRank, res.Status) >= slices.Index(caseRank, old.Status) {
				res = old
			}
			res.Files, res.Attempts = files, attempts
			found[i] = res
		}
	})
	if err != nil {
		return nil, err
	}
	out := make([]CaseResult, len(cases))
	for i, c := range cases {
		res, ok := found[i]
		if !ok {
			res = CaseResult{ID: c.ID, Status: CaseNotRun, Reason: "chưa có script"}
			if len(rep.Errors) > 0 {
				res.Reason = "bộ test dừng trước ca này: " + clip(noColor(rep.Errors[0].Message), 200)
			}
		}
		out[i] = res
	}
	return out, nil
}

func (t playTest) result() CaseResult {
	res := CaseResult{Attempts: len(t.Results)}
	notes := t.Annotations
	for _, a := range t.Results {
		notes = append(notes, a.Annotations...)
		for _, f := range a.Attachments {
			if f.Path != "" && !slices.Contains(res.Files, f.Path) {
				res.Files = append(res.Files, f.Path)
			}
		}
	}
	first := func() string {
		for _, a := range t.Results {
			for _, e := range a.Errors {
				return errorLine(noColor(e.Message))
			}
		}
		return ""
	}
	switch {
	case t.Status == "skipped" || len(t.Results) == 0:
		res.Status, res.Reason = CaseNotRun, "script tự bỏ qua ca này"
	case t.Expected != "passed":
		res.Status, res.Reason = CaseBlocked, "script khai trước là ca sẽ hỏng (test.fail), kết quả không dùng được"
	case t.Status == "expected":
		res.Status = CasePass
	case t.Status == "flaky":
		res.Status, res.Reason = CaseFlaky, "lần đầu hỏng, lần chạy lại đạt: "+first()
	default:
		last := t.Results[len(t.Results)-1]
		var text string
		if len(last.Errors) > 0 {
			text = noColor(last.Errors[0].Message)
		}
		res.Status, res.Reason = CaseFail, errorLine(text)
		if why := blockedBy(last.Status, text, last.Annotations); why != "" {
			res.Status, res.Reason = CaseBlocked, why
		}
	}
	for _, n := range notes {
		if n.Type == "audit-hosts" && !strings.Contains(res.Reason, n.Description) {
			res.Reason = strings.TrimPrefix(res.Reason+"; đã chặn host ngoài phạm vi: "+n.Description, "; ")
		}
	}
	return res
}

var (
	waitingFor  = regexp.MustCompile(`waiting for (.+)`)
	actionError = regexp.MustCompile(`^(?:\w*Error: )?(?:locator|page|frame|frameLocator|elementHandle|keyboard|mouse)\.\w+: |^(?:Error: )?Test timeout of`)
	brokenCode  = regexp.MustCompile(`^(?:SyntaxError|ReferenceError|TypeError): `)
	noPage      = regexp.MustCompile(`net::(ERR_\w+)`)
)

// blockedBy tells a test that could not do its steps from one that saw a wrong result.
func blockedBy(status, text string, notes []playAnnotation) string {
	for _, n := range notes {
		if n.Type == "audit-blocked" {
			return map[string]string{"session expired": "mất phiên đăng nhập", "no test account": "chưa có tài khoản kiểm thử"}[n.Description]
		}
	}
	if _, why, ok := strings.Cut(text, "AUDIT_BLOCKED:"); ok {
		return strings.Replace(errorLine(strings.TrimSpace(why)), "cannot sign in", "không đăng nhập được", 1)
	}
	if status == "interrupted" {
		return "lượt chạy bị ngắt"
	}
	if brokenCode.MatchString(text) {
		return "script lỗi: " + errorLine(text)
	}
	if !actionError.MatchString(text) {
		return ""
	}
	if m := noPage.FindStringSubmatch(text); m != nil {
		return "không mở được trang: " + m[1]
	}
	if strings.Contains(text, "strict mode violation") {
		return "bước chỉ tới nhiều phần tử: " + errorLine(text)
	}
	if m := waitingFor.FindStringSubmatch(text); m != nil && !strings.Contains(text, "locator resolved to") {
		return "không tìm thấy phần tử: " + clip(m[1], 200)
	}
	return ""
}

// errorLine is what a reader needs of an error: its first line and the two compared values.
func errorLine(text string) string {
	lines := strings.Split(text, "\n")
	out := strings.TrimPrefix(strings.TrimSpace(lines[0]), "Error: ")
	for _, l := range lines[1:] {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "Expected") || strings.HasPrefix(l, "Received") || strings.HasPrefix(l, "Locator:") {
			out += "; " + strings.Join(strings.Fields(l), " ")
		}
	}
	return clip(out, 400)
}

const webWorkers = "4"

func runWeb(ctx context.Context, j *Job) error {
	var p webPlanJob
	if err := json.Unmarshal(j.Spec.Plan, &p); err != nil {
		return err
	}
	for name, text := range p.Scripts {
		if err := writeFile(filepath.Join(j.Dir, "scripts", filepath.FromSlash(name)), []byte(text)); err != nil {
			return err
		}
	}
	work, err := workspace(j.Home, p.Scripts)
	defer os.RemoveAll(work)
	if err != nil {
		return err
	}
	j.Result.ToolVersions = map[string]string{"playwright": pinnedPackages()["@playwright/test"]}
	j.Result.Conditions = map[string]string{"base_url": p.BaseURL, "browser": filepath.Base(p.Browser), "viewport": "1280x720"}
	done := map[string]CaseResult{}
	for _, c := range p.Skipped {
		done[c.ID] = c
	}
	// Cases that change data could disturb the others, so they run alone, afterwards.
	for _, part := range []struct {
		name, workers string
		mutates       bool
	}{{"read", webWorkers, false}, {"write", "1", true}} {
		var cases []WebCase
		var titles []string
		for _, c := range p.Cases {
			if (c.Mutates || c.Destructive) == part.mutates {
				cases, titles = append(cases, c), append(titles, c.AutoID)
			}
		}
		if len(cases) == 0 {
			continue
		}
		report := filepath.Join(work, part.name+".json")
		command, env, err := j.Run.playwright(j.Home, work, p, toolJob{Out: filepath.Join(j.Dir, "files-"+part.name), Report: report, Titles: titles}, "--workers="+part.workers)
		if err != nil {
			return err
		}
		runErr := j.exec(ctx, command, env, nil, nil)
		if ctx.Err() != nil {
			return runErr
		}
		raw, err := os.ReadFile(report)
		if err != nil {
			return fmt.Errorf("Playwright wrote no report: %w", cmp.Or(runErr, err))
		}
		list, err := ParsePlaywrightJSON(raw, cases)
		if err != nil {
			return err
		}
		for _, c := range list {
			for i, f := range c.Files {
				if rel, err := filepath.Rel(j.Dir, f); err == nil {
					c.Files[i] = filepath.ToSlash(rel)
				}
			}
			done[c.ID] = c
		}
	}
	gone, err := j.scrub()
	if err != nil {
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(done)) {
		c := done[id]
		c.Reason = j.hide(c.Reason)
		c.Files = slices.DeleteFunc(c.Files, func(f string) bool { return gone[f] })
		j.Result.Cases = append(j.Result.Cases, c)
	}
	return j.automation()
}

// automation stores the four ratios of the spec, section 8.2.
func (j *Job) automation() error {
	cases, main, err := j.Run.webPlan()
	if err != nil || len(main.Functions) == 0 {
		return err
	}
	results, err := j.Run.caseResults()
	if err != nil {
		return err
	}
	for _, c := range j.Result.Cases {
		results[c.ID] = newer(results[c.ID], c)
	}
	a := Automation(main, cases, values(results))
	var list []Metric
	for name, r := range map[string]Ratio{"flow_coverage": a.FlowCoverage, "case_coverage": a.CaseCoverage, "flow_pass": a.FlowPass, "case_pass": a.CasePass} {
		if r.Pct != nil {
			list = append(list, Metric{Name: "automation." + name + "_pct", Source: "run:" + j.Result.ID, Value: *r.Pct, At: time.Now().UTC()})
		}
	}
	slices.SortFunc(list, func(a, b Metric) int { return cmp.Compare(a.Name, b.Name) })
	return j.Run.writeMetrics("run:"+j.Result.ID, list)
}

func (j *Job) secrets() []string {
	l := j.Run.State.Profile.Environment.Login
	pass := os.Getenv(l.PasswordEnv)
	if l.PasswordEnv == "" || len(pass) < 4 {
		return nil
	}
	quoted, _ := json.Marshal(pass)
	out := []string{pass, strings.Trim(string(quoted), `"`), url.QueryEscape(pass), url.PathEscape(pass)}
	slices.Sort(out)
	return slices.Compact(out)
}

func (j *Job) hide(s string) string {
	for _, v := range j.secrets() {
		s = strings.ReplaceAll(s, v, "***")
	}
	return s
}

// scrub takes the password of the test account out of every file of the run. A trace that
// holds it is removed, because it cannot be changed; the paths of such files are returned.
func (j *Job) scrub() (map[string]bool, error) { return j.scrubIn(j.Dir) }

func (j *Job) scrubIn(dir string) (map[string]bool, error) {
	gone := map[string]bool{}
	secrets := j.secrets()
	if len(secrets) == 0 {
		return gone, nil
	}
	holds := func(raw []byte) bool {
		return slices.ContainsFunc(secrets, func(v string) bool { return bytes.Contains(raw, []byte(v)) })
	}
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() || e.Name() == aliveFile {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if hasExt(p, ".zip") {
			z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
			if err != nil {
				return nil
			}
			for _, f := range z.File {
				rc, err := f.Open()
				if err != nil {
					return err
				}
				body, err := io.ReadAll(rc)
				rc.Close()
				if err != nil {
					return err
				}
				if holds(body) {
					rel, _ := filepath.Rel(dir, p)
					gone[filepath.ToSlash(rel)] = true
					return os.Remove(p)
				}
			}
			return nil
		}
		if !holds(raw) {
			return nil
		}
		return os.WriteFile(p, []byte(j.hide(string(raw))), 0o644)
	})
	return gone, err
}
