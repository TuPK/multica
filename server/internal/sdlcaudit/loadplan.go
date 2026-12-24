package sdlcaudit

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const loadFile = "load.json"

// LoadPlan describes load tests. {{name}} in a path, header or body stands for a column of
// the data file, a value extracted from an earlier answer, or {{user}} and {{password}} of
// the test account.
type LoadPlan struct {
	TargetUsers   int           `json:"target_users,omitempty" yaml:"target_users"`     // concurrent users the product has to serve; 0 when nobody knows
	PreviousUsers int           `json:"previous_users,omitempty" yaml:"previous_users"` // users of the last release's test; the same level is used again
	Tests         []LoadTest    `json:"tests" yaml:"tests"`
	Transactions  []Transaction `json:"transactions" yaml:"transactions"`
	DataFile      string        `json:"data_file,omitempty" yaml:"data_file"` // CSV with a header line, beside the plan
}

type LoadTest struct {
	Kind        string `json:"kind" yaml:"kind"`
	Users       int    `json:"users,omitempty" yaml:"users"`
	RampUpSec   int    `json:"ramp_up_sec,omitempty" yaml:"ramp_up_sec"`
	HoldSec     int    `json:"hold_sec,omitempty" yaml:"hold_sec"`
	LevelPct    int    `json:"level_pct,omitempty" yaml:"level_pct"`
	ThinkTimeMs int    `json:"think_time_ms,omitempty" yaml:"think_time_ms"`
}

// ID names a test inside a plan.
func (t LoadTest) ID() string { return fmt.Sprintf("%s-%d", t.Kind, t.Users) }

type Transaction struct {
	Name    string            `json:"name" yaml:"name"`
	Class   string            `json:"class,omitempty" yaml:"class"` // names a limit: class:<class>
	Method  string            `json:"method" yaml:"method"`
	Path    string            `json:"path" yaml:"path"`
	Weight  int               `json:"weight,omitempty" yaml:"weight"` // share of the calls, against the largest weight
	Once    bool              `json:"once,omitempty" yaml:"once"`     // once for each user before the others, such as the sign-in
	Headers map[string]string `json:"headers,omitempty" yaml:"headers"`
	Body    string            `json:"body,omitempty" yaml:"body"`
	Extract []Extract         `json:"extract,omitempty" yaml:"extract"`
	Assert  Assertion         `json:"assert" yaml:"assert"`
}

type Extract struct {
	Var      string `json:"var" yaml:"var"`
	JSONPath string `json:"json_path" yaml:"json_path"`
}

type Assertion struct {
	Status   int    `json:"status,omitempty" yaml:"status"`     // 200 when empty
	Contains string `json:"contains,omitempty" yaml:"contains"` // text of the answer
}

// LoadSituation says what is known about the load the product has to bear.
type LoadSituation struct {
	Known, Upgrade             bool
	TargetUsers, PreviousUsers int
}

func (p LoadPlan) situation() LoadSituation {
	return LoadSituation{Known: p.TargetUsers > 0, Upgrade: p.PreviousUsers > 0, TargetUsers: p.TargetUsers, PreviousUsers: p.PreviousUsers}
}

var loadKinds = []string{"smoke", "baseline", "step", "load", "peak", "stress", "spike", "stability"}

const (
	stepLevels = 7 // each with twice the users of the one before
	stepUsers  = 5
)

// ExpandLevels gives every test its users and times. A test of kind load without users
// becomes one test for each level around the target; with an unknown target it becomes
// steps, which stop at the first level that fails.
func ExpandLevels(p LoadPlan, t Thresholds, s LoadSituation) []LoadTest {
	var out []LoadTest
	add := func(l LoadTest) {
		l.Users = max(1, l.Users)
		ramp, hold := max(10, l.Users), 300
		switch l.Kind {
		case "smoke":
			l.Users, ramp, hold = 1, 1, 60
		case "baseline", "step":
			hold = 120
		case "spike":
			ramp, hold = max(1, l.Users/20), 120
		case "stability":
			hold = int(math.Max(t.StabilityMinHours, 1) * 3600)
		}
		l.RampUpSec, l.HoldSec = cmp.Or(l.RampUpSec, ramp), cmp.Or(l.HoldSec, hold)
		l.ThinkTimeMs = cmp.Or(l.ThinkTimeMs, 1000)
		out = append(out, l)
	}
	for _, l := range p.Tests {
		pct := map[string]int{"peak": 120, "stress": 150, "spike": 200, "stability": 80}[l.Kind]
		switch {
		case l.Users > 0 || l.Kind == "smoke" || l.Kind == "baseline":
			add(l)
		case l.Kind == "step" || !s.Known && !s.Upgrade:
			if l.Kind == "stability" { // hours at a load nobody chose say nothing
				continue
			}
			l.Kind = "step"
			if slices.ContainsFunc(out, func(o LoadTest) bool { return o.Kind == "step" }) {
				continue
			}
			for i := range stepLevels {
				l.Users = stepUsers << i
				add(l)
			}
		case l.Kind == "load" && s.Upgrade:
			l.Users, l.LevelPct = s.PreviousUsers, 100
			add(l)
		case l.Kind == "load":
			levels := t.LoadLevelsPct
			if l.LevelPct > 0 {
				levels = []int{l.LevelPct}
			}
			for _, pct := range levels {
				l.LevelPct, l.Users = pct, (s.TargetUsers*pct+99)/100
				add(l)
			}
		default:
			l.LevelPct = cmp.Or(l.LevelPct, pct)
			l.Users = (max(s.TargetUsers, s.PreviousUsers)*l.LevelPct + 99) / 100
			add(l)
		}
	}
	return out
}

var (
	planPlaceholder = regexp.MustCompile(`\{\{\s*([\w.-]+)\s*\}\}`)
	varName         = regexp.MustCompile(`^[A-Za-z_]\w*$`)
)

func heaviestWeight(p LoadPlan) int {
	out := 1
	for _, t := range p.Transactions {
		if !t.Once {
			out = max(out, t.Weight)
		}
	}
	return out
}

func (t Transaction) texts() []string {
	out := []string{t.Path, t.Body, t.Assert.Contains}
	for _, v := range t.Headers {
		out = append(out, v)
	}
	return out
}

// CheckLoadPlan names the mistakes in a plan. columns are those of the data file.
func CheckLoadPlan(p LoadPlan, columns []string) []string {
	out := []string{}
	if len(p.Tests) == 0 {
		out = append(out, "no tests")
	}
	for i, t := range p.Tests {
		if err := oneOf("kind", t.Kind, loadKinds); err != nil {
			out = append(out, fmt.Sprintf("test %d: %v", i+1, err))
		}
		if t.Users < 0 || t.RampUpSec < 0 || t.HoldSec < 0 || t.ThinkTimeMs < 0 || t.LevelPct < 0 {
			out = append(out, fmt.Sprintf("test %d: a number is negative", i+1))
		}
	}
	mix := false
	known := map[string]bool{"user": true, "password": true}
	for _, c := range columns {
		known[c] = true
	}
	heaviest := heaviestWeight(p)
	rare := map[string]string{} // variable -> the transaction that does not always run before the others
	seen := map[string]bool{}
	ordered := slices.Clone(p.Transactions)
	slices.SortStableFunc(ordered, func(a, b Transaction) int { return cmp.Compare(btoi(b.Once), btoi(a.Once)) })
	for _, t := range ordered {
		bad := func(format string, a ...any) { out = append(out, t.Name+": "+fmt.Sprintf(format, a...)) }
		if t.Name == "" || seen[t.Name] {
			bad("every transaction needs a name of its own")
		}
		seen[t.Name] = true
		mix = mix || !t.Once
		if err := oneOf("method", t.Method, []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD"}); err != nil {
			bad("%v", err)
		}
		if !strings.HasPrefix(t.Path, "/") || strings.HasPrefix(t.Path, "//") {
			bad("path %q must start with /", t.Path)
		}
		if t.Weight < 0 {
			bad("the weight is negative")
		}
		for _, text := range t.texts() {
			for _, m := range planPlaceholder.FindAllStringSubmatch(text, -1) {
				if from := rare[m[1]]; from != "" && from != t.Name {
					bad("{{%s}} comes from %s, which runs less often and may not have run yet; give %s the largest weight or once: true", m[1], from, from)
				} else if !known[m[1]] {
					bad("{{%s}} is no column of the data file and nothing extracted it before", m[1])
				}
			}
			if strings.Contains(text, "${") {
				bad("write {{name}} instead of ${name}")
			}
			if hardCredential.MatchString(text) {
				bad("a password or token is written into the plan; use {{user}} and {{password}}, or extract it")
			}
		}
		for _, e := range t.Extract {
			if !varName.MatchString(e.Var) || e.JSONPath == "" {
				bad("extract needs var, a word, and json_path")
			}
			known[e.Var] = true
			if !t.Once && cmp.Or(t.Weight, 1) < heaviest {
				rare[e.Var] = t.Name
			} else {
				delete(rare, e.Var)
			}
		}
	}
	if !mix {
		out = append(out, "no transactions besides those with once: true")
	}
	return out
}

// BuiltTest is one test of a plan with its script.
type BuiltTest struct {
	LoadTest
	File string `json:"file"` // in the audit folder
}

// LoadBuild is the answer of `audit load build`.
type LoadBuild struct {
	Problems []string    `json:"problems"`
	Tests    []BuiltTest `json:"tests"`
}

// BuildLoad checks a plan, writes one JMeter script for each of its tests and stores the
// plan for `audit load run`. dir is the folder of the plan.
func (r *Run) BuildLoad(p LoadPlan, dir string) (LoadBuild, error) {
	out := LoadBuild{Tests: []BuiltTest{}}
	var columns []string
	var data []byte
	if p.DataFile != "" {
		if !filepath.IsLocal(p.DataFile) {
			return out, errors.New("data_file must be beside the plan")
		}
		var err error
		if data, err = os.ReadFile(filepath.Join(dir, p.DataFile)); err != nil {
			return out, err
		}
		head, _, _ := strings.Cut(strings.TrimPrefix(string(data), "\ufeff"), "\n")
		for c := range strings.SplitSeq(head, ",") {
			columns = append(columns, strings.Trim(strings.TrimSpace(c), `"`))
		}
	}
	if out.Problems = CheckLoadPlan(p, columns); len(out.Problems) > 0 {
		return out, nil
	}
	levels := ExpandLevels(p, r.Criteria.Thresholds, p.situation())
	for i, t := range levels {
		if slices.ContainsFunc(levels[:i], func(o LoadTest) bool { return o.ID() == t.ID() }) {
			out.Problems = append(out.Problems, fmt.Sprintf("two tests are named %s; give them different users", t.ID()))
		}
	}
	if len(out.Problems) > 0 {
		return out, nil
	}
	base, _, _ := r.target("")
	if base == nil { // the scripts take the real address when they run
		base = &url.URL{Scheme: "http", Host: "localhost"}
	}
	if len(data) > 0 {
		p.DataFile = "load-data.csv"
		if err := writeFile(r.path("plans", p.DataFile), data); err != nil {
			return out, err
		}
	}
	if err := os.RemoveAll(r.path("plans", "jmx")); err != nil {
		return out, err
	}
	for _, t := range levels {
		raw, err := BuildJMX(p, t, base)
		if err != nil {
			return out, err
		}
		b := BuiltTest{LoadTest: t, File: "plans/jmx/" + t.ID() + ".jmx"}
		if err := writeFile(r.path(filepath.FromSlash(b.File)), raw); err != nil {
			return out, err
		}
		out.Tests = append(out.Tests, b)
	}
	return out, writeJSON(r.path("plans", loadFile), p)
}
