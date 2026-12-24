package sdlcaudit

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// sonarMetrics maps the measures of api/measures/component. sqale_index counts minutes.
var sonarMetrics = map[string]string{"blocker_violations": "quality.blocker", "critical_violations": "quality.critical", "code_smells": "quality.code_smells",
	"security_rating": "quality.security_rating", "sqale_index": "quality.debt_days", "alert_status": "quality.gate_passed"}

const minutesPerDay = 480

func readSonar(raw []byte) (contents, error) {
	out := contents{kind: "code_quality"}
	var doc struct {
		Component struct {
			Key, Name, Version string
			Measures           []struct{ Metric, Value string }
		}
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return out, err
	}
	out.version = doc.Component.Version
	for _, m := range doc.Component.Measures {
		name, ok := sonarMetrics[m.Metric]
		if !ok {
			continue
		}
		var v float64
		switch m.Metric {
		case "alert_status":
			if m.Value == "OK" {
				v = 1
			}
		default:
			var err error
			if v, err = strconv.ParseFloat(m.Value, 64); err != nil {
				out.bad = append(out.bad, Mismatch{Metric: name, Declared: m.Value, Reason: "giá trị không phải là số"})
				continue
			}
			if m.Metric == "sqale_index" {
				v /= minutesPerDay
			}
		}
		out.metrics = append(out.metrics, Metric{Name: name, Subject: doc.Component.Key, Value: v})
	}
	if len(doc.Component.Measures) == 0 {
		return out, fmt.Errorf("no measures of a component")
	}
	return out, nil
}
