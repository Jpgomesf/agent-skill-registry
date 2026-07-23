package registry

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// GetVersion returns the metadata view for an exact (name, version).
func (s *Service) GetVersion(ctx context.Context, name, version string) (VersionView, error) {
	ctx, span := tracer.Start(ctx, "registry.GetVersion")
	defer span.End()

	pack, err := s.packs.GetByName(ctx, name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return VersionView{}, NotFoundPack(name)
		}
		return VersionView{}, Internal(err)
	}
	v, err := s.versions.GetByVersion(ctx, pack.ID, version)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return VersionView{}, NotFoundVersion(name, version)
		}
		return VersionView{}, Internal(err)
	}
	return s.view(name, v), nil
}

// latestFor computes the highest non-prerelease, non-yanked version string for a
// pack, or nil when none exists. ListForResolve already excludes yanked rows.
func (s *Service) latestFor(ctx context.Context, packID uuid.UUID) (*string, error) {
	candidates, err := s.versions.ListForResolve(ctx, packID)
	if err != nil {
		return nil, err
	}
	best := pickLatest(candidates)
	if best == nil {
		return nil, nil
	}
	v := best.Version
	return &v, nil
}

// PackView is the metadata view for a pack (GET /v1/packs and /v1/packs/{name}).
type PackView struct {
	Name          string    `json:"name"`
	Description   string    `json:"description"`
	LatestVersion *string   `json:"latest_version"`
	CreatedAt     time.Time `json:"created_at"`
}

// GetPack returns pack metadata plus the computed latest version.
func (s *Service) GetPack(ctx context.Context, name string) (PackView, error) {
	pack, err := s.packs.GetByName(ctx, name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return PackView{}, NotFoundPack(name)
		}
		return PackView{}, Internal(err)
	}
	latest, err := s.latestFor(ctx, pack.ID)
	if err != nil {
		return PackView{}, Internal(err)
	}
	return PackView{
		Name:          pack.Name,
		Description:   pack.Description,
		LatestVersion: latest,
		CreatedAt:     pack.CreatedAt,
	}, nil
}

// clampLimit applies the default (50) and hard cap (100) from the spec.
func clampLimit(n int) int {
	const (
		defaultPageLimit = 50
		maxPageLimit     = 100
	)
	if n <= 0 {
		return defaultPageLimit
	}
	if n > maxPageLimit {
		return maxPageLimit
	}
	return n
}

// ListPacksRequest is the input to ListPacks.
type ListPacksRequest struct {
	Limit  int
	Cursor string
	Query  string
}

// ListPacksResult is a keyset page of packs.
type ListPacksResult struct {
	Items      []PackView `json:"items"`
	NextCursor *string    `json:"next_cursor"`
}

// ListPacks returns a keyset page of packs, each with its computed latest.
// The store's EncodeCursor takes a string sort key, so the ordering timestamp
// is formatted as RFC3339Nano; the store's List SQL parses it back.
func (s *Service) ListPacks(ctx context.Context, req ListPacksRequest) (ListPacksResult, error) {
	limit := clampLimit(req.Limit)
	rows, err := s.packs.List(ctx, store.PageParams{Limit: limit + 1, Cursor: req.Cursor}, req.Query)
	if err != nil {
		return ListPacksResult{}, Internal(err)
	}
	var next *string
	if len(rows) > limit {
		last := rows[limit-1]
		cur := store.EncodeCursor(last.CreatedAt.Format(time.RFC3339Nano), last.ID)
		next = &cur
		rows = rows[:limit]
	}
	items := make([]PackView, 0, len(rows))
	for _, p := range rows {
		latest, err := s.latestFor(ctx, p.ID)
		if err != nil {
			return ListPacksResult{}, Internal(err)
		}
		items = append(items, PackView{
			Name:          p.Name,
			Description:   p.Description,
			LatestVersion: latest,
			CreatedAt:     p.CreatedAt,
		})
	}
	return ListPacksResult{Items: items, NextCursor: next}, nil
}

// ListVersionsRequest is the input to ListVersions.
type ListVersionsRequest struct {
	Name          string
	Limit         int
	Cursor        string
	IncludeYanked bool
}

// ListVersionsResult is a keyset page of versions.
type ListVersionsResult struct {
	Items      []VersionView `json:"items"`
	NextCursor *string       `json:"next_cursor"`
}

// ListVersions returns a keyset page of versions for a pack. Yanked versions are
// included only when req.IncludeYanked is true (enforced in the repo query).
func (s *Service) ListVersions(ctx context.Context, req ListVersionsRequest) (ListVersionsResult, error) {
	pack, err := s.packs.GetByName(ctx, req.Name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ListVersionsResult{}, NotFoundPack(req.Name)
		}
		return ListVersionsResult{}, Internal(err)
	}
	limit := clampLimit(req.Limit)
	rows, err := s.versions.List(ctx, pack.ID, store.PageParams{Limit: limit + 1, Cursor: req.Cursor}, req.IncludeYanked)
	if err != nil {
		return ListVersionsResult{}, Internal(err)
	}
	var next *string
	if len(rows) > limit {
		last := rows[limit-1]
		cur := store.EncodeCursor(last.PublishedAt.Format(time.RFC3339Nano), last.ID)
		next = &cur
		rows = rows[:limit]
	}
	items := make([]VersionView, 0, len(rows))
	for _, v := range rows {
		items = append(items, s.view(req.Name, v))
	}
	return ListVersionsResult{Items: items, NextCursor: next}, nil
}

// downloadFilename is the attachment name presented to the client.
func downloadFilename(name, version string) string {
	return fmt.Sprintf("%s-%s.tar.gz", name, version)
}

// DownloadResult carries the presigned URL plus the yank state for the 302 handler.
type DownloadResult struct {
	URL        string
	Yanked     bool
	YankReason string
}

// GetDownload returns a short-lived presigned GET URL for an exact version.
// Yanked versions remain downloadable by exact coordinate (lockfiles keep
// working); the caller surfaces the yank state as a Warning header.
func (s *Service) GetDownload(ctx context.Context, name, version string) (DownloadResult, error) {
	ctx, span := tracer.Start(ctx, "registry.GetDownload")
	defer span.End()

	pack, err := s.packs.GetByName(ctx, name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.mx().IncDownload("not_found")
			return DownloadResult{}, NotFoundPack(name)
		}
		return DownloadResult{}, Internal(err)
	}
	v, err := s.versions.GetByVersion(ctx, pack.ID, version)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.mx().IncDownload("not_found")
			return DownloadResult{}, NotFoundVersion(name, version)
		}
		return DownloadResult{}, Internal(err)
	}
	url, err := s.blob.PresignGet(ctx, v.BlobDigest, downloadFilename(name, version), s.cfg.PresignTTL)
	if err != nil {
		return DownloadResult{}, Internal(err)
	}
	res := DownloadResult{URL: url, Yanked: v.Yanked}
	if v.YankedReason != nil {
		res.YankReason = *v.YankedReason
	}
	if v.Yanked {
		s.mx().IncDownload("yanked")
	} else {
		s.mx().IncDownload("redirect")
	}
	return res, nil
}
