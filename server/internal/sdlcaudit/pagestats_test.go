package sdlcaudit

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

var pageRules = Thresholds{PageStatistic: "median", PageOKPct: 75, Page: map[string]PageLimit{
	"LCP": {Max: 2500, Required: true}, "CLS": {Max: 0.1, Required: true}, "INP": {Max: 200, Required: true}, "SI": {Max: 3000}, "TTI": {Max: 5000, Required: true}}}

func lcp(values ...float64) []map[string]float64 {
	var out []map[string]float64
	for _, v := range values {
		out = append(out, map[string]float64{"LCP": v, "CLS": 0})
	}
	return out
}

var coldPage = PageCase{ID: "home", Path: "/", Mode: "cold"}

func judged(samples []map[string]float64, edit ...func(*PageCase)) PageResult {
	c := coldPage
	for _, e := range edit {
		e(&c)
	}
	return JudgePage(PageResult{ID: c.ID, Mode: c.Mode, Samples: samples}, c, pageRules)
}

// quiet makes the machine as busy as cpu says.
func quiet(t *testing.T, cpu float64) {
	t.Helper()
	old, oldLimit := hostCPU, quietTimeout
	hostCPU = func(context.Context, time.Duration) (float64, error) { return cpu, nil }
	quietTimeout = 20 * time.Millisecond
	t.Cleanup(func() { hostCPU, quietTimeout = old, oldLimit })
}

func measured(t *testing.T, values ...float64) PageResult {
	t.Helper()
	all := lcp(values...)
	res, _, err := measurePage(t.Context(), coldPage, pageRules, func(n int) (map[string]float64, error) { return all[n-1], nil })
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestSpreadIsMaxMinusMinOverMedian(t *testing.T) {
	quiet(t, 0)
	_, spread := Aggregate(lcp(1000, 1210, 1100), "median", nil)
	if math.Abs(spread["LCP"]-19.0909) > 0.001 {
		t.Error(spread)
	}
	if p := measured(t, 1000, 1210, 1100); len(p.Samples) != 3 || p.Value["LCP"] != 1100 {
		t.Errorf("%+v", p)
	}
	if v, _ := Aggregate(lcp(1000, 1200, 1400, 2400), "mean", nil); v["LCP"] != 1500 {
		t.Error(v)
	}
}

func TestSpreadOver20AddsRunsUpToFive(t *testing.T) {
	quiet(t, 0)
	if p := measured(t, 2000, 2400, 2600, 2400, 2400, 1); len(p.Samples) != 5 {
		t.Errorf("%d samples", len(p.Samples))
	}
}

func TestSpreadOnOneSideOfTheLimitDecides(t *testing.T) {
	quiet(t, 0)
	if p := measured(t, 60, 90, 150); len(p.Samples) != 3 || p.Status != StatusPass {
		t.Errorf("%+v", p)
	}
	if p := measured(t, 4000, 5000, 9000); len(p.Samples) != 3 || p.Status != StatusFail {
		t.Errorf("%+v", p)
	}
}

func TestStillUnstableIsNeedReview(t *testing.T) {
	quiet(t, 0)
	if p := measured(t, 1000, 3000, 1000, 3000, 1000); p.Status != StatusNeedReview || !strings.Contains(p.Reason, "LCP") {
		t.Errorf("%+v", p)
	}
}

func TestZeroMedianDoesNotDivideByZero(t *testing.T) {
	limits := map[string]PageLimit{"CLS": {Max: 0.1, Required: true}}
	for last, want := range map[float64]float64{0.05: 0, 0.3: 100, 0: 0} {
		_, spread := Aggregate([]map[string]float64{{"CLS": 0}, {"CLS": 0}, {"CLS": last}}, "median", limits)
		if spread["CLS"] != want {
			t.Errorf("%v: %v", last, spread)
		}
	}
}

func TestTTIAbsentIsNotApplicable(t *testing.T) {
	if p := judged(lcp(1000, 1000, 1000)); p.Status != StatusPass || !strings.Contains(p.Reason, "TTI không áp dụng") {
		t.Errorf("%+v", p)
	}
}

func TestINPOnlyFromFlowMode(t *testing.T) {
	if p := judged(lcp(1000, 1000, 1000)); strings.Contains(p.Reason, "INP") {
		t.Errorf("%+v", p)
	}
	flow := func(c *PageCase) { c.Mode = "flow" }
	if p := judged([]map[string]float64{{"INP": 300, "CLS": 0}}, flow); p.Status != StatusFail || strings.Contains(p.Reason, "LCP") {
		t.Errorf("%+v", p)
	}
	if p := judged([]map[string]float64{{"CLS": 0}}, flow); p.Status != StatusNeedReview || !strings.Contains(p.Reason, "không đo được INP") {
		t.Errorf("%+v", p)
	}
}

func TestBusyHostWaitsThenMarksNeedReview(t *testing.T) {
	quiet(t, 90)
	start := time.Now()
	p := measured(t, 1000, 1000, 1000)
	if p.Status != StatusNeedReview || !strings.Contains(p.Reason, "bận") || time.Since(start) < 3*quietTimeout {
		t.Errorf("%v %+v", time.Since(start), p)
	}
}

func TestPageThatFailsToLoadIsNotRun(t *testing.T) {
	quiet(t, 0)
	res, _, err := measurePage(t.Context(), coldPage, pageRules, func(int) (map[string]float64, error) { return nil, errors.New("trang trả mã 404") })
	if err != nil || res.Status != CaseNotRun || res.Reason != "trang trả mã 404" {
		t.Errorf("%+v %v", res, err)
	}
}

func TestWithoutLimitsIsNeedReview(t *testing.T) {
	if p := JudgePage(PageResult{Mode: "cold", Samples: lcp(1, 1, 1)}, coldPage, Thresholds{}); p.Status != StatusNeedReview {
		t.Errorf("%+v", p)
	}
}

func TestPlanCannotLoosenTheLimitOfTheOrganisation(t *testing.T) {
	p := judged([]map[string]float64{{"LCP": 4000, "CLS": 0, "TTFB": 900}}, func(c *PageCase) {
		c.Limits = map[string]PageLimit{"LCP": {Max: 9000}, "TTFB": {Max: 800, Required: true}}
	})
	if p.Status != StatusFail || !strings.Contains(p.Reason, "LCP 4000 vượt 2500") || !strings.Contains(p.Reason, "TTFB") {
		t.Errorf("%+v", p)
	}
}

func TestAdvisoryMetricNeverFailsAPage(t *testing.T) {
	p := judged([]map[string]float64{{"LCP": 1000, "CLS": 0, "SI": 4000}})
	if p.Status != StatusPass || !strings.Contains(p.Reason, "khuyến nghị: SI") {
		t.Errorf("%+v", p)
	}
}

func TestKeyPageFailureFailsTheSummary(t *testing.T) {
	var plan PagePlan
	var pages []PageResult
	for i := range 20 {
		id := string(rune('a' + i))
		plan.Pages = append(plan.Pages, PageCase{ID: id, Mode: "cold", Key: i == 0})
		pages = append(pages, PageResult{ID: id, Mode: "cold", Status: StatusPass})
	}
	pages[0].Status = StatusFail
	if s := JudgePages(pages, plan, pageRules); s.OKPct != 95 || s.Status != StatusFail || !slices.Equal(s.KeyFailed, []string{"a cold"}) {
		t.Errorf("%+v", s)
	}
	plan.Pages[0].Key = false
	if s := JudgePages(pages, plan, pageRules); s.Status != StatusPass {
		t.Errorf("%+v", s)
	}
	pages[1].Status = CaseNotRun
	if s := JudgePages(pages, plan, pageRules); s.Status != StatusNeedReview {
		t.Errorf("a page nobody measured was forgotten: %+v", s)
	}
}

func TestCheckPagesNamesEachProblem(t *testing.T) {
	flow := PageCase{ID: "s", Path: "/s", Mode: "flow", Steps: []string{"click #a"}}
	if p := CheckPages(PagePlan{Pages: []PageCase{coldPage, flow}}); len(p) != 0 {
		t.Errorf("%q", p)
	}
	for want, plan := range map[string]PagePlan{
		"no pages":          {},
		"device":            {Device: "tv", Pages: []PageCase{coldPage}},
		"network":           {Network: "2g", Pages: []PageCase{coldPage}},
		"used twice":        {Pages: []PageCase{coldPage, coldPage}},
		"steps belong":      {Pages: []PageCase{{ID: "a", Path: "/", Mode: "flow"}}},
		"mode":              {Pages: []PageCase{{ID: "a", Path: "/", Mode: "hot"}}},
		"must start with /": {Pages: []PageCase{{ID: "a", Path: "//evil.test", Mode: "cold"}}},
		"limit XYZ":         {Pages: []PageCase{{ID: "a", Path: "/", Mode: "cold", Limits: map[string]PageLimit{"XYZ": {}}}}},
	} {
		if p := CheckPages(plan); len(p) != 1 || !strings.Contains(p[0], want) {
			t.Errorf("%s: %q", want, p)
		}
	}
}
