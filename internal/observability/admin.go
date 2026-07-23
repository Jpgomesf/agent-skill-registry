package observability

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// AdminHandler builds the operational mux served on ADMIN_ADDR (:9090):
// Prometheus /metrics plus liveness /healthz and readiness /readyz. It registers
// the Health readiness gauge on reg so registry_ready is scraped alongside the
// NewMetrics collectors. No business routes live here, keeping metrics and health
// off the public listener.
func AdminHandler(reg *prometheus.Registry, h *Health) http.Handler {
	reg.MustRegister(h.readyGauge)
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.HandleFunc("/healthz", h.HandleHealthz)
	mux.HandleFunc("/readyz", h.HandleReadyz)
	return mux
}
