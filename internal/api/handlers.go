package api

import (
	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
)

// Handlers holds the HTTP handler dependencies for the business API.
type Handlers struct {
	svc     *registry.Service
	auth    *auth.Authenticator
	cfg     config.Config
	openapi []byte
}

// NewHandlers constructs the handler set. openapi is the embedded OpenAPI
// document served at GET /v1/openapi.yaml (see openapi.go OpenAPISpec).
func NewHandlers(svc *registry.Service, authr *auth.Authenticator, cfg config.Config, openapi []byte) *Handlers {
	return &Handlers{svc: svc, auth: authr, cfg: cfg, openapi: openapi}
}
