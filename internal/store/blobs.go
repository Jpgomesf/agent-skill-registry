package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Blob is the blobs row.
type Blob struct {
	Digest    string
	SizeBytes int64
	S3Key     string
	CreatedAt time.Time
}

// BlobRepo persists content-addressed blob metadata.
type BlobRepo struct{ q Queryer }

// NewBlobRepo binds a BlobRepo to any Queryer (pool or tx).
func NewBlobRepo(q Queryer) *BlobRepo { return &BlobRepo{q: q} }

// Get fetches a blob by its content digest.
func (r *BlobRepo) Get(ctx context.Context, digest string) (Blob, error) {
	var b Blob
	err := r.q.QueryRow(ctx,
		`SELECT digest, size_bytes, s3_key, created_at FROM blobs WHERE digest = $1`,
		digest,
	).Scan(&b.Digest, &b.SizeBytes, &b.S3Key, &b.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Blob{}, ErrNotFound
	}
	return b, err
}

// Upsert inserts a blob, treating a repeat digest as a dedup no-op via
// ON CONFLICT (digest) DO NOTHING rather than a conflict.
func (r *BlobRepo) Upsert(ctx context.Context, b Blob) error {
	_, err := r.q.Exec(ctx,
		`INSERT INTO blobs (digest, size_bytes, s3_key) VALUES ($1, $2, $3)
		 ON CONFLICT (digest) DO NOTHING`,
		b.Digest, b.SizeBytes, b.S3Key,
	)
	return err
}
