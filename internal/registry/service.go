package registry

import (
	"encoding/json"
	"time"

	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// Service is the pure domain layer. No HTTP, no SQL, no AWS types.
type Service struct {
	packs    PackRepo
	versions VersionRepo
	blobs    BlobRepo
	owners   OwnerRepo
	keys     APIKeyRepo
	blob     blob.Store
	tx       TxRunner
	metrics  Metrics
	cfg      Config
}

// Deps carries the constructor dependencies for NewService.
type Deps struct {
	Cfg      Config
	Packs    PackRepo
	Versions VersionRepo
	Blobs    BlobRepo
	Owners   OwnerRepo
	Keys     APIKeyRepo
	Blob     blob.Store
	Tx       TxRunner
	Metrics  Metrics
}

// NewService wires the domain service. A nil Metrics defaults to nopMetrics.
func NewService(d Deps) *Service {
	m := d.Metrics
	if m == nil {
		m = nopMetrics{}
	}
	return &Service{
		packs:    d.Packs,
		versions: d.Versions,
		blobs:    d.Blobs,
		owners:   d.Owners,
		keys:     d.Keys,
		blob:     d.Blob,
		tx:       d.Tx,
		metrics:  m,
		cfg:      d.Cfg,
	}
}

// mx returns the service metrics, defending against a nil field on struct
// literals built directly in tests.
func (s *Service) mx() Metrics {
	if s.metrics == nil {
		return nopMetrics{}
	}
	return s.metrics
}

// VersionView is the canonical JSON body for a version.
type VersionView struct {
	Name         string             `json:"name"`
	Version      string             `json:"version"`
	Digest       string             `json:"digest"`
	SizeBytes    int64              `json:"size_bytes"`
	Manifest     skillpack.Manifest `json:"manifest"`
	Files        []string           `json:"files"`
	Yanked       bool               `json:"yanked"`
	YankedReason string             `json:"yanked_reason,omitempty"`
	PublishedAt  time.Time          `json:"published_at"`
	PublishedBy  string             `json:"published_by"`
	DownloadURL  string             `json:"download_url"`
}

// downloadURL is the canonical relative download path for a (name, version).
func downloadURL(name, version string) string {
	return "/v1/packs/" + name + "/versions/" + version + "/download"
}

// view maps a persisted version row into the wire view. Manifest and Files are
// jsonb we wrote at publish time, so decode errors are treated as empty.
func (s *Service) view(name string, v store.Version) VersionView {
	var m skillpack.Manifest
	_ = json.Unmarshal(v.Manifest, &m)
	var files []string
	_ = json.Unmarshal(v.Files, &files)
	vv := VersionView{
		Name:        name,
		Version:     v.Version,
		Digest:      v.BlobDigest,
		SizeBytes:   v.SizeBytes,
		Manifest:    m,
		Files:       files,
		Yanked:      v.Yanked,
		PublishedAt: v.PublishedAt,
		PublishedBy: v.PublishedBy,
		DownloadURL: downloadURL(name, v.Version),
	}
	if v.YankedReason != nil {
		vv.YankedReason = *v.YankedReason
	}
	return vv
}
