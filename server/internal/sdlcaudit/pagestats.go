package sdlcaudit

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Every page is measured this often, and again while the samples disagree.
const (
	pageRunsMin  = 3
	pageRunsMax  = 5
	maxSpreadPct = 20
)

// flowMetrics can be measured while the page is used; the others only while it loads.
var flowMetrics = []string{"INP", "CLS"}

func inMode(metric, mode string) bool {
	if mode == "flow" {
		return slices.Contains(flowMetrics, metric)
	}
	return metric != "INP"
}

// Aggregate gives the value that stands for the samples, and how far they lie apart:
// (max - min) / median. A median of 0 has no such ratio: the spread is then 0 when every
// sample is within its limit and 100 otherwise.
func Aggregate(samples []map[string]float64, statistic string, limits map[string]PageLimit) (value, spreadPct map[string]float64) {
	value, spreadPct = map[string]float64{}, map[string]float64{}
	for name, list := range byMetric(samples) {
		slices.Sort(list)
		mid := median(list)
		switch low, high := list[0], list[len(list)-1]; {
		case mid != 0:
			spreadPct[name] = 100 * (high - low) / mid
		case high > 0 && high > limits[name].Max:
			spreadPct[name] = 100
		default:
			spreadPct[name] = 0
		}
		if value[name] = mid; statistic == "mean" {
			sum := 0.0
			for _, v := range list {
				sum += v
			}
			value[name] = sum / float64(len(list))
		}
	}
	return value, spreadPct
}

func byMetric(samples []map[string]float64) map[string][]float64 {
	out := map[string][]float64{}
	for _, s := range samples {
		for name, v := range s {
			out[name] = append(out[name], v)
		}
	}
	return out
}

func median(sorted []float64) float64 {
	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}

// undecided are the metrics whose samples spread too far and lie on both sides of their
// limit. A wide spread on one side of it changes no conclusion.
func undecided(samples []map[string]float64, limits map[string]PageLimit) []string {
	_, spread := Aggregate(samples, "", limits)
	var out []string
	for name, list := range byMetric(samples) {
		l, ok := limits[name]
		if !ok || !l.Required || spread[name] <= maxSpreadPct {
			continue
		}
		if slices.Min(list) <= l.Max && slices.Max(list) > l.Max {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// pageLimits are the limits of the organisation, and those of the plan where it has none.
func pageLimits(c PageCase, t Thresholds) map[string]PageLimit {
	out := map[string]PageLimit{}
	maps.Copy(out, c.Limits)
	maps.Copy(out, t.Page)
	maps.DeleteFunc(out, func(name string, _ PageLimit) bool { return !inMode(name, c.Mode) })
	return out
}

// JudgePage fills in the value, the spread and the status of a measured page.
func JudgePage(p PageResult, c PageCase, t Thresholds) PageResult {
	if len(p.Samples) == 0 {
		p.Status = CaseNotRun
		return p
	}
	limits := pageLimits(c, t)
	p.Value, p.SpreadPct = Aggregate(p.Samples, t.PageStatistic, limits)
	var failed, advice, missing, notes []string
	required := 0
	for _, name := range pageMetrics {
		l, ok := limits[name]
		if !ok {
			continue
		}
		v, measured := p.Value[name]
		switch {
		case !measured && name == "TTI":
			notes = append(notes, "TTI không áp dụng: công cụ không trả về chỉ số này")
		case !measured && l.Required:
			missing = append(missing, name)
		case measured && v > l.Max && l.Required:
			failed = append(failed, fmt.Sprintf("%s %s vượt %s", name, number(round(v)), number(l.Max)))
		case measured && v > l.Max:
			advice = append(advice, fmt.Sprintf("khuyến nghị: %s %s vượt %s", name, number(round(v)), number(l.Max)))
		}
		if l.Required && measured {
			required++
		}
	}
	loose := undecided(p.Samples, limits)
	switch {
	case p.Reason != "": // the machine was busy
		p.Status = StatusNeedReview
		notes = append([]string{p.Reason}, notes...)
	case len(loose) > 0:
		p.Status = StatusNeedReview
		notes = append(notes, fmt.Sprintf("%d lần đo %s lệch nhau quá %d%% và nằm hai phía của ngưỡng", len(p.Samples), strings.Join(loose, ", "), maxSpreadPct))
	case len(failed) > 0:
		p.Status = StatusFail
	case len(missing) > 0:
		p.Status = StatusNeedReview
		notes = append(notes, "không đo được "+strings.Join(missing, ", "))
	case required == 0:
		p.Status = StatusNeedReview
		notes = append(notes, "chưa có ngưỡng bắt buộc cho phép đo này")
	default:
		p.Status = StatusPass
	}
	p.Reason = strings.Join(slices.Concat(failed, notes, advice), "; ")
	return p
}

// PageSummary is the result over all pages of a plan.
type PageSummary struct {
	OKPct     float64  `json:"ok_pct"` // of the pages that could be judged
	Judged    int      `json:"judged"`
	Undecided []string `json:"undecided,omitempty"`
	KeyFailed []string `json:"key_failed,omitempty"`
	Status    string   `json:"status"`
}

func JudgePages(pages []PageResult, plan PagePlan, t Thresholds) PageSummary {
	key := map[string]bool{}
	for _, c := range plan.Pages {
		key[c.ID+" "+c.Mode] = c.Key
	}
	var out PageSummary
	good := 0
	for _, p := range pages {
		id := p.ID + " " + p.Mode
		switch p.Status {
		case StatusPass:
			good++
			out.Judged++
		case StatusFail:
			out.Judged++
			if key[id] {
				out.KeyFailed = append(out.KeyFailed, id)
			}
		default:
			out.Undecided = append(out.Undecided, id)
		}
	}
	if out.Judged > 0 {
		out.OKPct = 100 * float64(good) / float64(out.Judged)
	}
	switch {
	case len(out.KeyFailed) > 0 || out.Judged > 0 && len(out.Undecided) == 0 && out.OKPct < t.PageOKPct:
		out.Status = StatusFail
	case out.Judged == 0 || len(out.Undecided) > 0:
		out.Status = StatusNeedReview
	default:
		out.Status = StatusPass
	}
	return out
}
