package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Jpgomesf/agent-skill-registry/internal/observability"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
)

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) Problem {
	t.Helper()
	var p Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return p
}

func TestWriteProblemDomainError(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", nil).
		WithContext(observability.ContextWithRequestID(context.Background(), "req-1"))

	writeProblem(rec, req, registry.Conflict("web-scraper", "1.2.0"))

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %s", ct)
	}
	p := decodeProblem(t, rec)
	if p.Type != "https://github.com/Jpgomesf/agent-skill-registry/errors/version_conflict" {
		t.Fatalf("type = %s", p.Type)
	}
	if p.Status != 409 || p.RequestID != "req-1" {
		t.Fatalf("problem = %+v", p)
	}
}

func TestWriteProblemValidationErrorsArray(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	writeProblem(rec, req, registry.Validation([]skillpack.FieldError{{Field: "name", Reason: "mismatch"}}))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d", rec.Code)
	}
	p := decodeProblem(t, rec)
	if len(p.Errors) != 1 || p.Errors[0].Field != "name" {
		t.Fatalf("errors[] = %+v", p.Errors)
	}
}

func TestWriteProblemWrapsNonDomainAsInternal(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	writeProblem(rec, req, errors.New("boom"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}
	p := decodeProblem(t, rec)
	if p.Detail == "boom" {
		t.Fatal("internal errors must not leak the raw cause in detail")
	}
}
