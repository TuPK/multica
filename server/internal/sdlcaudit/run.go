package sdlcaudit

// Source is one repository under audit, pinned to commits.
type Source struct {
	Name        string `json:"name"`
	Path        string `json:"path,omitempty"`
	TargetSHA   string `json:"target_sha,omitempty"`
	BaselineSHA string `json:"baseline_sha,omitempty"`
}

type InheritedItem struct {
	RunID  string `json:"run_id"`
	Date   string `json:"date"`
	Status string `json:"status"`
}

// State is state.json: what every task of one audit agrees on.
type State struct {
	Version     int                      `json:"version"`
	RunID       string                   `json:"run_id"`
	Seed        int64                    `json:"seed"`
	Date        string                   `json:"date"`
	Sources     []Source                 `json:"sources"`
	Provisional bool                     `json:"provisional"`
	Assumptions []string                 `json:"assumptions"`
	Profile     Profile                  `json:"profile"`
	ChangeLevel string                   `json:"change_level"`
	Round       int                      `json:"round"`
	Inherited   map[string]InheritedItem `json:"inherited,omitempty"`
	PackID      string                   `json:"pack_id,omitempty"`
	Stop        string                   `json:"stop,omitempty"` // "", "no_input", "source_unreachable", "single_machine_source" or "external_models_denied"
}

// Run is one audit on disk.
type Run struct {
	Dir      string
	State    State
	Criteria Criteria
}
