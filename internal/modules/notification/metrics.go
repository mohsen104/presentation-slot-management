package notification

import (
	"github.com/prometheus/client_golang/prometheus"
)

// Metrics deliberately excludes user, notification, source and arbitrary error labels.
type Metrics struct {
	Created, Recipients            prometheus.Counter
	Errors, RedisErrors            *prometheus.CounterVec
	Active                         prometheus.Gauge
	Connections                    prometheus.Counter
	Disconnections, Sent, Dropped  *prometheus.CounterVec
	PublishDuration, WriteDuration prometheus.Histogram
}

func NewMetrics() *Metrics {
	return &Metrics{
		Created:         prometheus.NewCounter(prometheus.CounterOpts{Name: "notification_created_total", Help: "Committed shared notifications."}),
		Recipients:      prometheus.NewCounter(prometheus.CounterOpts{Name: "notification_recipients_total", Help: "Committed inbox entries."}),
		Errors:          prometheus.NewCounterVec(prometheus.CounterOpts{Name: "notification_errors_total", Help: "Notification operation errors."}, []string{"operation"}),
		RedisErrors:     prometheus.NewCounterVec(prometheus.CounterOpts{Name: "notification_redis_errors_total", Help: "Redis synchronization errors."}, []string{"operation"}),
		Active:          prometheus.NewGauge(prometheus.GaugeOpts{Name: "sse_active_connections", Help: "Current local SSE connections."}),
		Connections:     prometheus.NewCounter(prometheus.CounterOpts{Name: "sse_connections_total", Help: "Accepted SSE connections."}),
		Disconnections:  prometheus.NewCounterVec(prometheus.CounterOpts{Name: "sse_disconnections_total", Help: "SSE disconnections by bounded reason."}, []string{"reason"}),
		Sent:            prometheus.NewCounterVec(prometheus.CounterOpts{Name: "sse_events_sent_total", Help: "Events flushed by the writer; not confirmed client receipts."}, []string{"event"}),
		Dropped:         prometheus.NewCounterVec(prometheus.CounterOpts{Name: "sse_events_dropped_total", Help: "Events dropped because a local connection buffer was full."}, []string{"reason"}),
		PublishDuration: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "notification_publish_duration_seconds", Help: "Redis publication duration."}),
		WriteDuration:   prometheus.NewHistogram(prometheus.HistogramOpts{Name: "sse_write_duration_seconds", Help: "SSE write and flush duration."}),
	}
}
func (m *Metrics) Register(reg prometheus.Registerer) {
	reg.MustRegister(m.Created, m.Recipients, m.Errors, m.RedisErrors, m.Active, m.Connections, m.Disconnections, m.Sent, m.Dropped, m.PublishDuration, m.WriteDuration)
	for _, op := range []string{"send", "retention"} {
		m.Errors.WithLabelValues(op).Add(0)
	}
	for _, op := range []string{"publish", "subscribe", "decode"} {
		m.RedisErrors.WithLabelValues(op).Add(0)
	}
	for _, reason := range []string{"client", "expired", "inactive", "slow", "shutdown", "write_error", "limit"} {
		m.Disconnections.WithLabelValues(reason).Add(0)
	}
	m.Dropped.WithLabelValues("buffer_full").Add(0)
	for _, event := range []string{"connected", "notification.created", "notification.read", "notification.unread", "notification.read_all", "notification.deleted", "notification.deleted_all", "notification.sync_required"} {
		m.Sent.WithLabelValues(event).Add(0)
	}
}
