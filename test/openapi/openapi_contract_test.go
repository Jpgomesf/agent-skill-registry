package openapi

import (
	"path/filepath"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// TestOpenAPISpecIsValidAndComplete loads internal/api/openapi.yaml, validates it,
// and asserts every canonical route (contracts §4) is documented — the machine
// contract must not drift from the router.
func TestOpenAPISpecIsValidAndComplete(t *testing.T) {
	loader := openapi3.NewLoader()
	specPath := filepath.Join("..", "..", "internal", "api", "openapi.yaml")
	doc, err := loader.LoadFromFile(specPath)
	if err != nil {
		t.Fatalf("load %s: %v", specPath, err)
	}
	if err := doc.Validate(loader.Context); err != nil {
		t.Fatalf("%s is not a valid OpenAPI document: %v", specPath, err)
	}

	want := []struct{ method, path string }{
		{"GET", "/v1/openapi.yaml"},
		{"GET", "/v1/packs"},
		{"GET", "/v1/packs/{name}"},
		{"GET", "/v1/packs/{name}/versions"},
		{"POST", "/v1/packs/{name}/versions"},
		{"GET", "/v1/packs/{name}/versions/{version}"},
		{"GET", "/v1/packs/{name}/versions/{version}/download"},
		{"POST", "/v1/packs/{name}/versions/{version}/yank"},
		{"GET", "/v1/packs/{name}/resolve"},
		{"POST", "/v1/keys"},
	}
	for _, w := range want {
		item := doc.Paths.Find(w.path)
		if item == nil {
			t.Errorf("path not documented: %s", w.path)
			continue
		}
		if item.GetOperation(w.method) == nil {
			t.Errorf("operation not documented: %s %s", w.method, w.path)
		}
	}
}
