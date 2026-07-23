package registry

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func TestGetVersion(t *testing.T) {
	pack := store.Pack{ID: uuid.New(), Name: "web-scraper"}
	reason := "cve"
	v := store.Version{
		PackID:       pack.ID,
		Version:      "1.2.0",
		BlobDigest:   "sha256:abc",
		SizeBytes:    40213,
		Manifest:     []byte(`{"name":"web-scraper","description":"Scrape data."}`),
		Files:        []byte(`["SKILL.md","scripts/scrape.py"]`),
		Yanked:       true,
		YankedReason: &reason,
		PublishedBy:  "key_a1b2",
	}
	s := &Service{
		packs:    &fakePackRepo{byName: map[string]store.Pack{pack.Name: pack}},
		versions: &fakeVersionRepo{byVersion: map[string]store.Version{vkey(pack.ID, "1.2.0"): v}},
	}

	got, err := s.GetVersion(context.Background(), "web-scraper", "1.2.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Manifest.Name != "web-scraper" || got.Manifest.Description != "Scrape data." {
		t.Fatalf("manifest = %+v", got.Manifest)
	}
	if len(got.Files) != 2 || got.Files[0] != "SKILL.md" {
		t.Fatalf("files = %v", got.Files)
	}
	if !got.Yanked || got.YankedReason != "cve" {
		t.Fatalf("yank state = %v %q", got.Yanked, got.YankedReason)
	}
	if got.DownloadURL != "/v1/packs/web-scraper/versions/1.2.0/download" {
		t.Fatalf("download_url = %s", got.DownloadURL)
	}

	_, err = s.GetVersion(context.Background(), "web-scraper", "9.9.9")
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeVersionNotFound {
		t.Fatalf("want version_not_found, got %v", err)
	}
}

func TestGetPack(t *testing.T) {
	pack := store.Pack{ID: uuid.New(), Name: "web-scraper", Description: "scraper"}
	t.Run("computes latest stable", func(t *testing.T) {
		s := &Service{
			packs: &fakePackRepo{byName: map[string]store.Pack{pack.Name: pack}},
			versions: &fakeVersionRepo{forResolve: map[uuid.UUID][]store.Version{
				pack.ID: mkVersions("1.0.0", "1.2.0", "1.3.0-rc.1"),
			}},
		}
		got, err := s.GetPack(context.Background(), "web-scraper")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.LatestVersion == nil || *got.LatestVersion != "1.2.0" {
			t.Fatalf("latest = %v, want 1.2.0", got.LatestVersion)
		}
	})
	t.Run("latest null when no stable remains", func(t *testing.T) {
		s := &Service{
			packs: &fakePackRepo{byName: map[string]store.Pack{pack.Name: pack}},
			versions: &fakeVersionRepo{forResolve: map[uuid.UUID][]store.Version{
				pack.ID: mkVersions("1.0.0-rc.1"),
			}},
		}
		got, err := s.GetPack(context.Background(), "web-scraper")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.LatestVersion != nil {
			t.Fatalf("latest = %v, want nil", *got.LatestVersion)
		}
	})
	t.Run("pack not found", func(t *testing.T) {
		s := &Service{packs: &fakePackRepo{byName: map[string]store.Pack{}}}
		_, err := s.GetPack(context.Background(), "ghost")
		var de *Error
		if !errors.As(err, &de) || de.Code != CodePackNotFound {
			t.Fatalf("want pack_not_found, got %v", err)
		}
	})
}

func TestListPacks(t *testing.T) {
	id1, id2 := uuid.New(), uuid.New()
	p1 := store.Pack{ID: id1, Name: "aaa", CreatedAt: time.Unix(1, 0)}
	p2 := store.Pack{ID: id2, Name: "bbb", CreatedAt: time.Unix(2, 0)}
	s := &Service{
		packs: &fakePackRepo{list: []store.Pack{p1, p2}},
		versions: &fakeVersionRepo{forResolve: map[uuid.UUID][]store.Version{
			id1: mkVersions("1.0.0"),
			id2: nil,
		}},
	}
	// Limit 1 -> service requests limit+1=2 rows, fake returns 2, service trims to 1 and sets a cursor.
	got, err := s.ListPacks(context.Background(), ListPacksRequest{Limit: 1})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].Name != "aaa" {
		t.Fatalf("items = %+v", got.Items)
	}
	if got.Items[0].LatestVersion == nil || *got.Items[0].LatestVersion != "1.0.0" {
		t.Fatalf("latest = %v", got.Items[0].LatestVersion)
	}
	if got.NextCursor == nil {
		t.Fatal("want a next_cursor when more rows exist")
	}
	// No overflow -> no cursor.
	got2, _ := s.ListPacks(context.Background(), ListPacksRequest{Limit: 50})
	if got2.NextCursor != nil {
		t.Fatalf("want nil next_cursor, got %v", *got2.NextCursor)
	}
}

func TestListVersions(t *testing.T) {
	pack := store.Pack{ID: uuid.New(), Name: "web-scraper"}
	rows := []store.Version{
		{PackID: pack.ID, ID: uuid.New(), Version: "1.0.0", Manifest: []byte(`{"name":"web-scraper","description":"d"}`), Files: []byte(`["SKILL.md"]`), PublishedAt: time.Unix(1, 0)},
		{PackID: pack.ID, ID: uuid.New(), Version: "1.1.0", Manifest: []byte(`{"name":"web-scraper","description":"d"}`), Files: []byte(`["SKILL.md"]`), PublishedAt: time.Unix(2, 0)},
	}
	s := &Service{
		packs:    &fakePackRepo{byName: map[string]store.Pack{pack.Name: pack}},
		versions: &fakeVersionRepo{list: rows},
	}
	got, err := s.ListVersions(context.Background(), ListVersionsRequest{Name: "web-scraper", Limit: 1})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].Version != "1.0.0" {
		t.Fatalf("items = %+v", got.Items)
	}
	if got.NextCursor == nil {
		t.Fatal("want next_cursor")
	}

	_, err = s.ListVersions(context.Background(), ListVersionsRequest{Name: "ghost"})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodePackNotFound {
		t.Fatalf("want pack_not_found, got %v", err)
	}
}

func TestGetDownload(t *testing.T) {
	pack := store.Pack{ID: uuid.New(), Name: "web-scraper"}
	reason := "cve-2026"
	v := store.Version{PackID: pack.ID, Version: "1.2.0", BlobDigest: "sha256:abc", Yanked: true, YankedReason: &reason}
	s := &Service{
		packs:    &fakePackRepo{byName: map[string]store.Pack{pack.Name: pack}},
		versions: &fakeVersionRepo{byVersion: map[string]store.Version{vkey(pack.ID, "1.2.0"): v}},
		blob:     &fakeBlob{url: "https://minio.local/presigned"},
		cfg:      Config{PresignTTL: 5 * time.Minute},
	}
	got, err := s.GetDownload(context.Background(), "web-scraper", "1.2.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.URL != "https://minio.local/presigned" {
		t.Fatalf("url = %s", got.URL)
	}
	if !got.Yanked || got.YankReason != "cve-2026" {
		t.Fatalf("yank state = %v %q", got.Yanked, got.YankReason)
	}

	_, err = s.GetDownload(context.Background(), "web-scraper", "9.9.9")
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeVersionNotFound {
		t.Fatalf("want version_not_found, got %v", err)
	}
}
