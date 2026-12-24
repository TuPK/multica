//go:build !windows

package sdlcaudit

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func screen(id, path string) Screen { return Screen{ID: id, Title: "Screen " + id, Path: path} }

func TestCheckScreensNamesEachProblem(t *testing.T) {
	good := screen("orders", "/orders")
	good.States = []ScreenState{{Name: "error", Steps: []string{"fail **/orders", "wait 100", "fill #code = a = b"}}}
	if p := CheckScreens([]Screen{good}); len(p) != 0 {
		t.Errorf("%q", p)
	}
	for want, s := range map[string]Screen{
		"used twice":        screen("orders", "/x"),
		"must start with /": screen("a", "https://evil.test/"),
		"must be letters":   screen("../a", "/x"),
		"no title":          {ID: "a", Path: "/x"},
		"use goto, click":   {ID: "a", Title: "a", Path: "/x", States: []ScreenState{{Name: "s", Steps: []string{"eval alert(1)"}}}},
		"not complete":      {ID: "a", Title: "a", Path: "/x", States: []ScreenState{{Name: "s", Steps: []string{"click"}}}},
	} {
		if p := CheckScreens([]Screen{good, s}); len(p) != 1 || !strings.Contains(p[0], want) {
			t.Errorf("%s: %q", want, p)
		}
	}
	if _, err := ParseSteps([]string{"fail /x"}, false); err == nil {
		t.Error("a measurement may not break the page")
	}
}

// captureRun is an audit without an environment: the plan is checked and nothing is opened.
func captureRun(t *testing.T) (*Run, WebOptions) {
	r := emptyRun(t)
	return r, WebOptions{Home: t.TempDir()}
}

func TestCheckScreensCapsAtThirtyAndListsTheRest(t *testing.T) {
	r, o := captureRun(t)
	var list []Screen
	for i := range 32 {
		s := screen(fmt.Sprintf("s%02d", i), "/x")
		s.Main = i >= 10
		list = append(list, s)
	}
	plan, err := r.StartCapture(t.Context(), list, o)
	if err != nil || !slices.Equal(plan.NotCaptured, []string{"s08", "s09"}) || len(plan.Run.Cases) != maxScreens {
		t.Fatalf("%+v %v", plan, err)
	}
	all, err := r.Screens()
	if err != nil || len(all) != 32 || !strings.Contains(all[9].Reason, "30") {
		t.Errorf("%d %+v %v", len(all), all[9], err)
	}
}

func TestScreenNotInTheInventoryIsNamed(t *testing.T) {
	inv := Inventory{Items: []Item{{Kind: "screen", Key: "/orders"}, {Kind: "screen", Key: "/orders/{}"}, {Kind: "screen", Key: "/users"}, {Kind: "api", Key: "GET /help"}}}
	unknown, left := strangeScreens([]Screen{screen("a", "/orders?x=1"), screen("b", "/orders/7"), screen("c", "/help")}, inv)
	if !slices.Equal(unknown, []string{"c /help"}) || !slices.Equal(left, []string{"/users"}) {
		t.Errorf("%q %q", unknown, left)
	}
}

func screens(t *testing.T, r *Run, list ...ScreenResult) {
	t.Helper()
	res := RunResult{ID: "capture-1", Kind: "capture", Status: RunDone, StartedAt: time.Now()}
	for _, s := range list {
		s.Status = RunDone
		if err := writeJSON(r.path("screens", s.ID+".json"), s); err != nil {
			t.Fatal(err)
		}
		res.Cases = append(res.Cases, CaseResult{ID: s.ID, Status: CasePass})
	}
	if err := writeJSON(r.path("runs", res.ID, runFile), res); err != nil {
		t.Fatal(err)
	}
}

func TestAxeViolationAnswersTheItemNo(t *testing.T) {
	r := emptyRun(t)
	screens(t, r,
		ScreenResult{ID: "a", Axe: []AxeHit{{Rule: "color-contrast", Target: "#create", Summary: "2.1"}}, AxePassed: []string{"label"}, AxeAbsent: []string{"image-alt"}, AxeUnsure: []string{"link-name"}},
		ScreenResult{ID: "b", AxePassed: []string{"color-contrast", "label", "image-alt", "link-name"}})
	for key, want := range map[[2]string]string{
		{"axe:color-contrast", "a"}: "no", {"axe:color-contrast", "b"}: "yes", {"axe:color-contrast", ""}: "no",
		{"axe:image-alt", "a"}: "na", {"axe:image-alt", ""}: "yes", {"axe:label", ""}: "yes",
		{"axe:link-name", "a"}: "open", {"axe:link-name", ""}: "open", {"axe:label", "zz"}: "open",
	} {
		a, ok := auto(t, r, key[0], key[1])
		if !ok {
			a.Value = "open"
		}
		if a.Value != want {
			t.Errorf("%v: %q, want %q", key, a.Value, want)
		}
		if a.Value == "no" && (len(a.Evidence) != 1 || r.runHolds(a.Evidence[0]) != nil || !strings.Contains(a.Reason, "#create")) {
			t.Errorf("%+v", a)
		}
	}
}

func TestNoAxeViolationLeavesOtherContrastItemsOpen(t *testing.T) {
	r := emptyRun(t)
	screens(t, r, ScreenResult{ID: "a", AxePassed: []string{"color-contrast"}})
	r.Criteria.Checklists["ui"] = Checklist{ID: "ui", Items: []ChecklistItem{{ID: "1", Text: "Chữ đủ tương phản?", Auto: "axe:color-contrast"}, {ID: "2", Text: "Màu sắc dễ nhìn?"}}}
	if list := r.AutoAnswers("ui", "a"); len(list) != 1 || list[0].Item != "1" || list[0].Value != "yes" {
		t.Errorf("%+v", list)
	}
}

func TestDOMChecks(t *testing.T) {
	r := emptyRun(t)
	none, some := []string{}, []string{`input#code "Mã đơn"`}
	screens(t, r, ScreenResult{ID: "good", PageTitle: "Orders", Unreachable: &none},
		ScreenResult{ID: "bad", Unreachable: &some, Overflow: []int{390}, ConsoleErrors: []string{"x"}, Jumps: []string{"b"},
			DOM:    ScreenDOM{Required: 2, Unmarked: []string{"input#a"}, NewWindow: 1, SilentLinks: []string{"a"}},
			States: []StateResult{{Invalid: 1, SilentErrors: []string{"input#a"}}}},
		ScreenResult{ID: "long"})
	for name, want := range map[string][3]string{
		"title": {"yes", "no", "no"}, "unreachable": {"yes", "no", "open"}, "horizontal_scroll": {"yes", "no", "yes"}, "console": {"yes", "no", "yes"},
		"required_marks": {"na", "no", "na"}, "new_window_links": {"na", "no", "na"}, "error_text": {"open", "no", "open"}, "tab_order": {"yes", "open", "yes"},
	} {
		for i, id := range []string{"good", "bad", "long"} {
			a, ok := auto(t, r, "dom:"+name, id)
			if !ok {
				a.Value = "open"
			}
			if a.Value != want[i] {
				t.Errorf("%s of %s: %q, want %q", name, id, a.Value, want[i])
			}
		}
	}
}

func TestDefaultScreenQuestionsHaveASource(t *testing.T) {
	for _, l := range emptyRun(t).Criteria.Checklists {
		for _, q := range l.Items {
			if _, ok := autoSource(q.Auto); !ok && (strings.HasPrefix(q.Auto, "axe:") || strings.HasPrefix(q.Auto, "dom:")) {
				t.Errorf("%s: nothing answers %s", q.ID, q.Auto)
			}
		}
	}
}

func TestScreenThatCannotBeReachedStaysOpen(t *testing.T) {
	r, o := captureRun(t)
	plan, err := r.StartCapture(t.Context(), []Screen{screen("a", "/x")}, o)
	if err != nil || plan.Run.Status != RunNotRun {
		t.Fatalf("%+v %v", plan, err)
	}
	if _, ok := auto(t, r, "dom:title", "a"); ok {
		t.Error("a screen nobody opened was judged")
	}
	if c, err := r.caseResults(); err != nil || len(c) != 0 {
		t.Errorf("a screen counts as a test case: %v %v", c, err)
	}
	if s, err := r.Subjects("uiux"); err != nil || !slices.Contains(s, "a") && !slices.Contains(s, "") {
		t.Errorf("%v %v", s, err)
	}
}

func TestCaptureWaitsForTheEnvironmentLock(t *testing.T) {
	r, o := webRun(t, profileFor("test", "http://shop.test", false), []WebCase{webCase("A")}, passes("A"))
	release, _, err := LockEnvironment(t.Context(), o.Home, "shop.test:80")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := r.StartCapture(t.Context(), []Screen{screen("a", "/x")}, WebOptions{Home: o.Home})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if calls, _ := filepath.Glob(r.path("runs", plan.Run.ID, outputFile)); len(calls) != 0 {
		t.Error("the capture started while another test held the environment")
	}
	release()
	waited(t, r, plan.Run.ID)
	if calls, _ := filepath.Glob(r.path("runs", plan.Run.ID, outputFile)); len(calls) != 1 {
		t.Error("the capture never started")
	}
}

func TestPictureOfAScreenIsEvidence(t *testing.T) {
	r := auditRun(t)
	if err := errors.Join(writeJSON(r.path("runs", "capture-1", "result.json"), RunResult{ID: "capture-1", Kind: "capture", Cases: []CaseResult{{ID: "orders"}}}),
		os.MkdirAll(r.path("screens"), 0o755), os.WriteFile(r.path("screens", "orders-error.png"), []byte("x"), 0o644)); err != nil {
		t.Fatal(err)
	}
	for file, ok := range map[string]bool{"orders-error.png": true, "orders-loading.png": false} {
		if err := r.runHolds(Evidence{Type: "run", RunID: "capture-1", CaseID: "orders", Path: file}); (err == nil) != ok {
			t.Errorf("%s: %v", file, err)
		}
	}
}
