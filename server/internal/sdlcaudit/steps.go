package sdlcaudit

import (
	"fmt"
	"strconv"
	"strings"
)

// Step is one action on a page. A plan writes it as a line such as "fill #code = DS-1001".
type Step struct {
	Do     string `json:"do"`
	Target string `json:"target,omitempty"`
	Value  string `json:"value,omitempty"`
}

// StepHelp is the help text of the step language.
const StepHelp = `A step is one line: "goto /path", "click <selector>", "fill <selector> = <text>",
"select <selector> = <option>", "press <key>", "wait <selector>" or "wait <ms>". A selector is CSS,
text=<text> or role=button[name="<name>"].`

// ParseSteps reads the lines. offline allows "fail <url pattern>" and "hang <url pattern>",
// which make requests of the page fail or never answer.
func ParseSteps(lines []string, offline bool) ([]Step, error) {
	var out []Step
	for _, l := range lines {
		do, rest, _ := strings.Cut(strings.TrimSpace(l), " ")
		s := Step{Do: strings.ToLower(do), Target: strings.TrimSpace(rest)}
		switch s.Do {
		case "goto":
			if !strings.HasPrefix(s.Target, "/") || strings.HasPrefix(s.Target, "//") {
				return nil, fmt.Errorf("step %q: goto needs a path that starts with /", l)
			}
		case "click", "press", "wait":
			if n, err := strconv.Atoi(s.Target); s.Do == "wait" && err == nil && (n < 0 || n > 30_000) {
				return nil, fmt.Errorf("step %q: wait at most 30000 ms", l)
			}
		case "fill", "select":
			target, value, ok := strings.Cut(s.Target, " = ")
			if !ok {
				return nil, fmt.Errorf("step %q must look like \"%s <selector> = <text>\"", l, s.Do)
			}
			s.Target, s.Value = strings.TrimSpace(target), strings.TrimSpace(value)
		case "fail", "hang":
			if !offline {
				return nil, fmt.Errorf("step %q: a measurement cannot use %s", l, s.Do)
			}
		default:
			return nil, fmt.Errorf("step %q: use goto, click, fill, select, press, wait%s", l, map[bool]string{true: ", fail or hang"}[offline])
		}
		if s.Target == "" {
			return nil, fmt.Errorf("step %q is not complete", l)
		}
		out = append(out, s)
	}
	return out, nil
}
