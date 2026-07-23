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

func TestAPIKeyRepoRoundTrip(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()

	owner, err := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
	if err != nil {
		t.Fatalf("owner create: %v", err)
	}

	keys := store.NewAPIKeyRepo(db.Pool)
	in := store.APIKey{
		ID:      "key_a1b2",
		OwnerID: owner.ID,
		KeyHash: []byte("hash-bytes-32"),
		Name:    "ci",
		Scopes:  []string{"reader", "publisher"},
	}
	if err := keys.Create(ctx, in); err != nil {
		t.Fatalf("key create: %v", err)
	}

	got, err := keys.GetByID(ctx, "key_a1b2")
	if err != nil {
		t.Fatalf("get by id: %v", err)
	}
	if got.OwnerID != owner.ID {
		t.Fatalf("owner id = %v, want %v", got.OwnerID, owner.ID)
	}
	if len(got.Scopes) != 2 || got.Scopes[0] != "reader" || got.Scopes[1] != "publisher" {
		t.Fatalf("scopes = %v, want [reader publisher]", got.Scopes)
	}
	if got.LastUsedAt != nil || got.RevokedAt != nil {
		t.Fatalf("last_used_at/revoked_at should be nil, got %v / %v", got.LastUsedAt, got.RevokedAt)
	}

	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := keys.TouchLastUsed(ctx, "key_a1b2", now); err != nil {
		t.Fatalf("touch: %v", err)
	}
	if err := keys.Revoke(ctx, "key_a1b2", now); err != nil {
		t.Fatalf("revoke: %v", err)
	}

	got, err = keys.GetByID(ctx, "key_a1b2")
	if err != nil {
		t.Fatalf("get by id (2): %v", err)
	}
	if got.LastUsedAt == nil || !got.LastUsedAt.Equal(now) {
		t.Fatalf("last_used_at = %v, want %v", got.LastUsedAt, now)
	}
	if got.RevokedAt == nil || !got.RevokedAt.Equal(now) {
		t.Fatalf("revoked_at = %v, want %v", got.RevokedAt, now)
	}
}

func TestAPIKeyRepoNotFound(t *testing.T) {
	db := newTestDB(t)
	_, err := store.NewAPIKeyRepo(db.Pool).GetByID(context.Background(), "key_missing")
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestAPIKeyRepoDuplicateHashConflict(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	owner, _ := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
	keys := store.NewAPIKeyRepo(db.Pool)
	base := store.APIKey{
		ID: "key_a1b2", OwnerID: owner.ID, KeyHash: []byte("same-hash"),
		Name: "ci", Scopes: []string{"reader"},
	}
	if err := keys.Create(ctx, base); err != nil {
		t.Fatalf("first create: %v", err)
	}
	dup := base
	dup.ID = "key_c3d4" // different id, same key_hash (UNIQUE)
	if err := keys.Create(ctx, dup); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
}

func TestPackRepoCreateGetUpdate(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	owner, err := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
	if err != nil {
		t.Fatalf("owner: %v", err)
	}
	packs := store.NewPackRepo(db.Pool)

	created, err := packs.Create(ctx, "web-scraper", "scrape things", owner.ID)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Name != "web-scraper" || created.Description != "scrape things" {
		t.Fatalf("unexpected pack: %+v", created)
	}
	if created.OwnerID != owner.ID {
		t.Fatalf("owner id = %v, want %v", created.OwnerID, owner.ID)
	}

	if err := packs.UpdateDescription(ctx, created.ID, "scrape better"); err != nil {
		t.Fatalf("update desc: %v", err)
	}
	got, err := packs.GetByName(ctx, "web-scraper")
	if err != nil {
		t.Fatalf("get by name: %v", err)
	}
	if got.Description != "scrape better" {
		t.Fatalf("description = %q, want %q", got.Description, "scrape better")
	}
}

func TestPackRepoGetByNameNotFound(t *testing.T) {
	db := newTestDB(t)
	_, err := store.NewPackRepo(db.Pool).GetByName(context.Background(), "nope")
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestPackRepoDuplicateNameConflict(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	owner, _ := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
	packs := store.NewPackRepo(db.Pool)
	if _, err := packs.Create(ctx, "dup", "", owner.ID); err != nil {
		t.Fatalf("first create: %v", err)
	}
	if _, err := packs.Create(ctx, "dup", "", owner.ID); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict on duplicate name", err)
	}
}

func TestPackRepoListPaginatesByKeyset(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	owner, _ := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
	packs := store.NewPackRepo(db.Pool)
	for _, n := range []string{"alpha", "bravo", "charlie", "delta"} {
		if _, err := packs.Create(ctx, n, "", owner.ID); err != nil {
			t.Fatalf("seed %s: %v", n, err)
		}
	}

	page1, err := packs.List(ctx, store.PageParams{Limit: 2}, "")
	if err != nil {
		t.Fatalf("page1: %v", err)
	}
	if len(page1) != 2 {
		t.Fatalf("page1 len = %d, want 2", len(page1))
	}
	last := page1[len(page1)-1]
	cursor := store.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID)

	page2, err := packs.List(ctx, store.PageParams{Limit: 2, Cursor: cursor}, "")
	if err != nil {
		t.Fatalf("page2: %v", err)
	}
	if len(page2) != 2 {
		t.Fatalf("page2 len = %d, want 2", len(page2))
	}
	for _, a := range page1 {
		for _, b := range page2 {
			if a.ID == b.ID {
				t.Fatalf("pack %q appeared on both pages", a.Name)
			}
		}
	}

	filtered, err := packs.List(ctx, store.PageParams{Limit: 50}, "har")
	if err != nil {
		t.Fatalf("filtered: %v", err)
	}
	if len(filtered) != 1 || filtered[0].Name != "charlie" {
		t.Fatalf("q=har returned %+v, want [charlie]", filtered)
	}
}

func TestBlobRepoUpsertDedup(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	blobs := store.NewBlobRepo(db.Pool)

	b := store.Blob{
		Digest:    "sha256:aaaa",
		SizeBytes: 40213,
		S3Key:     "skills/sha256/aa/aaaa.tar.gz",
	}
	if err := blobs.Upsert(ctx, b); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	// Second upsert of the same digest is a no-op, never an error (dedup).
	dup := b
	dup.S3Key = "skills/sha256/aa/DIFFERENT.tar.gz"
	if err := blobs.Upsert(ctx, dup); err != nil {
		t.Fatalf("dedup upsert: %v", err)
	}

	got, err := blobs.Get(ctx, "sha256:aaaa")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.SizeBytes != 40213 {
		t.Fatalf("size = %d, want 40213", got.SizeBytes)
	}
	// DO NOTHING => original row wins, second S3Key ignored.
	if got.S3Key != "skills/sha256/aa/aaaa.tar.gz" {
		t.Fatalf("s3_key = %q, want original", got.S3Key)
	}
}

func TestBlobRepoGetNotFound(t *testing.T) {
	db := newTestDB(t)
	_, err := store.NewBlobRepo(db.Pool).Get(context.Background(), "sha256:missing")
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}
