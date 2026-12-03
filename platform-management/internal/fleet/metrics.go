package fleet

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"
)

// MetricsPattern is the route of the metrics text on the API listener.
const MetricsPattern = "GET /api/v1/internal/fleet/metrics"

// Observer receives the numbers the lifecycle produces. *Metrics is one.
type Observer interface {
	// Provisioned is how long a create or start took to reach the machine host.
	Provisioned(d time.Duration)
	// ProvisionFailed counts a machine that could not be provided. reason is one
	// of the Report kinds or a refusal name; any other value counts as "other".
	ProvisionFailed(reason string)
}

// UsageSnapshot is the model spend against the caps. It carries no workspace
// name or id: only ratios and a count.
type UsageSnapshot struct {
	// GlobalDayRatio is the spend of the UTC day over the global daily cap.
	GlobalDayRatio float64
	// WorkspaceMonthMaxRatio is the highest spend of one workspace over its
	// monthly cap, this UTC month.
	WorkspaceMonthMaxRatio float64
	// WorkspacesOverCap counts the workspaces at or over their monthly cap.
	WorkspacesOverCap int
}

// MetricsSource supplies the series that are read when the metrics are scraped.
// A nil field leaves its series out, and so does a read that fails.
type MetricsSource struct {
	Running func(ctx context.Context) (int, error)
	Usage   func(ctx context.Context) (UsageSnapshot, error)
}

// provisionReasons are the only values of the reason label. Anything else is "other",
// so a label can never carry a workspace or a machine name.
var provisionReasons = []string{
	ReportCreateFailed, ReportStartFailed, ReportCapReached, ReasonNotEntitled, ReasonNoOwner, "other",
}

// durationBuckets are the upper bounds, in seconds, of the provisioning histogram.
var durationBuckets = []float64{1, 5, 15, 30, 60, 120, 300, 600}

// Metrics holds the fleet series and writes them in the Prometheus text format.
// The running count and the usage ratios are read when the text is written; the
// provisioning series are counted as they happen.
type Metrics struct {
	src MetricsSource

	mu       sync.Mutex
	errors   map[string]uint64
	buckets  []uint64 // not cumulative; the last slot is above every bound
	sum      float64
	observed uint64
}

// NewMetrics returns the fleet metrics.
func NewMetrics(src MetricsSource) *Metrics {
	return &Metrics{src: src, errors: map[string]uint64{}, buckets: make([]uint64, len(durationBuckets)+1)}
}

// Provisioned implements Observer.
func (m *Metrics) Provisioned(d time.Duration) {
	sec := d.Seconds()
	if sec < 0 {
		sec = 0
	}
	i := sort.SearchFloat64s(durationBuckets, sec)
	m.mu.Lock()
	m.buckets[i]++
	m.sum += sec
	m.observed++
	m.mu.Unlock()
}

// ProvisionFailed implements Observer.
func (m *Metrics) ProvisionFailed(reason string) {
	known := false
	for _, r := range provisionReasons {
		known = known || r == reason
	}
	if !known {
		reason = "other"
	}
	m.mu.Lock()
	m.errors[reason]++
	m.mu.Unlock()
}

func num(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

// WriteText writes every series.
func (m *Metrics) WriteText(ctx context.Context, w io.Writer) error {
	var err error
	put := func(format string, args ...any) {
		if err == nil {
			_, err = fmt.Fprintf(w, format, args...)
		}
	}

	if m.src.Running != nil {
		if n, rerr := m.src.Running(ctx); rerr != nil {
			slog.Warn("fleet metrics: read the running machines failed", "error", rerr)
		} else {
			put("# HELP platform_fleet_nodes_running Managed machines that are running.\n")
			put("# TYPE platform_fleet_nodes_running gauge\n")
			put("platform_fleet_nodes_running %d\n", n)
		}
	}

	m.mu.Lock()
	errs := make(map[string]uint64, len(m.errors))
	for k, v := range m.errors {
		errs[k] = v
	}
	buckets := append([]uint64(nil), m.buckets...)
	sum, observed := m.sum, m.observed
	m.mu.Unlock()

	put("# HELP platform_fleet_provision_duration_seconds Time to create or start a managed machine on the host.\n")
	put("# TYPE platform_fleet_provision_duration_seconds histogram\n")
	var cumulative uint64
	for i, bound := range durationBuckets {
		cumulative += buckets[i]
		put("platform_fleet_provision_duration_seconds_bucket{le=\"%s\"} %d\n", num(bound), cumulative)
	}
	put("platform_fleet_provision_duration_seconds_bucket{le=\"+Inf\"} %d\n", observed)
	put("platform_fleet_provision_duration_seconds_sum %s\n", num(sum))
	put("platform_fleet_provision_duration_seconds_count %d\n", observed)

	put("# HELP platform_fleet_provision_errors_total Managed machines that could not be provided, by reason.\n")
	put("# TYPE platform_fleet_provision_errors_total counter\n")
	for _, reason := range provisionReasons {
		put("platform_fleet_provision_errors_total{reason=\"%s\"} %d\n", reason, errs[reason])
	}

	if m.src.Usage != nil {
		if u, uerr := m.src.Usage(ctx); uerr != nil {
			slog.Warn("fleet metrics: read the model usage failed", "error", uerr)
		} else {
			put("# HELP platform_model_usage_ratio Model spend over its cap: the global day, and the busiest workspace of the month.\n")
			put("# TYPE platform_model_usage_ratio gauge\n")
			put("platform_model_usage_ratio{window=\"global_day\"} %s\n", num(u.GlobalDayRatio))
			put("platform_model_usage_ratio{window=\"workspace_month_max\"} %s\n", num(u.WorkspaceMonthMaxRatio))
			put("# HELP platform_model_workspaces_over_cap Workspaces at or over their monthly model cap.\n")
			put("# TYPE platform_model_workspaces_over_cap gauge\n")
			put("platform_model_workspaces_over_cap{window=\"month\"} %d\n", u.WorkspacesOverCap)
		}
	}
	return err
}

// Handler serves WriteText as Prometheus text.
func (m *Metrics) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if err := m.WriteText(r.Context(), w); err != nil {
			slog.Warn("fleet metrics: write failed", "error", err)
		}
	})
}
