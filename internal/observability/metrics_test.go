package observability

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// registryMetrics mirrors registry.Metrics so we assert structural satisfaction
// without importing internal/registry (which would invert the layer direction).
type registryMetrics interface {
	ObservePublish(result string, dur time.Duration)
	IncResolve(result string)
	IncDownload(result string)
	IncValidationFailure(reason string)
	IncDedupHit()
	ObserveS3(op string, dur time.Duration)
}

var _ registryMetrics = (*Metrics)(nil)

func TestNewMetricsRegistersAllAndIsIdempotentlyStrict(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)
	if m == nil {
		t.Fatal("NewMetrics returned nil")
	}
	// A second NewMetrics on the same registry must panic (duplicate registration).
	defer func() {
		if recover() == nil {
			t.Fatal("expected duplicate-registration panic")
		}
	}()
	NewMetrics(reg)
}

func TestDomainMetricsRecord(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)

	m.ObservePublish("success", 42*time.Millisecond)
	m.IncResolve("hit")
	m.IncDownload("redirect")
	m.IncValidationFailure("path_traversal")
	m.IncDedupHit()
	m.ObserveS3("put", 10*time.Millisecond)

	if got := testutil.ToFloat64(m.publishTotal.WithLabelValues("success")); got != 1 {
		t.Fatalf("publish_total=%v", got)
	}
	if got := testutil.ToFloat64(m.resolveTotal.WithLabelValues("hit")); got != 1 {
		t.Fatalf("resolve_total=%v", got)
	}
	if got := testutil.ToFloat64(m.downloadTotal.WithLabelValues("redirect")); got != 1 {
		t.Fatalf("download_total=%v", got)
	}
	if got := testutil.ToFloat64(m.validationFails.WithLabelValues("path_traversal")); got != 1 {
		t.Fatalf("validation_failures=%v", got)
	}
	if got := testutil.ToFloat64(m.dedupHits); got != 1 {
		t.Fatalf("dedup_hits=%v", got)
	}
	if n := testutil.CollectAndCount(m.publishDuration); n != 1 {
		t.Fatalf("publish_duration series=%d", n)
	}
	if n := testutil.CollectAndCount(m.s3Duration); n != 1 {
		t.Fatalf("s3_duration series=%d", n)
	}
}

func TestSetBuildInfo(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)
	m.SetBuildInfo("1.4.2", "abc123", runtime.Version())
	if got := testutil.ToFloat64(m.buildInfo.WithLabelValues("1.4.2", "abc123", runtime.Version())); got != 1 {
		t.Fatalf("build_info=%v, want 1", got)
	}
}

func TestHTTPMiddlewareRecordsTemplatedRoute(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)

	r := chi.NewRouter()
	r.Use(m.HTTPMiddleware)
	r.Get("/v1/packs/{name}/resolve", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	r.ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, "/v1/packs/web-scraper/resolve", nil))

	if got := testutil.ToFloat64(
		m.httpRequests.WithLabelValues("GET", "/v1/packs/{name}/resolve", "200")); got != 1 {
		t.Fatalf("requests_total=%v", got)
	}
	if got := testutil.CollectAndCount(m.httpDuration); got != 1 {
		t.Fatalf("duration series=%d", got)
	}
	// in-flight must be back to zero once the request completes.
	if got := testutil.ToFloat64(
		m.httpInFlight.WithLabelValues("/v1/packs/{name}/resolve")); got != 0 {
		t.Fatalf("in_flight=%v", got)
	}
}

func TestHTTPMiddlewareUnmatchedBucketsCardinality(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)

	r := chi.NewRouter()
	r.Use(m.HTTPMiddleware)
	r.Get("/x", func(http.ResponseWriter, *http.Request) {})

	r.ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, "/no/such/path", nil))

	if got := testutil.ToFloat64(
		m.httpRequests.WithLabelValues("GET", "unmatched", "404")); got != 1 {
		t.Fatalf("unmatched requests_total=%v", got)
	}
}

func TestHTTPMiddlewareRecordsUploadBytes(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)

	r := chi.NewRouter()
	r.Use(m.HTTPMiddleware)
	r.Post("/v1/packs/{name}/versions/{version}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})

	req := httptest.NewRequest(http.MethodPost, "/v1/packs/x/versions/1.0.0",
		strings.NewReader("payload-bytes"))
	req.ContentLength = int64(len("payload-bytes"))
	r.ServeHTTP(httptest.NewRecorder(), req)

	if n := testutil.CollectAndCount(m.httpUploadBytes); n != 1 {
		t.Fatalf("upload_bytes series=%d, want 1", n)
	}
}

type fakePoolStats struct {
	inUse, idle int32
	acqCount    int64
	acqDur      time.Duration
}

func (f fakePoolStats) AcquiredConns() int32           { return f.inUse }
func (f fakePoolStats) IdleConns() int32               { return f.idle }
func (f fakePoolStats) AcquireCount() int64            { return f.acqCount }
func (f fakePoolStats) AcquireDuration() time.Duration { return f.acqDur }

func TestPoolCollector(t *testing.T) {
	stats := fakePoolStats{inUse: 3, idle: 7, acqCount: 5, acqDur: 250 * time.Millisecond}
	c := newPoolCollector(func() poolStats { return stats })

	reg := prometheus.NewRegistry()
	reg.MustRegister(c)

	expected := `
# HELP db_pool_conns_idle Idle connections in the pgx pool.
# TYPE db_pool_conns_idle gauge
db_pool_conns_idle 7
# HELP db_pool_conns_in_use Connections currently acquired from the pgx pool.
# TYPE db_pool_conns_in_use gauge
db_pool_conns_in_use 3
`
	if err := testutil.GatherAndCompare(reg, strings.NewReader(expected),
		"db_pool_conns_in_use", "db_pool_conns_idle"); err != nil {
		t.Fatal(err)
	}
	// Two gauges + one histogram = three descriptors.
	if n := testutil.CollectAndCount(c); n != 3 {
		t.Fatalf("collected series=%d, want 3", n)
	}
}
