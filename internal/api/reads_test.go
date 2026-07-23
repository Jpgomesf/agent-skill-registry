package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// routeGet mounts one handler on a chi router (to populate URL params) and serves
// a single GET, bypassing auth middleware.
func routeGet(h http.HandlerFunc, pattern, target string) *httptest.ResponseRecorder {
	r := chi.NewRouter()
	r.Get(pattern, h)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil).WithContext(context.Background()))
	return rec
}

func testHandlers(svc *registry.Service) *Handlers {
	return NewHandlers(svc, nil, config.Config{}, nil)
}

func TestHandleGetPack(t *testing.T) {
	id := uuid.New()
	svc := newTestService(
		&fakePacks{byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper", Description: "d"}}},
		&fakeVersions{forResolve: map[uuid.UUID][]store.Version{id: nil}},
		nil,
	)
	rec := routeGet(testHandlers(svc).HandleGetPack, "/v1/packs/{name}", "/v1/packs/web-scraper")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var pv registry.PackView
	if err := json.Unmarshal(rec.Body.Bytes(), &pv); err != nil {
		t.Fatalf("bad body: %v", err)
	}
	if pv.Name != "web-scraper" {
		t.Fatalf("name = %s", pv.Name)
	}
}

func TestHandleGetPackNotFound(t *testing.T) {
	svc := newTestService(&fakePacks{byName: map[string]store.Pack{}}, nil, nil)
	rec := routeGet(testHandlers(svc).HandleGetPack, "/v1/packs/{name}", "/v1/packs/ghost")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
}

func TestHandleGetVersion(t *testing.T) {
	id := uuid.New()
	v := store.Version{
		PackID: id, Version: "1.2.0", BlobDigest: "sha256:abc", SizeBytes: 7,
		Manifest: []byte(`{"name":"web-scraper","description":"d"}`), Files: []byte(`["SKILL.md"]`),
	}
	svc := newTestService(
		&fakePacks{byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper"}}},
		&fakeVersions{byVersion: map[string]store.Version{vkey(id, "1.2.0"): v}},
		nil,
	)
	rec := routeGet(testHandlers(svc).HandleGetVersion, "/v1/packs/{name}/versions/{version}", "/v1/packs/web-scraper/versions/1.2.0")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var view registry.VersionView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("bad body: %v", err)
	}
	if view.Version != "1.2.0" || view.Digest != "sha256:abc" {
		t.Fatalf("view = %+v", view)
	}
}

func TestHandleListVersions(t *testing.T) {
	id := uuid.New()
	rows := []store.Version{{
		PackID: id, Version: "1.0.0", ID: uuid.New(),
		Manifest: []byte(`{"name":"web-scraper","description":"d"}`), Files: []byte(`["SKILL.md"]`),
	}}
	svc := newTestService(
		&fakePacks{byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper"}}},
		&fakeVersions{list: rows},
		nil,
	)
	rec := routeGet(testHandlers(svc).HandleListVersions, "/v1/packs/{name}/versions", "/v1/packs/web-scraper/versions")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
}
