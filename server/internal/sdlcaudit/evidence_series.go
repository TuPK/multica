package sdlcaudit

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var seriesHead = regexp.MustCompile(`(?i)^\s*"?time"?\s*,\s*"?subject"?\s*,\s*"?metric"?\s*,\s*"?value"?\s*$`)

// window is the time of one load run.
type window struct{ from, to time.Time }

// loadWindows are the times at which this audit or the project put load on the product.
func (r *Run) loadWindows() ([]window, error) {
	runs, err := r.runResults()
	if err != nil {
		return nil, err
	}
	var out []window
	for _, res := range runs {
		if slices.ContainsFunc(res.Transactions, func(t TransactionResult) bool { return t.Samples > 0 }) {
			out = append(out, window{res.StartedAt, res.EndedAt})
		}
	}
	return out, nil
}

// ReadSeries reads monitoring data as CSV with the columns time, subject, metric, value.
// Rows that cannot be read are returned as text and not as an error.
func ReadSeries(r io.Reader) (list []Metric, bad []string, err error) {
	in := csv.NewReader(r)
	in.FieldsPerRecord, in.TrimLeadingSpace = -1, true
	for n := 1; ; n++ {
		rec, err := in.Read()
		if errors.Is(err, io.EOF) {
			return list, bad, nil
		}
		if err != nil {
			return nil, nil, err
		}
		if n == 1 {
			continue
		}
		line, _ := in.FieldPos(0)
		if len(rec) != 4 {
			bad = append(bad, fmt.Sprintf("dòng %d có %d cột", line, len(rec)))
			continue
		}
		at, okTime := seriesTime(rec[0])
		v, err := strconv.ParseFloat(strings.TrimSpace(rec[3]), 64)
		if !okTime || err != nil || rec[2] == "" {
			bad = append(bad, fmt.Sprintf("dòng %d: %s", line, strings.Join(rec, ",")))
			continue
		}
		list = append(list, Metric{Name: strings.TrimSpace(rec[2]), Subject: strings.TrimSpace(rec[1]), Value: v, At: at})
	}
}

// seriesTime reads a time. One without a zone is a time of this machine.
func seriesTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

var unitEnd = regexp.MustCompile(`_(?:pct|percent)$`)

// seriesName gives the metric of a column of monitoring data. Names without a dot are
// those of a server.
func seriesName(raw string) string {
	name := unitEnd.ReplaceAllString(strings.ToLower(raw), "")
	if !strings.Contains(name, ".") {
		name = "server." + name
	}
	return name
}

// Summarise gives the average and the peak of every series between from and to.
func Summarise(list []Metric, from, to time.Time) []Metric {
	return summarise(list, []window{{from, to}})
}

func summarise(list []Metric, windows []window) []Metric {
	type sum struct{ total, n, peak float64 }
	by := map[[2]string]*sum{}
	for _, m := range list {
		if !slices.ContainsFunc(windows, func(w window) bool { return !m.At.Before(w.from) && !m.At.After(w.to) }) {
			continue
		}
		key := [2]string{m.Subject, seriesName(m.Name)}
		if by[key] == nil {
			by[key] = &sum{peak: m.Value}
		}
		s := by[key]
		s.total, s.n, s.peak = s.total+m.Value, s.n+1, max(s.peak, m.Value)
	}
	var out []Metric
	for _, key := range slices.SortedFunc(maps.Keys(by), func(a, b [2]string) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) }) {
		s := by[key]
		out = append(out, Metric{Name: key[1] + "_avg", Subject: key[0], Value: s.total / s.n}, Metric{Name: key[1] + "_max", Subject: key[0], Value: s.peak})
	}
	return out
}

// readMonitoring sums monitoring data up. The numbers of a server count only while the
// product was under load; others, such as alerts, count for the whole file.
func readMonitoring(raw []byte, windows []window) (contents, error) {
	out := contents{kind: "series"}
	list, bad, err := ReadSeries(bytes.NewReader(raw))
	if err != nil {
		return out, err
	}
	for _, b := range bad {
		out.bad = append(out.bad, Mismatch{Reason: "không đọc được " + b})
	}
	var servers, others []Metric
	for _, m := range list {
		if strings.HasPrefix(seriesName(m.Name), "server.") {
			servers = append(servers, m)
		} else {
			others = append(others, m)
		}
	}
	out.metrics = summarise(servers, windows)
	if len(servers) > 0 && len(out.metrics) == 0 {
		out.bad = append(out.bad, Mismatch{Metric: "server.*", Reason: "không có dòng nào trong khung giờ bắn tải"})
	}
	if len(others) > 0 {
		first := slices.MinFunc(others, func(a, b Metric) int { return a.At.Compare(b.At) })
		last := slices.MaxFunc(others, func(a, b Metric) int { return a.At.Compare(b.At) })
		out.metrics = append(out.metrics, Summarise(others, first.At, last.At)...)
	}
	return out, nil
}
