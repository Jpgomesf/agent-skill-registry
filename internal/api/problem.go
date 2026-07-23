package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Jpgomesf/agent-skill-registry/internal/observability"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
)

const problemTypePrefix = "https://github.com/Jpgomesf/agent-skill-registry/errors/"

// Problem is the RFC 9457 application/problem+json wire shape (contracts §2.7).
type Problem struct {
	Type      string                 `json:"type"`
	Title     string                 `json:"title"`
	Status    int                    `json:"status"`
	Detail    string                 `json:"detail,omitempty"`
	RequestID string                 `json:"request_id,omitempty"`
	Errors    []skillpack.FieldError `json:"errors,omitempty"`
}

// writeJSON serializes v as application/json with the given status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// requestIDFrom returns the request id stamped by the RequestID middleware, or
// "" when none is present. It reads the same observability correlation key the
// slog handler uses, so log lines and the problem body carry one id.
func requestIDFrom(ctx context.Context) string {
	return observability.RequestIDFromContext(ctx)
}

// mapError normalizes any error to a *registry.Error. Non-domain errors collapse
// to CodeInternal so the raw cause never reaches the client.
func mapError(err error) *registry.Error {
	var de *registry.Error
	if errors.As(err, &de) {
		return de
	}
	return registry.Internal(err)
}

// writeProblem maps any error to problem+json. 5xx is logged with the request id
// (clients branch on Type, not Title or Detail).
func writeProblem(w http.ResponseWriter, r *http.Request, err error) {
	de := mapError(err)
	status := de.Code.HTTPStatus()
	reqID := requestIDFrom(r.Context())
	if status >= 500 {
		slog.ErrorContext(r.Context(), "request failed",
			"code", string(de.Code), "request_id", reqID, "error", de.Error())
	}
	p := Problem{
		Type:      problemTypePrefix + string(de.Code),
		Title:     titleFor(de.Code),
		Status:    status,
		Detail:    de.Detail,
		RequestID: reqID,
		Errors:    de.Fields,
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(p)
}

// titleFor is a short human title per code.
func titleFor(c registry.Code) string {
	switch c {
	case registry.CodePackNotFound:
		return "pack not found"
	case registry.CodeVersionNotFound:
		return "version not found"
	case registry.CodeNoMatchingVersion:
		return "no matching version"
	case registry.CodeVersionConflict:
		return "version already exists"
	case registry.CodeValidationFailed:
		return "validation failed"
	case registry.CodeInvalidConstraint:
		return "invalid constraint"
	case registry.CodePayloadTooLarge:
		return "payload too large"
	case registry.CodeUnauthorized:
		return "unauthorized"
	case registry.CodeForbidden:
		return "forbidden"
	default:
		return "internal error"
	}
}
