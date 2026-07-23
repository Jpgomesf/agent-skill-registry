//go:build integration

package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// startPostgres boots a throwaway Postgres 16 container and returns its DSN.
func startPostgres(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	ctr, err := postgres.Run(ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("registry"),
		postgres.WithUsername("registry"),
		postgres.WithPassword("registry"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(60*time.Second)),
	)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	t.Cleanup(func() {
		if err := ctr.Terminate(context.Background()); err != nil {
			t.Logf("terminate postgres: %v", err)
		}
	})
	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	return dsn
}

// newTestDB starts Postgres, applies migrations, and returns an open *store.DB.
func newTestDB(t *testing.T) *store.DB {
	t.Helper()
	dsn := startPostgres(t)
	ctx := context.Background()
	if err := store.MigrateUp(ctx, dsn); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	db, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(db.Close)
	return db
}

func tableExists(t *testing.T, pool *pgxpool.Pool, name string) bool {
	t.Helper()
	var exists bool
	err := pool.QueryRow(context.Background(),
		`SELECT EXISTS (SELECT 1 FROM information_schema.tables
		                WHERE table_schema = 'public' AND table_name = $1)`,
		name,
	).Scan(&exists)
	if err != nil {
		t.Fatalf("tableExists(%s): %v", name, err)
	}
	return exists
}

func TestOpenPingClose(t *testing.T) {
	dsn := startPostgres(t)
	ctx := context.Background()
	db, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := db.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	db.Close()
}

func TestMigrateUpDown(t *testing.T) {
	dsn := startPostgres(t)
	ctx := context.Background()

	if err := store.MigrateUp(ctx, dsn); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	// Idempotent: a second up is a no-op, not an error.
	if err := store.MigrateUp(ctx, dsn); err != nil {
		t.Fatalf("migrate up (second): %v", err)
	}

	db, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	for _, tbl := range []string{"owners", "api_keys", "packs", "blobs", "versions"} {
		if !tableExists(t, db.Pool, tbl) {
			t.Fatalf("table %q missing after MigrateUp", tbl)
		}
	}

	if err := store.MigrateDown(ctx, dsn); err != nil {
		t.Fatalf("migrate down: %v", err)
	}
	if tableExists(t, db.Pool, "versions") {
		t.Fatal("table versions still present after MigrateDown")
	}
}

func TestOwnerRepoRoundTrip(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	repo := store.NewOwnerRepo(db.Pool)

	created, err := repo.Create(ctx, "acme")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID == uuid.Nil {
		t.Fatal("expected a generated owner id")
	}
	if created.Name != "acme" {
		t.Fatalf("name = %q, want acme", created.Name)
	}
	if created.CreatedAt.IsZero() {
		t.Fatal("created_at not populated")
	}

	byID, err := repo.GetByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("get by id: %v", err)
	}
	if byID.ID != created.ID {
		t.Fatalf("GetByID id = %v, want %v", byID.ID, created.ID)
	}

	byName, err := repo.GetByName(ctx, "acme")
	if err != nil {
		t.Fatalf("get by name: %v", err)
	}
	if byName.ID != created.ID {
		t.Fatalf("GetByName id = %v, want %v", byName.ID, created.ID)
	}
}

func TestOwnerRepoNotFound(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	repo := store.NewOwnerRepo(db.Pool)

	if _, err := repo.GetByName(ctx, "ghost"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetByName err = %v, want ErrNotFound", err)
	}
	if _, err := repo.GetByID(ctx, uuid.New()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetByID err = %v, want ErrNotFound", err)
	}
}

func TestOwnerRepoDuplicateNameConflict(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	repo := store.NewOwnerRepo(db.Pool)
	if _, err := repo.Create(ctx, "acme"); err != nil {
		t.Fatalf("first create: %v", err)
	}
	if _, err := repo.Create(ctx, "acme"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
}
