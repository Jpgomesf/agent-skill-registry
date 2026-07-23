package api

import (
	"encoding/json"
	"net/http"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
)

type createKeyBody struct {
	Owner  string   `json:"owner"`
	Name   string   `json:"name"`
	Scopes []string `json:"scopes"`
}

// HandleCreateKey serves POST /v1/keys (admin scope enforced by the route). The
// plaintext is returned once and never persisted or logged.
func (h *Handlers) HandleCreateKey(w http.ResponseWriter, r *http.Request) {
	var body createKeyBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, r, registry.Validation([]skillpack.FieldError{{Field: "body", Reason: "invalid JSON"}}))
		return
	}
	if body.Owner == "" {
		writeProblem(w, r, registry.Validation([]skillpack.FieldError{{Field: "owner", Reason: "required"}}))
		return
	}
	scopes := make([]auth.Scope, 0, len(body.Scopes))
	for _, s := range body.Scopes {
		scopes = append(scopes, auth.Scope(s))
	}
	res, err := h.svc.CreateKey(r.Context(), registry.CreateKeyRequest{
		OwnerName: body.Owner,
		Name:      body.Name,
		Scopes:    scopes,
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":     res.KeyID,
		"key":    res.Plaintext,
		"scopes": res.Scopes,
	})
}
