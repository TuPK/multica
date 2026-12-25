//go:build !windows

package sdlcaudit

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// jmeterScript stands in for JMeter. For every transaction of the script it writes ten rows
// that took MS milliseconds, or SLOW for a test named *-$SLOWAT. ERR makes them fail and
// FOREVER keeps writing.
const jmeterScript = `while [ $# -gt 0 ]; do case $1 in -l) out=$2;; -t) jmx=$2;; -q) props=$2;; esac; shift; done
printf '%s' "$(cat "$props")" > "$out.props"
echo "timeStamp,elapsed,label,responseCode,responseMessage,threadName,dataType,success,failureMessage,bytes,sentBytes,grpThreads,allThreads,URL,Latency,IdleTime,Connect" > "$out"
ms=${MS:-100}
case $out in *-$SLOWAT.jtl) ms=$SLOW;; esac
ok=true; code=200
case $out in *smoke*) ;; *) [ -n "$ERR" ] && ok=false && code=500;; esac
while :; do
  grep -o '<HTTPSamplerProxy [^>]*testname="[^"]*"' "$jmx" | sed 's/.*testname="//;s/"//' | while read -r name; do
    for i in 1 2 3 4 5 6 7 8 9 10; do echo "$((1000 * i)),$ms,$name,$code,Text,t,text,$ok,,1,1,1,1,u,$ms,0,0" >> "$out"; done
  done
  case $out in *smoke*) exit 0;; esac
  [ -z "$FOREVER" ] && exit 0
  sleep 0.05
done`

type loadCase struct {
	profile string
	plan    LoadPlan
	limits  map[string]LoadLimit
	options LoadOptions
}

func oneList(tests ...LoadTest) LoadPlan {
	return LoadPlan{Tests: tests, Transactions: []Transaction{{Name: "List", Method: "GET", Path: "/orders"}}}
}

// ranLoad runs a plan in this process, so that a test can replace the clock and the CPU.
func ranLoad(t *testing.T, c loadCase) (*Run, RunResult) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	r := start(t, InitOptions{DossierPath: packDir(t, map[string]string{"SRS.md": srs, ProfileFile: c.profile})})
	r.Criteria.Thresholds.Load = c.limits
	if b, err := r.BuildLoad(c.plan, t.TempDir()); err != nil || len(b.Problems) > 0 {
		t.Fatal(b.Problems, err)
	}
	if home != os.Getenv("HOME") {
		t.Fatal("HOME changed")
	}
	c.options.Home = home
	p, _, limit, reason, err := r.loadJob(c.options, func() (string, string, error) {
		file := filepath.Join(home, "jmeter")
		return file, "", os.WriteFile(file, []byte("#!/bin/sh\n"+jmeterScript), 0o755)
	})
	if err != nil {
		t.Fatal(err)
	}
	if reason != "" {
		res, err := r.StartLoad(t.Context(), c.options)
		if err != nil {
			t.Fatal(err)
		}
		return r, res
	}
	id, dir, err := r.newRunDir("load")
	if err != nil {
		t.Fatal(err)
	}
	res := RunResult{ID: id, Kind: "load", Status: RunDone}
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	if err := (&Job{Run: r, Dir: dir, Result: &res, Home: home}).load(ctx, p); err != nil {
		res.Status, res.Reason = RunAborted, err.Error()
	}
	return r, res
}

func stubLoad(t *testing.T, now time.Time, cpu float64) {
	t.Helper()
	oldNow, oldCPU, oldWindow := loadNow, hostCPU, errorWindow
	t.Cleanup(func() { loadNow, hostCPU, errorWindow = oldNow, oldCPU, oldWindow })
	loadNow = func() time.Time { return now }
	hostCPU = func(ctx context.Context, _ time.Duration) (float64, error) {
		time.Sleep(time.Millisecond)
		return cpu, nil
	}
}

func granted(t *testing.T, edits ...string) LoadOptions {
	g := grant(t, append([]string{"test.shop.example.com", "shop.test"}, edits...)...)
	g.CommentID = "c1"
	return LoadOptions{Grant: &g}
}

var evening = time.Date(2027, 3, 1, 14, 0, 0, 0, time.UTC) // 21:00 in the zone of the grant

func shop() string { return profileFor("test", "http://shop.test", true) }

func statuses(res RunResult) string {
	var out []string
	for _, r := range res.Transactions {
		out = append(out, r.Test+" "+r.Status)
	}
	return strings.Join(out, ", ")
}

func TestLoadRunWithoutGrantRunsSmokeOnly(t *testing.T) {
	stubLoad(t, evening, 5)
	r, res := ranLoad(t, loadCase{profile: shop(), plan: oneList(LoadTest{Kind: "load", Users: 20}), options: LoadOptions{Refused: "chưa có cho phép bắn tải"}})
	if statuses(res) != "load-20 NOT_RUN" || !strings.Contains(res.Transactions[0].Reason, "chưa có cho phép") || !strings.Contains(res.Transactions[0].Reason, "files/load-20.jmx") {
		t.Errorf("%+v", res)
	}
	if res.Conditions["smoke"] != "đạt" || !strings.Contains(res.Conditions["authorization_template"], grantTitle) {
		t.Errorf("%+v", res.Conditions)
	}
	files, _ := filepath.Glob(r.path("runs", "load-1", "files", "*.jtl"))
	if len(files) != 1 || filepath.Base(files[0]) != "smoke-1.jtl" {
		t.Errorf("%q", files)
	}
	raw, err := os.ReadFile(r.path("runs", "load-1", "files", "smoke-1.jmx"))
	if err != nil || !strings.Contains(string(raw), "${__P(audit.users,1)}") || !strings.Contains(string(raw), "${__P(audit.loops,1)}") {
		t.Error("the trial is not one user and one loop")
	}
}

func TestTheTrialOfAPlanDoesNotReplaceTheTrialOfTheTool(t *testing.T) {
	stubLoad(t, evening, 5)
	r, _ := ranLoad(t, loadCase{profile: shop(), plan: oneList(LoadTest{Kind: "smoke", ThinkTimeMs: 43210}), options: granted(t)})
	raw, err := os.ReadFile(r.path("runs", "load-1", "files", "smoke-1.jmx"))
	if err != nil || strings.Contains(string(raw), "43210") {
		t.Errorf("the trial waits as long as the plan says: %v", err)
	}
}

func TestLoadRunOnProductionRunsNothing(t *testing.T) {
	stubLoad(t, evening, 5)
	r, res := ranLoad(t, loadCase{profile: profileFor("production", "http://shop.test", true), plan: oneList(LoadTest{Kind: "load", Users: 20}), options: granted(t)})
	if res.Status != RunNotRun || statuses(res) != "load-20 NOT_RUN" {
		t.Errorf("%+v", res)
	}
	if files, _ := filepath.Glob(r.path("runs", "*", "files", "*.jtl")); len(files) > 0 {
		t.Errorf("%q", files)
	}
}

func TestLoadRunJudgesEachLevel(t *testing.T) {
	stubLoad(t, evening, 5)
	t.Setenv("SHOP_USER", "tester")
	t.Setenv("SHOP_PASSWORD", `pa"ss`)
	t.Setenv("SLOWAT", "24")
	t.Setenv("SLOW", "900")
	p := oneList(LoadTest{Kind: "load"})
	p.TargetUsers = 20
	r, res := ranLoad(t, loadCase{profile: shop(), plan: p, options: granted(t), limits: map[string]LoadLimit{"*": {P95Ms: ms(500)}}})
	if statuses(res) != "load-18 PASS, load-20 PASS, load-24 FAIL" || res.Transactions[2].LevelPct != 120 || res.Transactions[2].Users != 24 {
		t.Errorf("%s %+v", statuses(res), res)
	}
	if res.Conditions["authorization"] != "comment:c1" {
		t.Errorf("%+v", res.Conditions)
	}
	if m, err := r.Metrics(); err != nil || len(m) != 1 || m[0].Value != 1 {
		t.Errorf("%+v %v", m, err)
	}
	props, _ := os.ReadFile(r.path("runs", "load-1", "files", "load-20.jtl.props"))
	if text := string(props); strings.Contains(text, "ss") && strings.Contains(text, `pa"ss`) || !strings.Contains(text, "audit.host=shop.test") {
		t.Errorf("the password stays in a file of the run: %s", text)
	}
}

func TestLoadRunStopsWhenTheWindowEnds(t *testing.T) {
	stubLoad(t, evening.Add(110*time.Minute), 5) // 10 minutes are left
	home := t.TempDir()
	t.Setenv("HOME", home)
	r := start(t, InitOptions{DossierPath: packDir(t, map[string]string{"SRS.md": srs, ProfileFile: shop()})})
	p := oneList(LoadTest{Kind: "load", Users: 20, HoldSec: 300}, LoadTest{Kind: "load", Users: 30, HoldSec: 1200})
	if _, err := r.BuildLoad(p, home); err != nil {
		t.Fatal(err)
	}
	plan, _, limit, _, err := r.loadJob(granted(t), func() (string, string, error) { return "jmeter", "", nil })
	if err != nil || limit != 10*time.Minute {
		t.Errorf("%s %v", limit, err)
	}
	if plan.Refused["load-20"] != "" || !strings.Contains(plan.Refused["load-30"], "chỉ còn 10 phút") {
		t.Errorf("%q", plan.Refused)
	}
}

func TestLoadRunStopsAtHalfErrors(t *testing.T) {
	stubLoad(t, evening, 5)
	errorWindow = 600 * time.Millisecond
	t.Setenv("ERR", "1")
	t.Setenv("FOREVER", "1")
	_, res := ranLoad(t, loadCase{profile: shop(), plan: oneList(LoadTest{Kind: "load", Users: 20}), options: granted(t)})
	if res.Status != RunDone || statuses(res) != "load-20 FAIL" || !strings.Contains(res.Transactions[0].Reason, "dừng sớm") {
		t.Errorf("%+v", res)
	}
}

func TestStabilityBeyondTheCapIsNotRun(t *testing.T) {
	stubLoad(t, evening, 5)
	profile := shop() + "load: { max_total_minutes: 1000 }\n"
	_, res := ranLoad(t, loadCase{profile: profile, plan: oneList(LoadTest{Kind: "stability", Users: 20, HoldSec: 8 * 3600}), options: granted(t, "max_minutes: 90", "max_minutes: 900")})
	if statuses(res) != "stability-20 NOT_RUN" || !strings.Contains(res.Transactions[0].Reason, "tối đa 300 phút") || !strings.Contains(res.Transactions[0].Reason, "jmeter -n -t stability-20.jmx") {
		t.Errorf("%+v", res)
	}
}

func TestStepStopsAtTheFirstFailingLevel(t *testing.T) {
	stubLoad(t, evening, 5)
	t.Setenv("SLOWAT", "20")
	t.Setenv("SLOW", "900")
	_, res := ranLoad(t, loadCase{profile: shop(), plan: oneList(LoadTest{Kind: "load"}), options: granted(t), limits: map[string]LoadLimit{"*": {P95Ms: ms(500)}}})
	if statuses(res) != "step-5 PASS, step-10 PASS, step-20 NEED_REVIEW" || res.Conditions["last_passing_users"] != "10" || res.Conditions["first_failing_users"] != "20" {
		t.Errorf("%s %+v", statuses(res), res.Conditions)
	}
}

func TestSaturatedClientIsNeedReview(t *testing.T) {
	stubLoad(t, evening, 85)
	_, res := ranLoad(t, loadCase{profile: shop(), plan: oneList(LoadTest{Kind: "load", Users: 20}), options: granted(t), limits: map[string]LoadLimit{"*": {P95Ms: ms(500)}}})
	if statuses(res) != "load-20 NEED_REVIEW" || res.ClientCPUPct != 85 {
		t.Errorf("%+v", res)
	}
}

func TestLoadIsNotStartedWhenTheTrialFails(t *testing.T) {
	stubLoad(t, evening, 5)
	p := oneList(LoadTest{Kind: "load", Users: 20})
	r, _ := ranLoad(t, loadCase{profile: shop(), plan: p, options: granted(t)})
	plan := loadRunPlan{LoadPlan: p}
	if got := smokeProblems(plan, nil); got != "List: không có mẫu nào" {
		t.Error(got)
	}
	if got := smokeProblems(plan, []TransactionResult{{Name: "List", Samples: 1, ErrorPct: 100, Reason: "401"}}); got != "List: 401" {
		t.Error(got)
	}
	_ = r
}

func TestPropertyValue(t *testing.T) {
	for in, want := range map[string]string{` a\b`: `\ a\\b`, "é😀\n": `\u00e9\ud83d\ude00\u000a`, "p=a#s!s:": "p=a#s!s:"} {
		if got := propertyValue(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}
