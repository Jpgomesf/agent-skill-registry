//go:build integration

package store_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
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

// seedVersionDeps creates an owner, key, pack, and blob so versions can be
// inserted. Returns the pack id, blob digest, and key id.
func seedVersionDeps(t *testing.T, db *store.DB) (packID uuid.UUID, digest, keyID string) {
	t.Helper()
	ctx := context.Background()
	owner, err := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
	if err != nil {
		t.Fatalf("owner: %v", err)
	}
	keyID = "key_a1b2"
	if err := store.NewAPIKeyRepo(db.Pool).Create(ctx, store.APIKey{
		ID: keyID, OwnerID: owner.ID, KeyHash: []byte("h"), Name: "ci",
		Scopes: []string{"publisher"},
	}); err != nil {
		t.Fatalf("key: %v", err)
	}
	pack, err := store.NewPackRepo(db.Pool).Create(ctx, "web-scraper", "", owner.ID)
	if err != nil {
		t.Fatalf("pack: %v", err)
	}
	digest = "sha256:aaaa"
	if err := store.NewBlobRepo(db.Pool).Upsert(ctx, store.Blob{
		Digest: digest, SizeBytes: 10, S3Key: "skills/sha256/aa/aaaa.tar.gz",
	}); err != nil {
		t.Fatalf("blob: %v", err)
	}
	return pack.ID, digest, keyID
}

func mkVersion(packID uuid.UUID, digest, keyID, v string, maj, minr, pat int, pre string) store.Version {
	return store.Version{
		PackID:       packID,
		Version:      v,
		Major:        maj,
		Minor:        minr,
		Patch:        pat,
		Prerelease:   pre,
		IsPrerelease: pre != "",
		BlobDigest:   digest,
		SizeBytes:    10,
		Manifest:     []byte(`{"name":"web-scraper","description":"x"}`),
		Files:        []byte(`["SKILL.md"]`),
		PublishedBy:  keyID,
	}
}

func TestVersionRepoInsertGet(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	packID, digest, keyID := seedVersionDeps(t, db)
	vers := store.NewVersionRepo(db.Pool)

	if err := vers.Insert(ctx, mkVersion(packID, digest, keyID, "1.2.0", 1, 2, 0, "")); err != nil {
		t.Fatalf("insert: %v", err)
	}

	got, err := vers.GetByVersion(ctx, packID, "1.2.0")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Major != 1 || got.Minor != 2 || got.Patch != 0 {
		t.Fatalf("semver cols = %d.%d.%d, want 1.2.0", got.Major, got.Minor, got.Patch)
	}
	if got.ID == uuid.Nil {
		t.Fatal("expected generated version id")
	}
	if string(got.Manifest) == "" || string(got.Files) == "" {
		t.Fatal("manifest/files jsonb did not round-trip")
	}

	// UNIQUE(pack_id, version) rejects a re-insert, surfaced as ErrConflict.
	if err := vers.Insert(ctx, mkVersion(packID, digest, keyID, "1.2.0", 1, 2, 0, "")); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict on duplicate (pack_id, version)", err)
	}
}

func TestVersionRepoGetNotFound(t *testing.T) {
	db := newTestDB(t)
	packID, _, _ := seedVersionDeps(t, db)
	_, err := store.NewVersionRepo(db.Pool).GetByVersion(context.Background(), packID, "9.9.9")
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestVersionRepoListForResolveExcludesYanked(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	packID, digest, keyID := seedVersionDeps(t, db)
	vers := store.NewVersionRepo(db.Pool)

	must := func(v store.Version) {
		if err := vers.Insert(ctx, v); err != nil {
			t.Fatalf("insert %s: %v", v.Version, err)
		}
	}
	must(mkVersion(packID, digest, keyID, "1.0.0", 1, 0, 0, ""))
	must(mkVersion(packID, digest, keyID, "1.1.0", 1, 1, 0, ""))
	must(mkVersion(packID, digest, keyID, "1.2.0-rc.1", 1, 2, 0, "rc.1"))

	v110, err := vers.GetByVersion(ctx, packID, "1.1.0")
	if err != nil {
		t.Fatalf("get 1.1.0: %v", err)
	}
	reason := "bad build"
	if err := vers.SetYanked(ctx, v110.ID, true, &reason); err != nil {
		t.Fatalf("set yanked: %v", err)
	}

	cands, err := vers.ListForResolve(ctx, packID)
	if err != nil {
		t.Fatalf("list for resolve: %v", err)
	}
	if len(cands) != 2 {
		t.Fatalf("candidate count = %d, want 2 (yanked excluded)", len(cands))
	}
	// Coarse order: stable ranks above prerelease.
	if cands[0].IsPrerelease {
		t.Fatal("expected a stable version first (coarse index order)")
	}
	if !cands[len(cands)-1].IsPrerelease {
		t.Fatal("expected the prerelease last")
	}
}

func TestVersionRepoListForResolveOrdersByPatchDesc(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	packID, digest, keyID := seedVersionDeps(t, db)
	vers := store.NewVersionRepo(db.Pool)

	// Same major/minor, differing ONLY in patch — exercises the patch DESC arm
	// of idx_versions_resolve. Seeded out of order so ordering is real, not
	// insertion order.
	for _, pat := range []int{1, 3, 0} {
		if err := vers.Insert(ctx, mkVersion(packID, digest, keyID,
			fmt.Sprintf("1.2.%d", pat), 1, 2, pat, "")); err != nil {
			t.Fatalf("insert patch %d: %v", pat, err)
		}
	}

	cands, err := vers.ListForResolve(ctx, packID)
	if err != nil {
		t.Fatalf("list for resolve: %v", err)
	}
	gotPatches := make([]int, len(cands))
	for i, c := range cands {
		gotPatches[i] = c.Patch
	}
	wantPatches := []int{3, 1, 0} // highest patch first
	if !reflect.DeepEqual(gotPatches, wantPatches) {
		t.Fatalf("patch order = %v, want %v (patch DESC)", gotPatches, wantPatches)
	}
	if cands[0].Version != "1.2.3" {
		t.Fatalf("highest candidate = %q, want 1.2.3", cands[0].Version)
	}
}

func TestVersionRepoListPagination(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	packID, digest, keyID := seedVersionDeps(t, db)
	vers := store.NewVersionRepo(db.Pool)
	for _, v := range []struct {
		s      string
		ma, mi int
	}{{"1.0.0", 1, 0}, {"1.1.0", 1, 1}, {"1.2.0", 1, 2}} {
		if err := vers.Insert(ctx, mkVersion(packID, digest, keyID, v.s, v.ma, v.mi, 0, "")); err != nil {
			t.Fatalf("insert %s: %v", v.s, err)
		}
	}

	page1, err := vers.List(ctx, packID, store.PageParams{Limit: 2}, false)
	if err != nil {
		t.Fatalf("page1: %v", err)
	}
	if len(page1) != 2 {
		t.Fatalf("page1 len = %d, want 2", len(page1))
	}
	last := page1[len(page1)-1]
	page2, err := vers.List(ctx, packID,
		store.PageParams{Limit: 2, Cursor: store.EncodeCursor(last.PublishedAt.UTC().Format(time.RFC3339Nano), last.ID)}, false)
	if err != nil {
		t.Fatalf("page2: %v", err)
	}
	if len(page2) != 1 {
		t.Fatalf("page2 len = %d, want 1", len(page2))
	}
}

func TestRunTxCommitsPublishTuple(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()

	// Seed owner + key + pack outside the tx (publish reuses these).
	owner, _ := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
	_ = store.NewAPIKeyRepo(db.Pool).Create(ctx, store.APIKey{
		ID: "key_a1b2", OwnerID: owner.ID, KeyHash: []byte("h"),
		Name: "ci", Scopes: []string{"publisher"},
	})
	pack, _ := store.NewPackRepo(db.Pool).Create(ctx, "web-scraper", "", owner.ID)

	err := db.RunTx(ctx, func(ctx context.Context, tr store.TxRepos) error {
		if err := tr.Blobs.Upsert(ctx, store.Blob{
			Digest: "sha256:bbbb", SizeBytes: 10, S3Key: "skills/sha256/bb/bbbb.tar.gz",
		}); err != nil {
			return err
		}
		return tr.Versions.Insert(ctx, store.Version{
			PackID: pack.ID, Version: "1.0.0", Major: 1, Minor: 0, Patch: 0,
			BlobDigest: "sha256:bbbb", SizeBytes: 10,
			Manifest: []byte(`{"name":"web-scraper","description":"x"}`),
			Files:    []byte(`["SKILL.md"]`), PublishedBy: "key_a1b2",
		})
	})
	if err != nil {
		t.Fatalf("RunTx: %v", err)
	}

	if _, err := store.NewVersionRepo(db.Pool).GetByVersion(ctx, pack.ID, "1.0.0"); err != nil {
		t.Fatalf("version not committed: %v", err)
	}
	if _, err := store.NewBlobRepo(db.Pool).Get(ctx, "sha256:bbbb"); err != nil {
		t.Fatalf("blob not committed: %v", err)
	}
}

func TestRunTxRollsBackOnError(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	owner, _ := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")

	sentinel := errors.New("boom")
	err := db.RunTx(ctx, func(ctx context.Context, tr store.TxRepos) error {
		if _, cerr := tr.Packs.Create(ctx, "rolled-back", "", owner.ID); cerr != nil {
			return cerr
		}
		return sentinel // force rollback
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("RunTx err = %v, want sentinel", err)
	}

	if _, err := store.NewPackRepo(db.Pool).GetByName(ctx, "rolled-back"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("pack should have rolled back, got err = %v", err)
	}
}
