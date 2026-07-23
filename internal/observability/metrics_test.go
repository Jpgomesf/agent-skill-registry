package observability

import (
	"runtime"
	"testing"
	"time"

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
