package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

func TestHandleCreateKeyRejectsMalformedBody(t *testing.T) {
	h := NewHandlers(newTestService(nil, nil, nil), nil, config.Config{}, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/keys", strings.NewReader("not json"))
	rec := httptest.NewRecorder()
	h.HandleCreateKey(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
}

func TestHandleCreateKeyRequiresOwner(t *testing.T) {
	h := NewHandlers(newTestService(nil, nil, nil), nil, config.Config{}, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/keys", strings.NewReader(`{"name":"ci"}`))
	rec := httptest.NewRecorder()
	h.HandleCreateKey(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
}
