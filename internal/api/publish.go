package api

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
)

// HandlePublish serves POST /v1/packs/{name}/versions (publisher scope).
// Body is bounded by MaxBytesReader(cfg.MaxUploadBytes); the server computes the
// digest (X-Content-SHA256 is only cross-checked in the service). 201 on create,
// 200 on idempotent replay, with Location + ETag: "sha256:...".
func (h *Handlers) HandlePublish(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	version := r.Header.Get("X-Pack-Version")
	if version == "" {
		writeProblem(w, r, registry.Validation([]skillpack.FieldError{{
			Field: "X-Pack-Version", Reason: "required header is missing",
		}}))
		return
	}
	principal, _ := principalFrom(r.Context())
	// MaxBytesReader caps the body at MaxUploadBytes, keeping the spool bounded.
	// It trips at the cap before the service's own size guard can, surfacing a
	// *http.MaxBytesError that the domain wraps as CodeInternal; intercept it here
	// (the api layer owns net/http) and map it to the documented 413.
	body := http.MaxBytesReader(w, r.Body, h.cfg.MaxUploadBytes)
	res, err := h.svc.Publish(r.Context(), registry.PublishRequest{
		Name:      name,
		Version:   version,
		Principal: principal,
		ClientSHA: r.Header.Get("X-Content-SHA256"),
		Body:      body,
	})
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeProblem(w, r, &registry.Error{
				Code:   registry.CodePayloadTooLarge,
				Detail: "compressed upload exceeds the maximum allowed size",
			})
			return
		}
		writeProblem(w, r, err)
		return
	}
	w.Header().Set("ETag", `"`+res.Version.Digest+`"`)
	w.Header().Set("Location", "/v1/packs/"+name+"/versions/"+res.Version.Version)
	status := http.StatusCreated
	if !res.Created {
		status = http.StatusOK
	}
	writeJSON(w, status, res.Version)
}
