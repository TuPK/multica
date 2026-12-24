package sdlcaudit

import (
	"path/filepath"
	"strings"
	"testing"
)

const junit = `<?xml version="1.0"?><testsuites><testsuite name="s">
<testcase classname="Orders" name="TC-1: listed"/>
<testcase classname="Orders" name="wrong"><failure message="expected 1">at x</failure></testcase>
<testcase classname="Orders" name="broken"><error>no database</error></testcase>
<testcase classname="Orders" name="later"><skipped/></testcase></testsuite></testsuites>`

func TestImportJUnitCountsFailuresAndErrorsApart(t *testing.T) {
	res, err := readJUnit([]byte(junit), []WebCase{webCase("TC-1")})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range res {
		got[c.ID] = c.Status + " " + c.Reason
	}
	for id, want := range map[string]string{"TC-1": "PASS ", "Orders.wrong": "FAIL expected 1", "Orders.broken": "BLOCKED no database", "Orders.later": "NOT_RUN bộ test bỏ qua ca này"} {
		if got[id] != want {
			t.Errorf("%s: %q, want %q", id, got[id], want)
		}
	}
}

func TestImportRecognisesEachFormatByContent(t *testing.T) {
	r := emptyRun(t)
	r.Criteria.Thresholds.Load = map[string]LoadLimit{"List": {P95Ms: ms(1)}}
	files := packDir(t, map[string]string{
		"a.txt": junit, "b.txt": string(playJSON(t, passes("X"), spec("no id", "expected", attempt("passed", "")))),
		"c.txt": jtlHead + jtlRow(1, 5, "List", "200", "OK", true, 1),
		"d.txt": `{"lighthouseVersion":"13.9.1","finalDisplayedUrl":"http://shop.test/","audits":{"largest-contentful-paint":{"numericValue":9000}}}`,
		"e.txt": "hello", "f.txt": `{"a":1}`, "g.txt": "<html></html>", "h.txt": "",
	})
	for name, want := range map[string]string{"a": "junit", "b": "playwright", "c": "jtl", "d": "lighthouse"} {
		res, err := ImportResults(r, filepath.Join(files, name+".txt"))
		if err != nil || res.Conditions["format"] != want || len(res.Cases)+len(res.Pages)+len(res.Transactions) == 0 {
			t.Errorf("%s: %+v %v", want, res, err)
		}
		if want == "lighthouse" && res.Pages[0].Status != StatusNeedReview {
			t.Errorf("one sample decided a page: %+v", res.Pages)
		}
	}
	for _, name := range []string{"e", "f", "g", "h"} {
		if _, err := ImportResults(r, filepath.Join(files, name+".txt")); err == nil || !strings.Contains(err.Error(), name+".txt") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if m, err := r.Metrics(); err != nil || len(m) != 1 || m[0].Value != 1 {
		t.Errorf("%+v %v", m, err)
	}
}
