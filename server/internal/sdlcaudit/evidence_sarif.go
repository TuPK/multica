package sdlcaudit

import (
	"cmp"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

type sarifProperties struct {
	Severity any `json:"security-severity"` // text by convention, a number in some tools
}

func (p sarifProperties) score() (float64, bool) {
	switch v := p.Severity.(type) {
	case float64:
		return v, true
	case string:
		f, err := strconv.ParseFloat(v, 64)
		return f, err == nil
	}
	return 0, false
}

type sarifRule struct {
	ID      string
	Default struct {
		Level string
	} `json:"defaultConfiguration"`
	Properties sarifProperties
}

type sarifTool struct {
	Name  string
	Rules []sarifRule
}

type sarifFile struct {
	Runs []struct {
		Tool struct {
			Driver     sarifTool
			Extensions []sarifTool
		}
		Results []struct {
			RuleID string `json:"ruleId"`
			Rule   struct {
				ID string
			}
			Level, Kind, BaselineState string
			Properties                 sarifProperties
			Suppressions               []struct{ Status, Justification string }
		}
	}
}

// readSARIF counts the open results by severity. A result that the project set aside
// without saying why is still open.
func readSARIF(raw []byte) (contents, error) {
	out := contents{kind: "security_scan"}
	var doc sarifFile
	if err := json.Unmarshal(raw, &doc); err != nil {
		return out, err
	}
	if len(doc.Runs) == 0 {
		return out, errors.New("no runs")
	}
	for _, run := range doc.Runs {
		rules := map[string]sarifRule{}
		for _, t := range append(run.Tool.Extensions, run.Tool.Driver) {
			for _, rule := range t.Rules {
				rules[rule.ID] = rule
			}
		}
		count := map[string]int{}
		for _, res := range run.Results {
			if res.Kind != "" && res.Kind != "fail" && res.Kind != "open" && res.Kind != "review" || res.BaselineState == "absent" {
				continue
			}
			justified := false
			for _, s := range res.Suppressions {
				justified = justified || strings.TrimSpace(s.Justification) != "" && (s.Status == "" || s.Status == "accepted")
			}
			if justified {
				continue
			}
			id := cmp.Or(res.RuleID, res.Rule.ID)
			rule, ok := rules[id]
			if !ok { // "group/rule/detail" names the rule "group/rule"
				if i := strings.LastIndexByte(id, '/'); i > 0 {
					rule = rules[id[:i]]
				}
			}
			score, scored := res.Properties.score()
			if !scored {
				score, scored = rule.Properties.score()
			}
			level := cmp.Or(res.Level, rule.Default.Level, "warning")
			switch {
			case scored && score >= 9:
				count["critical"]++
			case scored && score >= 7, !scored && level == "error":
				count["high"]++
			case scored && score >= 4, !scored && level == "warning":
				count["medium"]++
			case scored && score > 0, !scored && level == "note":
				count["low"]++
			}
		}
		for _, severity := range []string{"critical", "high", "medium", "low"} {
			name := "security_scan." + severity
			found := false
			for i := range out.metrics { // a tool may write several runs
				if m := &out.metrics[i]; m.Name == name && m.Subject == run.Tool.Driver.Name {
					m.Value, found = m.Value+float64(count[severity]), true
				}
			}
			if !found {
				out.metrics = append(out.metrics, Metric{Name: name, Subject: run.Tool.Driver.Name, Value: float64(count[severity])})
			}
		}
	}
	return out, nil
}
