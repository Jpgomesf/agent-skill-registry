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

func TestHandleYankRejectsMalformedBody(t *testing.T) {
	h := NewHandlers(newTestService(nil, nil, nil), nil, config.Config{}, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/packs/web-scraper/versions/1.2.0/yank", strings.NewReader("{"))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("name", "web-scraper")
	rctx.URLParams.Add("version", "1.2.0")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rec := httptest.NewRecorder()
	h.HandleYank(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
}
