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
	_ = time.Now
}
