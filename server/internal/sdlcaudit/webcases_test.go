package sdlcaudit

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func webCase(id string, edit ...func(*WebCase)) WebCase {
	c := WebCase{ID: id, Requirement: "FR-01", Title: "Case " + id, Steps: []string{"Do " + id}, Expected: []string{"Done"}}
	for _, e := range edit {
		e(&c)
	}
	return c
}

func TestCheckWebCasesNamesEachProblem(t *testing.T) {
	trace := Trace{Rows: []TraceRow{{ID: "FR-01"}, {ID: "FR-2"}}}
	if p := CheckWebCases([]WebCase{webCase("A"), webCase("B", func(c *WebCase) { c.Requirement = "fr 2" })}, trace); len(p) != 0 {
		t.Errorf("%q", p)
	}
	for want, edit := range map[string]func(*WebCase){
		"no requirement":         func(c *WebCase) { c.Requirement = "" },
		"in no document":         func(c *WebCase) { c.Requirement = "FR-99" },
		"no expected result":     func(c *WebCase) { c.Expected = nil },
		"no steps":               func(c *WebCase) { c.Steps = nil },
		"no title":               func(c *WebCase) { c.Title = "" },
		"same data, steps":       func(c *WebCase) { c.Steps = []string{"do a"} },
		"used twice":             func(c *WebCase) { c.ID = "A" },
		"without spaces":         func(c *WebCase) { c.ID = "TC 1" },
		"script X already runs ": func(c *WebCase) { c.AutoID = "X" },
	} {
		p := CheckWebCases([]WebCase{webCase("A", func(c *WebCase) { c.AutoID = "X" }), webCase("B", edit)}, trace)
		if len(p) != 1 || !strings.Contains(p[0], want) {
			t.Errorf("%s: %q", want, p)
		}
	}
}

// attempt is one try of a script in a Playwright report.
func attempt(status, message string, notes ...string) map[string]any {
	out := map[string]any{"status": status, "errors": []any{}, "annotations": []any{}}
	if message != "" {
		out["errors"] = []any{map[string]any{"message": message}}
	}
	if len(notes) == 2 {
		out["annotations"] = []any{map[string]any{"type": notes[0], "description": notes[1]}}
	}
	return out
}

func spec(title, status string, attempts ...map[string]any) map[string]any {
	return map[string]any{"title": title, "tests": []any{map[string]any{"expectedStatus": "passed", "status": status, "results": attempts}}}
}

func playJSON(t *testing.T, specs ...map[string]any) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"suites": []any{map[string]any{"title": "a.spec.mjs", "suites": []any{map[string]any{"specs": specs}}}}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func parsed(t *testing.T, cases []WebCase, specs ...map[string]any) []CaseResult {
	t.Helper()
	res, err := ParsePlaywrightJSON(playJSON(t, specs...), cases)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestScriptIDMustMatchTheReport(t *testing.T) {
	cases := []WebCase{webCase("TC-1"), webCase("TC-2", func(c *WebCase) { c.AutoID = "AUTO-7" })}
	if _, err := ParsePlaywrightJSON(playJSON(t, spec("TC-10: other", "expected", attempt("passed", ""))), cases); err == nil || !strings.Contains(err.Error(), "TC-10") {
		t.Error(err)
	}
	res := parsed(t, cases, spec("TC-1: a", "expected", attempt("passed", "")), spec("AUTO-7: b", "expected", attempt("passed", "")))
	if res[0].Status != CasePass || res[1].ID != "TC-2" || res[1].Status != CasePass {
		t.Errorf("%+v", res)
	}
	for _, titles := range [][]string{{"TC-1: a", "TC-9: b"}, {"no colon"}, {"TC-1: a"}} { // the last lacks AUTO-7
		if err := linkScripts(slices.Clone(cases), titles); err == nil {
			t.Errorf("%q was accepted", titles)
		}
	}
	if err := linkScripts(cases, []string{"TC-1: a", "AUTO-7: b"}); err != nil || cases[0].AutoID != "TC-1" {
		t.Error(err, cases[0])
	}
}

func TestPassOnRetryIsFlaky(t *testing.T) {
	res := parsed(t, []WebCase{webCase("A")}, spec("A: x", "flaky", attempt("failed", "Error: expect(received).toBe(expected)\n\nExpected: 1\nReceived: 2"), attempt("passed", "")))
	if res[0].Status != CaseFlaky || res[0].Attempts != 2 || !strings.Contains(res[0].Reason, "Received: 2") {
		t.Errorf("%+v", res)
	}
}

func TestCaseWithoutAScriptIsNotRun(t *testing.T) {
	if res := parsed(t, []WebCase{webCase("A")}); res[0].Status != CaseNotRun || res[0].Reason == "" {
		t.Errorf("%+v", res)
	}
}

func TestWorstScriptDecidesTheCase(t *testing.T) {
	res := parsed(t, []WebCase{webCase("A")}, spec("A: x", "expected", attempt("passed", "")), spec("A: y", "unexpected", attempt("failed", "Error: expect(a).toBe(b)")))
	if res[0].Status != CaseFail {
		t.Errorf("%+v", res)
	}
}

func TestMissingElementIsBlocked(t *testing.T) {
	missing := "\x1b[31mTimeoutError: locator.click: Timeout 10000ms exceeded.\x1b[39m\nCall log:\n  - waiting for getByRole('button', { name: 'Pay' })\n"
	for text, want := range map[string]string{
		missing: CaseBlocked,
		missing + "    - locator resolved to <button disabled>\n    - element is not enabled\n":                                                 CaseFail,
		"Error: page.goto: net::ERR_CONNECTION_REFUSED at http://shop.test/":                                                                    CaseBlocked,
		"Error: locator.click: Error: strict mode violation: getByText('a') resolved to 2 elements":                                             CaseBlocked,
		"ReferenceError: foo is not defined":                                                                                                    CaseBlocked,
		"AUDIT_BLOCKED: cannot sign in: the login form is still there":                                                                          CaseBlocked,
		"Error: expect(locator).toBeVisible() failed\n\nLocator: getByText('Paid')\nExpected: visible\nTimeout: 10000ms\nwaiting for getByText": CaseFail,
	} {
		if res := parsed(t, []WebCase{webCase("A")}, spec("A: x", "unexpected", attempt("failed", text), attempt("failed", text))); res[0].Status != want || res[0].Reason == "" {
			t.Errorf("%q: %+v", text, res[0])
		}
	}
}

func TestLostSessionBlocksTheRemainingCases(t *testing.T) {
	var cases []WebCase
	var specs []map[string]any
	for _, id := range []string{"A", "B", "C"} {
		cases = append(cases, webCase(id))
		specs = append(specs, spec(id+": x", "unexpected", attempt("failed", "Error: expect(received).toBe(expected)", "audit-blocked", "session expired")))
	}
	for _, c := range parsed(t, cases, specs...) {
		if c.Status != CaseBlocked || c.Reason != "mất phiên đăng nhập" {
			t.Errorf("%+v", c)
		}
	}
}

func TestExpectedFailureIsNoPass(t *testing.T) {
	s := spec("A: x", "expected", attempt("failed", "Error: expect(a).toBe(b)"))
	s["tests"].([]any)[0].(map[string]any)["expectedStatus"] = "failed"
	if res := parsed(t, []WebCase{webCase("A")}, s); res[0].Status != CaseBlocked {
		t.Errorf("%+v", res)
	}
}

func TestBlockedHostIsNamed(t *testing.T) {
	if res := parsed(t, []WebCase{webCase("A")}, spec("A: x", "expected", attempt("passed", "", "audit-hosts", "cdn.test"))); res[0].Status != CasePass || !strings.Contains(res[0].Reason, "cdn.test") {
		t.Errorf("%+v", res)
	}
}

func passes(id string) map[string]any { return spec(id+": x", "expected", attempt("passed", "")) }
