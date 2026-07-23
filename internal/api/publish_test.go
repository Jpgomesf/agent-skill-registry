package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

func TestHandlePublishMissingVersionHeaderIs422(t *testing.T) {
	h := NewHandlers(newTestService(nil, nil, nil), nil, config.Config{MaxUploadBytes: 1 << 20}, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/packs/web-scraper/versions", strings.NewReader("ignored"))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("name", "web-scraper")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rec := httptest.NewRecorder()
	h.HandlePublish(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
}

// TestHandlePublishOversizeBodyIs413 proves an upload exceeding MaxUploadBytes is
// a client error (413 payload_too_large), not a 500: MaxBytesReader caps the read
// (memory stays bounded) and the handler maps the wrapped *http.MaxBytesError to
// the documented problem+json. A publisher principal is injected so Publish gets
// past its scope/version checks and reaches the body.
func TestHandlePublishOversizeBodyIs413(t *testing.T) {
	h := NewHandlers(newTestService(nil, nil, nil), nil, config.Config{MaxUploadBytes: 16}, nil)
	oversize := strings.Repeat("x", 4096) // far past the 16-byte cap
	req := httptest.NewRequest(http.MethodPost, "/v1/packs/web-scraper/versions", strings.NewReader(oversize))
	req.Header.Set("X-Pack-Version", "1.0.0")
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("name", "web-scraper")
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	ctx = context.WithValue(ctx, principalKey, auth.Principal{Scopes: []auth.Scope{auth.ScopePublisher}})
	req = req.WithContext(ctx)
	rec := httptest.NewRecorder()

	h.HandlePublish(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
	var p Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !strings.HasSuffix(p.Type, "/payload_too_large") {
		t.Fatalf("type = %q, want suffix /payload_too_large", p.Type)
	}
	if p.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("problem.status = %d, want 413", p.Status)
	}
}
