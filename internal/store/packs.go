package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Pack is the packs row.
type Pack struct {
	ID          uuid.UUID
	Name        string
	Description string
	OwnerID     uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// PackRepo persists packs.
type PackRepo struct{ q Queryer }

// NewPackRepo binds a PackRepo to any Queryer (pool or tx).
func NewPackRepo(q Queryer) *PackRepo { return &PackRepo{q: q} }

const selectPack = `SELECT id, name, description, owner_id, created_at, updated_at FROM packs`

func scanPack(row pgx.Row) (Pack, error) {
	var p Pack
	err := row.Scan(&p.ID, &p.Name, &p.Description, &p.OwnerID, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

// GetByName fetches a pack by its unique name.
func (r *PackRepo) GetByName(ctx context.Context, name string) (Pack, error) {
	p, err := scanPack(r.q.QueryRow(ctx, selectPack+` WHERE name = $1`, name))
	if errors.Is(err, pgx.ErrNoRows) {
		return Pack{}, ErrNotFound
	}
	return p, err
}

// Create inserts a pack and returns the persisted row. A duplicate name surfaces
// as ErrConflict.
func (r *PackRepo) Create(ctx context.Context, name, description string, ownerID uuid.UUID) (Pack, error) {
	p, err := scanPack(r.q.QueryRow(ctx,
		`INSERT INTO packs (name, description, owner_id) VALUES ($1, $2, $3)
		 RETURNING id, name, description, owner_id, created_at, updated_at`,
		name, description, ownerID))
	return p, mapErr(err)
}

// UpdateDescription updates a pack's description and bumps updated_at.
func (r *PackRepo) UpdateDescription(ctx context.Context, id uuid.UUID, description string) error {
	_, err := r.q.Exec(ctx,
		`UPDATE packs SET description = $2, updated_at = now() WHERE id = $1`,
		id, description)
	return err
}

// List keyset-paginates packs on (created_at, id), optionally filtering by an
// ILIKE substring match on name.
func (r *PackRepo) List(ctx context.Context, p PageParams, q string) ([]Pack, error) {
	limit := clampLimit(p.Limit)
	var (
		rows pgx.Rows
		err  error
	)
	if p.Cursor == "" {
		rows, err = r.q.Query(ctx,
			selectPack+`
			 WHERE ($1 = '' OR name ILIKE '%' || $1 || '%')
			 ORDER BY created_at, id
			 LIMIT $2`,
			q, limit)
	} else {
		sortKey, id, derr := DecodeCursor(p.Cursor)
		if derr != nil {
			return nil, derr
		}
		rows, err = r.q.Query(ctx,
			selectPack+`
			 WHERE ($1 = '' OR name ILIKE '%' || $1 || '%')
			   AND (created_at, id) > ($3::timestamptz, $4)
			 ORDER BY created_at, id
			 LIMIT $2`,
			q, limit, sortKey, id)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Pack
	for rows.Next() {
		pk, serr := scanPack(rows)
		if serr != nil {
			return nil, serr
		}
		out = append(out, pk)
	}
	return out, rows.Err()
}
