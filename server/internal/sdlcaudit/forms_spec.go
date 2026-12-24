package sdlcaudit

// FormSpec says which file a form is, what fills it and where the result goes.
type FormSpec struct {
	ID           string            `yaml:"id" json:"id"`
	Name         string            `yaml:"name,omitempty" json:"name,omitempty"`
	Kind         string            `yaml:"kind" json:"kind"`                     // "checklist", "xlsx", "docx", or "blank" for a form that goes out unfilled
	File         string            `yaml:"file,omitempty" json:"file,omitempty"` // empty: the tool builds the form
	Output       string            `yaml:"output" json:"output"`
	Each         string            `yaml:"each,omitempty" json:"each,omitempty"` // "" and "run" are the same; or "subject"
	Checklists   []string          `yaml:"checklists,omitempty" json:"checklists,omitempty"`
	Items        []string          `yaml:"items,omitempty" json:"items,omitempty"`   // items this form reports, beside those of its checklists
	Header       map[string]string `yaml:"header,omitempty" json:"header,omitempty"` // cell -> field, for kind "checklist"
	When         []string          `yaml:"when,omitempty" json:"when,omitempty"`
	Blank        []string          `yaml:"blank,omitempty" json:"blank,omitempty"` // left for a person
	Confidential bool              `yaml:"confidential,omitempty" json:"confidential,omitempty"`
}
