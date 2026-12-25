//go:build !windows

package sdlcaudit

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const superviseEnv = "AUDIT_TEST_SUPERVISE"

// TestMain lets the test binary play the supervisor that StartRun starts.
func TestMain(m *testing.M) {
	superviseCommand = func(dir, id string) (*exec.Cmd, error) {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), superviseEnv+"="+dir+"|"+id)
		return cmd, nil
	}
	if job := os.Getenv(superviseEnv); job != "" {
		dir, id, _ := strings.Cut(job, "|")
		_ = os.Unsetenv(superviseEnv)
		r, err := OpenRun(dir)
		if err == nil {
			err = Supervise(context.Background(), r, id)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if report := os.Getenv(fakePlayEnv); report != "" {
		if err := fakePlaywright(report); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1) // as Playwright does when a test fails
	}
	os.Exit(m.Run())
}

func shell(script string) []string { return []string{"/bin/sh", "-c", script} }

func started(t *testing.T, r *Run, s RunSpec) string {
	t.Helper()
	if s.Kind == "" {
		s.Kind = "tool"
	}
	id, err := StartRun(r, s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func waited(t *testing.T, r *Run, id string) RunResult {
	t.Helper()
	res, err := WaitRun(r, id, 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// childPID waits until a script wrote its pid.
func childPID(t *testing.T, file string) int {
	t.Helper()
	for range 200 {
		raw, _ := os.ReadFile(file)
		if n, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil {
			return n
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the script did not start")
	return 0
}

func gone(pid int) bool {
	for range 150 {
		if syscall.Kill(pid, 0) != nil {
			return true
		}
		if raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil && strings.Contains(string(raw), ") Z ") {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func killAndWait(t *testing.T, pid int) {
	t.Helper()
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	gone(pid)
}

func TestRunGivesItsResult(t *testing.T) {
	r := emptyRun(t)
	id := started(t, r, RunSpec{Command: shell("echo out; echo $SECRET | wc -c"), Env: []string{"SECRET=Sup3rSecret99"}})
	res := waited(t, r, id)
	if res.Status != RunDone || id != "tool-1" || res.EndedAt.Before(res.StartedAt) {
		t.Errorf("%+v", res)
	}
	dir := r.path("runs", id)
	if out := string(readFile(t, filepath.Join(dir, outputFile))); out != "out\n14\n" {
		t.Errorf("%q", out)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, f := range files {
		if strings.Contains(string(readFile(t, f)), "Sup3rSecret99") {
			t.Errorf("%s holds the secret", f)
		}
	}
	if res := waited(t, r, started(t, r, RunSpec{Command: shell("exit 3")})); res.Status != RunAborted || !strings.Contains(res.Reason, "exit status 3") {
		t.Errorf("%+v", res)
	}
}

func TestRunSurvivesTheCallingProcess(t *testing.T) {
	r := emptyRun(t)
	file := filepath.Join(t.TempDir(), "sid")
	id := started(t, r, RunSpec{Command: shell("echo $$ > " + file + "; sleep 1")})
	raw, err := exec.Command("ps", "-o", "sid=", "-p", strconv.Itoa(childPID(t, file))).Output()
	if err != nil {
		t.Skip("ps is not usable here")
	}
	own, _ := exec.Command("ps", "-o", "sid=", "-p", strconv.Itoa(os.Getpid())).Output()
	if string(raw) == string(own) {
		t.Error("the tool runs in the session of its caller and would die with it")
	}
	if res := waited(t, r, id); res.Status != RunDone {
		t.Errorf("%+v", res)
	}
}

func TestRunWithSamePlanIsReused(t *testing.T) {
	r := emptyRun(t)
	spec := RunSpec{PlanSHA256: "p1", Command: shell("sleep 0.5")}
	first := started(t, r, spec)
	if again := started(t, r, spec); again != first {
		t.Errorf("a second test started while the first still runs: %s", again)
	}
	waited(t, r, first)
	if again := started(t, r, spec); again != first {
		t.Errorf("a finished test ran again: %s", again)
	}
	spec.PlanSHA256 = "p2"
	other := started(t, r, spec)
	if other == first {
		t.Error("another plan took the old result")
	}
	if _, err := CancelRun(r, other); err != nil {
		t.Fatal(err)
	}
	if again := started(t, r, spec); again == other {
		t.Error("a stopped test was taken for a result")
	}
}

func TestAbandonedRunIsKilledAndAborted(t *testing.T) {
	r := emptyRun(t)
	file := filepath.Join(t.TempDir(), "pid")
	id := started(t, r, RunSpec{IdleLimit: time.Second, Command: shell("sleep 60 & echo $! > " + file + "; wait")})
	pid := childPID(t, file)
	if !gone(pid) {
		t.Error("what the tool started is still there")
	}
	for range 100 {
		if res, err := RunStatus(r, id); err != nil || res.Status != RunRunning {
			if res.Status != RunAborted || !strings.Contains(res.Reason, "nobody waited") {
				t.Errorf("%+v %v", res, err)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("the run never ended")
}

func TestRunStopsAtItsLimitAndWhenCancelled(t *testing.T) {
	r := emptyRun(t)
	if res := waited(t, r, started(t, r, RunSpec{MaxDuration: 300 * time.Millisecond, Command: shell("sleep 60")})); res.Status != RunAborted || !strings.Contains(res.Reason, "limit") {
		t.Errorf("%+v", res)
	}
	res, err := CancelRun(r, started(t, r, RunSpec{Command: shell("sleep 60")}))
	if err != nil || res.Status != RunAborted || res.Reason != "cancelled" {
		t.Errorf("%+v %v", res, err)
	}
}

func TestDeadSupervisorReadsAsAborted(t *testing.T) {
	r := emptyRun(t)
	file := filepath.Join(t.TempDir(), "pids")
	id := started(t, r, RunSpec{Command: shell("echo $$ > " + file + ".me; echo $PPID > " + file + "; sleep 60")})
	supervisor := childPID(t, file)
	killAndWait(t, supervisor)
	if res := waited(t, r, id); res.Status != RunAborted || res.Reason != "supervisor died" {
		t.Errorf("%+v", res)
	}
	if _, err := os.Stat("/proc"); err == nil && !gone(childPID(t, file+".me")) {
		t.Error("the tool goes on without its supervisor")
	}
}

func TestExcludedFileNeedsAReason(t *testing.T) {
	r := emptyRun(t)
	id := started(t, r, RunSpec{Command: shell("echo x > shot.png")})
	waited(t, r, id)
	for name, c := range map[string][3]string{"no reason": {id, "shot.png", ""}, "no file": {id, "other.png", "x"}, "outside": {id, "../../state.json", "x"}, "no run": {"tool-9", "shot.png", "x"}, "odd id": {"../x", "shot.png", "x"}} {
		if _, err := r.ExcludeFile(c[0], c[1], c[2]); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	for range 2 {
		if list, err := r.ExcludeFile(id, "shot.png", "Có tên người thật"); err != nil || len(list) != 1 {
			t.Errorf("%+v %v", list, err)
		}
	}
}

func TestARunHasATemporaryFolderShortEnoughForABrowser(t *testing.T) {
	r := start(t, InitOptions{DossierPath: packDir(t, map[string]string{"SRS.md": "# SRS"})})
	long := filepath.Join(t.TempDir(), strings.Repeat("x", longestTemp))
	if err := os.MkdirAll(long, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", long)
	id := started(t, r, RunSpec{Command: shell(`printf %s "$TMPDIR" > tmp.txt; test -d "$TMPDIR"`)})
	res := waited(t, r, id)
	raw, _ := os.ReadFile(r.path("runs", id, "tmp.txt"))
	if res.Status != RunDone || len(raw) == 0 || len(raw) > longestTemp {
		t.Fatalf("%q, %+v", raw, res)
	}
	if _, err := os.Stat(string(raw)); !os.IsNotExist(err) {
		t.Errorf("%s was left behind: %v", raw, err)
	}
}
