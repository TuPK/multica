package sdlcaudit

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
)

// WebCheck is the answer of `audit web check`.
type WebCheck struct {
	Cases      int               `json:"cases"`
	Problems   []string          `json:"problems"`
	Automation *AutomationReport `json:"automation,omitempty"` // with results of earlier runs
}

// CheckWebCases names what keeps a case from being run or judged.
func CheckWebCases(cases []WebCase, t Trace) []string {
	known := map[string]bool{}
	for _, row := range t.Rows {
		known[row.ID] = true
	}
	out := []string{}
	ids, titles, bodies := map[string]bool{}, map[string]string{}, map[string]string{}
	for i, c := range cases {
		bad := func(format string, a ...any) { out = append(out, c.ID+": "+fmt.Sprintf(format, a...)) }
		if c.ID == "" || strings.ContainsAny(c.ID, " :\t\n") {
			out = append(out, fmt.Sprintf("case %d: id %q must be a word without spaces and colons", i+1, c.ID))
			continue
		}
		if ids[c.ID] {
			bad("the id is used twice")
		}
		ids[c.ID] = true
		if c.AutoID != "" {
			if other := titles[c.AutoID]; other != "" {
				bad("script %s already runs %s", c.AutoID, other)
			}
			titles[c.AutoID] = c.ID
		}
		switch id := requirementID(c.Requirement); {
		case c.Requirement == "":
			bad("no requirement")
		case len(known) > 0 && !known[id]:
			bad("requirement %s is in no document", c.Requirement)
		}
		if c.Title == "" {
			bad("no title")
		}
		if len(c.Steps) == 0 {
			bad("no steps")
		}
		if len(c.Expected) == 0 {
			bad("no expected result")
		}
		body := strings.ToLower(strings.Join(slices.Concat(c.Preconditions, c.Data, []string{"|"}, c.Steps, []string{"|"}, c.Expected), "\n"))
		if other := bodies[body]; other != "" && len(c.Steps) > 0 {
			bad("same data, steps and expected result as %s", other)
		} else {
			bodies[body] = c.ID
		}
	}
	return out
}

// CheckWeb checks the cases and stores them for `audit web run` and the report. A nil main
// keeps the main functions stored before.
func (r *Run) CheckWeb(cases []WebCase, main *MainFunctions) (WebCheck, error) {
	var t Trace
	if err := readJSON(r.path("trace.json"), &t); err != nil {
		return WebCheck{}, fmt.Errorf("run `delegora audit trace` first: %w", err)
	}
	rep := WebCheck{Cases: len(cases), Problems: CheckWebCases(cases, t)}
	if len(cases) == 0 {
		rep.Problems = append(rep.Problems, "no cases")
	}
	_, stored, err := r.webPlan()
	if err != nil {
		return rep, err
	}
	if main == nil {
		main = &stored
	}
	for _, f := range main.Functions {
		if f.Name == "" {
			rep.Problems = append(rep.Problems, "a main function has no name")
		} else if f.NotAutomatable == "" && !slices.ContainsFunc(cases, f.has) {
			rep.Problems = append(rep.Problems, fmt.Sprintf("main function %q has no case; name it in functions, or say in not_automatable why it cannot be tested", f.Name))
		}
	}
	if len(main.Functions) > 0 {
		results, err := r.caseResults()
		if err != nil {
			return rep, err
		}
		a := Automation(*main, cases, values(results))
		rep.Automation = &a
	}
	if len(rep.Problems) > 0 {
		return rep, nil
	}
	if err := writeJSON(r.path("plans", functionsFile), main); err != nil {
		return rep, err
	}
	return rep, writeJSON(r.path("plans", webCasesFile), cases)
}

func values(m map[string]CaseResult) []CaseResult {
	out := make([]CaseResult, 0, len(m))
	for _, c := range m {
		out = append(out, c)
	}
	return out
}

// target is the address a test may call. A reason says why there is none. An address given
// on the command line has to be one of the allowed hosts or this machine, where an agent
// started the project itself.
func (r *Run) target(given string) (base *url.URL, hosts []string, reason string) {
	env := r.State.Profile.Environment
	raw := env.BaseURL
	if given != "" {
		raw = given
	}
	if raw == "" {
		return nil, nil, "hồ sơ không có địa chỉ môi trường kiểm thử (environment.base_url)"
	}
	base, err := url.Parse(raw)
	if err != nil || base.Host == "" || base.Scheme != "http" && base.Scheme != "https" {
		return nil, nil, fmt.Sprintf("địa chỉ môi trường kiểm thử %q không hợp lệ", raw)
	}
	base.Host = strings.ToLower(base.Host)
	for _, h := range env.AllowedHosts {
		hosts = append(hosts, strings.ToLower(strings.TrimSpace(h)))
	}
	own, _ := url.Parse(strings.ToLower(env.BaseURL))
	if len(hosts) == 0 && given == "" {
		hosts = []string{base.Host}
	} else if own != nil && own.Host == base.Host && slices.Contains(hosts, own.Hostname()) {
		hosts = append(hosts, own.Host) // the profile names the host without its port
	}
	if slices.Contains(hosts, base.Host) {
		return base, hosts, ""
	}
	if ip := net.ParseIP(base.Hostname()); given != "" && (base.Hostname() == "localhost" || ip != nil && ip.IsLoopback()) {
		return base, append(hosts, base.Host), ""
	}
	return nil, nil, fmt.Sprintf("%s không nằm trong environment.allowed_hosts", base.Host)
}

func hostPort(u *url.URL) string {
	if u.Port() != "" {
		return u.Host
	}
	return net.JoinHostPort(u.Hostname(), map[string]string{"http": "80", "https": "443"}[u.Scheme])
}

func sha(parts ...[]byte) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d\x00", len(p))
		h.Write(p)
	}
	return hex.EncodeToString(h.Sum(nil))
}
