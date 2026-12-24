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
	"runtime"
	"time"
)

func init() { runKinds["page"] = runPage }

// Replaced in tests.
var (
	hostCPU      = HostCPU
	cpuWindow    = 2 * time.Second
	quietTimeout = 10 * time.Minute // longest wait for this machine to be idle enough
)

const quietPct = 50

type pageRunPlan struct {
	PagePlan
	BaseURL string            `json:"base_url"`
	Hosts   []string          `json:"hosts"`
	Browser string            `json:"browser"`
	Node    string            `json:"node"`
	Scripts map[string]string `json:"scripts,omitempty"`
}

// StartPages starts the measurements of the stored plan in the background.
func (r *Run) StartPages(ctx context.Context, o WebOptions) (RunResult, error) {
	var plan pageRunPlan
	if err := readJSON(r.path("plans", pagesFile), &plan.PagePlan); errors.Is(err, fs.ErrNotExist) {
		return RunResult{}, errors.New("store the plan first with `delegora audit page check`")
	} else if err != nil {
		return RunResult{}, err
	}
	notRun := func(reason string) (RunResult, error) {
		return r.notRun("page", reason, func(res *RunResult) {
			for _, c := range plan.Pages {
				res.Pages = append(res.Pages, PageResult{ID: c.ID, Mode: c.Mode, Status: CaseNotRun, Reason: reason})
			}
		})
	}
	base, hosts, reason := r.target(o.BaseURL)
	if reason != "" {
		return notRun(reason)
	}
	doc, err := Doctor(ctx, DoctorOptions{Home: o.Home})
	if err != nil {
		return RunResult{}, err
	}
	if reason := doc.lacks("node", "packages", "browser"); reason != "" {
		return notRun(reason)
	}
	plan.BaseURL, plan.Hosts, plan.Browser, plan.Node = base.String(), hosts, doc.tool("browser").Path, doc.tool("node").Path
	if plan.Scripts, err = loginScript(o.Scripts, hosts); err != nil {
		return RunResult{}, err
	}
	return r.background("page", plan, hostPort(base), o.Again, cmp.Or(o.MaxDuration, 45*time.Minute))
}

// waitQuiet waits until this machine is idle enough to measure. It returns false when it
// stays busy.
func waitQuiet(ctx context.Context) (quiet bool, cpu float64, err error) {
	for end := time.Now().Add(quietTimeout); ; {
		cpu, err = hostCPU(ctx, cpuWindow)
		if errors.Is(err, errNoCPU) {
			return true, 0, nil
		}
		if err != nil || cpu < quietPct || time.Now().After(end) {
			return err == nil && cpu < quietPct, cpu, err
		}
	}
}

// measurePage takes samples of one page until they agree or there are enough of them.
func measurePage(ctx context.Context, c PageCase, t Thresholds, sample func(n int) (map[string]float64, error)) (PageResult, float64, error) {
	res := PageResult{ID: c.ID, Mode: c.Mode}
	limits := pageLimits(c, t)
	top := 0.0
	busy := ""
	for n := 1; n <= pageRunsMax; n++ {
		quiet, cpu, err := waitQuiet(ctx)
		if err != nil {
			return res, top, err
		}
		if top = max(top, cpu); !quiet {
			busy = fmt.Sprintf("máy đo đang bận: CPU %.0f%% trước lần đo", cpu)
		}
		v, err := sample(n)
		if err != nil {
			if ctx.Err() != nil {
				return res, top, err
			}
			res.Samples, res.Reason, res.Status = nil, err.Error(), CaseNotRun
			return res, top, nil
		}
		res.Samples = append(res.Samples, v)
		if n >= pageRunsMin && (busy != "" || len(undecided(res.Samples, limits)) == 0) {
			break
		}
	}
	res.Reason = busy
	return JudgePage(res, c, t), top, nil
}

type pageAnswer struct {
	Values map[string]float64 `json:"values"`
	Error  string             `json:"error"`
}

func runPage(ctx context.Context, j *Job) error {
	var p pageRunPlan
	if err := json.Unmarshal(j.Spec.Plan, &p); err != nil {
		return err
	}
	work, err := workspace(j.Home, p.Scripts)
	defer os.RemoveAll(work)
	if err != nil {
		return err
	}
	type pageJob struct {
		PageCase
		Steps []Step `json:"steps,omitempty"`
	}
	pages := make([]pageJob, len(p.Pages))
	for i, c := range p.Pages {
		pages[i].PageCase = c
		if pages[i].Steps, err = ParseSteps(c.Steps, false); err != nil {
			return err
		}
	}
	job := toolJob{BaseURL: p.BaseURL, Hosts: p.Hosts, Browser: p.Browser, Out: filepath.Join(j.Dir, "files"),
		Plan: map[string]any{"device": p.Device, "network": p.Network, "pages": pages}}

	// One browser serves all measurements: each request is a line to it.
	in, requests, err := os.Pipe()
	if err != nil {
		return err
	}
	defer in.Close()
	answers, ended := make(chan pageAnswer, 1), make(chan error, 1)
	toolCtx, stop := context.WithCancel(ctx)
	go func() {
		ended <- j.node(toolCtx, work, p.Node, "audit-page.mjs", p.Scripts, job, in, &lineWriter{line: func(l []byte) {
			var a pageAnswer
			if json.Unmarshal(l, &a) == nil {
				select {
				case answers <- a:
				case <-toolCtx.Done():
				}
			}
		}})
	}()
	var over error
	finished := false
	sample := func(i int) func(int) (map[string]float64, error) {
		return func(n int) (map[string]float64, error) {
			if finished {
				return nil, over
			}
			if _, err := fmt.Fprintf(requests, "{\"case\":%d,\"n\":%d}\n", i, n); err != nil {
				return nil, err
			}
			select {
			case a := <-answers:
				if a.Error != "" {
					return nil, errors.New(a.Error)
				}
				return a.Values, nil
			case err := <-ended:
				finished, over = true, fmt.Errorf("công cụ đo dừng giữa chừng: %w", cmp.Or(err, errors.New("không có lỗi")))
				return nil, over
			}
		}
	}
	t := j.Run.Criteria.Thresholds
	for i, c := range p.Pages {
		var res PageResult
		var cpu float64
		if res, cpu, err = measurePage(ctx, c, t, sample(i)); err != nil {
			break
		}
		j.Result.ClientCPUPct = max(j.Result.ClientCPUPct, cpu)
		j.Result.Pages = append(j.Result.Pages, res)
	}
	requests.Close()
	if !finished {
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
		}
		stop()
	}
	stop()
	if err != nil {
		return err
	}
	versions := pinnedPackages()
	j.Result.ToolVersions = map[string]string{"lighthouse": versions["lighthouse"], "puppeteer": versions["puppeteer-core"]}
	j.Result.Conditions = map[string]string{"base_url": p.BaseURL, "browser": filepath.Base(p.Browser), "device": p.Device, "network": p.Network,
		"machine": fmt.Sprintf("%s/%s, %d CPU", runtime.GOOS, runtime.GOARCH, runtime.NumCPU())}
	if _, err := j.scrub(); err != nil {
		return err
	}
	return j.pageMetrics(p.PagePlan, t)
}

func (j *Job) pageMetrics(p PagePlan, t Thresholds) error {
	sum := JudgePages(j.Result.Pages, p, t)
	if sum.Judged == 0 {
		return nil
	}
	unsure := ""
	if len(sum.Undecided) > 0 {
		unsure = fmt.Sprintf("%d phép đo trang chưa kết luận được", len(sum.Undecided))
	}
	source, now := "run:"+j.Result.ID, time.Now().UTC()
	keyUnsure := unsure
	if len(sum.KeyFailed) > 0 { // a failed key page decides, whatever the others give
		keyUnsure = ""
	}
	return j.Run.writeMetrics(source, []Metric{
		{Name: "page.key_failed", Source: source, Value: float64(len(sum.KeyFailed)), At: now, Unsure: keyUnsure},
		{Name: "page.ok_pct", Source: source, Value: sum.OKPct, At: now, Unsure: unsure},
	})
}
