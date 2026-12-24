package sdlcaudit

import "time"

// RunResult is runs/<id>/result.json: what one test, measurement, load run or import gave.
type RunResult struct {
	ID            string              `json:"id"`
	Kind          string              `json:"kind"`   // "web", "page", "load" or "import"
	Status        string              `json:"status"` // "DONE", "NOT_RUN" or "ABORTED"
	Reason        string              `json:"reason,omitempty"`
	StartedAt     time.Time           `json:"started_at"`
	EndedAt       time.Time           `json:"ended_at"`
	WaitedSeconds int                 `json:"waited_seconds,omitempty"`
	ToolVersions  map[string]string   `json:"tool_versions,omitempty"`
	Cases         []CaseResult        `json:"cases,omitempty"`
	Pages         []PageResult        `json:"pages,omitempty"`
	Transactions  []TransactionResult `json:"transactions,omitempty"`
	ClientCPUPct  float64             `json:"client_cpu_pct,omitempty"`
	Conditions    map[string]string   `json:"conditions,omitempty"`
}

type CaseResult struct {
	ID       string   `json:"id"`
	Status   string   `json:"status"` // "PASS", "FAIL", "FLAKY", "BLOCKED" or "NOT_RUN"
	Reason   string   `json:"reason,omitempty"`
	Attempts int      `json:"attempts,omitempty"`
	Files    []string `json:"files,omitempty"`
}

type PageResult struct {
	ID        string               `json:"id"`
	Mode      string               `json:"mode"`
	Status    string               `json:"status"` // "PASS", "FAIL", "NEED_REVIEW" or "NOT_RUN"
	Reason    string               `json:"reason,omitempty"`
	Samples   []map[string]float64 `json:"samples,omitempty"`
	Value     map[string]float64   `json:"value,omitempty"`
	SpreadPct map[string]float64   `json:"spread_pct,omitempty"`
}

type TransactionResult struct {
	Name           string             `json:"name"`
	Class          string             `json:"class,omitempty"`
	Test           string             `json:"test,omitempty"`      // the load test, such as "load-100"
	LevelPct       int                `json:"level_pct,omitempty"` // 0 when the run has no load levels
	Users          int                `json:"users,omitempty"`
	Samples        int                `json:"samples"`
	AvgMs          float64            `json:"avg_ms"`
	P90Ms          float64            `json:"p90_ms"`
	P95Ms          float64            `json:"p95_ms"`
	P99Ms          float64            `json:"p99_ms"`
	TPS            float64            `json:"tps"`
	ErrorPct       float64            `json:"error_pct"`
	TimeoutPct     float64            `json:"timeout_pct"`
	FirstByteP90Ms float64            `json:"first_byte_p90_ms"`
	FirstByteP95Ms float64            `json:"first_byte_p95_ms"`
	FirstByteP99Ms float64            `json:"first_byte_p99_ms"`
	Status         string             `json:"status"` // as in PageResult
	Reason         string             `json:"reason,omitempty"`
	Previous       *TransactionResult `json:"previous,omitempty"`
}

// Metric is one number that a threshold can judge.
type Metric struct {
	Name    string    `json:"name"`
	Subject string    `json:"subject,omitempty"`
	Source  string    `json:"source"` // "run:<id>" or "evidence:<file>"
	Value   float64   `json:"value"`
	At      time.Time `json:"at"`
	Unsure  string    `json:"unsure,omitempty"` // why the number cannot decide anything, for example an unstable measurement
}

// ItemResult is the conclusion for one audit item.
type ItemResult struct {
	ID         string   `json:"id"`
	Status     string   `json:"status"`
	Reason     string   `json:"reason,omitempty"`
	Pass       int      `json:"pass"` // checklist questions by result
	Fail       int      `json:"fail"`
	NA         int      `json:"na"`
	Open       int      `json:"open"`
	FindingIDs []string `json:"finding_ids,omitempty"`
	Missing    []string `json:"missing,omitempty"` // evidence the project has to hand in
}

// Finding is one defect with the evidence for it.
type Finding struct {
	ID             string     `json:"id"`
	Criterion      string     `json:"criterion"` // a criterion id or a question as "<checklist>/<question id>"
	DocumentType   string     `json:"document_type,omitempty"`
	Kind           string     `json:"kind"`
	Severity       string     `json:"severity"`
	Statement      string     `json:"statement"`
	Recommendation string     `json:"recommendation,omitempty"`
	Status         string     `json:"status"`
	Note           string     `json:"note,omitempty"` // why it was withdrawn or changed
	Revision       int        `json:"revision,omitempty"`
	Restricted     bool       `json:"restricted,omitempty"` // how to exploit it stays out of the main report
	Key            string     `json:"key,omitempty"`        // only in an outcome: names the same defect in a later audit
	Evidence       []Evidence `json:"evidence"`
}

// Outcome is ket-qua.json: the finished audit as a later audit reads it.
type Outcome struct {
	Version       int               `json:"version"`
	RunID         string            `json:"run_id"`
	Date          string            `json:"date"`
	Product       Product           `json:"product"`
	TargetVersion string            `json:"target_version,omitempty"`
	Round         int               `json:"round"`
	PackID        string            `json:"pack_id,omitempty"`
	Provisional   bool              `json:"provisional"`
	Verdict       string            `json:"verdict"`
	Items         []OutcomeItem     `json:"items"`
	Documents     []OutcomeDoc      `json:"documents"`
	Answers       []Answer          `json:"answers"`
	Questions     map[string]string `json:"questions,omitempty"` // "<list>/<question>" -> fingerprint of its text
	Findings      []Finding         `json:"findings"`
	Totals        map[string]int    `json:"totals,omitempty"`
	Files         []ReportFile      `json:"files,omitempty"`
}

// ReportFile is one file of a report set as it was written.
type ReportFile struct {
	Path   string   `json:"path"`
	SHA256 string   `json:"sha256"`
	Items  []string `json:"items,omitempty"` // the audit items it reports
}

type OutcomeItem struct {
	ItemResult
	Since       string `json:"since"`       // the date the result was first reached; an inherited result keeps it
	Fingerprint string `json:"fingerprint"` // of the questions and limits that decided the item
}

type OutcomeDoc struct {
	Path   string `json:"path"`
	Type   string `json:"type,omitempty"`
	SHA256 string `json:"sha256"`
}

// OutcomeFile is the name of the outcome inside a report set.
const OutcomeFile = "ket-qua.json"

// EvidenceReport is evidence.json: what the project handed in and what was made of it.
type EvidenceReport struct {
	Accepted    []EvidenceFile    `json:"accepted"`
	Refused     []RefusedEvidence `json:"refused"`
	Mismatches  []Mismatch        `json:"mismatches"` // declared numbers the file does not state
	Metrics     int               `json:"metrics"`
	Assumptions []string          `json:"assumptions,omitempty"`
}

type EvidenceFile struct {
	File       string     `json:"file"`
	SHA256     string     `json:"sha256"`
	Kind       string     `json:"kind"`
	System     string     `json:"system,omitempty"`
	Version    string     `json:"version,omitempty"`
	Date       string     `json:"date,omitempty"`
	By         string     `json:"by,omitempty"`
	Items      []string   `json:"items,omitempty"`
	Weaknesses []Weakness `json:"weaknesses,omitempty"`
}

type RefusedEvidence struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

type Mismatch struct {
	File     string `json:"file"`
	Metric   string `json:"metric"`
	Declared string `json:"declared"`
	Reason   string `json:"reason"`
}

// Weakness is one security weakness a supplied report names.
type Weakness struct {
	Name     string `json:"name" yaml:"name"`
	Severity string `json:"severity" yaml:"severity"`
	State    string `json:"state" yaml:"state"` // "open", "fixed" or "accepted"
	Detail   string `json:"detail,omitempty" yaml:"detail"`
}
