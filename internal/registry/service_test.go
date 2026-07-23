package registry

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func TestViewFromRow(t *testing.T) {
	manifest, _ := json.Marshal(skillpack.Manifest{Name: "web-scraper", Description: "scrape"})
	files, _ := json.Marshal([]string{"SKILL.md", "scripts/scrape.py"})
	reason := "security issue"
	row := store.Version{
		Version:      "1.2.0",
		BlobDigest:   "sha256:abc",
		SizeBytes:    42,
		Manifest:     manifest,
		Files:        files,
		Yanked:       true,
		YankedReason: &reason,
		PublishedBy:  "key_a1b2",
		PublishedAt:  time.Unix(0, 0).UTC(),
	}
	s := &Service{}
	got := s.view("web-scraper", row)
	if got.Name != "web-scraper" || got.Version != "1.2.0" || got.Digest != "sha256:abc" {
		t.Fatalf("view basic fields wrong: %+v", got)
	}
	if got.Manifest.Name != "web-scraper" || len(got.Files) != 2 {
		t.Fatalf("view manifest/files wrong: %+v", got)
	}
	if got.DownloadURL != "/v1/packs/web-scraper/versions/1.2.0/download" {
		t.Fatalf("download url = %s", got.DownloadURL)
	}
	if !got.Yanked || got.YankedReason != "security issue" {
		t.Fatalf("yank fields wrong: %+v", got)
	}
}

func TestNewServiceDefaultsMetrics(t *testing.T) {
	s := NewService(Deps{})
	if s.metrics == nil {
		t.Fatal("NewService must default nil Metrics to nopMetrics")
	}
	// mx() on a struct literal with nil metrics must not panic.
	(&Service{}).mx().IncResolve("hit")
}
