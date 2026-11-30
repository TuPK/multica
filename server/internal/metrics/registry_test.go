package metrics

import "testing"

func TestRegistryExcludesDatabaseSampledMetrics(t *testing.T) {
	registry := NewRegistry(RegistryOptions{})
	families, err := registry.Gatherer.Gather()
	if err != nil {
		t.Fatalf("gather metrics: %v", err)
	}

	retired := map[string]struct{}{
		"delegora_agent_task_queued":                               {},
		"delegora_agent_task_running":                              {},
		"delegora_agent_task_stuck_total":                          {},
		"delegora_business_sampler_query_errors_total":             {},
		"delegora_business_sampler_query_seconds":                  {},
		"delegora_workspace_total":                                 {},
		"delegora_seat_capacity_outbox_pending":                    {},
		"delegora_seat_capacity_outbox_dead_lettered":              {},
		"delegora_seat_capacity_outbox_oldest_pending_age_seconds": {},
		"delegora_channel_media_pending_objects":                   {},
		"delegora_channel_media_tombstoned_objects":                {},
		"delegora_runtime_gc_blocked_observation_failed_total":     {},
		"delegora_runtime_gc_blocked_runtimes":                     {},
		"delegora_runtime_gc_backlog_runtimes":                     {},
	}
	for _, family := range families {
		if _, found := retired[family.GetName()]; found {
			t.Errorf("retired database-sampled metric %q is still registered", family.GetName())
		}
	}
}
