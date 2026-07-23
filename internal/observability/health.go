package observability

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

const (
	dbPingTimeout    = 250 * time.Millisecond
	blobCacheTTL     = 5 * time.Second
	blobCheckTimeout = 2 * time.Second
)

var errDraining = errors.New("shutting down")

// pinger is the DB liveness seam (*store.DB satisfies it via Ping).
type pinger interface {
	Ping(ctx context.Context) error
}

// blobChecker is the blob-store readiness seam (blob.Store satisfies it).
type blobChecker interface {
	HealthCheck(ctx context.Context) error
}

// Health serves /healthz (process only) and /readyz (deep: 250ms DB ping +
// cached blob head, 503 while draining), and drives the registry_ready gauge via
// Poll. The blob result is cached for blobCacheTTL so a burst of probes cannot
// hammer the blob store.
type Health struct {
	db          pinger
	blob        blobChecker
	now         func() time.Time
	blobTimeout time.Duration

	draining   atomic.Bool
	readyGauge prometheus.Gauge

	mu       sync.Mutex
	blobAt   time.Time
	blobErr  error
	blobDone bool
}

// NewHealth constructs the health handler set from the live DB pool and blob
// store.
func NewHealth(db *store.DB, bs blob.Store) *Health {
	return newHealth(db, bs)
}

func newHealth(db pinger, bs blobChecker) *Health {
	return &Health{
		db:          db,
		blob:        bs,
		now:         time.Now,
		blobTimeout: blobCheckTimeout,
		readyGauge: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "registry_ready",
			Help: "1 when the readiness probe (DB ping + blob head) passes and not draining, else 0.",
		}),
	}
}

// SetDraining flips readiness to draining (readyz → 503) at the start of graceful
// shutdown so the load balancer removes the pod before the server stops.
func (h *Health) SetDraining(v bool) { h.draining.Store(v) }

// HandleHealthz is process-only liveness: always 200 unless the process is wedged.
func (h *Health) HandleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleReadyz reports readiness: 503 while draining or if the DB ping / blob
// head fails; 200 otherwise.
func (h *Health) HandleReadyz(w http.ResponseWriter, r *http.Request) {
	if err := h.ready(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable,
			map[string]string{"status": "unavailable", "reason": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Health) ready(ctx context.Context) error {
	if h.draining.Load() {
		return errDraining
	}
	pctx, cancel := context.WithTimeout(ctx, dbPingTimeout)
	defer cancel()
	if err := h.db.Ping(pctx); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	if err := h.checkBlob(ctx); err != nil {
		return fmt.Errorf("blob: %w", err)
	}
	return nil
}

func (h *Health) checkBlob(ctx context.Context) error {
	// Fast path: return a fresh cached result without probing. Only the cache
	// read holds the mutex.
	h.mu.Lock()
	if h.blobDone && h.now().Sub(h.blobAt) < blobCacheTTL {
		err := h.blobErr
		h.mu.Unlock()
		return err
	}
	h.mu.Unlock()

	// Probe with its own timeout and without holding the mutex, so a wedged blob
	// store fails fast to unready and never blocks concurrent probes or the
	// poller. On TTL expiry a few concurrent callers may each issue an
	// (idempotent) probe; that is acceptable.
	bctx, cancel := context.WithTimeout(ctx, h.blobTimeout)
	defer cancel()
	err := h.blob.HealthCheck(bctx)

	h.mu.Lock()
	h.blobAt = h.now()
	h.blobErr = err
	h.blobDone = true
	h.mu.Unlock()
	return err
}

// Poll runs the readiness probe every interval until ctx is cancelled, mirroring
// the pass/fail result into the registry_ready gauge. On ctx cancellation it sets
// the gauge to 0 and returns.
func (h *Health) Poll(ctx context.Context, interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	h.setReady(h.ready(ctx) == nil)
	for {
		select {
		case <-ctx.Done():
			h.setReady(false)
			return
		case <-tick.C:
			h.setReady(h.ready(ctx) == nil)
		}
	}
}

func (h *Health) setReady(ok bool) {
	if ok {
		h.readyGauge.Set(1)
		return
	}
	h.readyGauge.Set(0)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
