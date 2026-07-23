package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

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
