package presentation

import "github.com/prometheus/client_golang/prometheus"

type Metrics struct {
	events    *prometheus.CounterVec
	conflicts *prometheus.CounterVec
	wait      prometheus.Histogram
}

func NewMetrics(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		events:    prometheus.NewCounterVec(prometheus.CounterOpts{Name: "presentation_events_total", Help: "Committed presentation events by type."}, []string{"type"}),
		conflicts: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "presentation_conflicts_total", Help: "Conflicting presentation operations."}, []string{"operation"}),
		wait:      prometheus.NewHistogram(prometheus.HistogramOpts{Name: "presentation_wait_seconds", Help: "Elapsed time before successful waitlist promotion.", Buckets: []float64{1, 5, 30, 60, 300, 900, 3600, 14400, 86400, 604800}}),
	}
	reg.MustRegister(m.events, m.conflicts, m.wait)
	return m
}
