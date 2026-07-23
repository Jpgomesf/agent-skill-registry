package observability

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

type countingBlob struct {
	calls int32
	err   error
}

func (c *countingBlob) HealthCheck(context.Context) error {
	atomic.AddInt32(&c.calls, 1)
	return c.err
}

func doReq(t *testing.T, h http.HandlerFunc) int {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	return rec.Code
}

func TestHealthzAlwaysOK(t *testing.T) {
	h := newHealth(fakePinger{}, &countingBlob{})
	rec := httptest.NewRecorder()
	h.HandleHealthz(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz=%d, want 200", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" {
		t.Fatalf("status=%q", body["status"])
	}
}

func TestReadyzOK(t *testing.T) {
	h := newHealth(fakePinger{}, &countingBlob{})
	if code := doReq(t, h.HandleReadyz); code != http.StatusOK {
		t.Fatalf("readyz=%d, want 200", code)
	}
}

func TestReadyzDBDown(t *testing.T) {
	h := newHealth(fakePinger{err: errors.New("boom")}, &countingBlob{})
	if code := doReq(t, h.HandleReadyz); code != http.StatusServiceUnavailable {
		t.Fatalf("readyz=%d, want 503", code)
	}
}

func TestReadyzBlobDown(t *testing.T) {
	h := newHealth(fakePinger{}, &countingBlob{err: errors.New("nope")})
	if code := doReq(t, h.HandleReadyz); code != http.StatusServiceUnavailable {
		t.Fatalf("readyz=%d, want 503", code)
	}
}

func TestReadyzDrainingReturns503WithoutProbing(t *testing.T) {
	blob := &countingBlob{}
	h := newHealth(fakePinger{err: errors.New("must not be called")}, blob)
	h.SetDraining(true)
	if code := doReq(t, h.HandleReadyz); code != http.StatusServiceUnavailable {
		t.Fatalf("readyz=%d, want 503", code)
	}
	if atomic.LoadInt32(&blob.calls) != 0 {
		t.Fatalf("blob checked while draining")
	}
}

func TestReadyzCachesBlobResult(t *testing.T) {
	blob := &countingBlob{}
	now := time.Now()
	h := newHealth(fakePinger{}, blob)
	h.now = func() time.Time { return now }

	_ = doReq(t, h.HandleReadyz)
	now = now.Add(2 * time.Second) // within TTL
	_ = doReq(t, h.HandleReadyz)
	if got := atomic.LoadInt32(&blob.calls); got != 1 {
		t.Fatalf("blob checked %d times within TTL, want 1", got)
	}
	now = now.Add(10 * time.Second) // past TTL
	_ = doReq(t, h.HandleReadyz)
	if got := atomic.LoadInt32(&blob.calls); got != 2 {
		t.Fatalf("blob checked %d times, want 2 after TTL expiry", got)
	}
}

func TestPollSetsGaugeReadyWhenHealthy(t *testing.T) {
	h := newHealth(fakePinger{}, &countingBlob{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.Poll(ctx, 5*time.Millisecond)

	deadline := time.After(time.Second)
	for {
		if testutil.ToFloat64(h.readyGauge) == 1 {
			return
		}
		select {
		case <-deadline:
			t.Fatal("gauge never reached 1")
		case <-time.After(2 * time.Millisecond):
		}
	}
}

func TestPollSetsGaugeNotReadyWhenDBDown(t *testing.T) {
	h := newHealth(fakePinger{err: errors.New("db down")}, &countingBlob{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.Poll(ctx, 5*time.Millisecond)

	deadline := time.After(time.Second)
	for {
		if testutil.ToFloat64(h.readyGauge) == 0 {
			return
		}
		select {
		case <-deadline:
			t.Fatal("gauge never dropped to 0")
		case <-time.After(2 * time.Millisecond):
		}
	}
}
