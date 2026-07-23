// Package observability holds the registry's Prometheus metrics, the HTTP RED
// middleware, the pgx-pool collector, build info, liveness/readiness handlers,
// the OTLP tracer provider, and the trace/request-id slog correlation handler.
package observability

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// Metrics owns every Prometheus collector the registry exports. Construct once at
// boot with NewMetrics and share the pointer; all methods are goroutine-safe. Its
// ObservePublish/IncResolve/IncDownload/IncValidationFailure/IncDedupHit/ObserveS3
// method set structurally satisfies registry.Metrics, so the domain service
// records through this type without observability importing registry.
type Metrics struct {
	httpRequests    *prometheus.CounterVec
	httpDuration    *prometheus.HistogramVec
	httpInFlight    *prometheus.GaugeVec
	httpUploadBytes prometheus.Histogram

	publishTotal    *prometheus.CounterVec
	publishDuration prometheus.Histogram
	resolveTotal    *prometheus.CounterVec
	downloadTotal   *prometheus.CounterVec
	validationFails *prometheus.CounterVec
	dedupHits       prometheus.Counter
	s3Duration      *prometheus.HistogramVec

	buildInfo *prometheus.GaugeVec
}

// NewMetrics builds and registers every spec §5.1 collector on reg. It panics
// (via MustRegister) if a collector is already registered — a boot-time
// programming error, not a runtime condition.
func NewMetrics(reg *prometheus.Registry) *Metrics {
	m := &Metrics{
		httpRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total HTTP requests by method, templated route, and status.",
		}, []string{"method", "route", "status"}),
		httpDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request latency by method and templated route.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),
		httpInFlight: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "http_requests_in_flight",
			Help: "In-flight HTTP requests by templated route.",
		}, []string{"route"}),
		httpUploadBytes: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "http_upload_bytes",
			Help:    "Compressed upload payload size in bytes.",
			Buckets: prometheus.ExponentialBuckets(1024, 4, 8),
		}),
		publishTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "registry_publish_total",
			Help: "Publish outcomes (success|conflict|invalid|error).",
		}, []string{"result"}),
		publishDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "registry_publish_duration_seconds",
			Help:    "Full server-side publish latency in seconds.",
			Buckets: prometheus.DefBuckets,
		}),
		resolveTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "registry_resolve_total",
			Help: "Resolve outcomes (hit|no_match|pack_not_found).",
		}, []string{"result"}),
		downloadTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "registry_download_total",
			Help: "Download outcomes (redirect|not_found|yanked).",
		}, []string{"result"}),
		validationFails: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "registry_validation_failures_total",
			Help: "Publish validation failures by reason.",
		}, []string{"reason"}),
		dedupHits: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "registry_blob_dedup_hits_total",
			Help: "Blob dedup hits (upload skipped, object already present).",
		}),
		s3Duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "s3_request_duration_seconds",
			Help:    "Blob-store request latency by operation (put|head|presign).",
			Buckets: prometheus.DefBuckets,
		}, []string{"op"}),
		buildInfo: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "build_info",
			Help: "Build metadata; value is always 1.",
		}, []string{"version", "commit", "go_version"}),
	}
	reg.MustRegister(
		m.httpRequests, m.httpDuration, m.httpInFlight, m.httpUploadBytes,
		m.publishTotal, m.publishDuration, m.resolveTotal, m.downloadTotal,
		m.validationFails, m.dedupHits, m.s3Duration, m.buildInfo,
	)
	return m
}

// ObservePublish records a publish outcome and its full server-side latency.
func (m *Metrics) ObservePublish(result string, dur time.Duration) {
	m.publishTotal.WithLabelValues(result).Inc()
	m.publishDuration.Observe(dur.Seconds())
}

// IncResolve counts a resolve outcome (hit|no_match|pack_not_found).
func (m *Metrics) IncResolve(result string) { m.resolveTotal.WithLabelValues(result).Inc() }

// IncDownload counts a download outcome (redirect|not_found|yanked).
func (m *Metrics) IncDownload(result string) { m.downloadTotal.WithLabelValues(result).Inc() }

// IncValidationFailure counts a publish-time validation failure by reason token.
func (m *Metrics) IncValidationFailure(reason string) {
	m.validationFails.WithLabelValues(reason).Inc()
}

// IncDedupHit counts a blob dedup hit (content already present in the store).
func (m *Metrics) IncDedupHit() { m.dedupHits.Inc() }

// ObserveS3 records blob-store call latency for an op (put|head|presign).
func (m *Metrics) ObserveS3(op string, dur time.Duration) {
	m.s3Duration.WithLabelValues(op).Observe(dur.Seconds())
}

// SetBuildInfo stamps the build_info gauge (constant 1) with the binary's
// version, git commit, and Go version. Call once at boot with runtime.Version().
func (m *Metrics) SetBuildInfo(version, commit, goVersion string) {
	m.buildInfo.WithLabelValues(version, commit, goVersion).Set(1)
}

// statusRecorder captures the response status for the metrics label without
// buffering the body.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// HTTPMiddleware records RED metrics (http_requests_total,
// http_request_duration_seconds), the http_requests_in_flight gauge, and
// http_upload_bytes — all labelled by the templated chi route. Its shape matches
// api.NewRouter's httpMetrics func so it is passed directly there. The route is
// pre-resolved from the chi routing tree on the request context (chi sets
// RouteContext().Routes before the middleware chain runs), keeping label
// cardinality bounded (unmatched → "unmatched").
func (m *Metrics) HTTPMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := routeLabel(r)

		inFlight := m.httpInFlight.WithLabelValues(route)
		inFlight.Inc()
		defer inFlight.Dec()

		if r.ContentLength > 0 {
			m.httpUploadBytes.Observe(float64(r.ContentLength))
		}

		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		m.httpRequests.WithLabelValues(r.Method, route, strconv.Itoa(rec.status)).Inc()
		m.httpDuration.WithLabelValues(r.Method, route).Observe(time.Since(start).Seconds())
	})
}

// routeLabel resolves the bounded, templated route label for r by pre-matching
// against the chi routing tree already attached to the request context.
func routeLabel(r *http.Request) string {
	rctx := chi.RouteContext(r.Context())
	if rctx == nil || rctx.Routes == nil {
		return "unmatched"
	}
	tctx := chi.NewRouteContext()
	if rctx.Routes.Match(tctx, r.Method, r.URL.Path) {
		if p := tctx.RoutePattern(); p != "" {
			return p
		}
	}
	return "unmatched"
}

// poolStats is the slice of *pgxpool.Stat the collector needs; *pgxpool.Stat
// satisfies it, so production passes pool.Stat directly and tests fake it.
type poolStats interface {
	AcquiredConns() int32
	IdleConns() int32
	AcquireCount() int64
	AcquireDuration() time.Duration
}

type poolCollector struct {
	stat        func() poolStats
	inUseDesc   *prometheus.Desc
	idleDesc    *prometheus.Desc
	acquireDesc *prometheus.Desc
}

// NewPoolCollector builds a prometheus.Collector that reads db_pool_* metrics
// from pool.Stat() on every scrape. Register it on the same registry as
// NewMetrics.
func NewPoolCollector(pool *pgxpool.Pool) prometheus.Collector {
	return newPoolCollector(func() poolStats { return pool.Stat() })
}

func newPoolCollector(stat func() poolStats) *poolCollector {
	return &poolCollector{
		stat:        stat,
		inUseDesc:   prometheus.NewDesc("db_pool_conns_in_use", "Connections currently acquired from the pgx pool.", nil, nil),
		idleDesc:    prometheus.NewDesc("db_pool_conns_idle", "Idle connections in the pgx pool.", nil, nil),
		acquireDesc: prometheus.NewDesc("db_pool_acquire_seconds", "Cumulative time spent acquiring connections from the pgx pool.", nil, nil),
	}
}

func (c *poolCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.inUseDesc
	ch <- c.idleDesc
	ch <- c.acquireDesc
}

func (c *poolCollector) Collect(ch chan<- prometheus.Metric) {
	s := c.stat()
	ch <- prometheus.MustNewConstMetric(c.inUseDesc, prometheus.GaugeValue, float64(s.AcquiredConns()))
	ch <- prometheus.MustNewConstMetric(c.idleDesc, prometheus.GaugeValue, float64(s.IdleConns()))
	ch <- prometheus.MustNewConstHistogram(
		c.acquireDesc,
		uint64(s.AcquireCount()),
		s.AcquireDuration().Seconds(),
		map[float64]uint64{}, // no explicit buckets: only _count/_sum from cumulative stats
	)
}
