package sdlcaudit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TuPK/multica/server/internal/daemon/processtree"
)

// Long tests run in a process of their own, the supervisor, because the command an agent
// can wait for is shorter than a load test. The supervisor holds the lock of the tested
// environment, writes result.json, and ends the test when nobody asks for it any more.

// Values of RunResult.Status.
const (
	RunDone    = "DONE"
	RunNotRun  = "NOT_RUN"
	RunAborted = "ABORTED"
	RunRunning = "RUNNING" // never stored
)

// RunSpec says what to run. Secrets go into Env, which is never written to a file.
type RunSpec struct {
	Kind        string          `json:"kind"` // a key of runKinds, or anything with Command
	PlanSHA256  string          `json:"plan_sha256,omitempty"`
	Host        string          `json:"host,omitempty"`
	Command     []string        `json:"command,omitempty"`
	Plan        json.RawMessage `json:"plan,omitempty"`
	MaxDuration time.Duration   `json:"max_duration"`
	IdleLimit   time.Duration   `json:"idle_limit"`
	Env         []string        `json:"-"`
	Again       bool            `json:"-"` // run even when the same plan already gave a result
}

const (
	runFile      = "result.json"
	specFile     = "spec.json"
	outputFile   = "output.log"
	aliveFile    = "alive.tmp" // locked while the supervisor lives; .tmp files are not packed
	beatFile     = "beat.tmp"
	cancelFile   = "cancel.tmp"
	startedFile  = "started.tmp"
	beatEvery    = 5 * time.Second
	defaultLimit = 30 * time.Minute
	waitDelay    = 5 * time.Second
)

// Job is a run as the code of its kind sees it.
type Job struct {
	Run    *Run
	Dir    string // of the run
	Spec   RunSpec
	Result *RunResult
	Home   string
}

// runKinds is filled by the files that know a kind of test.
var runKinds = map[string]func(ctx context.Context, j *Job) error{}

// superviseCommand starts the supervisor. Tests replace it.
var superviseCommand = func(dir, id string) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return exec.Command(exe, "audit", "run", "supervise", id, "--dir", dir), nil
}

var runID = regexp.MustCompile(`^[a-z]+-\d+$`)

func (r *Run) runDir(id string) (string, error) {
	if !runID.MatchString(id) {
		return "", fmt.Errorf("run id %q must look like web-1", id)
	}
	dir := r.path("runs", id)
	if _, err := os.Stat(dir); err != nil {
		return "", fmt.Errorf("there is no run %s", id)
	}
	return dir, nil
}

// newRunDir takes the next free number of a kind.
func (r *Run) newRunDir(kind string) (id, dir string, err error) {
	if err := os.MkdirAll(r.path("runs"), 0o755); err != nil {
		return "", "", err
	}
	for n := 1; ; n++ {
		id = kind + "-" + strconv.Itoa(n)
		err := os.Mkdir(r.path("runs", id), 0o755)
		if err == nil {
			return id, r.path("runs", id), nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", "", err
		}
	}
}

// sameRun finds a run of the same plan that is finished or still going, so that a task that
// is tried again does not test twice.
func (r *Run) sameRun(spec RunSpec) string {
	if spec.PlanSHA256 == "" {
		return ""
	}
	files, _ := filepath.Glob(r.path("runs", spec.Kind+"-*", specFile))
	for _, f := range slices.Backward(files) {
		var old RunSpec
		id := filepath.Base(filepath.Dir(f))
		if readJSON(f, &old) != nil || old.Kind != spec.Kind || old.PlanSHA256 != spec.PlanSHA256 {
			continue
		}
		if res, err := RunStatus(r, id); err == nil && (res.Status == RunDone || res.Status == RunRunning) {
			return id
		}
	}
	return ""
}

// StartRun starts a run in the background and returns its id.
func StartRun(r *Run, spec RunSpec) (string, error) {
	if id := r.sameRun(spec); id != "" && !spec.Again {
		return id, nil
	}
	if spec.MaxDuration <= 0 {
		spec.MaxDuration = defaultLimit
	}
	if spec.IdleLimit <= 0 {
		spec.IdleLimit = 15 * time.Minute
		if spec.Kind == "load" {
			spec.IdleLimit = 3 * time.Minute
		}
	}
	id, dir, err := r.newRunDir(spec.Kind)
	if err != nil {
		return "", err
	}
	if err := writeJSON(filepath.Join(dir, specFile), spec); err != nil {
		return "", err
	}
	if err := beat(dir); err != nil {
		return "", err
	}
	audit, err := filepath.Abs(r.Dir)
	if err != nil {
		return "", err
	}
	cmd, err := superviseCommand(audit, id)
	if err != nil {
		return "", err
	}
	log, err := os.Create(filepath.Join(dir, "supervisor.log"))
	if err != nil {
		return "", err
	}
	defer log.Close()
	cmd.Stdout, cmd.Stderr = log, log
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, spec.Env...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("start the supervisor: %w", err)
	}
	gone := make(chan struct{})
	go func() { _ = cmd.Wait(); close(gone) }()
	for deadline := time.After(20 * time.Second); ; {
		if _, err := os.Stat(filepath.Join(dir, startedFile)); err == nil {
			return id, nil
		}
		select {
		case <-gone:
			if _, err := os.Stat(filepath.Join(dir, startedFile)); err == nil {
				return id, nil
			}
			raw, _ := os.ReadFile(filepath.Join(dir, "supervisor.log"))
			return "", fmt.Errorf("the supervisor ended at once: %s", clip(strings.TrimSpace(string(raw)), 400))
		case <-deadline:
			_ = cmd.Process.Kill()
			return "", errors.New("the supervisor did not start in 20 seconds")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func beat(dir string) error {
	return os.WriteFile(filepath.Join(dir, beatFile), []byte(time.Now().Format(time.RFC3339)), 0o644)
}

// Supervise does the run id and writes its result. It is the body of the hidden command
// that StartRun starts.
func Supervise(ctx context.Context, r *Run, id string) error {
	dir, err := r.runDir(id)
	if err != nil {
		return err
	}
	var spec RunSpec
	if err := readJSON(filepath.Join(dir, specFile), &spec); err != nil {
		return err
	}
	alive, err := openLock(filepath.Join(dir, aliveFile))
	if err != nil {
		return err
	}
	defer alive.Close()
	for n := 0; ; n++ { // a status command may hold the lock for a moment
		ok, err := tryLock(alive)
		if err != nil {
			return err
		}
		if ok {
			break
		}
		if n == 20 {
			return fmt.Errorf("run %s already has a supervisor", id)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Join(dir, runFile)); err == nil {
		return fmt.Errorf("run %s is finished", id)
	}
	if err := os.WriteFile(filepath.Join(dir, startedFile), nil, 0o644); err != nil {
		return err
	}
	res := RunResult{ID: id, Kind: spec.Kind, Status: RunDone, StartedAt: time.Now().UTC()}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if clean, err := shortenTemp(); err != nil {
		return err
	} else if clean != nil {
		defer clean()
	}
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	go watchRun(ctx, stop, dir, spec.IdleLimit)

	err = func() error {
		if spec.Host != "" {
			release, waited, err := LockEnvironment(ctx, home, spec.Host)
			if err != nil {
				return err
			}
			defer release()
			res.WaitedSeconds, res.StartedAt = int(waited.Seconds()), time.Now().UTC()
		}
		limited, cancel := context.WithTimeoutCause(ctx, spec.MaxDuration, stopped(fmt.Sprintf("stopped after the limit of %s", spec.MaxDuration)))
		defer cancel()
		j := &Job{Run: r, Dir: dir, Spec: spec, Result: &res, Home: home}
		do, ok := runKinds[spec.Kind]
		if !ok {
			do = func(ctx context.Context, j *Job) error { return j.exec(ctx, spec.Command, nil, nil, nil) }
		}
		err := do(limited, j)
		if cause := context.Cause(limited); cause != nil && err != nil {
			return cause
		}
		return err
	}()
	res.EndedAt = time.Now().UTC()
	if err != nil {
		res.Status, res.Reason = RunAborted, err.Error()
	}
	return writeJSON(filepath.Join(dir, runFile), res)
}

// stopped is the reason a run ended before its tool did.
// longestTemp leaves room for the socket Chromium makes in its temporary folder: a path of
// a Unix socket has at most 103 characters on macOS and 107 on Linux.
const longestTemp = 55

// shortenTemp moves the temporary folder of this process and its tools when its path is too
// long for a browser, as that of an agent's task can be.
func shortenTemp() (clean func(), err error) {
	if runtime.GOOS == "windows" || len(os.TempDir()) <= longestTemp {
		return nil, nil
	}
	dir, err := os.MkdirTemp("/tmp", "audit-")
	if err != nil {
		return nil, err
	}
	return func() { _ = os.RemoveAll(dir) }, os.Setenv("TMPDIR", dir)
}

type stopped string

func (s stopped) Error() string { return string(s) }

func watchRun(ctx context.Context, stop context.CancelCauseFunc, dir string, idle time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(idle/4, 500*time.Millisecond)):
		}
		if _, err := os.Stat(filepath.Join(dir, cancelFile)); err == nil {
			stop(stopped("cancelled"))
			return
		}
		if st, err := os.Stat(filepath.Join(dir, beatFile)); err == nil && time.Since(st.ModTime()) > idle {
			stop(stopped("nobody waited for the run any more"))
			return
		}
	}
}

// exec runs a tool to its end with everything it starts. Its output goes to stdout when
// that is set and to output.log otherwise. env is added to the environment.
func (j *Job) exec(ctx context.Context, command []string, env []string, stdin *os.File, stdout io.Writer) error {
	if len(command) == 0 {
		return errors.New("the run has no command")
	}
	log, err := os.OpenFile(filepath.Join(j.Dir, outputFile), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = j.Dir, append(os.Environ(), env...), log, log
	if stdin != nil {
		cmd.Stdin = stdin
	}
	if stdout != nil {
		cmd.Stdout = stdout
	}
	runtime.LockOSThread() // see dieWithParent
	defer runtime.UnlockOSThread()
	dieWithParent(cmd)
	return processtree.Run(ctx, cmd, waitDelay)
}

// RunStatus returns the result of a run, or RUNNING while its supervisor lives. A run whose
// supervisor died without a result is over.
func RunStatus(r *Run, id string) (RunResult, error) {
	dir, err := r.runDir(id)
	if err != nil {
		return RunResult{}, err
	}
	res, ok, err := readResult(dir)
	if ok || err != nil {
		return res, err
	}
	f, err := openLock(filepath.Join(dir, aliveFile))
	if err != nil {
		return res, err
	}
	defer f.Close()
	free, err := tryLock(f)
	if err != nil {
		return res, err
	}
	var spec RunSpec
	if err := readJSON(filepath.Join(dir, specFile), &spec); err != nil {
		return res, err
	}
	res = RunResult{ID: id, Kind: spec.Kind, Status: RunRunning}
	if st, err := os.Stat(filepath.Join(dir, startedFile)); err == nil {
		res.StartedAt = st.ModTime().UTC()
	}
	if !free {
		return res, nil
	}
	if done, ok, err := readResult(dir); ok || err != nil { // it ended between the two looks
		return done, err
	}
	res.Status, res.Reason, res.EndedAt = RunAborted, "supervisor died", time.Now().UTC()
	return res, writeJSON(filepath.Join(dir, runFile), res)
}

func readResult(dir string) (RunResult, bool, error) {
	var res RunResult
	err := readJSON(filepath.Join(dir, runFile), &res)
	if errors.Is(err, fs.ErrNotExist) {
		return res, false, nil
	}
	return res, err == nil, err
}

// WaitRun waits at most max for a run to end. The run goes on as long as someone waits.
func WaitRun(r *Run, id string, max time.Duration) (RunResult, error) {
	dir, err := r.runDir(id)
	if err != nil {
		return RunResult{}, err
	}
	end := time.Now().Add(max)
	var last time.Time
	for {
		if time.Since(last) > beatEvery {
			if last = time.Now(); beat(dir) != nil {
				return RunResult{}, fmt.Errorf("run %s cannot be watched", id)
			}
		}
		res, err := RunStatus(r, id)
		if err != nil || res.Status != RunRunning || time.Now().After(end) {
			return res, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// CancelRun ends a run and returns what became of it.
func CancelRun(r *Run, id string) (RunResult, error) {
	dir, err := r.runDir(id)
	if err != nil {
		return RunResult{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, cancelFile), nil, 0o644); err != nil {
		return RunResult{}, err
	}
	return WaitRun(r, id, 20*time.Second)
}

// notRun stores a run that could not start, with the reason.
func (r *Run) notRun(kind, reason string, fill func(*RunResult)) (RunResult, error) {
	id, dir, err := r.newRunDir(kind)
	if err != nil {
		return RunResult{}, err
	}
	now := time.Now().UTC()
	res := RunResult{ID: id, Kind: kind, Status: RunNotRun, Reason: reason, StartedAt: now, EndedAt: now}
	if fill != nil {
		fill(&res)
	}
	return res, writeJSON(filepath.Join(dir, runFile), res)
}

// ExcludeFile keeps a file of a run, or of the screens, out of the report.
func (r *Run) ExcludeFile(id, file, reason string) ([]Exclusion, error) {
	dir := r.path("screens")
	if id != "screens" {
		var err error
		if dir, err = r.runDir(id); err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(reason) == "" {
		return nil, errors.New("say why the file is left out")
	}
	local := filepath.FromSlash(file)
	if !filepath.IsLocal(local) {
		return nil, fmt.Errorf("file %q must be inside the run", file)
	}
	if _, err := os.Stat(filepath.Join(dir, local)); err != nil {
		return nil, fmt.Errorf("%s has no file %q", id, file)
	}
	var list []Exclusion
	at := filepath.Join(dir, excludedFile)
	if err := readJSON(at, &list); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	list = slices.DeleteFunc(list, func(e Exclusion) bool { return e.File == filepath.ToSlash(local) })
	list = append(list, Exclusion{File: filepath.ToSlash(local), Reason: reason})
	return list, writeJSON(at, list)
}

// lineWriter hands over whole lines of a tool's output.
type lineWriter struct {
	line func([]byte)
	rest []byte
}

func (w *lineWriter) Write(b []byte) (int, error) {
	w.rest = append(w.rest, b...)
	for {
		i := bytes.IndexByte(w.rest, '\n')
		if i < 0 {
			return len(b), nil
		}
		w.line(w.rest[:i])
		w.rest = w.rest[i+1:]
	}
}
