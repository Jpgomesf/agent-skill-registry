//go:build integration

package integration

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/testcontainers/testcontainers-go"
	tcminio "github.com/testcontainers/testcontainers-go/modules/minio"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/Jpgomesf/agent-skill-registry/internal/api"
	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/observability"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// retryUntil calls fn up to attempts times, sleeping backoff between tries, and
// returns nil on the first success. Wraps container readiness probes.
func retryUntil(ctx context.Context, attempts int, backoff time.Duration, fn func(context.Context) error) error {
	var err error
	for i := 0; i < attempts; i++ {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = fn(ctx); err == nil {
			return nil
		}
		if i == attempts-1 {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
	}
	return err
}

// tarGzDir builds a gzip tar whose entry names are relative to root.
func tarGzDir(t *testing.T, root string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		hdr := &tar.Header{Name: filepath.ToSlash(rel), Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err = tw.Write(data)
		return err
	})
	if err != nil {
		t.Fatalf("tar walk: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func createBucket(ctx context.Context, endpoint, region, id, secret, bucket string) error {
	cfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(id, secret, "")),
	)
	if err != nil {
		return err
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String("http://" + endpoint)
		o.UsePathStyle = true
	})
	_, err = client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)})
	return err
}

func TestEndToEndPublishResolveDownload(t *testing.T) {
	ctx := context.Background()

	pg, err := tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("registry"),
		tcpostgres.WithUsername("registry"),
		tcpostgres.WithPassword("registry"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("5432/tcp").WithStartupTimeout(90*time.Second)),
	)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	dbURL, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("pg conn string: %v", err)
	}

	mc, err := tcminio.Run(ctx, "minio/minio:RELEASE.2024-09-13T20-26-02Z")
	if err != nil {
		t.Fatalf("start minio: %v", err)
	}
	t.Cleanup(func() { _ = mc.Terminate(ctx) })
	s3Endpoint, err := mc.ConnectionString(ctx)
	if err != nil {
		t.Fatalf("minio conn string: %v", err)
	}
	const bucket = "skill-packs"
	if err := createBucket(ctx, s3Endpoint, "us-east-1", mc.Username, mc.Password, bucket); err != nil {
		t.Fatalf("create bucket: %v", err)
	}

	cfg := config.Config{
		APIAddr:              ":8080",
		AdminAddr:            ":9090",
		DatabaseURL:          dbURL,
		S3Endpoint:           "http://" + s3Endpoint,
		S3Bucket:             bucket,
		S3Region:             "us-east-1",
		S3AccessKeyID:        mc.Username,
		S3SecretAccessKey:    mc.Password,
		LogLevel:             "info",
		MaxUploadBytes:       10485760,
		MaxUncompressedBytes: 52428800,
		MaxTarballFiles:      2000,
		PresignTTL:           5 * time.Minute,
		RequestTimeout:       30 * time.Second,
		UploadTimeout:        60 * time.Second,
		ShutdownTimeout:      15 * time.Second,
		AnonReadEnabled:      false,
	}

	if err := store.MigrateUp(ctx, cfg.DatabaseURL); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatalf("store open: %v", err)
	}
	t.Cleanup(db.Close)
	readyCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := retryUntil(readyCtx, 30, time.Second, db.Ping); err != nil {
		t.Fatalf("postgres never became ready: %v", err)
	}

	bs, err := blob.NewS3Store(ctx, cfg)
	if err != nil {
		t.Fatalf("blob store: %v", err)
	}

	reg := prometheus.NewRegistry()
	metrics := observability.NewMetrics(reg)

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
		Metrics:  metrics,
	})

	authr := auth.NewAuthenticator(store.NewAPIKeyRepo(db.Pool))
	handlers := api.NewHandlers(svc, authr, cfg, nil)
	router := api.NewRouter(handlers, cfg, metrics.HTTPMiddleware)
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	// Mint a publisher key directly through the service (setup shortcut).
	created, err := svc.CreateKey(ctx, registry.CreateKeyRequest{
		OwnerName: "e2e",
		Name:      "e2e-publisher",
		Scopes:    []auth.Scope{auth.ScopePublisher, auth.ScopeReader},
	})
	if err != nil {
		t.Fatalf("create key: %v", err)
	}
	key := created.Plaintext

	client := srv.Client()
	packDir := filepath.Join("..", "..", "examples", "web-scraper")
	archive := tarGzDir(t, packDir)

	// Publish two versions (exercises the real skillpack.Validate gate).
	for _, ver := range []string{"1.0.0", "1.1.0"} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
			srv.URL+"/v1/packs/web-scraper/versions", bytes.NewReader(archive))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/gzip")
		req.Header.Set("X-Pack-Version", ver)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("publish %s: %v", ver, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
			t.Fatalf("publish %s: status %d, body %s", ver, resp.StatusCode, body)
		}
	}

	// authGet issues an authenticated GET (reads require the reader scope unless
	// ANON_READ_ENABLED is set, which it is not here).
	authGet := func(url string) (*http.Response, error) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if reqErr != nil {
			return nil, reqErr
		}
		req.Header.Set("Authorization", "Bearer "+key)
		return client.Do(req)
	}

	// Resolve ^1.0.0 -> expect 1.1.0.
	resp, err := authGet(srv.URL + "/v1/packs/web-scraper/resolve?constraint=^1.0.0")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	var resolved struct {
		Resolved string `json:"resolved"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&resolved); err != nil {
		t.Fatalf("decode resolve: %v", err)
	}
	_ = resp.Body.Close()
	if resolved.Resolved != "1.1.0" {
		t.Fatalf("resolve ^1.0.0 = %q, want 1.1.0", resolved.Resolved)
	}

	// Fetch the published digest for the resolved version.
	resp, err = authGet(srv.URL + "/v1/packs/web-scraper/versions/1.1.0")
	if err != nil {
		t.Fatalf("get version: %v", err)
	}
	var vv struct {
		Digest string `json:"digest"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&vv); err != nil {
		t.Fatalf("decode version: %v", err)
	}
	_ = resp.Body.Close()

	// Download (follows the 302 to the presigned MinIO GET) and verify sha256.
	dlResp, err := authGet(srv.URL + "/v1/packs/web-scraper/versions/1.1.0/download")
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	downloaded, err := io.ReadAll(dlResp.Body)
	_ = dlResp.Body.Close()
	if err != nil {
		t.Fatalf("read download: %v", err)
	}
	sum := sha256.Sum256(downloaded)
	got := "sha256:" + hex.EncodeToString(sum[:])
	if got != vv.Digest {
		t.Fatalf("downloaded digest %s != published %s", got, vv.Digest)
	}
}
