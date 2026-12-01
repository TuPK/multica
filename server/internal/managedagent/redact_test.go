package managedagent

import (
	"reflect"
	"testing"
)

func TestHideAgentReturnsNonOperatorValues(t *testing.T) {
	visible := AgentView{
		Model:             "model-x",
		CustomArgs:        []string{"--token", "secret"},
		HasCustomEnv:      true,
		CustomEnvKeyCount: 3,
		McpConfig:         []byte(`{"servers":{}}`),
	}

	got := HideAgent(visible)

	// custom_args stays a non-nil empty list so the JSON value is [] and not null.
	if got.CustomArgs == nil || len(got.CustomArgs) != 0 {
		t.Fatalf("CustomArgs = %#v, want empty non-nil slice", got.CustomArgs)
	}
	got.CustomArgs = nil
	want := AgentView{}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("HideAgent() = %#v, want zero values", got)
	}
}

func TestHideRuntimeReturnsNonOperatorValues(t *testing.T) {
	owner := "00000000-0000-0000-0000-0000000000aa"
	visible := RuntimeView{
		Provider:   "claude",
		DeviceInfo: "laptop-01",
		OwnerID:    &owner,
		Metadata:   map[string]any{"version": "1.2.3"},
	}

	got := HideRuntime(visible)

	if got.Provider != "" || got.DeviceInfo != "" || got.OwnerID != nil {
		t.Fatalf("HideRuntime() kept a hidden field: %#v", got)
	}
	// metadata stays an object, so the JSON value is {} and not null.
	if m, ok := got.Metadata.(map[string]any); !ok || len(m) != 0 {
		t.Fatalf("Metadata = %#v, want empty object", got.Metadata)
	}
}
