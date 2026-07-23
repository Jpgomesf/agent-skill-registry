//go:build integration

package registry_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/minio"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// minioImage is pinned (not :latest) to the image the Day-03 blob integration
// test already uses, for reproducible, pull-free runs.
const minioImage = "minio/minio:RELEASE.2024-07-16T23-46-41Z"

type harness struct {
	svc       *registry.Service
	principal auth.Principal
	db        *store.DB
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	ctx := context.Background()

	pg, err := tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("registry"),
		tcpostgres.WithUsername("registry"),
		tcpostgres.WithPassword("registry"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(pg) })
	dbURL, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}

	mc, err := minio.Run(ctx, minioImage)
	if err != nil {
		t.Fatalf("start minio: %v", err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(mc) })
	s3Endpoint, err := mc.ConnectionString(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if err := store.MigrateUp(ctx, dbURL); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	db, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)

	cfg := config.Config{
		S3Endpoint:           "http://" + s3Endpoint,
		S3Bucket:             "skills",
		S3Region:             "us-east-1",
		S3AccessKeyID:        mc.Username,
		S3SecretAccessKey:    mc.Password,
		MaxUploadBytes:       10 << 20,
		MaxUncompressedBytes: 50 << 20,
		MaxTarballFiles:      2000,
		PresignTTL:           5 * time.Minute,
	}
	ensureBucket(t, ctx, cfg)
	bs, err := blob.NewS3Store(ctx, cfg)
	if err != nil {
		t.Fatalf("blob store: %v", err)
	}

	owner, err := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
	if err != nil {
		t.Fatal(err)
	}
	principal := auth.Principal{KeyID: "key_test", OwnerID: owner.ID, Scopes: []auth.Scope{auth.ScopePublisher}}
	if err := store.NewAPIKeyRepo(db.Pool).Create(ctx, store.APIKey{
		ID: principal.KeyID, OwnerID: owner.ID, KeyHash: []byte("test-hash"), Name: "test", Scopes: []string{"publisher"},
	}); err != nil {
		t.Fatalf("seed api key: %v", err)
	}

	svc := registry.NewService(registry.Deps{
		Cfg: registry.Config{
			MaxUploadBytes:       cfg.MaxUploadBytes,
			MaxUncompressedBytes: cfg.MaxUncompressedBytes,
			MaxTarballFiles:      cfg.MaxTarballFiles,
			PresignTTL:           cfg.PresignTTL,
		},
		Packs:    store.NewPackRepo(db.Pool),
		Versions: store.NewVersionRepo(db.Pool),
		Blobs:    store.NewBlobRepo(db.Pool),
		Owners:   store.NewOwnerRepo(db.Pool),
		Keys:     store.NewAPIKeyRepo(db.Pool),
		Blob:     bs,
		Tx:       registry.NewTxRunner(db),
	})
	return &harness{svc: svc, principal: principal, db: db}
}

func ensureBucket(t *testing.T, ctx context.Context, cfg config.Config) {
	t.Helper()
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(cfg.S3Region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cfg.S3AccessKeyID, cfg.S3SecretAccessKey, "")),
	)
	if err != nil {
		t.Fatalf("aws config: %v", err)
	}
	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(cfg.S3Endpoint)
		o.UsePathStyle = true
	})
	if _, err = client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(cfg.S3Bucket)}); err != nil {
		var owned *s3types.BucketAlreadyOwnedByYou
		var exists *s3types.BucketAlreadyExists
		if errors.As(err, &owned) || errors.As(err, &exists) {
			return
		}
		t.Fatalf("create bucket: %v", err)
	}
}

func gzTar(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func skill(name string) map[string]string {
	return map[string]string{
		"SKILL.md": "---\nname: " + name + "\ndescription: Scrape structured data from web pages.\n---\n# " + name + "\n",
	}
}

func TestIntegrationPublishHappyThenIdempotentThenConflict(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	body := gzTar(t, skill("web-scraper"))

	res, err := h.svc.Publish(ctx, registry.PublishRequest{Name: "web-scraper", Version: "1.2.0", Principal: h.principal, Body: bytes.NewReader(body)})
	if err != nil || !res.Created {
		t.Fatalf("publish: created=%v err=%v", res.Created, err)
	}
	replay, err := h.svc.Publish(ctx, registry.PublishRequest{Name: "web-scraper", Version: "1.2.0", Principal: h.principal, Body: bytes.NewReader(body)})
	if err != nil || replay.Created {
		t.Fatalf("replay: created=%v err=%v", replay.Created, err)
	}
	other := gzTar(t, map[string]string{"SKILL.md": "---\nname: web-scraper\ndescription: Scrape structured data from web pages.\n---\n", "x.txt": "diff"})
	_, err = h.svc.Publish(ctx, registry.PublishRequest{Name: "web-scraper", Version: "1.2.0", Principal: h.principal, Body: bytes.NewReader(other)})
	var de *registry.Error
	if !errors.As(err, &de) || de.Code != registry.CodeVersionConflict {
		t.Fatalf("want version_conflict, got %v", err)
	}
}

func TestIntegrationPublishDedupOneBlobTwoVersions(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	body := gzTar(t, skill("web-scraper"))
	if _, err := h.svc.Publish(ctx, registry.PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: h.principal, Body: bytes.NewReader(body)}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Publish(ctx, registry.PublishRequest{Name: "web-scraper", Version: "1.0.1", Principal: h.principal, Body: bytes.NewReader(body)}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := h.db.Pool.QueryRow(ctx, "SELECT count(*) FROM blobs").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected 1 deduped blob, got %d", count)
	}
}

func TestIntegrationConcurrentSameVersion(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	body := gzTar(t, skill("web-scraper"))
	var wg sync.WaitGroup
	results := make([]registry.PublishResult, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = h.svc.Publish(ctx, registry.PublishRequest{Name: "web-scraper", Version: "2.0.0", Principal: h.principal, Body: bytes.NewReader(body)})
		}(i)
	}
	wg.Wait()
	for i := 0; i < 2; i++ {
		if errs[i] != nil {
			t.Fatalf("goroutine %d errored: %v", i, errs[i])
		}
	}
	if results[0].Created == results[1].Created {
		t.Fatalf("expected exactly one Created=true, got %v/%v", results[0].Created, results[1].Created)
	}
}

func TestIntegrationConcurrentDifferentDigest(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	// Two DIFFERENT tarballs for the same (pack, version): different digests.
	bodies := [2][]byte{
		gzTar(t, skill("web-scraper")),
		gzTar(t, map[string]string{
			"SKILL.md": "---\nname: web-scraper\ndescription: Scrape structured data from web pages.\n---\n",
			"x.txt":    "different bytes",
		}),
	}
	var wg sync.WaitGroup
	results := make([]registry.PublishResult, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = h.svc.Publish(ctx, registry.PublishRequest{Name: "web-scraper", Version: "3.0.0", Principal: h.principal, Body: bytes.NewReader(bodies[i])})
		}(i)
	}
	wg.Wait()

	// Exactly one publisher wins (Created=true); the loser gets a clean domain
	// version_conflict — never a 500 or an aborted-transaction error.
	var created, conflicts int
	for i := 0; i < 2; i++ {
		if errs[i] == nil {
			if results[i].Created {
				created++
			} else {
				t.Fatalf("goroutine %d: different bytes must never replay (Created=false, nil err)", i)
			}
			continue
		}
		var de *registry.Error
		if !errors.As(errs[i], &de) {
			t.Fatalf("goroutine %d: non-domain error (possible 500 / aborted tx): %v", i, errs[i])
		}
		if de.Code != registry.CodeVersionConflict {
			t.Fatalf("goroutine %d: want version_conflict, got %s: %v", i, de.Code, errs[i])
		}
		conflicts++
	}
	if created != 1 || conflicts != 1 {
		t.Fatalf("expected exactly one Created and one version_conflict, got created=%d conflicts=%d", created, conflicts)
	}
	// And exactly one version row persisted for (web-scraper, 3.0.0).
	var rows int
	if err := h.db.Pool.QueryRow(ctx,
		"SELECT count(*) FROM versions v JOIN packs p ON p.id = v.pack_id WHERE p.name='web-scraper' AND v.version='3.0.0'").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("expected exactly one persisted version row, got %d", rows)
	}
}

func TestIntegrationConcurrentFirstPublishSameName(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	body := gzTar(t, skill("brand-new"))
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = h.svc.Publish(ctx, registry.PublishRequest{Name: "brand-new", Version: "1.0.0", Principal: h.principal, Body: bytes.NewReader(body)})
		}(i)
	}
	wg.Wait()
	for i := 0; i < 2; i++ {
		if errs[i] != nil {
			t.Fatalf("first-publish race goroutine %d errored (must not 500): %v", i, errs[i])
		}
	}
	var packs int
	if err := h.db.Pool.QueryRow(ctx, "SELECT count(*) FROM packs WHERE name='brand-new'").Scan(&packs); err != nil {
		t.Fatal(err)
	}
	if packs != 1 {
		t.Fatalf("expected exactly one pack row, got %d", packs)
	}
}
