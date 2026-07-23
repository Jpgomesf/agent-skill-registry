package api

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
)

// HandleResolve serves GET /v1/packs/{name}/resolve?constraint= — a blank or
// missing constraint defaults to "latest" (passing "" to Resolve would map to
// invalid_constraint, so the default is supplied here).
func (h *Handlers) HandleResolve(w http.ResponseWriter, r *http.Request) {
	constraint := r.URL.Query().Get("constraint")
	if constraint == "" {
		constraint = "latest"
	}
	res, err := h.svc.Resolve(r.Context(), registry.ResolveRequest{
		Name:       chi.URLParam(r, "name"),
		Constraint: constraint,
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// HandleDownload serves GET /v1/packs/{name}/versions/{version}/download.
// Responds 302 to a presigned S3 GET with Cache-Control: no-store. A yanked
// version still redirects but carries a Warning: 299 header.
func (h *Handlers) HandleDownload(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetDownload(r.Context(), chi.URLParam(r, "name"), chi.URLParam(r, "version"))
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	if res.Yanked {
		w.Header().Set("Warning", fmt.Sprintf(`299 - "version yanked: %s"`, res.YankReason))
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", res.URL)
	w.WriteHeader(http.StatusFound)
}
