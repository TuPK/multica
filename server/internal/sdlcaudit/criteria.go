package sdlcaudit

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

type Area string

// Areas is the closed list of audit areas. Each one is a branch of the workflow.
var Areas = []Area{"code", "docs", "trace", "test", "perf", "ops"}

type Criterion struct {
	ID          string   `yaml:"id" json:"id"`
	Group       string   `yaml:"group" json:"group,omitempty"`
	Title       string   `yaml:"title" json:"title"`
	Description string   `yaml:"description" json:"description,omitempty"`
	PassWhen    string   `yaml:"pass_when" json:"pass_when"`
	Stage       string   `yaml:"stage" json:"stage"` // "baseline" or "change"
	Area        Area     `yaml:"area" json:"area"`
	DocTypes    []string `yaml:"doc_types" json:"doc_types,omitempty"`
	Required    bool     `yaml:"required" json:"required"`
}

type DocumentType struct {
	ID         string            `yaml:"id" json:"id"`
	Name       string            `yaml:"name" json:"name"`
	Match      []string          `yaml:"match" json:"match"` // regexps on the file name and the first heading
	Required   bool              `yaml:"required" json:"required"`
	Sections   []string          `yaml:"sections" json:"sections,omitempty"`
	LinksTo    []string          `yaml:"links_to" json:"links_to,omitempty"`
	When       []string          `yaml:"when" json:"when,omitempty"`
	SkipWhen   []string          `yaml:"skip_when" json:"skip_when,omitempty"`
	UpdateWhen map[string]string `yaml:"update_when" json:"update_when,omitempty"` // major, minor, patch -> "always" or a condition
}

type Thresholds struct {
	Version           int                   `yaml:"version" json:"-"`
	PassScore         int                   `yaml:"pass_score" json:"pass_score"`
	PageStatistic     string                `yaml:"page_statistic" json:"page_statistic"`
	Page              map[string]PageLimit  `yaml:"page" json:"page,omitempty"`
	PageOKPct         float64               `yaml:"page_ok_pct" json:"page_ok_pct"`
	Load              map[string]LoadLimit  `yaml:"load" json:"load,omitempty"` // transaction name, "class:<name>" or "*"
	LoadLevelsPct     []int                 `yaml:"load_levels_pct" json:"load_levels_pct"`
	StabilityMinHours float64               `yaml:"stability_min_hours" json:"stability_min_hours,omitempty"`
	Metrics           map[string]MetricRule `yaml:"metrics" json:"metrics,omitempty"`
	InheritDays       int                   `yaml:"inherit_days" json:"inherit_days"`
	InheritAnswerDays int                   `yaml:"inherit_answer_days" json:"inherit_answer_days,omitempty"` // 0 turns it off
	RoundsMax         int                   `yaml:"rounds_max" json:"rounds_max"`
}

type PageLimit struct {
	Max      float64 `yaml:"max" json:"max"`
	Required bool    `yaml:"required" json:"required"`
}

type LoadLimit struct {
	AvgMs          *float64 `yaml:"avg_ms" json:"avg_ms,omitempty"`
	P90Ms          *float64 `yaml:"p90_ms" json:"p90_ms,omitempty"`
	P95Ms          *float64 `yaml:"p95_ms" json:"p95_ms,omitempty"`
	P99Ms          *float64 `yaml:"p99_ms" json:"p99_ms,omitempty"`
	MinTPS         *float64 `yaml:"min_tps" json:"min_tps,omitempty"`
	MaxErrorPct    *float64 `yaml:"max_error_pct" json:"max_error_pct,omitempty"`
	MaxTimeoutPct  *float64 `yaml:"max_timeout_pct" json:"max_timeout_pct,omitempty"`
	FirstByteP90Ms *float64 `yaml:"first_byte_p90_ms" json:"first_byte_p90_ms,omitempty"`
	FirstByteP95Ms *float64 `yaml:"first_byte_p95_ms" json:"first_byte_p95_ms,omitempty"`
	FirstByteP99Ms *float64 `yaml:"first_byte_p99_ms" json:"first_byte_p99_ms,omitempty"`
}

// MetricRule bounds a number the project hands in. Exclusive makes both bounds strict.
type MetricRule struct {
	Min       *float64 `yaml:"min" json:"min,omitempty"`
	Max       *float64 `yaml:"max" json:"max,omitempty"`
	Exclusive bool     `yaml:"exclusive" json:"exclusive,omitempty"`
	Required  bool     `yaml:"required" json:"required,omitempty"`
}

// Criteria is one form pack as the rest of the package reads it.
type Criteria struct {
	Criteria    []Criterion          `json:"criteria"`
	Documents   []DocumentType       `json:"documents"`
	Thresholds  Thresholds           `json:"thresholds"`
	Items       []AuditItem          `json:"items"`
	Checklists  map[string]Checklist `json:"checklists"`
	Forms       []FormSpec           `json:"forms"`
	Provisional bool                 `json:"provisional"` // at least one part is the built-in default
	Compiled    CompileReport        `json:"-"`
	Dir         string               `json:"-"`
}

//go:embed defaults
var defaults embed.FS

// LoadCriteria reads a pack directory. A part the directory lacks comes from the built-in
// defaults and makes the result provisional. An empty dir gives the defaults alone.
func LoadCriteria(dir string) (Criteria, error) {
	c := Criteria{Dir: dir, Checklists: map[string]Checklist{}}
	base, err := fs.Sub(defaults, "defaults")
	if err != nil {
		return c, err
	}
	own := fs.FS(nil)
	if dir != "" {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return c, fmt.Errorf("criteria directory %s cannot be read", dir)
		}
		own = os.DirFS(dir)
	}
	parts := []struct {
		file string
		into any
	}{
		{"criteria.yaml", &struct {
			Version  int          `yaml:"version"`
			Criteria *[]Criterion `yaml:"criteria"`
		}{Criteria: &c.Criteria}},
		{"documents.yaml", &struct {
			Version   int             `yaml:"version"`
			Documents *[]DocumentType `yaml:"documents"`
		}{Documents: &c.Documents}},
		{"thresholds.yaml", &c.Thresholds},
		{"items.yaml", &struct {
			Version int          `yaml:"version"`
			Items   *[]AuditItem `yaml:"items"`
		}{Items: &c.Items}},
		{"forms.yaml", &struct {
			Version int         `yaml:"version"`
			Forms   *[]FormSpec `yaml:"forms"`
		}{Forms: &c.Forms}},
	}
	for _, part := range parts {
		raw, name, err := readPart(own, base, part.file, &c.Provisional)
		if err != nil {
			return c, err
		}
		if err := decodeStrict(raw, part.into); err != nil {
			return c, fmt.Errorf("%s: %w", name, err)
		}
	}
	// A pack that lists its own items brings its own checklists; the default questions
	// would only be reachable through default items.
	lists := base
	if own != nil {
		if _, err := fs.Stat(own, "checklists"); err == nil {
			lists = own
		} else {
			c.Provisional = true
		}
	}
	files, _ := fs.Glob(lists, "checklists/*.yaml")
	for _, f := range files {
		raw, err := fs.ReadFile(lists, f)
		if err != nil {
			return c, err
		}
		var list Checklist
		if err := decodeStrict(raw, &list); err != nil {
			return c, fmt.Errorf("%s: %w", f, err)
		}
		if list.ID == "" {
			list.ID = strings.TrimSuffix(path.Base(f), ".yaml")
		}
		c.Checklists[list.ID] = list
	}
	if own != nil {
		if raw, err := fs.ReadFile(own, compiledFile); err == nil {
			if err := json.Unmarshal(raw, &c.Compiled); err != nil {
				return c, fmt.Errorf("%s: %w", compiledFile, err)
			}
			c.Provisional = c.Provisional || len(c.Compiled.Defaults) > 0
		}
	}
	c.Thresholds.fill()
	return c, nil
}

func readPart(own, base fs.FS, file string, provisional *bool) ([]byte, string, error) {
	if own != nil {
		raw, err := fs.ReadFile(own, file)
		if err == nil {
			return raw, file, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, file, err
		}
	}
	*provisional = true
	raw, err := fs.ReadFile(base, file)
	return raw, "default " + file, err
}

func (t *Thresholds) fill() {
	if t.PassScore == 0 {
		t.PassScore = 3
	}
	if t.PageStatistic == "" {
		t.PageStatistic = "median"
	}
	if len(t.LoadLevelsPct) == 0 {
		t.LoadLevelsPct = []int{90, 100, 120}
	}
	if t.InheritDays == 0 {
		t.InheritDays = 90
	}
	if t.RoundsMax == 0 {
		t.RoundsMax = 2
	}
}

// LoadLimitFor merges the limits that apply to a transaction field by field: its name
// wins over its class, and its class over "*".
func (t Thresholds) LoadLimitFor(name, class string) (LoadLimit, bool) {
	var out LoadLimit
	found := false
	for _, key := range []string{"*", "class:" + class, name} {
		l, ok := t.Load[key]
		if !ok {
			continue
		}
		found = true
		for _, f := range []struct{ to, from **float64 }{
			{&out.AvgMs, &l.AvgMs}, {&out.P90Ms, &l.P90Ms}, {&out.P95Ms, &l.P95Ms}, {&out.P99Ms, &l.P99Ms},
			{&out.MinTPS, &l.MinTPS}, {&out.MaxErrorPct, &l.MaxErrorPct}, {&out.MaxTimeoutPct, &l.MaxTimeoutPct},
			{&out.FirstByteP90Ms, &l.FirstByteP90Ms}, {&out.FirstByteP95Ms, &l.FirstByteP95Ms}, {&out.FirstByteP99Ms, &l.FirstByteP99Ms},
		} {
			if *f.from != nil {
				*f.to = *f.from
			}
		}
	}
	return out, found
}

// Problems lists what makes the pack unusable or misleading, one sentence each.
func (c Criteria) Problems() []string {
	var out []string
	say := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	seen := map[string]bool{}
	docs := map[string]bool{}
	for _, d := range c.Documents {
		if d.ID == "" || docs[d.ID] {
			say("document type %q is missing an id or listed twice", d.ID)
		}
		docs[d.ID] = true
		if len(d.Match) == 0 {
			say("document type %s has no match pattern", d.ID)
		}
		for _, m := range d.Match {
			if _, err := regexp.Compile(m); err != nil {
				say("document type %s: match %q is not a valid pattern", d.ID, m)
			}
		}
	}
	for _, k := range c.Criteria {
		switch {
		case k.ID == "":
			say("a criterion has no id (%s)", k.Title)
		case seen[k.ID]:
			say("criterion %s is listed twice", k.ID)
		}
		seen[k.ID] = true
		if !slices.Contains(Areas, k.Area) {
			say("criterion %s: unknown area %q", k.ID, k.Area)
		}
		if strings.TrimSpace(k.PassWhen) == "" {
			say("criterion %s has no pass_when", k.ID)
		}
		if k.Stage != "baseline" && k.Stage != "change" {
			say("criterion %s: stage is %q; use baseline or change", k.ID, k.Stage)
		}
		for _, d := range k.DocTypes {
			if !docs[d] {
				say("criterion %s names the unknown document type %s", k.ID, d)
			}
		}
	}
	if s := c.Thresholds.PageStatistic; s != "median" && s != "mean" {
		say("thresholds: page_statistic is %q; use median or mean", s)
	}
	if s := c.Thresholds.PassScore; s < 1 || s > 4 {
		say("thresholds: pass_score is %d; use 1 to 4", s)
	}
	return append(out, c.itemProblems(seen, docs)...)
}

func writeYAML(file string, v any) error {
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(v); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(b.String()), 0o644)
}
