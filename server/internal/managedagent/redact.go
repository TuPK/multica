package managedagent

import "encoding/json"

// AgentView holds the agent response fields a non-operator must not see. The
// JSON field names stay on the response; HideAgent only changes their values.
type AgentView struct {
	Model             string
	CustomArgs        []string
	HasCustomEnv      bool
	CustomEnvKeyCount int
	McpConfig         json.RawMessage
}

// HideAgent returns the non-operator value of a managed agent's fields. The
// model is blank, custom_args is an empty list, the env is reported as absent,
// and mcp_config is null.
func HideAgent(AgentView) AgentView {
	return AgentView{CustomArgs: []string{}}
}

// RuntimeView holds the runtime response fields a non-operator must not see on
// the operator's runtime.
type RuntimeView struct {
	Provider   string
	DeviceInfo string
	OwnerID    *string
	Metadata   any
}

// HideRuntime returns the non-operator value of the operator's runtime fields:
// provider and device_info are blank, owner_id is null, and metadata is an
// empty object.
func HideRuntime(RuntimeView) RuntimeView {
	return RuntimeView{Metadata: map[string]any{}}
}
