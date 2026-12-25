//go:build !windows

package sdlcaudit

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const shopProfile = `product: { name: Demo Shop, site: %s }
environment:
  base_url: %s
  allowed_hosts: [shop.test]
  disposable: %v
  login: { user_env: SHOP_USER, password_env: SHOP_PASSWORD }
`

// webRun is an audit with stored cases, on a machine whose Playwright is a shell script. The
// script lists the titles and then reports each of them with the given result.
func webRun(t *testing.T, profile string, cases []WebCase, specs ...map[string]any) (*Run, WebOptions) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	r := start(t, InitOptions{DossierPath: packDir(t, map[string]string{"SRS.md": srs, ProfileFile: profile})})
	if err := writeJSON(r.path("trace.json"), Trace{}); err != nil {
		t.Fatal(err)
	}
	if rep, err := r.CheckWeb(cases, &MainFunctions{Functions: []MainFunction{{Name: "Search", Requirements: []string{"FR-01"}}}}); err != nil || len(rep.Problems) > 0 {
		t.Fatal(rep, err)
	}
	installed(t, toolsDir(home))
	report := filepath.Join(home, "report.json")
	if err := os.WriteFile(report, playJSON(t, specs...), 0o644); err != nil {
		t.Fatal(err)
	}
	path := os.Getenv("PATH")
	fakeTools(t, map[string]string{"chromium": "exit 0", "node": `case "$1" in --version) echo v24.0.0; exit 0;; --input-type*) exit 1;; esac
echo "$*" >> ` + home + `/calls
echo "typed $SHOP_PASSWORD"
` + fakePlayEnv + `=` + report + ` exec ` + os.Args[0]})
	t.Setenv("PATH", os.Getenv("PATH")+":"+path)
	scripts := packDir(t, map[string]string{"a.spec.mjs": `import { test, expect } from "audit-web";`})
	return r, WebOptions{Scripts: scripts, Home: home}
}

const fakePlayEnv = "AUDIT_TEST_PLAYWRIGHT"

// fakePlaywright writes what the report says about the titles it was asked to run.
func fakePlaywright(from string) error {
	var rep struct {
		Suites []struct {
			Suites []struct {
				Specs []map[string]any `json:"specs"`
			} `json:"suites"`
		} `json:"suites"`
	}
	var j toolJob
	if err := errors.Join(readJSON(from, &rep), readJSON(os.Getenv("AUDIT_JOB"), &j)); err != nil {
		return err
	}
	specs := &rep.Suites[0].Suites[0].Specs
	*specs = slices.DeleteFunc(*specs, func(s map[string]any) bool {
		id, _, _ := strings.Cut(s["title"].(string), ":")
		return !j.List && !slices.Contains(j.Titles, id)
	})
	return writeJSON(j.Report, rep)
}

func profileFor(site, url string, disposable bool) string {
	return fmt.Sprintf(shopProfile, site, url, disposable)
}

func ranWeb(t *testing.T, r *Run, o WebOptions) (RunResult, map[string]CaseResult) {
	t.Helper()
	res, err := r.StartWeb(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status == RunRunning {
		res = waited(t, r, res.ID)
	}
	out := map[string]CaseResult{}
	for _, c := range res.Cases {
		out[c.ID] = c
	}
	return res, out
}

func mutating(c *WebCase)    { c.Mutates = true }
func destructive(c *WebCase) { c.Destructive = true }

func TestWebRunStoresCasesAndRatios(t *testing.T) {
	r, o := webRun(t, profileFor("test", "http://shop.test/app", false), []WebCase{webCase("A"), webCase("B", mutating), webCase("C")}, passes("A"), passes("B"))
	res, cases := ranWeb(t, r, o)
	if res.Status != RunDone || cases["A"].Status != CasePass || cases["B"].Status != CasePass || cases["C"].Status != CaseNotRun {
		t.Fatalf("%+v", res)
	}
	calls := string(readFile(t, filepath.Join(o.Home, "calls")))
	if !strings.Contains(calls, "--workers=4") || !strings.Contains(calls, "--workers=1") {
		t.Errorf("cases that change data did not run apart: %s", calls)
	}
	m, err := r.Metrics()
	if err != nil || len(m) != 4 || m[0].Name != "automation.case_coverage_pct" || int(m[0].Value) != 66 {
		t.Errorf("%+v %v", m, err)
	}
	if again, _ := ranWeb(t, r, o); again.ID != res.ID {
		t.Error("the same scripts ran twice")
	}
	if o.Again = true; true {
		if again, _ := ranWeb(t, r, o); again.ID == res.ID {
			t.Error("--again gave the old result")
		}
	}
	if left, _ := filepath.Glob(filepath.Join(toolsDir(o.Home), "work", "*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestDestructiveCaseNeedsADisposableEnvironment(t *testing.T) {
	for _, disposable := range []bool{false, true} {
		r, o := webRun(t, profileFor("test", "http://shop.test", disposable), []WebCase{webCase("A"), webCase("B", destructive)}, passes("A"), passes("B"))
		if _, cases := ranWeb(t, r, o); (cases["B"].Status == CasePass) != disposable {
			t.Errorf("disposable %v: %+v", disposable, cases["B"])
		}
	}
}

func TestProductionRunsOnlyReadCases(t *testing.T) {
	r, o := webRun(t, profileFor("production", "http://shop.test", true), []WebCase{webCase("A"), webCase("B", destructive), webCase("C", mutating)}, passes("A"), passes("B"), passes("C"))
	if _, cases := ranWeb(t, r, o); cases["A"].Status != CasePass || cases["B"].Status != CaseNotRun || cases["C"].Status != CaseNotRun {
		t.Errorf("%+v", cases)
	}
}

func TestMissingBaseURLIsNotRun(t *testing.T) {
	r, o := webRun(t, profileFor("test", `""`, false), []WebCase{webCase("A")}, passes("A"))
	res, cases := ranWeb(t, r, o)
	if res.Status != RunNotRun || cases["A"].Status != CaseNotRun || !strings.Contains(cases["A"].Reason, "base_url") {
		t.Errorf("%+v", res)
	}
	for url, want := range map[string]string{"http://evil.test": RunNotRun, "http://shop.test.evil.io": RunNotRun, "ftp://shop.test": RunNotRun, "http://127.0.0.1:9": RunDone, "http://shop.test": RunDone} {
		o.BaseURL = url
		if res, _ := ranWeb(t, r, o); res.Status != want {
			t.Errorf("%s: %+v", url, res)
		}
	}
}

func TestMissingToolsAreNotRun(t *testing.T) {
	r, o := webRun(t, profileFor("test", "http://shop.test", false), []WebCase{webCase("A")}, passes("A"))
	o.Home = t.TempDir()
	if res, _ := ranWeb(t, r, o); res.Status != RunNotRun || !strings.Contains(res.Reason, "doctor --install") {
		t.Errorf("%+v", res)
	}
}

func TestScriptsMayOnlyTest(t *testing.T) {
	hosts := []string{"shop.test"}
	head := `import { test, expect } from "audit-web";` + "\n"
	for name, body := range map[string]string{
		"starts programs":   head + `import { exec } from 'node:child_process';`,
		"loads dynamically": head + "await import(`node:fs`);",
		"calls elsewhere":   head + `await page.goto("https://evil.test/x");`,
		"compares nothing":  `import { test } from "audit-web";`,
	} {
		if _, err := readScripts(packDir(t, map[string]string{"a.spec.mjs": body}), hosts); err == nil {
			t.Errorf("a script that %s was accepted", name)
		}
	}
	if _, err := readScripts(packDir(t, map[string]string{"a.spec.mjs": head + `import x from "./lib/x.mjs"; page.goto("http://shop.test/a")`, "lib/x.mjs": ""}), hosts); err != nil {
		t.Error(err)
	}
	if _, err := readScripts(t.TempDir(), hosts); err == nil {
		t.Error("a folder without scripts was accepted")
	}
}

func TestCredentialsNeverReachTheResultFiles(t *testing.T) {
	const pass = `demo-"pass"&9`
	t.Setenv("SHOP_PASSWORD", pass)
	r, o := webRun(t, profileFor("test", "http://shop.test", false), []WebCase{webCase("A")},
		spec("A: x", "unexpected", attempt("failed", `Error: expect(received).toBe(`+pass+`)`)))
	res, cases := ranWeb(t, r, o)
	if cases["A"].Status != CaseFail || !strings.Contains(cases["A"].Reason, "***") {
		t.Errorf("%+v", res)
	}
	dir := r.path("runs", res.ID)
	log := string(readFile(t, filepath.Join(dir, outputFile)))
	if !strings.Contains(log, "typed ***") {
		t.Errorf("%q", log)
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("trace")
	fmt.Fprint(w, "fill demo-%22pass%22%269")
	_ = z.Close()
	if err := os.WriteFile(filepath.Join(dir, "trace.zip"), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	gone, err := (&Job{Run: r, Dir: dir}).scrub()
	if err != nil || !gone["trace.zip"] {
		t.Errorf("a trace with the password stayed: %v %v", gone, err)
	}
	err = filepath.WalkDir(r.Dir, func(p string, e os.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() && (bytes.Contains(readFile(t, p), []byte(pass)) || bytes.Contains(readFile(t, p), []byte(`demo-\"pass`))) {
			t.Errorf("%s holds the password", p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTheAddressOfTheProfileNeedsNoPortAmongTheAllowedHosts(t *testing.T) {
	r := &Run{}
	r.State.Profile.Environment = Environment{BaseURL: "http://test.shop.example.com:8080", AllowedHosts: []string{"test.shop.example.com"}}
	if _, hosts, why := r.target(""); why != "" || !slices.Contains(hosts, "test.shop.example.com:8080") {
		t.Errorf("%v %s", hosts, why)
	}
	if _, _, why := r.target("http://test.shop.example.com:9090"); why == "" {
		t.Error("another port of the host is allowed")
	}
}
