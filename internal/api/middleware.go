package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/observability"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
)

const requestIDHeader = "X-Request-Id"

// ctxKey namespaces api's private context values. The request id lives under
// observability's own key (RequestID/requestIDFrom delegate there); only the
// authenticated principal is stored under this key.
type ctxKey int

const principalKey ctxKey = iota

// RequestID stamps a request id (inbound header or a fresh UUID) and stores it
// under observability's correlation context key, so slog lines (via
// NewCorrelationHandler) and the problem+json body share one id. It also echoes
// the id on the response. requestIDFrom (problem.go) reads it back through the
// same observability seam.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(requestIDHeader)
		if id == "" {
			id = uuid.NewString()
		}
		w.Header().Set(requestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(observability.ContextWithRequestID(r.Context(), id)))
	})
}

// Recoverer converts a panic in a downstream handler into a 500 problem+json
// response instead of a dropped connection. The panic value is logged, never
// serialized to the client.
func Recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.ErrorContext(r.Context(), "panic recovered",
					"request_id", requestIDFrom(r.Context()), "panic", rec)
				writeProblem(w, r, registry.Internal(nil))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// principalFrom returns the authenticated principal attached by Authenticate.
func principalFrom(ctx context.Context) (auth.Principal, bool) {
	p, ok := ctx.Value(principalKey).(auth.Principal)
	return p, ok
}

// Authenticate resolves a present bearer token to a Principal. A missing token
// passes through anonymously (RequireScope then decides); a present but invalid
// or revoked token is a hard 401. The Authorization header is never logged.
func (h *Handlers) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bearer := bearerToken(r)
		if bearer == "" {
			next.ServeHTTP(w, r)
			return
		}
		p, err := h.auth.Authenticate(r.Context(), bearer)
		if err != nil {
			writeProblem(w, r, registry.Unauthorized("invalid or revoked API key"))
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
	})
}

// RequireScope gates a handler on a scope. Anonymous callers pass only when the
// required scope is reader and ANON_READ_ENABLED is set.
func (h *Handlers) RequireScope(s auth.Scope) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := principalFrom(r.Context())
			if !ok {
				if s == auth.ScopeReader && h.cfg.AnonReadEnabled {
					next.ServeHTTP(w, r)
					return
				}
				writeProblem(w, r, registry.Unauthorized("authentication required"))
				return
			}
			if !p.Has(s) {
				writeProblem(w, r, registry.Forbidden("missing required scope: "+string(s)))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// WithTimeout bounds each request's context to d (config.RequestTimeout for reads,
// config.UploadTimeout for publish), replacing any server-wide WriteTimeout. A
// non-positive duration disables the bound.
func WithTimeout(d time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if d <= 0 {
				next.ServeHTTP(w, r)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), d)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// bearerToken extracts the token from an "Authorization: Bearer <token>" header.
func bearerToken(r *http.Request) string {
	const prefix = "Bearer "
	v := r.Header.Get("Authorization")
	if len(v) > len(prefix) && strings.EqualFold(v[:len(prefix)], prefix) {
		return v[len(prefix):]
	}
	return ""
}
