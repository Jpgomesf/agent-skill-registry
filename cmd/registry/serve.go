package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/Jpgomesf/agent-skill-registry/internal/api"
	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/observability"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// adminMux is the operational listener router. Day 01 exposes liveness only;
// /readyz and /metrics arrive with the observability milestone.
func adminMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	return mux
}

// runServe is the `registry serve` entrypoint: load config, build the logger,
// then run the full composition until SIGINT/SIGTERM.
func runServe(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	logger := newLogger(os.Stdout, cfg.LogLevel)
	return serveHTTP(ctx, cfg, logger)
}

// serveHTTP composes and runs the registry: correlated slog, tracer provider,
// store, blob, Prometheus metrics, the registry.Service (metrics injected), the
// Authenticator, the admin-key Bootstrap, the business router (otelhttp root
// span + metrics middleware), and dual :8080/:9090 listeners with a readiness
// poller and graceful drain. Split from runServe so the smoke test can inject a
// testcontainer-backed config.
func serveHTTP(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Correlated structured logging (injects trace_id/request_id).
	slog.SetDefault(slog.New(observability.NewCorrelationHandler(logger.Handler())))

	// Tracing: OTLP exporter when configured, no-op otherwise.
	tp, err := observability.NewTracerProvider(ctx, cfg)
	if err != nil {
		return fmt.Errorf("tracing: %w", err)
	}
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		_ = tp.Shutdown(sctx)
	}()

	db, err := openStore(ctx, cfg)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer db.Close()

	bs, err := blob.NewS3Store(ctx, cfg)
	if err != nil {
		return fmt.Errorf("blob: %w", err)
	}

	reg := prometheus.NewRegistry()
	metrics := observability.NewMetrics(reg)
	metrics.SetBuildInfo("dev", "none", runtime.Version())
	reg.MustRegister(observability.NewPoolCollector(db.Pool))

	svc := newService(db, bs, metrics, cfg) // registry.Metrics seam injected
	authr := newAuthenticator(db)

	if err := registry.Bootstrap(ctx,
		store.NewOwnerRepo(db.Pool), store.NewAPIKeyRepo(db.Pool),
		registry.NewTxRunner(db), cfg.AdminKeyBootstrap); err != nil {
		return fmt.Errorf("bootstrap admin key: %w", err)
	}

	handlers := api.NewHandlers(svc, authr, cfg, api.OpenAPISpec)
	router := api.NewRouter(handlers, cfg, metrics.HTTPMiddleware)
	businessHandler := otelhttp.NewHandler(router, "http.server",
		otelhttp.WithMessageEvents(otelhttp.ReadEvents, otelhttp.WriteEvents))

	health := observability.NewHealth(db, bs)
	go health.Poll(ctx, 5*time.Second)

	apiSrv := &http.Server{Addr: cfg.APIAddr, Handler: businessHandler, ReadHeaderTimeout: 5 * time.Second}
	adminSrv := &http.Server{Addr: cfg.AdminAddr, Handler: observability.AdminHandler(reg, health), ReadHeaderTimeout: 5 * time.Second}

	errCh := make(chan error, 2)
	go func() {
		if e := apiSrv.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
			errCh <- fmt.Errorf("api listener: %w", e)
		}
	}()
	go func() {
		if e := adminSrv.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
			errCh <- fmt.Errorf("admin listener: %w", e)
		}
	}()
	logger.Info("registry listening", "api", cfg.APIAddr, "admin", cfg.AdminAddr)

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received; draining")
	case e := <-errCh:
		return e
	}

	// Drain: flip readiness to false so /readyz sheds new traffic, then shut down.
	health.SetDraining(true)
	sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	_ = apiSrv.Shutdown(sctx)
	_ = adminSrv.Shutdown(sctx)
	return nil
}
