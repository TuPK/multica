package sdlcaudit

import (
	"fmt"
	"io"
	"runtime"
	"strings"
	"testing"
)

const jtlHead = "timeStamp,elapsed,label,responseCode,responseMessage,threadName,dataType,success,failureMessage,bytes,sentBytes,grpThreads,allThreads,URL,Latency,IdleTime,Connect\n"

func jtlRow(at, took int, label, code, message string, ok bool, first int) string {
	return fmt.Sprintf("%d,%d,%s,%s,\"%s\",g 1-1,text,%v,,1,1,5,5,http://shop.test/,%d,0,1\n", at, took, label, code, message, ok, first)
}

func readJTL(t *testing.T, rows string) []TransactionResult {
	t.Helper()
	res, err := ReadJTL(strings.NewReader(jtlHead + rows))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestReadJTLPercentiles(t *testing.T) {
	var b strings.Builder
	for i := 100; i >= 1; i-- {
		b.WriteString(jtlRow(1000*i, i, "List", "200", "OK", true, i/2))
	}
	r := readJTL(t, b.String())[0]
	if r.P90Ms != 90 || r.P95Ms != 95 || r.P99Ms != 99 || r.AvgMs != 50.5 || r.Samples != 100 || r.Users != 5 || r.TPS < 1 || r.TPS > 1.02 {
		t.Errorf("%+v", r)
	}
}

// manyRows is a result file that never exists as a whole.
type manyRows struct {
	n    int
	rest string
}

func (m *manyRows) Read(p []byte) (int, error) {
	if m.rest == "" {
		if m.n == 0 {
			return 0, io.EOF
		}
		m.n--
		m.rest = jtlRow(m.n, m.n%1000, "List", "200", "OK", true, 1)
	}
	n := copy(p, m.rest)
	m.rest = m.rest[n:]
	return n, nil
}

func TestReadJTLStreamsLargeFiles(t *testing.T) {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	res, err := ReadJTL(&manyRows{n: 1_000_000, rest: jtlHead})
	if err != nil || res[0].Samples != 1_000_000 || res[0].P90Ms != 899 {
		t.Fatalf("%+v %v", res, err)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	if grown := int64(after.HeapSys) - int64(before.HeapSys); grown > 90<<20 { // the file has about 100 MB
		t.Errorf("reading took %d MB", grown>>20)
	}
}

func TestReadJTLEmptyFileIsNotAPass(t *testing.T) {
	for _, text := range []string{"", jtlHead} {
		if _, err := ReadJTL(strings.NewReader(text)); err == nil {
			t.Errorf("%q gave a result", text)
		}
	}
	if _, err := ReadJTL(strings.NewReader("a,b\n1,2\n")); err == nil {
		t.Error("a file of another kind gave a result")
	}
	if r := JudgeLoad([]TransactionResult{{Name: "a"}}, nil, Thresholds{}); r[0].Status != CaseNotRun {
		t.Errorf("%+v", r)
	}
}

func TestReadJTLKeepsACutLastLine(t *testing.T) {
	if r := readJTL(t, jtlRow(1, 5, "List", "200", "OK", true, 1)+"173"); r[0].Samples != 1 {
		t.Errorf("%+v", r)
	}
}

func ms(v float64) *float64 { return &v }

func one(edit func(*TransactionResult)) []TransactionResult {
	r := TransactionResult{Name: "List", Class: "simple", Samples: 100, AvgMs: 200, P90Ms: 300, P95Ms: 400, P99Ms: 500, TPS: 10, FirstByteP95Ms: 100}
	if edit != nil {
		edit(&r)
	}
	return []TransactionResult{r}
}

func TestJudgeWithoutThresholdIsNeedReview(t *testing.T) {
	if r := JudgeLoad(one(nil), nil, Thresholds{}); r[0].Status != StatusNeedReview {
		t.Errorf("%+v", r)
	}
}

func TestJudgeUsesTheClassLimit(t *testing.T) {
	limits := Thresholds{Load: map[string]LoadLimit{"*": {P95Ms: ms(1000)}, "class:simple": {P95Ms: ms(300)}}}
	if r := JudgeLoad(one(nil), nil, limits); r[0].Status != StatusFail || r[0].Reason != "P95 400 ms vượt 300 ms" {
		t.Errorf("%+v", r)
	}
	limits.Load["List"] = LoadLimit{P95Ms: ms(500), MinTPS: ms(5)}
	if r := JudgeLoad(one(nil), nil, limits); r[0].Status != StatusPass {
		t.Errorf("%+v", r)
	}
	limits.Load["List"] = LoadLimit{MinTPS: ms(20)}
	if r := JudgeLoad(one(nil), nil, limits); r[0].Status != StatusFail || !strings.Contains(r[0].Reason, "thông lượng") {
		t.Errorf("%+v", r)
	}
}

func TestUpgradeMayNotBeSlower(t *testing.T) {
	limits := Thresholds{Load: map[string]LoadLimit{"*": {P95Ms: ms(1000)}}}
	for before, want := range map[float64]string{360: StatusFail, 370: StatusPass, 800: StatusPass} { // 400 is 11%, 8% and -50% slower
		prev := one(func(r *TransactionResult) { r.P95Ms = before })
		if r := JudgeLoad(one(nil), prev, limits); r[0].Status != want || r[0].Previous == nil {
			t.Errorf("before %v: %+v", before, r)
		}
	}
	prev := one(func(r *TransactionResult) { r.LevelPct = 90 })
	if r := JudgeLoad(one(func(r *TransactionResult) { r.LevelPct = 120 }), prev, limits); r[0].Previous != nil {
		t.Error("two different levels were compared")
	}
}

func TestExpandLevelsTable(t *testing.T) {
	limits := Thresholds{LoadLevelsPct: []int{90, 100, 120}, StabilityMinHours: 8}
	users := func(p LoadPlan) (out []string) {
		for _, l := range ExpandLevels(p, limits, p.situation()) {
			out = append(out, l.ID())
			if l.HoldSec == 0 || l.RampUpSec == 0 {
				t.Errorf("%+v", l)
			}
		}
		return out
	}
	load := []LoadTest{{Kind: "load"}}
	for _, c := range []struct {
		name string
		plan LoadPlan
		want string
	}{
		{"target", LoadPlan{TargetUsers: 100, Tests: load}, "load-90 load-100 load-120"},
		{"rounded up", LoadPlan{TargetUsers: 15, Tests: load}, "load-14 load-15 load-18"},
		{"upgrade", LoadPlan{TargetUsers: 100, PreviousUsers: 80, Tests: load}, "load-80"},
		{"unknown", LoadPlan{Tests: []LoadTest{{Kind: "smoke"}, {Kind: "load"}, {Kind: "stress"}}}, "smoke-1 step-5 step-10 step-20 step-40 step-80 step-160 step-320"},
		{"given", LoadPlan{Tests: []LoadTest{{Kind: "load", Users: 7}}}, "load-7"},
		{"others", LoadPlan{TargetUsers: 100, Tests: []LoadTest{{Kind: "stress"}, {Kind: "stability"}}}, "stress-150 stability-80"},
	} {
		if got := strings.Join(users(c.plan), " "); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if l := ExpandLevels(LoadPlan{Tests: []LoadTest{{Kind: "stability", Users: 5}}}, limits, LoadSituation{}); l[0].HoldSec != 8*3600 {
		t.Errorf("%+v", l)
	}
}

func TestFirstByteComesFromTheLatencyColumn(t *testing.T) {
	r := readJTL(t, jtlRow(1, 9000, "Ask", "200", "OK", true, 700))
	if r[0].FirstByteP95Ms != 700 || r[0].P95Ms != 9000 {
		t.Errorf("%+v", r)
	}
	limits := Thresholds{Load: map[string]LoadLimit{"Ask": {FirstByteP95Ms: ms(500)}}}
	if r := JudgeLoad(r, nil, limits); r[0].Status != StatusFail || !strings.Contains(r[0].Reason, "byte đầu") {
		t.Errorf("%+v", r)
	}
}

func TestTimeoutsAreCountedApartFromErrors(t *testing.T) {
	r := readJTL(t, jtlRow(1, 1, "a", "200", "OK", true, 1)+jtlRow(2, 1, "a", "500", "Server Error", false, 1)+
		jtlRow(3, 1, "a", "Non HTTP response code: java.net.SocketTimeoutException", "Non HTTP response message: Read timed out", false, 0)+jtlRow(4, 1, "a", "504", "Gateway Timeout", false, 1))
	if r[0].ErrorPct != 25 || r[0].TimeoutPct != 50 {
		t.Errorf("%+v", r)
	}
	limit := LoadLimit{MaxErrorPct: ms(30)}
	if r := JudgeLoad(r, nil, Thresholds{Load: map[string]LoadLimit{"a": limit}}); r[0].Status != StatusFail {
		t.Errorf("without a limit of their own the timeouts were lost: %+v", r)
	}
	limit.MaxTimeoutPct = ms(60)
	if r := JudgeLoad(r, nil, Thresholds{Load: map[string]LoadLimit{"a": limit}}); r[0].Status != StatusPass {
		t.Errorf("%+v", r)
	}
}
