package sdlcaudit

import "strings"

// Evidence points at what a statement rests on. Which fields are set depends on Type.
type Evidence struct {
	Type     string   `json:"type"` // "code", "document", "run" or "absence"
	Source   string   `json:"source,omitempty"`
	Path     string   `json:"path,omitempty"`
	Commit   string   `json:"commit,omitempty"`
	Line     int      `json:"line,omitempty"`
	Quote    string   `json:"quote,omitempty"`
	Document string   `json:"document,omitempty"`
	Section  string   `json:"section,omitempty"`
	RunID    string   `json:"run_id,omitempty"`
	CaseID   string   `json:"case_id,omitempty"`
	Scope    []string `json:"scope,omitempty"`
	Queries  []string `json:"queries,omitempty"`
	SearchID string   `json:"search_id,omitempty"`
}

// Answer statuses. The same words are used for criteria and items.
const (
	StatusPass          = "PASS"
	StatusFail          = "FAIL"
	StatusNeedReview    = "NEED_REVIEW"
	StatusNotAssessed   = "NOT_ASSESSED"
	StatusNotApplicable = "NOT_APPLICABLE"
	StatusInherited     = "INHERITED"
)

// Answer is the reply to one checklist question, for one subject when the checklist has subjects.
type Answer struct {
	Checklist string     `json:"checklist"`
	Item      string     `json:"item"`
	Subject   string     `json:"subject,omitempty"`
	Value     string     `json:"value"` // "yes", "no", "na" or ""
	Status    string     `json:"status,omitempty"`
	Reason    string     `json:"reason,omitempty"`
	Where     string     `json:"where,omitempty"`
	By        string     `json:"by,omitempty"` // "tool", "agent" or "inherited"
	FindingID string     `json:"finding_id,omitempty"`
	Since     string     `json:"since,omitempty"` // when an inherited answer was first given
	Revision  int        `json:"revision,omitempty"`
	Evidence  []Evidence `json:"evidence,omitempty"`
}

// AutoSource answers a question without an agent. It returns false when it cannot tell.
type AutoSource func(r *Run, item ChecklistItem, subject string) (Answer, bool)

var autoSources = map[string]AutoSource{}

// RegisterAuto adds the source for every auto key that is prefix, or starts with prefix
// when prefix ends in ":".
func RegisterAuto(prefix string, s AutoSource) { autoSources[prefix] = s }

func autoSource(key string) (AutoSource, bool) {
	if s, ok := autoSources[key]; ok {
		return s, true
	}
	if i := strings.IndexByte(key, ':'); i > 0 {
		s, ok := autoSources[key[:i+1]]
		return s, ok
	}
	return nil, false
}
