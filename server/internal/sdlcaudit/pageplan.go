package sdlcaudit

import (
	"fmt"
	"slices"
	"strings"
)

const pagesFile = "pages.json"

// PagePlan says which pages to measure and how.
type PagePlan struct {
	Device  string     `json:"device" yaml:"device"`   // "desktop" (default) or "mobile"
	Network string     `json:"network" yaml:"network"` // "none" (default: as it is), "4g" or "slow-4g"
	Pages   []PageCase `json:"pages" yaml:"pages"`
}

type PageCase struct {
	ID     string               `json:"id" yaml:"id"`
	Path   string               `json:"path" yaml:"path"`
	Mode   string               `json:"mode" yaml:"mode"` // "cold", "warm" or "flow"
	Role   string               `json:"role,omitempty" yaml:"role"`
	Key    bool                 `json:"key,omitempty" yaml:"key"`       // must pass, whatever the share of good pages
	Steps  []string             `json:"steps,omitempty" yaml:"steps"`   // of mode flow, see StepHelp
	Limits map[string]PageLimit `json:"limits,omitempty" yaml:"limits"` // for numbers the organisation has no limit for
}

func (p PagePlan) withDefaults() PagePlan {
	if p.Device == "" {
		p.Device = "desktop"
	}
	if p.Network == "" {
		p.Network = "none"
	}
	return p
}

// CheckPages names the mistakes in a plan.
func CheckPages(p PagePlan) []string {
	p = p.withDefaults()
	out := []string{}
	if err := oneOf("device", p.Device, []string{"desktop", "mobile"}); err != nil {
		out = append(out, err.Error())
	}
	if err := oneOf("network", p.Network, []string{"none", "4g", "slow-4g"}); err != nil {
		out = append(out, err.Error())
	}
	if len(p.Pages) == 0 {
		out = append(out, "no pages")
	}
	seen := map[string]bool{}
	for i, c := range p.Pages {
		bad := func(format string, a ...any) {
			out = append(out, fmt.Sprintf("%s (%s): ", c.ID, c.Mode)+fmt.Sprintf(format, a...))
		}
		if !screenID.MatchString(c.ID) {
			out = append(out, fmt.Sprintf("page %d: id %q must be letters, digits, - and _", i+1, c.ID))
			continue
		}
		if seen[c.ID+" "+c.Mode] {
			bad("the id is used twice for this mode")
		}
		seen[c.ID+" "+c.Mode] = true
		if err := oneOf("mode", c.Mode, []string{"cold", "warm", "flow"}); err != nil {
			bad("%v", err)
		}
		if !strings.HasPrefix(c.Path, "/") || strings.HasPrefix(c.Path, "//") {
			bad("path %q must start with /", c.Path)
		}
		if (c.Mode == "flow") != (len(c.Steps) > 0) {
			bad("steps belong to mode flow, and it needs them")
		}
		if _, err := ParseSteps(c.Steps, false); err != nil {
			bad("%v", err)
		}
		for name := range c.Limits {
			if !slices.Contains(pageMetrics, name) {
				bad("limit %s is not one of %s", name, strings.Join(pageMetrics, ", "))
			}
		}
	}
	return out
}

// CheckPagePlan checks a plan and stores it for `audit page run`.
func (r *Run) CheckPagePlan(p PagePlan) ([]string, error) {
	problems := CheckPages(p)
	if len(problems) > 0 {
		return problems, nil
	}
	return problems, writeJSON(r.path("plans", pagesFile), p.withDefaults())
}
