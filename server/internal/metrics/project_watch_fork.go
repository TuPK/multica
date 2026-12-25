package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// projectWatchMetrics are the readings of the project watch (docs/specs/project-watch).
type projectWatchMetrics struct {
	projects  *prometheus.GaugeVec
	confirmed *prometheus.CounterVec
	stuck     *prometheus.HistogramVec
	tick      prometheus.Histogram
	actions   *prometheus.CounterVec
}

func newProjectWatchMetrics() projectWatchMetrics {
	opts := func(name, help string) prometheus.Opts {
		return prometheus.Opts{Namespace: "delegora", Subsystem: "project_watch", Name: name, Help: help}
	}
	return projectWatchMetrics{
		projects:  prometheus.NewGaugeVec(prometheus.GaugeOpts(opts("projects", "Projects by watch state.")), []string{"state"}),
		confirmed: prometheus.NewCounterVec(prometheus.CounterOpts(opts("findings_confirmed_total", "Findings confirmed, by kind.")), []string{"kind"}),
		stuck: prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: "delegora", Subsystem: "project_watch", Name: "finding_open_seconds",
			Help: "Time from the confirmation of a finding to its end, by kind.", Buckets: []float64{60, 300, 900, 3600, 2 * 3600, 6 * 3600, 24 * 3600, 7 * 24 * 3600}}, []string{"kind"}),
		tick: prometheus.NewHistogram(prometheus.HistogramOpts{Namespace: "delegora", Subsystem: "project_watch", Name: "tick_seconds",
			Help: "Duration of one tick of the project watch.", Buckets: runtimeSweepStageDurationBuckets}),
		actions: prometheus.NewCounterVec(prometheus.CounterOpts(opts("actions_total", "Repairs, lead runs and notices, by action and the notice's reason.")), []string{"action", "reason"}),
	}
}

func (m projectWatchMetrics) collectors() []prometheus.Collector {
	return []prometheus.Collector{m.projects, m.confirmed, m.stuck, m.tick, m.actions}
}

// The callers pass kinds and states from their own fixed sets.

func (m *BusinessMetrics) SetProjectWatchProjects(byState map[string]int64) {
	if m == nil {
		return
	}
	m.projectWatch.projects.Reset()
	for state, n := range byState {
		m.projectWatch.projects.WithLabelValues(state).Set(float64(n))
	}
}

func (m *BusinessMetrics) RecordProjectWatchConfirmed(kind string) {
	if m != nil {
		m.projectWatch.confirmed.WithLabelValues(kind).Inc()
	}
}

func (m *BusinessMetrics) RecordProjectWatchResolved(kind string, open time.Duration) {
	if m != nil {
		m.projectWatch.stuck.WithLabelValues(kind).Observe(open.Seconds())
	}
}

func (m *BusinessMetrics) ObserveProjectWatchTick(d time.Duration) {
	if m != nil {
		m.projectWatch.tick.Observe(d.Seconds())
	}
}

func (m *BusinessMetrics) RecordProjectWatchAction(action, reason string) {
	if m != nil {
		m.projectWatch.actions.WithLabelValues(action, reason).Inc()
	}
}
