package sdlcaudit

import (
	"bufio"
	"cmp"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var timeoutText = regexp.MustCompile(`(?i)time[d]?[ -]?out|\b504\b|\b408\b`)

var errNoSamples = errors.New("the result file has no samples")

type jtlLabel struct {
	name                   string
	elapsed, latency       []int32
	first, last            int64 // ms
	failed, timedOut, most int
	why                    string // the first failure
}

// ReadJTL sums a JMeter result file in CSV format up by transaction. ErrorPct leaves out the
// timeouts, which TimeoutPct counts. FirstByte* come from the Latency column: the time to the
// first byte, which for a streamed answer need not be the first word. Reason is the first failure.
func ReadJTL(r io.Reader) ([]TransactionResult, error) {
	list, _, err := readJTL(r)
	return list, err
}

func readJTL(r io.Reader) ([]TransactionResult, window, error) {
	var during window
	in := csv.NewReader(bufio.NewReaderSize(r, 1<<20))
	in.ReuseRecord, in.FieldsPerRecord, in.LazyQuotes = true, -1, true
	head, err := in.Read()
	if errors.Is(err, io.EOF) {
		return nil, during, errNoSamples
	}
	if err != nil {
		return nil, during, err
	}
	col := map[string]int{}
	for i, name := range head {
		col[strings.TrimPrefix(name, "\ufeff")] = i
	}
	for _, need := range []string{"timeStamp", "elapsed", "label", "success"} {
		if _, ok := col[need]; !ok {
			return nil, during, fmt.Errorf("not a JMeter result file in CSV format: column %s is missing", need)
		}
	}
	by := map[string]*jtlLabel{}
	var order []*jtlLabel
	for line := 2; ; line++ {
		rec, err := in.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, during, err
		}
		get := func(name string) string {
			if i, ok := col[name]; ok && i < len(rec) {
				return rec[i]
			}
			return ""
		}
		at, err1 := strconv.ParseInt(get("timeStamp"), 10, 64)
		took, err2 := strconv.ParseInt(get("elapsed"), 10, 32)
		if err1 != nil || err2 != nil {
			if len(rec) < len(head) { // the last line of a test that was killed
				continue
			}
			return nil, during, fmt.Errorf("line %d: timeStamp and elapsed must be numbers in milliseconds", line)
		}
		l := by[get("label")]
		if l == nil {
			name := strings.Clone(get("label"))
			l = &jtlLabel{name: name, first: at}
			by[name] = l
			order = append(order, l)
		}
		l.elapsed = append(l.elapsed, int32(took))
		if first, err := strconv.ParseInt(get("Latency"), 10, 32); err == nil && first > 0 {
			l.latency = append(l.latency, int32(first))
		}
		l.first, l.last = min(l.first, at), max(l.last, at+took)
		if threads, err := strconv.Atoi(get("allThreads")); err == nil {
			l.most = max(l.most, threads)
		}
		if get("success") != "true" {
			if l.why == "" {
				l.why = failureText(get("responseCode"), get("responseMessage"))
			}
			if timeoutText.MatchString(get("responseCode") + " " + get("responseMessage")) {
				l.timedOut++
			} else {
				l.failed++
			}
		}
	}
	if len(order) == 0 {
		return nil, during, errNoSamples
	}
	out := make([]TransactionResult, len(order))
	from, to := order[0].first, order[0].last
	for i, l := range order {
		from, to = min(from, l.first), max(to, l.last)
		n := float64(len(l.elapsed))
		sum := 0.0
		for _, v := range l.elapsed {
			sum += float64(v)
		}
		slices.Sort(l.elapsed)
		slices.Sort(l.latency)
		out[i] = TransactionResult{Name: l.name, Reason: l.why, Users: l.most, Samples: len(l.elapsed), AvgMs: sum / n,
			P90Ms: percentile(l.elapsed, 90), P95Ms: percentile(l.elapsed, 95), P99Ms: percentile(l.elapsed, 99),
			FirstByteP90Ms: percentile(l.latency, 90), FirstByteP95Ms: percentile(l.latency, 95), FirstByteP99Ms: percentile(l.latency, 99),
			TPS: 1000 * n / float64(max(1, l.last-l.first)), ErrorPct: 100 * float64(l.failed) / n, TimeoutPct: 100 * float64(l.timedOut) / n}
	}
	during = window{time.UnixMilli(from).UTC(), time.UnixMilli(to).UTC()}
	return out, during, nil
}

func failureText(code, message string) string {
	if strings.HasPrefix(code, "2") && len(code) == 3 {
		return "nội dung trả về không đúng"
	}
	const plain = "Non HTTP response "
	if strings.HasPrefix(code, plain) {
		code = ""
	}
	return clip(strings.TrimSpace(code+" "+strings.TrimPrefix(message, plain+"message: ")), 120)
}

// percentile is the nearest rank of a sorted list.
func percentile(sorted []int32, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	return float64(sorted[max(0, int(math.Ceil(p/100*float64(len(sorted))))-1)])
}

const (
	slowerPct = 10 // a new release may be this much slower than the last one
	slowerMs  = 10 // smaller differences are noise
)

// JudgeLoad compares the results with the limits and with the last release at the same level.
func JudgeLoad(cur, prev []TransactionResult, t Thresholds) []TransactionResult {
	out := slices.Clone(cur)
	for i := range out {
		r := &out[i]
		if r.Samples == 0 {
			r.Status, r.Reason = CaseNotRun, cmp.Or(r.Reason, "không có mẫu nào")
			continue
		}
		for j := range prev {
			if p := prev[j]; p.Name == r.Name && (p.LevelPct == 0 || p.LevelPct == r.LevelPct) {
				p.Previous = nil
				r.Previous = &p
			}
		}
		limit, known := t.LoadLimitFor(r.Name, r.Class)
		var bad []string
		first := r.Reason
		over := func(what string, v float64, l *float64, unit string) {
			if l != nil && v > *l {
				bad = append(bad, fmt.Sprintf("%s %s%s vượt %s%s", what, number(round(v)), unit, number(*l), unit))
			}
		}
		over("trung bình", r.AvgMs, limit.AvgMs, " ms")
		over("P90", r.P90Ms, limit.P90Ms, " ms")
		over("P95", r.P95Ms, limit.P95Ms, " ms")
		over("P99", r.P99Ms, limit.P99Ms, " ms")
		over("byte đầu P90", r.FirstByteP90Ms, limit.FirstByteP90Ms, " ms")
		over("byte đầu P95", r.FirstByteP95Ms, limit.FirstByteP95Ms, " ms")
		over("byte đầu P99", r.FirstByteP99Ms, limit.FirstByteP99Ms, " ms")
		over("quá thời gian chờ", r.TimeoutPct, limit.MaxTimeoutPct, "%")
		if limit.MaxTimeoutPct == nil { // then a timeout is an error like any other
			over("lỗi", r.ErrorPct+r.TimeoutPct, limit.MaxErrorPct, "%")
		} else {
			over("lỗi", r.ErrorPct, limit.MaxErrorPct, "%")
		}
		if n := len(bad); first != "" && n > 0 && (strings.HasPrefix(bad[n-1], "lỗi") || strings.HasPrefix(bad[n-1], "quá thời gian")) {
			bad[n-1] += " (" + first + ")"
		}
		if l := limit.MinTPS; l != nil && r.TPS < *l {
			bad = append(bad, fmt.Sprintf("thông lượng %s/giây dưới %s/giây", number(round(r.TPS)), number(*l)))
		}
		if p := r.Previous; p != nil {
			if r.P95Ms > p.P95Ms*(1+slowerPct/100.0) && r.P95Ms-p.P95Ms >= slowerMs {
				bad = append(bad, fmt.Sprintf("P95 %s ms, bản trước %s ms (cho phép chậm hơn %d%%)", number(round(r.P95Ms)), number(round(p.P95Ms)), slowerPct))
			}
			if now, then := r.ErrorPct+r.TimeoutPct, p.ErrorPct+p.TimeoutPct; now > then+1 {
				bad = append(bad, fmt.Sprintf("lỗi %s%%, bản trước %s%%", number(round(now)), number(round(then))))
			}
		}
		switch {
		case len(bad) > 0:
			r.Status, r.Reason = StatusFail, strings.Join(bad, "; ")
		case !known:
			r.Status, r.Reason = StatusNeedReview, "chưa có ngưỡng cho giao dịch này"
		default:
			r.Status, r.Reason = StatusPass, ""
		}
	}
	return out
}

// unsure withdraws the conclusions of a test whose conditions were not good enough.
func unsure(list []TransactionResult, why string) {
	for i := range list {
		if list[i].Status == StatusPass || list[i].Status == StatusFail {
			list[i].Status, list[i].Reason = StatusNeedReview, strings.TrimSuffix(why+"; "+list[i].Reason, "; ")
		}
	}
}
