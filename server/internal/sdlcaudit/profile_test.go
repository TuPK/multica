package sdlcaudit

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func mustProfile(t *testing.T, raw string) Profile {
	t.Helper()
	p, err := ParseProfile([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParseProfileRefusesPlainPassword(t *testing.T) {
	for _, raw := range []string{
		"environment:\n  login:\n    password: hunter2\n",
		"environment: { login: { user_env: A, password: hunter2 } }\n",
	} {
		_, err := ParseProfile([]byte(raw))
		if err == nil || !strings.Contains(err.Error(), "password_env") || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%q: error = %v", raw, err)
		}
	}
	mustProfile(t, "environment: { login: { user_env: A, password_env: B } }")
}

func TestParseProfileRejectsUnknownKeys(t *testing.T) {
	if _, err := ParseProfile([]byte("sorce: { repo: x }")); err == nil || !strings.Contains(err.Error(), "sorce") {
		t.Errorf("error = %v", err)
	}
}

func TestParseProfileEmptyIsValid(t *testing.T) {
	for _, raw := range []string{"", "version: 1"} {
		if p := mustProfile(t, raw); p.Product.Name != "" || p.Scope != nil {
			t.Errorf("%q gave %+v", raw, p)
		}
	}
}

func TestParseProfileProductionSite(t *testing.T) {
	for site, ok := range map[string]bool{"test": true, "production": true, "staging": false} {
		if _, err := ParseProfile([]byte("product: { site: " + site + " }")); (err == nil) != ok {
			t.Errorf("site %s: %v", site, err)
		}
	}
}

func TestScopeMatchesEqualsAndAtLeast(t *testing.T) {
	p := mustProfile(t, "scope: { security_level: 3, deployment: shared, core: false }")
	for _, c := range []struct {
		when    []string
		ok      bool
		unknown int
	}{
		{nil, true, 0},
		{[]string{"security_level>=3"}, true, 0},
		{[]string{"security_level>=4"}, false, 0},
		{[]string{"security_level=3", "deployment=shared"}, true, 0},
		{[]string{"deployment=on_premise"}, false, 0},
		{[]string{"core=false"}, true, 0},
		{[]string{"supplier=external"}, false, 1},
	} {
		ok, unknown := p.Matches(c.when)
		if ok != c.ok || len(unknown) != c.unknown {
			t.Errorf("%v: ok=%v unknown=%v", c.when, ok, unknown)
		}
	}
}

func TestChangeLevelTable(t *testing.T) {
	for _, c := range [][3]string{
		{"1.4.0", "2.0.0", "major"}, {"1.4.0", "1.5.0", "minor"}, {"v1.4", "v1.4.1", "patch"},
		{"1.4.0", "1.4.0", ""}, {"", "1.0.0", ""}, {"main", "1.0.0", ""}, {"release-1.2.3", "release-1.3.0", "minor"},
	} {
		if got := ChangeLevel(c[0], c[1]); got != c[2] {
			t.Errorf("%s -> %s = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestDefaultCriteriaAreSoundAndProvisional(t *testing.T) {
	c, err := LoadCriteria("")
	if err != nil {
		t.Fatal(err)
	}
	if !c.Provisional || len(c.Criteria) != 27 || len(c.Documents) != 18 || len(c.Items) != 29 || len(c.Checklists) != 16 || c.Thresholds.PassScore != 3 {
		t.Errorf("provisional=%v criteria=%d documents=%d items=%d checklists=%d pass=%d", c.Provisional, len(c.Criteria), len(c.Documents), len(c.Items), len(c.Checklists), c.Thresholds.PassScore)
	}
	if p := c.Problems(); len(p) != 0 {
		t.Errorf("problems: %s", strings.Join(p, "\n"))
	}
}

func packDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCriteriaWithoutThresholdsIsProvisional(t *testing.T) {
	c, err := LoadCriteria(packDir(t, map[string]string{"criteria.yaml": "criteria: [{ id: X, title: t, area: docs, stage: baseline, pass_when: p }]"}))
	if err != nil {
		t.Fatal(err)
	}
	if !c.Provisional || c.Thresholds.PassScore != 3 || len(c.Criteria) != 1 {
		t.Errorf("%+v", c)
	}
}

func hasProblem(problems []string, words ...string) bool {
	return slices.ContainsFunc(problems, func(p string) bool {
		for _, w := range words {
			if !strings.Contains(p, w) {
				return false
			}
		}
		return true
	})
}

func TestProblemsNamesDuplicateIDUnknownAreaAndEmptyPassWhen(t *testing.T) {
	c, err := LoadCriteria(packDir(t, map[string]string{"criteria.yaml": `criteria:
  - { id: A1, title: t, area: docs, stage: baseline, pass_when: p }
  - { id: A1, title: t, area: docs, stage: baseline, pass_when: p }
  - { id: A2, title: t, area: legal, stage: baseline, pass_when: p }
  - { id: A3, title: t, area: docs, stage: baseline }
`}))
	if err != nil {
		t.Fatal(err)
	}
	p := c.Problems()
	if !hasProblem(p, "A1", "twice") || !hasProblem(p, "A2", "legal") || !hasProblem(p, "A3", "pass_when") {
		t.Errorf("problems: %s", strings.Join(p, "\n"))
	}
}

func TestLoadLimitMostSpecificWins(t *testing.T) {
	n := func(v float64) *float64 { return &v }
	th := Thresholds{Load: map[string]LoadLimit{
		"*":            {P95Ms: n(2500), P99Ms: n(5000), MaxErrorPct: n(1)},
		"class:report": {P95Ms: n(8000), P99Ms: n(10000)},
		"GET /big":     {P95Ms: n(9000)},
	}}
	l, ok := th.LoadLimitFor("GET /big", "report")
	if !ok || *l.P95Ms != 9000 || *l.P99Ms != 10000 || *l.MaxErrorPct != 1 {
		t.Errorf("%+v", l)
	}
	if l, _ := th.LoadLimitFor("GET /x", ""); *l.P95Ms != 2500 {
		t.Errorf("%+v", l)
	}
	if _, ok := (Thresholds{}).LoadLimitFor("GET /x", ""); ok {
		t.Error("no limit must not match")
	}
}
