package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// APIKey is the api_keys row.
type APIKey struct {
	ID         string
	OwnerID    uuid.UUID
	KeyHash    []byte
	Name       string
	Scopes     []string
	CreatedAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
}

// APIKeyRepo persists API keys.
type APIKeyRepo struct{ q Queryer }

// NewAPIKeyRepo binds an APIKeyRepo to any Queryer (pool or tx).
func NewAPIKeyRepo(q Queryer) *APIKeyRepo { return &APIKeyRepo{q: q} }

// Create inserts an API key. A duplicate key_hash surfaces as ErrConflict.
func (r *APIKeyRepo) Create(ctx context.Context, k APIKey) error {
	_, err := r.q.Exec(ctx,
		`INSERT INTO api_keys (id, owner_id, key_hash, name, scopes)
		 VALUES ($1, $2, $3, $4, $5)`,
		k.ID, k.OwnerID, k.KeyHash, k.Name, k.Scopes,
	)
	return mapErr(err)
}

// GetByID fetches an API key by its primary key.
func (r *APIKeyRepo) GetByID(ctx context.Context, id string) (APIKey, error) {
	var k APIKey
	err := r.q.QueryRow(ctx,
		`SELECT id, owner_id, key_hash, name, scopes,
		        created_at, last_used_at, revoked_at
		 FROM api_keys WHERE id = $1`, id,
	).Scan(&k.ID, &k.OwnerID, &k.KeyHash, &k.Name, &k.Scopes,
		&k.CreatedAt, &k.LastUsedAt, &k.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return APIKey{}, ErrNotFound
	}
	return k, err
}

// TouchLastUsed records the most recent time a key authenticated a request.
func (r *APIKeyRepo) TouchLastUsed(ctx context.Context, id string, at time.Time) error {
	_, err := r.q.Exec(ctx,
		`UPDATE api_keys SET last_used_at = $2 WHERE id = $1`, id, at)
	return err
}

// Revoke marks a key revoked at the given time.
func (r *APIKeyRepo) Revoke(ctx context.Context, id string, at time.Time) error {
	_, err := r.q.Exec(ctx,
		`UPDATE api_keys SET revoked_at = $2 WHERE id = $1`, id, at)
	return err
}
