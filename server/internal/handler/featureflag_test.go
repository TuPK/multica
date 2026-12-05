package handler

import (
	"testing"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

func withComposioMCPAppsFlag(t *testing.T, h *Handler, enabled bool) {
	withFeatureFlag(t, h, featureflags.ComposioMCPApps, enabled)
}

func withPluginsV1Flag(t *testing.T, h *Handler, enabled bool) {
	withFeatureFlag(t, h, featureflags.PluginsV1, enabled)
}

func withFeatureFlag(t *testing.T, h *Handler, key string, enabled bool) {
	t.Helper()
	withFeatureFlags(t, h, map[string]bool{key: enabled})
}

// withDurableFlag turns a durable flag on together with the flags it depends on: a durable
// gate reads as off while any flag it needs is off (featureflags.durableFlagEnabled).
func withDurableFlag(t *testing.T, h *Handler, key string, enabled bool) {
	t.Helper()
	flags := map[string]bool{key: enabled}
	if enabled {
		addDurableDependencies(key, flags)
	}
	withFeatureFlags(t, h, flags)
}

func addDurableDependencies(key string, flags map[string]bool) {
	for _, dep := range featureflags.DurableDependencies()[key] {
		flags[dep] = true
		addDurableDependencies(dep, flags)
	}
}

func withFeatureFlags(t *testing.T, h *Handler, enabled map[string]bool) {
	t.Helper()
	provider := featureflag.NewStaticProvider()
	for key, on := range enabled {
		provider.Set(key, featureflag.Rule{Default: on})
	}
	flags := featureflag.NewService(provider)

	origHandlerFlags := h.FeatureFlags
	h.FeatureFlags = flags
	var origTaskFlags *featureflag.Service
	if h.TaskService != nil {
		origTaskFlags = h.TaskService.FeatureFlags
		h.TaskService.FeatureFlags = flags
	}
	t.Cleanup(func() {
		h.FeatureFlags = origHandlerFlags
		if h.TaskService != nil {
			h.TaskService.FeatureFlags = origTaskFlags
		}
	})
}
