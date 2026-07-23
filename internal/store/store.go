package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound is the sentinel every repo returns when a row is absent.
var ErrNotFound = errors.New("store: not found")

// ErrConflict is returned when a write violates a UNIQUE constraint (Postgres
// SQLSTATE 23505) — e.g. duplicate owner name, api_key hash, pack name, or
// (pack_id, version). The registry layer maps it to 409 version_conflict or an
// ownership recheck; see the Day 07 publish pipeline.
var ErrConflict = errors.New("store: conflict")

// mapErr translates a Postgres unique-violation (23505) into ErrConflict and
// passes every other error (including nil) through unchanged. Every repo write
// guarded by a UNIQUE constraint funnels its result through mapErr so callers
// branch on the sentinel rather than sniffing driver errors.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrConflict
	}
	return err
}

// DB wraps the pgx connection pool.
type DB struct {
	Pool *pgxpool.Pool
}

// Open dials Postgres and verifies connectivity with a Ping. Fail-fast: a bad
// DSN or unreachable server returns a non-nil error and no open pool.
func Open(ctx context.Context, databaseURL string) (*DB, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	db := &DB{Pool: pool}
	if err := db.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return db, nil
}

// Close releases the pool.
func (db *DB) Close() { db.Pool.Close() }

// Ping verifies the pool can reach the database.
func (db *DB) Ping(ctx context.Context) error { return db.Pool.Ping(ctx) }

// Queryer is the subset of pgx methods shared by *pgxpool.Pool and pgx.Tx, so
// each repo runs unchanged against the pool or inside a transaction.
type Queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}
