package sdlcaudit

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// Rule is a limit an organisation's document sets, with the words that set it.
type Rule struct {
	Target    string  `yaml:"target" json:"target"` // see thresholdTargets
	Value     float64 `yaml:"value" json:"value"`   // in the unit of the target: ms, hours, days or percent
	Required  bool    `yaml:"required" json:"required,omitempty"`
	Exclusive bool    `yaml:"exclusive" json:"exclusive,omitempty"` // of a metric: the limit itself is not enough
	File      string  `yaml:"file" json:"file"`
	Section   string  `yaml:"section" json:"section,omitempty"`
	Quote     string  `yaml:"quote" json:"quote"`
}

var (
	quotedNumber = regexp.MustCompile(`\d+(?:[.,]\d+)*`)
	timeUnit     = `(mili ?giây|milliseconds?|ms|giây|seconds?|secs?|s|phút|minutes?|mins?|giờ|hours?|h|ngày|days?|tháng|months?)`
	unitAfter    = regexp.MustCompile(`^\s*[(\[]?\s*` + timeUnit + `(?:[^\p{L}\p{N}]|$)`)
	unitAnywhere = regexp.MustCompile(`(?:^|[^\p{L}])` + timeUnit + `(?:[^\p{L}\p{N}]|$)`)
	metricName   = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`)
)

const longestQuote = 600

func unitMs(name string) float64 {
	switch {
	case strings.HasPrefix(name, "mili"), name == "ms", strings.HasPrefix(name, "milli"):
		return 1
	case name == "giây", strings.HasPrefix(name, "s"):
		return 1000
	case name == "phút", strings.HasPrefix(name, "min"):
		return 60_000
	case name == "giờ", strings.HasPrefix(name, "h"):
		return 3_600_000
	case name == "ngày", strings.HasPrefix(name, "d"):
		return 86_400_000
	}
	return 30 * 86_400_000
}

// targetMs is the length of one unit of a target that is a time, or 0.
func targetMs(target string) float64 {
	switch {
	case strings.HasPrefix(target, "page.") && target != "page.CLS", strings.HasPrefix(target, "load.") && strings.HasSuffix(target, "_ms"):
		return 1
	case target == "stability_min_hours":
		return unitMs("h")
	case target == "inherit_days", target == "inherit_answer_days":
		return unitMs("d")
	}
	return 0
}

// readings are the values a number may have: "2,5" and "2.5" are the same, and "2.500" can
// be two and a half or two thousand five hundred.
func readings(s string) []float64 {
	var out []float64
	add := func(t string) {
		if v, err := strconv.ParseFloat(t, 64); err == nil {
			out = append(out, v)
		}
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '.' || r == ',' })
	if len(parts) <= 2 {
		add(strings.Join(parts, "."))
	}
	if len(parts) > 1 && !slices.ContainsFunc(parts[1:], func(p string) bool { return len(p) != 3 }) {
		add(strings.Join(parts, ""))
	}
	if n := len(parts); n > 2 {
		add(strings.Join(parts[:n-1], "") + "." + parts[n-1])
	}
	return out
}

// saysValue reports whether a quote holds the value of a target.
func saysValue(quote, target string, value float64) bool {
	quote = strings.ToLower(norm.NFC.String(quote))
	one := targetMs(target)
	var elsewhere []string // units that stand apart from the number, as in a table header
	for _, m := range unitAnywhere.FindAllStringSubmatch(quote, -1) {
		elsewhere = append(elsewhere, m[1])
	}
	for _, at := range quotedNumber.FindAllStringIndex(quote, -1) {
		var units []string
		if m := unitAfter.FindStringSubmatch(quote[at[1]:]); m != nil {
			units = m[1:2]
		} else {
			units = elsewhere
		}
		for _, v := range readings(quote[at[0]:at[1]]) {
			if one == 0 || len(units) == 0 {
				if near(v, value) {
					return true
				}
				continue
			}
			for _, u := range units {
				if near(v*unitMs(u)/one, value) {
					return true
				}
			}
		}
	}
	return false
}

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-9*max(1, math.Abs(a), math.Abs(b)) }

// text is the text of a file as one line, for comparing quotes.
func (p *Pack) text(f *PackFile) (string, error) {
	if t, ok := p.texts[f.SHA256]; ok {
		return t, nil
	}
	d, err := ReadDocument(p.path(filepathOf(f.Source)))
	if err != nil {
		return "", err
	}
	if d.Unreadable != "" {
		return "", errors.New(d.Unreadable)
	}
	var b strings.Builder
	for _, s := range d.Sections {
		b.WriteString(s.Heading + "\n" + s.Text + "\n")
	}
	t := oneLine(b.String())
	if p.texts == nil {
		p.texts = map[string]string{}
	}
	p.texts[f.SHA256] = t
	return t, nil
}

func oneLine(s string) string { return strings.Join(strings.Fields(norm.NFC.String(s)), " ") }

func (p *Pack) checkQuote(r Rule) error {
	f := p.findFile(r.File)
	if f == nil {
		return fmt.Errorf("there is no file %q", r.File)
	}
	if f.SupersededBy != "" {
		return fmt.Errorf("file %s is replaced by %s", f.ID, f.SupersededBy)
	}
	quote := oneLine(r.Quote)
	switch n := len([]rune(quote)); {
	case n == 0:
		return errors.New("a limit needs the words that set it, as quote")
	case n > longestQuote:
		return fmt.Errorf("the quote is longer than %d characters", longestQuote)
	}
	text, err := p.text(f)
	if err != nil {
		return err
	}
	if !strings.Contains(text, quote) {
		return fmt.Errorf("file %s does not contain the quote word for word", f.ID)
	}
	if !saysValue(quote, r.Target, r.Value) {
		return fmt.Errorf("the quote does not contain the value %v", r.Value)
	}
	return nil
}

func (p *Pack) setRule(r Rule) error {
	if math.IsNaN(r.Value) || math.IsInf(r.Value, 0) || r.Value < 0 {
		return errors.New("the value must be a number that is not negative")
	}
	t := builtinThresholds()
	if err := t.set(r); err != nil {
		return err
	}
	if err := p.checkQuote(r); err != nil {
		return err
	}
	r.File = p.findFile(r.File).ID
	p.dropRule(r.Target)
	p.NoLimit = slices.DeleteFunc(p.NoLimit, func(t string) bool { return t == r.Target })
	p.Rules = append(p.Rules, r)
	return nil
}

func (p *Pack) dropRule(target string) bool {
	n := len(p.Rules)
	p.Rules = slices.DeleteFunc(p.Rules, func(r Rule) bool { return r.Target == target })
	return len(p.Rules) < n
}

func (p *Pack) forgetRule(target string) bool {
	if !p.dropRule(target) {
		return false
	}
	if !slices.Contains(p.NoLimit, target) {
		p.NoLimit = append(p.NoLimit, target)
	}
	return true
}

// carryRules keeps the limits whose words still stand. A limit that is gone does not fall
// back to the default one: what it bounded then needs a person's review.
func (p *Pack) carryRules(prev *Pack) {
	p.Rules, p.NoLimit = slices.Clone(prev.Rules), slices.Clone(prev.NoLimit)
	for _, r := range prev.Rules {
		old, now := prev.file(r.File), p.file(r.File)
		if now != nil && old != nil && now.SHA256 == old.SHA256 && now.SupersededBy == "" {
			continue
		}
		if p.checkQuote(r) != nil {
			p.forgetRule(r.Target)
		}
	}
}

func builtinThresholds() Thresholds {
	t := builtinCriteria().Thresholds
	t.Page, t.Load, t.Metrics = maps.Clone(t.Page), maps.Clone(t.Load), maps.Clone(t.Metrics)
	return t
}

// thresholds are the default limits with the organisation's in their place.
func (p *Pack) thresholds() Thresholds {
	t := builtinThresholds()
	for _, target := range p.NoLimit {
		t.remove(target)
	}
	for _, r := range p.Rules {
		if f := p.file(r.File); f == nil || f.SupersededBy != "" {
			t.remove(r.Target)
			continue
		}
		_ = t.set(r) // setRule accepted it
	}
	return t
}

func (t *Thresholds) set(r Rule) error {
	whole := func(to *int, least, most float64) error {
		if r.Value != math.Trunc(r.Value) || r.Value < least || r.Value > most {
			return fmt.Errorf("%s must be a whole number from %v to %v", r.Target, least, most)
		}
		*to = int(r.Value)
		return nil
	}
	v := r.Value
	kind, rest, _ := strings.Cut(r.Target, ".")
	switch kind {
	case "pass_score":
		return whole(&t.PassScore, 1, 4)
	case "inherit_days":
		return whole(&t.InheritDays, 0, 3660)
	case "inherit_answer_days":
		return whole(&t.InheritAnswerDays, 0, 3660)
	case "rounds_max":
		return whole(&t.RoundsMax, 1, 99)
	case "page_ok_pct":
		if v > 100 {
			return errors.New("page_ok_pct is a percentage")
		}
		t.PageOKPct = v
		return nil
	case "stability_min_hours":
		t.StabilityMinHours = v
		return nil
	case "page":
		if !slices.Contains(pageMetrics, rest) {
			return fmt.Errorf("page.%s is not one of %s", rest, strings.Join(pageMetrics, ", "))
		}
		if t.Page == nil {
			t.Page = map[string]PageLimit{}
		}
		t.Page[rest] = PageLimit{Max: v, Required: r.Required}
		return nil
	case "load":
		name, field := cutLast(rest)
		if name == "" {
			return errors.New("a load limit is load.<transaction>.<field>")
		}
		if t.Load == nil {
			t.Load = map[string]LoadLimit{}
		}
		l := t.Load[name]
		to := l.field(field)
		if to == nil {
			return fmt.Errorf("a load limit has no field %q", field)
		}
		*to = &v
		t.Load[name] = l
		return nil
	case "metric":
		name, field := cutLast(rest)
		if !metricName.MatchString(name) || field != "min" && field != "max" {
			return errors.New("a limit of a metric is metric.<name>.min or metric.<name>.max")
		}
		if t.Metrics == nil {
			t.Metrics = map[string]MetricRule{}
		}
		m := t.Metrics[name]
		if field == "min" {
			m.Min = &v
		} else {
			m.Max = &v
		}
		m.Exclusive, m.Required = m.Exclusive || r.Exclusive, m.Required || r.Required
		t.Metrics[name] = m
		return nil
	}
	return fmt.Errorf("nothing is called %q; see thresholds in the vocabulary", r.Target)
}

// remove takes a limit away. A setting such as pass_score keeps its default, because the
// audit cannot run without it.
func (t *Thresholds) remove(target string) {
	kind, rest, _ := strings.Cut(target, ".")
	switch name, field := cutLast(rest); kind {
	case "page":
		delete(t.Page, rest)
	case "load":
		if l, ok := t.Load[name]; ok {
			if to := l.field(field); to != nil {
				*to = nil
				t.Load[name] = l
			}
		}
	case "metric":
		if m, ok := t.Metrics[name]; ok {
			if field == "min" {
				m.Min = nil
			} else {
				m.Max = nil
			}
			if t.Metrics[name] = m; m.Min == nil && m.Max == nil {
				delete(t.Metrics, name)
			}
		}
	}
}

// field finds a limit by its name in the pack files.
func (l *LoadLimit) field(name string) **float64 {
	v := reflect.ValueOf(l).Elem()
	for i := range v.NumField() {
		if v.Type().Field(i).Tag.Get("yaml") == name {
			return v.Field(i).Addr().Interface().(**float64)
		}
	}
	return nil
}

func cutLast(s string) (before, after string) {
	i := strings.LastIndex(s, ".")
	if i < 0 {
		return "", s
	}
	return s[:i], s[i+1:]
}

type limit struct {
	value    float64
	required bool
}

// limits lists every limit by its target.
func (t Thresholds) limits() map[string]limit {
	out := map[string]limit{"pass_score": {float64(t.PassScore), true}, "page_ok_pct": {t.PageOKPct, true}, "inherit_days": {float64(t.InheritDays), true}, "rounds_max": {float64(t.RoundsMax), true}}
	if t.InheritAnswerDays > 0 {
		out["inherit_answer_days"] = limit{float64(t.InheritAnswerDays), true}
	}
	if t.StabilityMinHours > 0 {
		out["stability_min_hours"] = limit{t.StabilityMinHours, true}
	}
	for name, l := range t.Page {
		out["page."+name] = limit{l.Max, l.Required}
	}
	for name, l := range t.Load {
		v := reflect.ValueOf(l)
		for i := range v.NumField() {
			if x, _ := v.Field(i).Interface().(*float64); x != nil {
				out["load."+name+"."+v.Type().Field(i).Tag.Get("yaml")] = limit{*x, true}
			}
		}
	}
	for name, m := range t.Metrics {
		if m.Min != nil {
			out["metric."+name+".min"] = limit{*m.Min, m.Required}
		}
		if m.Max != nil {
			out["metric."+name+".max"] = limit{*m.Max, m.Required}
		}
	}
	return out
}

// wantsMore reports whether a higher value of a target makes the audit stricter.
func wantsMore(target string) bool {
	return target == "pass_score" || target == "page_ok_pct" || target == "stability_min_hours" || strings.HasSuffix(target, ".min") || strings.HasSuffix(target, ".min_tps")
}
