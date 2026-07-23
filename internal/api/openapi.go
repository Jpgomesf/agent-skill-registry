package api

import (
	_ "embed"
	"net/http"
)

// OpenAPISpec is the embedded OpenAPI 3.1 document. Callers pass it to
// NewHandlers so HandleOpenAPI can serve it; the composition root wires it in
// cmd/registry/serve.go.
//
//go:embed openapi.yaml
var OpenAPISpec []byte

// HandleOpenAPI serves the embedded OpenAPI document (public per contracts §4).
func (h *Handlers) HandleOpenAPI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write(h.openapi)
}
