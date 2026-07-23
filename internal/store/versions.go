package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Version is the versions row. Manifest/Files are raw jsonb payloads.
type Version struct {
	ID           uuid.UUID
	PackID       uuid.UUID
	Version      string
	Major        int
	Minor        int
	Patch        int
	Prerelease   string
	IsPrerelease bool
	BlobDigest   string
	SizeBytes    int64
	Manifest     []byte
	Files        []byte
	Yanked       bool
	YankedReason *string
	PublishedBy  string
	PublishedAt  time.Time
}

// VersionRepo persists pack versions.
type VersionRepo struct{ q Queryer }

// NewVersionRepo binds a VersionRepo to any Queryer (pool or tx).
func NewVersionRepo(q Queryer) *VersionRepo { return &VersionRepo{q: q} }

const selectVersion = `SELECT id, pack_id, version, major, minor, patch, prerelease,
	is_prerelease, blob_digest, size_bytes, manifest, files, yanked, yanked_reason,
	published_by, published_at FROM versions`

func scanVersion(row pgx.Row) (Version, error) {
	var v Version
	err := row.Scan(&v.ID, &v.PackID, &v.Version, &v.Major, &v.Minor, &v.Patch,
		&v.Prerelease, &v.IsPrerelease, &v.BlobDigest, &v.SizeBytes, &v.Manifest,
		&v.Files, &v.Yanked, &v.YankedReason, &v.PublishedBy, &v.PublishedAt)
	return v, err
}

// Insert persists a new version. A duplicate (pack_id, version) surfaces as
// ErrConflict — the immutability/concurrency arbiter the publish pipeline
// branches on. Manifest/Files are cast to ::jsonb so pgx does not encode the
// []byte payloads as bytea.
func (r *VersionRepo) Insert(ctx context.Context, v Version) error {
	_, err := r.q.Exec(ctx,
		`INSERT INTO versions
		   (pack_id, version, major, minor, patch, prerelease, is_prerelease,
		    blob_digest, size_bytes, manifest, files, yanked, yanked_reason, published_by)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11::jsonb,$12,$13,$14)`,
		v.PackID, v.Version, v.Major, v.Minor, v.Patch, v.Prerelease, v.IsPrerelease,
		v.BlobDigest, v.SizeBytes, string(v.Manifest), string(v.Files),
		v.Yanked, v.YankedReason, v.PublishedBy,
	)
	return mapErr(err)
}

// GetByVersion fetches a specific version of a pack.
func (r *VersionRepo) GetByVersion(ctx context.Context, packID uuid.UUID, version string) (Version, error) {
	v, err := scanVersion(r.q.QueryRow(ctx,
		selectVersion+` WHERE pack_id = $1 AND version = $2`, packID, version))
	if errors.Is(err, pgx.ErrNoRows) {
		return Version{}, ErrNotFound
	}
	return v, err
}

// ListForResolve returns non-yanked candidates in idx_versions_resolve's coarse
// order (stable before prerelease, then semver descending).
func (r *VersionRepo) ListForResolve(ctx context.Context, packID uuid.UUID) ([]Version, error) {
	rows, err := r.q.Query(ctx,
		selectVersion+`
		 WHERE pack_id = $1 AND yanked = false
		 ORDER BY is_prerelease, major DESC, minor DESC, patch DESC`, packID)
	if err != nil {
		return nil, err
	}
	return collectVersions(rows)
}

// List keyset-paginates a pack's versions on (published_at, id), optionally
// including yanked rows.
func (r *VersionRepo) List(ctx context.Context, packID uuid.UUID, p PageParams, includeYanked bool) ([]Version, error) {
	limit := clampLimit(p.Limit)
	var (
		rows pgx.Rows
		err  error
	)
	if p.Cursor == "" {
		rows, err = r.q.Query(ctx,
			selectVersion+`
			 WHERE pack_id = $1 AND ($3 OR yanked = false)
			 ORDER BY published_at, id
			 LIMIT $2`,
			packID, limit, includeYanked)
	} else {
		sortKey, id, derr := DecodeCursor(p.Cursor)
		if derr != nil {
			return nil, derr
		}
		rows, err = r.q.Query(ctx,
			selectVersion+`
			 WHERE pack_id = $1 AND ($3 OR yanked = false)
			   AND (published_at, id) > ($4::timestamptz, $5)
			 ORDER BY published_at, id
			 LIMIT $2`,
			packID, limit, includeYanked, sortKey, id)
	}
	if err != nil {
		return nil, err
	}
	return collectVersions(rows)
}

// SetYanked flips a version's yanked flag and reason.
func (r *VersionRepo) SetYanked(ctx context.Context, id uuid.UUID, yanked bool, reason *string) error {
	_, err := r.q.Exec(ctx,
		`UPDATE versions SET yanked = $2, yanked_reason = $3 WHERE id = $1`,
		id, yanked, reason)
	return err
}

func collectVersions(rows pgx.Rows) ([]Version, error) {
	defer rows.Close()
	var out []Version
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
