package api

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
)

// parseLimit reads ?limit= (blank/invalid => 0, letting the service default it).
func parseLimit(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	return n
}

// HandleListPacks serves GET /v1/packs?limit=&cursor=&q= (reader scope).
func (h *Handlers) HandleListPacks(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListPacks(r.Context(), registry.ListPacksRequest{
		Limit:  parseLimit(r),
		Cursor: r.URL.Query().Get("cursor"),
		Query:  r.URL.Query().Get("q"),
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// HandleGetPack serves GET /v1/packs/{name}.
func (h *Handlers) HandleGetPack(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetPack(r.Context(), chi.URLParam(r, "name"))
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// HandleListVersions serves GET /v1/packs/{name}/versions?limit=&cursor=&include_yanked=.
func (h *Handlers) HandleListVersions(w http.ResponseWriter, r *http.Request) {
	includeYanked, _ := strconv.ParseBool(r.URL.Query().Get("include_yanked"))
	res, err := h.svc.ListVersions(r.Context(), registry.ListVersionsRequest{
		Name:          chi.URLParam(r, "name"),
		Limit:         parseLimit(r),
		Cursor:        r.URL.Query().Get("cursor"),
		IncludeYanked: includeYanked,
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// HandleGetVersion serves GET /v1/packs/{name}/versions/{version}.
func (h *Handlers) HandleGetVersion(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetVersion(r.Context(), chi.URLParam(r, "name"), chi.URLParam(r, "version"))
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
