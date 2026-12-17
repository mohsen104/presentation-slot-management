package metrics

import "github.com/prometheus/client_golang/prometheus"

type Metrics struct {
	HTTPRequestsTotal    *prometheus.CounterVec
	FileDownloadsTotal   *prometheus.CounterVec
	FileDownloadBytes    *prometheus.CounterVec
	HTTPRequestDuration  *prometheus.HistogramVec
	HTTPRequestsInFlight prometheus.Gauge
}

func New(reg prometheus.Registerer) *Metrics {
	m := &Metrics{
		FileDownloadsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "file_downloads_total", Help: "File streams by completion outcome."}, []string{"result"}),
		FileDownloadBytes:  prometheus.NewCounterVec(prometheus.CounterOpts{Name: "file_download_bytes_total", Help: "File bytes accepted by the response writer, not a client receipt acknowledgement."}, []string{"result"}),
		HTTPRequestsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Name: "http_requests_total",
				Help: "Total number of HTTP requests.",
			},
			[]string{"method", "route", "status"},
		),

		HTTPRequestDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "http_request_duration_seconds",
				Help:    "HTTP request duration in seconds.",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"method", "route"},
		),

		HTTPRequestsInFlight: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Name: "http_requests_in_flight",
				Help: "Number of HTTP requests currently being processed.",
			},
		),
	}

	reg.MustRegister(
		m.HTTPRequestsTotal,
		m.FileDownloadsTotal, m.FileDownloadBytes,
		m.HTTPRequestDuration,
		m.HTTPRequestsInFlight,
	)
	for _, result := range []string{"success", "error", "timeout", "canceled"} {
		m.FileDownloadsTotal.WithLabelValues(result).Add(0)
		m.FileDownloadBytes.WithLabelValues(result).Add(0)
	}

	return m
}

// ObserveDownload records transport outcomes separately from committed HTTP status.
func (m *Metrics) ObserveDownload(result string, bytes int64) {
	m.FileDownloadsTotal.WithLabelValues(result).Inc()
	m.FileDownloadBytes.WithLabelValues(result).Add(float64(bytes))
}
