package sdlcaudit

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

func init() {
	runKinds["capture"] = runCapture
	RegisterAuto("axe:", func(r *Run, q ChecklistItem, subject string) (Answer, bool) {
		return r.everyScreen(subject, func(s ScreenResult) (string, string, bool) { return s.axe(strings.TrimPrefix(q.Auto, "axe:")) })
	})
	for name, look := range domChecks {
		RegisterAuto("dom:"+name, func(r *Run, _ ChecklistItem, subject string) (Answer, bool) { return r.everyScreen(subject, look) })
	}
}

// maxScreens keeps the capture and the reading of its pictures within one task.
const maxScreens = 30

// Screen is one page to look at.
type Screen struct {
	ID     string        `json:"id" yaml:"id"`
	Title  string        `json:"title" yaml:"title"`
	Path   string        `json:"path" yaml:"path"`
	Role   string        `json:"role,omitempty" yaml:"role"` // "anonymous": without signing in; else only a note
	Main   bool          `json:"main,omitempty" yaml:"main"`
	States []ScreenState `json:"states,omitempty" yaml:"states"`
}

// ScreenState is something else the page can show, such as an error or a loading state.
type ScreenState struct {
	Name  string   `json:"name" yaml:"name"`
	Steps []string `json:"steps" yaml:"steps"` // see StepHelp
}

// ScreenResult is screens/<id>.json.
type ScreenResult struct {
	ID            string        `json:"id"`
	Title         string        `json:"title"`
	Path          string        `json:"path"`
	Role          string        `json:"role,omitempty"`
	Main          bool          `json:"main,omitempty"`
	Status        string        `json:"status"` // "DONE", "BLOCKED" or "NOT_RUN"
	Reason        string        `json:"reason,omitempty"`
	Shots         []Shot        `json:"shots"`
	States        []StateResult `json:"states,omitempty"`
	PageTitle     string        `json:"page_title,omitempty"`
	TabOrder      []string      `json:"tab_order,omitempty"`
	Jumps         []string      `json:"jumps,omitempty"`       // stops above the one before
	Unreachable   *[]string     `json:"unreachable,omitempty"` // nil: the page has too many stops to tell
	Overflow      []int         `json:"overflow,omitempty"`    // widths at which the page scrolls sideways
	Axe           []AxeHit      `json:"axe,omitempty"`
	AxePassed     []string      `json:"axe_passed,omitempty"`
	AxeUnsure     []string      `json:"axe_unsure,omitempty"`
	AxeAbsent     []string      `json:"axe_absent,omitempty"` // rules for elements the page does not have
	DOM           ScreenDOM     `json:"dom"`
	ConsoleErrors []string      `json:"console_errors,omitempty"`
	BlockedHosts  []string      `json:"blocked_hosts,omitempty"`
}

type Shot struct {
	File  string `json:"file"`
	State string `json:"state,omitempty"`
	Width int    `json:"width"`
}

type StateResult struct {
	Name         string   `json:"name"`
	Status       string   `json:"status"`
	Reason       string   `json:"reason,omitempty"`
	Invalid      int      `json:"invalid,omitempty"`
	SilentErrors []string `json:"silent_errors,omitempty"`
}

type AxeHit struct {
	Rule    string `json:"rule"`
	Impact  string `json:"impact,omitempty"`
	Target  string `json:"target"`
	Summary string `json:"summary,omitempty"`
}

type ScreenDOM struct {
	Required         int      `json:"required"`
	Unmarked         []string `json:"unmarked,omitempty"`
	NewWindow        int      `json:"newWindow"`
	SilentLinks      []string `json:"silentLinks,omitempty"`
	PositiveTabindex []string `json:"positiveTabindex,omitempty"`
}

var screenID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// CheckScreens names the mistakes in a plan.
func CheckScreens(list []Screen) []string {
	out := []string{}
	seen := map[string]bool{}
	for i, s := range list {
		bad := func(format string, a ...any) { out = append(out, s.ID+": "+fmt.Sprintf(format, a...)) }
		if !screenID.MatchString(s.ID) || strings.EqualFold(s.ID, strings.TrimSuffix(excludedFile, ".json")) {
			out = append(out, fmt.Sprintf("screen %d: id %q must be letters, digits, - and _", i+1, s.ID))
			continue
		}
		if seen[s.ID] {
			bad("the id is used twice")
		}
		seen[s.ID] = true
		if s.Title == "" {
			bad("no title")
		}
		if !strings.HasPrefix(s.Path, "/") || strings.HasPrefix(s.Path, "//") {
			bad("path %q must start with /", s.Path)
		}
		for _, st := range s.States {
			if !screenID.MatchString(st.Name) {
				bad("state name %q must be letters, digits, - and _", st.Name)
			}
			if _, err := ParseSteps(st.Steps, true); err != nil {
				bad("state %s: %v", st.Name, err)
			}
		}
	}
	return out
}

// strangeScreens are the planned screens the inventory does not have, and the ones of the
// inventory that nobody planned.
func strangeScreens(list []Screen, inv Inventory) (unknown, left []string) {
	planned := map[string]bool{}
	for _, s := range list {
		found := false
		for _, i := range inv.Items {
			if i.Kind == "screen" && samePath(i.Key, s.Path) {
				found, planned[i.Key] = true, true
			}
		}
		if !found {
			unknown = append(unknown, s.ID+" "+s.Path)
		}
	}
	for _, i := range inv.Items {
		if i.Kind == "screen" && !planned[i.Key] {
			planned[i.Key] = true
			left = append(left, i.Key)
		}
	}
	return unknown, left
}

// samePath compares a route such as /orders/{} with an address.
func samePath(route, path string) bool {
	path, _, _ = strings.Cut(path, "?")
	a, b := strings.Split(strings.Trim(route, "/"), "/"), strings.Split(strings.Trim(path, "/"), "/")
	return slices.EqualFunc(a, b, func(x, y string) bool { return x == y || strings.HasPrefix(x, "{") && y != "" })
}

// choose keeps the screens of the main functions when there are too many.
func choose(list []Screen) (take, rest []Screen) {
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b Screen) int { return cmp.Compare(btoi(b.Main), btoi(a.Main)) })
	n := min(len(list), maxScreens)
	return list[:n], list[n:]
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// CapturePlan is the answer of `audit web capture`.
type CapturePlan struct {
	Problems     []string   `json:"problems"`
	NotInCode    []string   `json:"not_in_code,omitempty"` // planned, but in no inventory: a wrong path, or a route the tool cannot read
	NotPlanned   []string   `json:"not_planned,omitempty"`
	NotCaptured  []string   `json:"not_captured,omitempty"` // beyond the limit
	Run          *RunResult `json:"run,omitempty"`
	ScreensLimit int        `json:"screens_limit"`
}

type screenJob struct {
	Screen
	States []stateJob `json:"states,omitempty"`
}

type stateJob struct {
	Name  string `json:"name"`
	Steps []Step `json:"steps"`
}

type capturePlan struct {
	BaseURL string            `json:"base_url"`
	Hosts   []string          `json:"hosts"`
	Browser string            `json:"browser"`
	Node    string            `json:"node"`
	Scripts map[string]string `json:"scripts,omitempty"` // login.mjs
	Screens []screenJob       `json:"screens"`
}

// StartCapture checks the plan and starts the capture in the background. o.Scripts may name
// the folder with the login.mjs of the web tests.
func (r *Run) StartCapture(ctx context.Context, list []Screen, o WebOptions) (CapturePlan, error) {
	out := CapturePlan{Problems: CheckScreens(list), ScreensLimit: maxScreens}
	if len(list) == 0 {
		out.Problems = append(out.Problems, "no screens")
	}
	if len(out.Problems) > 0 {
		return out, nil
	}
	if inv, _, err := r.Inventory("target"); err == nil {
		out.NotInCode, out.NotPlanned = strangeScreens(list, inv)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return out, err
	}
	take, rest := choose(list)
	for _, s := range rest {
		out.NotCaptured = append(out.NotCaptured, s.ID)
		if err := r.writeScreen(s, CaseNotRun, fmt.Sprintf("đợt này chỉ chụp %d màn hình", maxScreens)); err != nil {
			return out, err
		}
	}
	done := func(res RunResult, err error) (CapturePlan, error) { out.Run = &res; return out, err }
	notRun := func(reason string) (CapturePlan, error) {
		for _, s := range take {
			if err := r.writeScreen(s, CaseNotRun, reason); err != nil {
				return out, err
			}
		}
		return done(r.notRun("capture", reason, func(res *RunResult) {
			for _, s := range take {
				res.Cases = append(res.Cases, CaseResult{ID: s.ID, Status: CaseNotRun, Reason: reason})
			}
		}))
	}
	base, hosts, reason := r.target(o.BaseURL)
	if reason != "" {
		return notRun(reason)
	}
	doc, err := Doctor(ctx, DoctorOptions{Home: o.Home})
	if err != nil {
		return out, err
	}
	if reason := doc.lacks("node", "packages", "browser"); reason != "" {
		return notRun(reason)
	}
	plan := capturePlan{BaseURL: base.String(), Hosts: hosts, Browser: doc.tool("browser").Path, Node: doc.tool("node").Path}
	if plan.Scripts, err = loginScript(o.Scripts, hosts); err != nil {
		return out, err
	}
	for _, s := range take {
		j := screenJob{Screen: s}
		for _, st := range s.States {
			steps, err := ParseSteps(st.Steps, true)
			if err != nil {
				return out, err
			}
			j.States = append(j.States, stateJob{Name: st.Name, Steps: steps})
		}
		plan.Screens = append(plan.Screens, j)
	}
	return done(r.background("capture", plan, hostPort(base), o.Again, cmp.Or(o.MaxDuration, 20*time.Minute)))
}

// loginScript reads login.mjs from the folder of the scripts, if it is there.
func loginScript(dir string, hosts []string) (map[string]string, error) {
	if dir == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "login.mjs"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]string{"login.mjs": string(raw)}, checkScript("login.mjs", string(raw), hosts)
}

func (r *Run) writeScreen(s Screen, status, reason string) error {
	return writeJSON(r.path("screens", s.ID+".json"), ScreenResult{ID: s.ID, Title: s.Title, Path: s.Path, Role: s.Role, Main: s.Main, Status: status, Reason: reason, Shots: []Shot{}})
}

func runCapture(ctx context.Context, j *Job) error {
	var p capturePlan
	if err := json.Unmarshal(j.Spec.Plan, &p); err != nil {
		return err
	}
	work, err := workspace(j.Home, p.Scripts)
	defer os.RemoveAll(work)
	if err != nil {
		return err
	}
	job := toolJob{BaseURL: p.BaseURL, Hosts: p.Hosts, Browser: p.Browser, Out: filepath.Join(work, "screens"), Plan: p.Screens}
	if err := j.node(ctx, work, p.Node, "audit-capture.mjs", p.Scripts, job, nil); err != nil {
		return err
	}
	versions := pinnedPackages()
	j.Result.ToolVersions = map[string]string{"playwright": versions["@playwright/test"], "axe": versions["@axe-core/playwright"]}
	j.Result.Conditions = map[string]string{"base_url": p.BaseURL, "browser": filepath.Base(p.Browser), "widths": "1440, 1024, 390"}
	if _, err := j.scrubIn(job.Out); err != nil {
		return err
	}
	for _, s := range p.Screens {
		var res ScreenResult
		if err := readJSON(filepath.Join(job.Out, s.ID+".json"), &res); err != nil {
			return fmt.Errorf("screen %s was not captured: %w", s.ID, err)
		}
		// PASS says that the pictures exist, nothing about the screen.
		c := CaseResult{ID: s.ID, Status: CasePass, Reason: res.Reason}
		if res.Status != RunDone {
			c.Status = res.Status
		}
		j.Result.Cases = append(j.Result.Cases, c)
	}
	if _, err := j.scrub(); err != nil {
		return err
	}
	return copyAll(job.Out, j.Run.path("screens"))
}

// node runs one of the scripts in tools/ with its job.
func (j *Job) node(ctx context.Context, work, node, script string, files map[string]string, job toolJob, out *lineWriter) error {
	j.Run.fillLogin(&job, work, files)
	file := filepath.Join(work, "job.json")
	if err := writeJSON(file, job); err != nil {
		return err
	}
	command := []string{node, filepath.Join(work, "node_modules", "audit-web", script)}
	if out == nil {
		return j.exec(ctx, command, []string{"AUDIT_JOB=" + file}, nil)
	}
	return j.exec(ctx, command, []string{"AUDIT_JOB=" + file}, out)
}

// Screens returns what was captured, and the screens that could not be.
func (r *Run) Screens() ([]ScreenResult, error) { return ReadScreens(r.path("screens")) }

func ReadScreens(dir string) ([]ScreenResult, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	var out []ScreenResult
	for _, f := range files {
		if filepath.Base(f) == excludedFile {
			continue
		}
		var s ScreenResult
		if err := readJSON(f, &s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// everyScreen answers a question for one screen, or for the system when the subject is empty:
// then one bad screen is enough for "no", and "yes" needs all of them.
func (r *Run) everyScreen(subject string, look func(ScreenResult) (value, why string, known bool)) (Answer, bool) {
	list, err := r.Screens()
	if err != nil {
		return Answer{}, false
	}
	a := Answer{Value: "na"}
	var bad, absent []string
	seen := 0
	for _, s := range list {
		if subject != "" && s.ID != subject || subject == "" && s.Status != RunDone {
			continue
		}
		if s.Status != RunDone {
			return Answer{}, false
		}
		value, why, known := look(s)
		if !known {
			if subject == "" {
				a.Value = ""
			}
			continue
		}
		seen++
		switch value {
		case "no":
			if subject == "" {
				why = s.ID + ": " + why
			}
			bad = append(bad, why)
			a.Evidence = append(a.Evidence, Evidence{Type: "run", RunID: r.captureOf(s.ID), CaseID: s.ID})
			a.Where = cmp.Or(a.Where, s.ID+"-1440.png")
		case "na":
			absent = append(absent, why)
		case "yes":
			if a.Value == "na" {
				a.Value = "yes"
			}
		}
	}
	switch {
	case len(bad) > 0:
		a.Value, a.Reason = "no", clip(strings.Join(bad, "; "), 600)
	case seen == 0 || a.Value == "":
		return Answer{}, false
	case a.Value == "na":
		a.Reason = absent[0]
	case subject != "":
		a.Where = subject + "-1440.png"
	default:
		a.Where = fmt.Sprintf("%d màn hình", seen)
	}
	return a, true
}

// captureOf is the newest run that captured a screen.
func (r *Run) captureOf(screen string) string {
	runs, _ := r.runResults()
	for _, run := range slices.Backward(runs) {
		if run.Kind == "capture" && slices.ContainsFunc(run.Cases, func(c CaseResult) bool { return c.ID == screen && c.Status == CasePass }) {
			return run.ID
		}
	}
	return ""
}

func (s ScreenResult) axe(rule string) (string, string, bool) {
	var hits []string
	for _, h := range s.Axe {
		if h.Rule == rule {
			hits = append(hits, strings.TrimSpace(h.Target+": "+h.Summary))
		}
	}
	switch {
	case len(hits) > 0:
		return "no", some(hits), true
	case slices.Contains(s.AxeUnsure, rule):
		return "", "", false
	case slices.Contains(s.AxePassed, rule):
		return "yes", "", true
	case slices.Contains(s.AxeAbsent, rule):
		return "na", "màn hình không có thành phần mà câu này xét", true
	}
	return "", "", false
}

func some(list []string) string {
	if n := len(list); n > 3 {
		return strings.Join(list[:3], "; ") + fmt.Sprintf(" và %d chỗ khác", n-3)
	}
	return strings.Join(list, "; ")
}

func unless(bad []string, why string) (string, string, bool) {
	if len(bad) > 0 {
		return "no", why + ": " + some(bad), true
	}
	return "yes", "", true
}

// domChecks look at what the capture measured. They return false when that cannot tell.
var domChecks = map[string]func(ScreenResult) (value, why string, known bool){
	"title": func(s ScreenResult) (string, string, bool) {
		if strings.TrimSpace(s.PageTitle) == "" {
			return "no", "trang không có tiêu đề", true
		}
		return "yes", "", true
	},
	"tab_order": func(s ScreenResult) (string, string, bool) {
		if len(s.DOM.PositiveTabindex) > 0 {
			return "no", "thứ tự Tab bị đặt tay bằng tabindex dương: " + some(s.DOM.PositiveTabindex), true
		}
		return "yes", "", len(s.Jumps) == 0 // a jump up may be a second column
	},
	"unreachable": func(s ScreenResult) (string, string, bool) {
		if s.Unreachable == nil {
			return "", "", false
		}
		return unless(*s.Unreachable, "không tới được bằng bàn phím")
	},
	"horizontal_scroll": func(s ScreenResult) (string, string, bool) {
		if len(s.Overflow) > 0 {
			return "no", fmt.Sprintf("trang cuộn ngang ở bề rộng %s px", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(s.Overflow)), ", "), "[]")), true
		}
		return "yes", "", true
	},
	"required_marks": func(s ScreenResult) (string, string, bool) {
		if s.DOM.Required == 0 {
			return "na", "màn hình không có ô bắt buộc", true
		}
		return unless(s.DOM.Unmarked, "ô bắt buộc không có dấu")
	},
	"error_text": func(s ScreenResult) (string, string, bool) {
		n, silent := 0, []string{}
		for _, st := range s.States {
			n += st.Invalid
			silent = append(silent, st.SilentErrors...)
		}
		if n == 0 {
			return "", "", false
		}
		return unless(silent, "ô lỗi không có câu giải thích")
	},
	"new_window_links": func(s ScreenResult) (string, string, bool) {
		if s.DOM.NewWindow == 0 {
			return "na", "màn hình không có liên kết mở cửa sổ mới", true
		}
		return unless(s.DOM.SilentLinks, "liên kết mở cửa sổ mới mà không báo")
	},
	"console": func(s ScreenResult) (string, string, bool) {
		return unless(s.ConsoleErrors, "lỗi trong bảng điều khiển")
	},
}
