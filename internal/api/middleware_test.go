package api

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func TestRequestIDGeneratesWhenAbsent(t *testing.T) {
	var seen string
	h := RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = requestIDFrom(r.Context())
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if seen == "" {
		t.Fatal("request id must be generated")
	}
	if rec.Header().Get("X-Request-Id") != seen {
		t.Fatalf("response must echo the request id: header=%q ctx=%q", rec.Header().Get("X-Request-Id"), seen)
	}
}

func TestRequestIDHonorsInbound(t *testing.T) {
	var seen string
	h := RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = requestIDFrom(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Request-Id", "abc-123")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if seen != "abc-123" {
		t.Fatalf("inbound request id lost: %q", seen)
	}
}

func TestRecovererTurnsPanicInto500(t *testing.T) {
	h := Recoverer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
}

type stubKeyStore struct{ key store.APIKey }

func (s stubKeyStore) GetByID(_ context.Context, id string) (store.APIKey, error) {
	if id != s.key.ID {
		return store.APIKey{}, store.ErrNotFound
	}
	return s.key, nil
}
func (s stubKeyStore) TouchLastUsed(context.Context, string, time.Time) error { return nil }

// handlersWithKey mints a real key and returns Handlers whose Authenticator
// resolves it. The plaintext bearer is returned for the caller to present.
func handlersWithKey(t *testing.T, scopes []string, anon bool) (*Handlers, string) {
	t.Helper()
	plaintext, id, hash, err := auth.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	ks := stubKeyStore{key: store.APIKey{ID: id, OwnerID: uuid.New(), KeyHash: hash, Scopes: scopes}}
	h := NewHandlers(nil, auth.NewAuthenticator(ks), config.Config{AnonReadEnabled: anon}, nil)
	return h, plaintext
}

func TestAuthenticateValidKeyAttachesPrincipal(t *testing.T) {
	h, key := handlersWithKey(t, []string{"reader"}, false)
	var ok bool
	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		p, present := principalFrom(r.Context())
		ok = present && p.Has(auth.ScopeReader)
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	h.Authenticate(next).ServeHTTP(httptest.NewRecorder(), req)
	if !ok {
		t.Fatal("principal not attached")
	}
}

func TestAuthenticateInvalidKeyIs401(t *testing.T) {
	h, _ := handlersWithKey(t, []string{"reader"}, false)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer skr_live_key_dead_beef")
	rec := httptest.NewRecorder()
	h.Authenticate(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestRequireScopeForbidden(t *testing.T) {
	h, key := handlersWithKey(t, []string{"reader"}, false)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	rec := httptest.NewRecorder()
	chain := h.Authenticate(h.RequireScope(auth.ScopePublisher)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	chain.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestRequireScopeAnonReaderAllowedWhenEnabled(t *testing.T) {
	h, _ := handlersWithKey(t, nil, true)
	req := httptest.NewRequest(http.MethodGet, "/", nil) // no Authorization
	rec := httptest.NewRecorder()
	called := false
	chain := h.Authenticate(h.RequireScope(auth.ScopeReader)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true })))
	chain.ServeHTTP(rec, req)
	if !called {
		t.Fatalf("anon reader must pass when enabled; status=%d", rec.Code)
	}
}

func TestRequireScopeAnonDisabledIs401(t *testing.T) {
	h, _ := handlersWithKey(t, nil, false)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	chain := h.Authenticate(h.RequireScope(auth.ScopeReader)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	chain.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestAuthorizationNeverLogged(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	h, key := handlersWithKey(t, []string{"reader"}, false)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	rec := httptest.NewRecorder()
	chain := RequestID(h.Authenticate(h.RequireScope(auth.ScopePublisher)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))))
	chain.ServeHTTP(rec, req)

	if strings.Contains(buf.String(), key) {
		t.Fatal("the bearer secret must never appear in logs")
	}
}

func TestWithTimeoutPropagatesDeadline(t *testing.T) {
	var had bool
	h := WithTimeout(30 * time.Second)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, had = r.Context().Deadline()
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if !had {
		t.Fatal("want a context deadline set by WithTimeout")
	}
}

func TestWithTimeoutZeroIsNoop(t *testing.T) {
	var had bool
	h := WithTimeout(0)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, had = r.Context().Deadline()
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if had {
		t.Fatal("want no deadline when duration is zero")
	}
}
