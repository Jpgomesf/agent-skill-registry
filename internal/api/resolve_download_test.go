package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func TestHandleResolve(t *testing.T) {
	id := uuid.New()
	vs := []store.Version{
		{PackID: id, Version: "1.0.0", Major: 1, Minor: 0, Patch: 0, BlobDigest: "sha256:a"},
		{PackID: id, Version: "1.2.0", Major: 1, Minor: 2, Patch: 0, BlobDigest: "sha256:b"},
	}
	svc := newTestService(
		&fakePacks{byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper"}}},
		&fakeVersions{forResolve: map[uuid.UUID][]store.Version{id: vs}},
		nil,
	)
	rec := routeGet(testHandlers(svc).HandleResolve, "/v1/packs/{name}/resolve", "/v1/packs/web-scraper/resolve?constraint=^1.0.0")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleResolveDefaultsToLatest(t *testing.T) {
	id := uuid.New()
	vs := []store.Version{
		{PackID: id, Version: "1.0.0", Major: 1, Minor: 0, Patch: 0, BlobDigest: "sha256:a"},
		{PackID: id, Version: "2.1.0", Major: 2, Minor: 1, Patch: 0, BlobDigest: "sha256:c"},
	}
	svc := newTestService(
		&fakePacks{byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper"}}},
		&fakeVersions{forResolve: map[uuid.UUID][]store.Version{id: vs}},
		nil,
	)
	// No constraint query param — the handler must default to "latest", not "".
	rec := routeGet(testHandlers(svc).HandleResolve, "/v1/packs/{name}/resolve", "/v1/packs/web-scraper/resolve")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s (missing constraint must resolve latest, not 400)", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, "2.1.0") {
		t.Fatalf("latest not resolved: %s", body)
	}
}

func TestHandleResolveInvalidConstraint(t *testing.T) {
	id := uuid.New()
	svc := newTestService(
		&fakePacks{byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper"}}},
		&fakeVersions{forResolve: map[uuid.UUID][]store.Version{id: nil}},
		nil,
	)
	rec := routeGet(testHandlers(svc).HandleResolve, "/v1/packs/{name}/resolve", "/v1/packs/web-scraper/resolve?constraint=@@@")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHandleDownloadYankedWarning(t *testing.T) {
	id := uuid.New()
	reason := "cve"
	v := store.Version{PackID: id, Version: "1.2.0", BlobDigest: "sha256:b", Yanked: true, YankedReason: &reason}
	svc := newTestService(
		&fakePacks{byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper"}}},
		&fakeVersions{byVersion: map[string]store.Version{vkey(id, "1.2.0"): v}},
		&fakeBlob{url: "https://minio.local/presigned"},
	)
	rec := routeGet(testHandlers(svc).HandleDownload, "/v1/packs/{name}/versions/{version}/download", "/v1/packs/web-scraper/versions/1.2.0/download")
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "https://minio.local/presigned" {
		t.Fatalf("location = %q", loc)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("cache-control = %q", cc)
	}
	if warn := rec.Header().Get("Warning"); warn != `299 - "version yanked: cve"` {
		t.Fatalf("warning = %q", warn)
	}
}
