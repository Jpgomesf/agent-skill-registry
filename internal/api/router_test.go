package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func passthroughMetrics(next http.Handler) http.Handler { return next }

func routerHandlers(t *testing.T, anon bool) *Handlers {
	t.Helper()
	id := uuid.New()
	svc := newTestService(
		&fakePacks{
			byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper"}},
			list:   []store.Pack{{ID: id, Name: "web-scraper"}},
		},
		&fakeVersions{
			forResolve: map[uuid.UUID][]store.Version{id: nil},
			byVersion: map[string]store.Version{
				vkey(id, "1.0.0"): {PackID: id, Version: "1.0.0", BlobDigest: "sha256:a"},
			},
		},
		&fakeBlob{url: "https://minio.local/presigned"},
	)
	// Authenticator with no valid keys — fine, these tests use anon or expect 401.
	authr := auth.NewAuthenticator(fakeKeys{})
	return NewHandlers(svc, authr, config.Config{AnonReadEnabled: anon}, OpenAPISpec)
}

func TestRouterOpenAPIPublic(t *testing.T) {
	router := NewRouter(routerHandlers(t, false), config.Config{}, passthroughMetrics)
	srv := httptest.NewServer(router)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/v1/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

func TestRouterListPacksUnauthorizedWhenAnonDisabled(t *testing.T) {
	router := NewRouter(routerHandlers(t, false), config.Config{}, passthroughMetrics)
	srv := httptest.NewServer(router)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/v1/packs")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestRouterDownloadRedirectsWithAnon(t *testing.T) {
	router := NewRouter(routerHandlers(t, true), config.Config{}, passthroughMetrics)
	srv := httptest.NewServer(router)
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(srv.URL + "/v1/packs/web-scraper/versions/1.0.0/download")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want 302", resp.StatusCode)
	}
}
