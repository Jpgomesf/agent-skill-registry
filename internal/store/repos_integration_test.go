//go:build integration

package store_test

import (
	"context"
	"testing"
	"time"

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
