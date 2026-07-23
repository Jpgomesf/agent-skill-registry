package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Owner is the owners row.
type Owner struct {
	ID        uuid.UUID
	Name      string
	CreatedAt time.Time
}

// OwnerRepo persists owners. Satisfies the consumer-defined registry.OwnerRepo
// interface (Day 06) structurally.
type OwnerRepo struct{ q Queryer }

// NewOwnerRepo binds an OwnerRepo to any Queryer (pool or tx).
func NewOwnerRepo(q Queryer) *OwnerRepo { return &OwnerRepo{q: q} }

// Create inserts an owner and returns the persisted row.
func (r *OwnerRepo) Create(ctx context.Context, name string) (Owner, error) {
	var o Owner
	err := r.q.QueryRow(ctx,
		`INSERT INTO owners (name) VALUES ($1)
		 RETURNING id, name, created_at`,
		name,
	).Scan(&o.ID, &o.Name, &o.CreatedAt)
	return o, mapErr(err)
}

// GetByID fetches an owner by primary key.
func (r *OwnerRepo) GetByID(ctx context.Context, id uuid.UUID) (Owner, error) {
	return r.getBy(ctx, `id = $1`, id)
}

// GetByName fetches an owner by its unique name.
func (r *OwnerRepo) GetByName(ctx context.Context, name string) (Owner, error) {
	return r.getBy(ctx, `name = $1`, name)
}

func (r *OwnerRepo) getBy(ctx context.Context, where string, arg any) (Owner, error) {
	var o Owner
	err := r.q.QueryRow(ctx,
		`SELECT id, name, created_at FROM owners WHERE `+where, arg,
	).Scan(&o.ID, &o.Name, &o.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Owner{}, ErrNotFound
	}
	return o, err
}
