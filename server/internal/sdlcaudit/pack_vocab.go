package sdlcaudit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
)

// Vocab is the closed list of meanings a form slot can have. Forms change without it; it
// changes only when the tool can do something new.
type Vocab struct {
	Version     string            `json:"version"`
	Uses        map[string]string `json:"uses"`
	Fields      []VocabField      `json:"fields"`
	Lists       []VocabField      `json:"lists"`
	Marks       map[string]string `json:"marks"` // other targets of a field
	ColumnRoles []string          `json:"column_roles"`
	Texts       []string          `json:"texts"`
	Thresholds  []string          `json:"thresholds"` // targets of a rule
	AutoChecks  []string          `json:"auto_checks"`
	Roles       []string          `json:"roles"`
	Areas       []string          `json:"areas"`
}

// VocabField is a value of FormData. A field of a list element is ".name" in that list.
type VocabField struct {
	Path    string   `json:"path"`
	Type    string   `json:"type"`
	Meaning string   `json:"meaning,omitempty"`
	Fields  []string `json:"fields,omitempty"` // of a list
}

// thresholdTargets is what a limit quoted from a regulation can set.
var thresholdTargets = []string{
	"pass_score", "page_ok_pct", "inherit_days", "inherit_answer_days", "rounds_max", "stability_min_hours", "page.<FCP|LCP|SI|TTFB|CLS|INP|TTI>",
	"load.<transaction|class:name|*>.<avg_ms|p90_ms|p95_ms|p99_ms|min_tps|max_error_pct|max_timeout_pct|first_byte_p90_ms|first_byte_p95_ms|first_byte_p99_ms>", "metric.<name>.<min|max>",
}

// branchMeanings explains the parts of FormData that a name alone does not.
var branchMeanings = map[string]string{
	"product": "the audited product", "run": "this audit", "environment": "where the tests ran", "environment.servers": "one row per server of the test environment",
	"documents": "one row per document type of the dossier", "items": "one row per audit item that applies", "excluded": "audit items that do not apply, with the reason",
	"checklists": "one row per checklist with its totals", "criteria": "one row per criterion", "metrics": "one row per measured number and its limit",
	"functions": "functional test results by function", "totals": "sums over all functions", "automation": "automation ratios", "automation.flows": "one row per main function",
	"automation.cases": "one row per web test case", "cases": "one row per web test case", "pages": "page load measurements", "load": "one row per transaction and load level",
	"servers": "server measurements during the load run", "weaknesses": "one row per security weakness, without detail", "backup": "backup and recovery evidence",
	"evidence": "evidence files that were accepted", "refused": "evidence files that were refused, with the reason", "findings": "one row per finding", "top_findings": "the five most severe findings",
	"fixed": "findings of the previous audit that are gone", "prior_issues": "known issues the project handed in", "open": "what could not be assessed and why", "assumptions": "defaults the audit applied",
	"recommendations": "one row per recommendation", "root_causes": "suspected causes", "retest": "what to test again", "updates": "proposed document updates",
	"verdict": "the conclusion in words", "verdict_code": "the conclusion as a code", "count": "totals of findings and items", "text": "remarks written by the reporter",
	"checklist": "totals of the checklist in this file", "subject": "the screen this file is about, for a form written per screen", "restricted": "only in a confidential form",
	"restricted.weaknesses": "weaknesses with detail", "restricted.findings": "findings with detail", "restricted.items": "confidential audit items",
}

// builtinCriteria is the default pack. Callers must not change it.
var builtinCriteria = sync.OnceValue(func() Criteria {
	c, err := LoadCriteria("")
	if err != nil {
		panic(err) // the defaults are part of the program
	}
	return c
})

var vocabulary = sync.OnceValue(func() Vocab {
	c := builtinCriteria()
	v := Vocab{
		Uses: map[string]string{
			"field": "a value of the audit; target is a field, a mark, or .name inside a repeated table", "answer": "an answer column of a checklist; target is a column role, role@subject, or blank for a column to empty",
			"repeat": "a table with one row per element; target is a list", "text": "a remark the reporter writes; target is a text", "human": "a person fills it; target is the reason",
			"keep": "fixed text of the form",
		},
		Marks: map[string]string{
			"result item:<id>": "result of an item, a checklist:<id> or a criterion:<id>; several with a comma give the worst", "note item:<id>": "why it did not pass",
			"tick item:<id> <STATUS|STATUS>": "x when the status is one of these: " + strings.Join(worstFirst, ", "), "has doc:<type>": "whether the dossier has the document type",
			".no": "number of the row in a repeated table",
		},
		ColumnRoles: append(slices.Clone(ColumnRoles), "blank"), Texts: []string{"summary", "conclusion", "recommendations"}, Thresholds: thresholdTargets, Roles: Roles,
	}
	for _, a := range Areas {
		v.Areas = append(v.Areas, string(a))
	}
	keys := map[string]bool{}
	for k := range autoSources {
		if !strings.HasSuffix(k, ":") {
			keys[k] = true
		}
	}
	for _, l := range c.Checklists {
		for _, q := range l.Items {
			if _, ok := autoSource(q.Auto); ok {
				keys[q.Auto] = true
			}
		}
	}
	v.AutoChecks = slices.Sorted(maps.Keys(keys))
	v.Fields, v.Lists = describe(formSample(c), "")
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(raw)
	v.Version = hex.EncodeToString(sum[:])[:8]
	return v
})

// Vocabulary returns the meanings a slot can have.
func Vocabulary() Vocab { return vocabulary() }

// formSample is sampleData with what a single form adds to it.
func formSample(c Criteria) FormData {
	d := sampleData(c)
	d["subject"] = FormData{"id": "s", "title": "s", "url": "u", "role": "r"}
	d["checklist"] = tally(nil)
	return d
}

func describe(d FormData, prefix string) (fields, lists []VocabField) {
	for _, name := range slices.Sorted(maps.Keys(d)) {
		at := prefix + name
		switch v := d[name].(type) {
		case FormData:
			f, l := describe(v, at+".")
			fields, lists = append(fields, f...), append(lists, l...)
		case []FormData:
			list := VocabField{Path: at, Type: "list", Meaning: branchMeanings[at]}
			if len(v) > 0 {
				list.Fields = []string{".no"}
				for _, k := range slices.Sorted(maps.Keys(v[0])) {
					list.Fields = append(list.Fields, "."+k)
				}
			}
			lists = append(lists, list)
		default:
			branch, _, _ := strings.Cut(at, ".")
			fields = append(fields, VocabField{Path: at, Type: map[bool]string{true: "number", false: "text"}[isNumeric(v)], Meaning: branchMeanings[branch]})
		}
	}
	return fields, lists
}

func isNumeric(v any) bool {
	switch v.(type) {
	case int, float64:
		return true
	}
	return false
}
