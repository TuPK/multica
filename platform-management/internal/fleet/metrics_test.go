package fleet

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func metricsText(t *testing.T, m *Metrics) string {
	t.Helper()
	var b bytes.Buffer
	if err := m.WriteText(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func wantLine(t *testing.T, text, line string) {
	t.Helper()
	for _, l := range strings.Split(text, "\n") {
		if l == line {
			return
		}
	}
	t.Errorf("metrics lack the line %q:\n%s", line, text)
}

// rigWithMetrics wires the lifecycle to metrics that read the running count off the store.
func rigWithMetrics(t *testing.T, usage UsageSnapshot) (*rig, *Metrics) {
	t.Helper()
	r := newRig(5)
	m := NewMetrics(MetricsSource{
		Running: func(ctx context.Context) (int, error) {
			nodes, err := r.store.ListAllNodes(ctx)
			n := 0
			for _, x := range nodes {
				if x.Status == StatusRunning {
					n++
				}
			}
			return n, err
		},
		Usage: func(context.Context) (UsageSnapshot, error) { return usage, nil },
	})
	r.svc.Observer = m
	return r, m
}

func TestMetricsShowARunningNodeAndAProvisioningError(t *testing.T) {
	r, m := rigWithMetrics(t, UsageSnapshot{GlobalDayRatio: 0.25, WorkspaceMonthMaxRatio: 0.5, WorkspacesOverCap: 2})
	now := r.clock.Now()
	r.store.seed("ws-run", StatusRunning, now, now.Add(700*time.Hour))

	// A create that fails on every attempt counts one error and no duration.
	r.drv.createFails = 3
	if _, err := r.svc.Ensure(context.Background(), "ws-bad"); err == nil {
		t.Fatal("Ensure succeeded, want the create to fail")
	}
	// A create that works adds one duration.
	if _, err := r.svc.Ensure(context.Background(), "ws-ok"); err != nil {
		t.Fatal(err)
	}

	text := metricsText(t, m)
	wantLine(t, text, "platform_fleet_nodes_running 1")
	wantLine(t, text, `platform_fleet_provision_errors_total{reason="create_failed"} 1`)
	wantLine(t, text, `platform_fleet_provision_errors_total{reason="cap_reached"} 0`)
	wantLine(t, text, "platform_fleet_provision_duration_seconds_count 1")
	wantLine(t, text, `platform_model_usage_ratio{window="global_day"} 0.25`)
	wantLine(t, text, `platform_model_usage_ratio{window="workspace_month_max"} 0.5`)
	wantLine(t, text, `platform_model_workspaces_over_cap{window="month"} 2`)
	for _, name := range []string{
		"# TYPE platform_fleet_nodes_running gauge",
		"# TYPE platform_fleet_provision_duration_seconds histogram",
		"# TYPE platform_fleet_provision_errors_total counter",
	} {
		wantLine(t, text, name)
	}
}

func TestMetricsCountEachRefusalByItsReason(t *testing.T) {
	r, m := rigWithMetrics(t, UsageSnapshot{})
	r.ent.not["ws-no"] = true
	_, _ = r.svc.Ensure(context.Background(), "ws-no")
	r.svc.MaxNodes = 0
	_, _ = r.svc.Ensure(context.Background(), "ws-full")
	r.store.noOwner = true
	r.svc.MaxNodes = 5
	_, _ = r.svc.Ensure(context.Background(), "ws-orphan")

	text := metricsText(t, m)
	wantLine(t, text, `platform_fleet_provision_errors_total{reason="not_entitled"} 1`)
	wantLine(t, text, `platform_fleet_provision_errors_total{reason="cap_reached"} 1`)
	wantLine(t, text, `platform_fleet_provision_errors_total{reason="no_owner"} 1`)
}

func TestMetricsHaveNoWorkspaceOrNodeIdentifiers(t *testing.T) {
	r, m := rigWithMetrics(t, UsageSnapshot{WorkspacesOverCap: 1})
	now := r.clock.Now()
	n := r.store.seed("ws-secret-name", StatusRunning, now, now.Add(time.Hour))
	r.drv.createFails = 3
	_, _ = r.svc.Ensure(context.Background(), "ws-other-name")

	text := metricsText(t, m)
	for _, banned := range []string{"ws-secret-name", "ws-other-name", n.ID, n.InstanceID, "workspace_id", "node_id"} {
		if strings.Contains(text, banned) {
			t.Errorf("the metrics contain %q", banned)
		}
	}
	// An unknown reason is folded into "other" instead of becoming a new label value.
	m.ProvisionFailed("ws-secret-name")
	if strings.Contains(metricsText(t, m), "ws-secret-name") {
		t.Error("an unknown reason became a label value")
	}
	wantLine(t, metricsText(t, m), `platform_fleet_provision_errors_total{reason="other"} 1`)
}

func TestMetricsHandlerServesThePrometheusText(t *testing.T) {
	_, m := rigWithMetrics(t, UsageSnapshot{})
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/internal/fleet/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("content type = %q, want text/plain", ct)
	}
	if !strings.Contains(rec.Body.String(), "platform_fleet_nodes_running") {
		t.Fatalf("body lacks the running gauge:\n%s", rec.Body.String())
	}
}
