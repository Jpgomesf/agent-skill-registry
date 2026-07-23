package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

// NewRouter builds the business :8080 router (contracts §4). httpMetrics is the
// observability HTTP RED middleware (templated route); it is passed in to keep
// internal/api decoupled from internal/observability. Reads use RequestTimeout;
// publish uses UploadTimeout.
func NewRouter(h *Handlers, cfg config.Config, httpMetrics func(http.Handler) http.Handler) http.Handler {
	r := chi.NewRouter()
	r.Use(RequestID)
	r.Use(Recoverer)
	if httpMetrics != nil {
		r.Use(httpMetrics)
	}

	reqTimeout := WithTimeout(cfg.RequestTimeout)
	upTimeout := WithTimeout(cfg.UploadTimeout)

	r.Route("/v1", func(r chi.Router) {
		// Public: the OpenAPI contract (no auth).
		r.Get("/openapi.yaml", h.HandleOpenAPI)

		r.Group(func(r chi.Router) {
			r.Use(h.Authenticate)
			reader := h.RequireScope(auth.ScopeReader)
			publisher := h.RequireScope(auth.ScopePublisher)
			admin := h.RequireScope(auth.ScopeAdmin)

			r.With(reqTimeout, reader).Get("/packs", h.HandleListPacks)
			r.With(reqTimeout, reader).Get("/packs/{name}", h.HandleGetPack)
			r.With(reqTimeout, reader).Get("/packs/{name}/versions", h.HandleListVersions)
			r.With(reqTimeout, reader).Get("/packs/{name}/versions/{version}", h.HandleGetVersion)
			r.With(reqTimeout, reader).Get("/packs/{name}/versions/{version}/download", h.HandleDownload)
			r.With(reqTimeout, reader).Get("/packs/{name}/resolve", h.HandleResolve)

			r.With(upTimeout, publisher).Post("/packs/{name}/versions", h.HandlePublish)
			r.With(reqTimeout, publisher).Post("/packs/{name}/versions/{version}/yank", h.HandleYank)
			r.With(reqTimeout, admin).Post("/keys", h.HandleCreateKey)
		})
	})
	return r
}
