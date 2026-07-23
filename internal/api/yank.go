package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
)

type yankBody struct {
	Yanked bool   `json:"yanked"`
	Reason string `json:"reason"`
}

// HandleYank serves POST /v1/packs/{name}/versions/{version}/yank (publisher +
// owner, enforced in the service). A successful yank mirrors the download-time
// Warning header.
func (h *Handlers) HandleYank(w http.ResponseWriter, r *http.Request) {
	var body yankBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, r, registry.Validation([]skillpack.FieldError{{Field: "body", Reason: "invalid JSON"}}))
		return
	}
	principal, _ := principalFrom(r.Context())
	view, err := h.svc.Yank(r.Context(), registry.YankRequest{
		Name:      chi.URLParam(r, "name"),
		Version:   chi.URLParam(r, "version"),
		Yanked:    body.Yanked,
		Reason:    body.Reason,
		Principal: principal,
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	if view.Yanked {
		w.Header().Set("Warning", fmt.Sprintf(`299 - "version yanked: %s"`, view.YankedReason))
	}
	writeJSON(w, http.StatusOK, view)
}
