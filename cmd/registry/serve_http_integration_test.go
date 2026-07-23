//go:build integration

package main

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/minio"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func TestServeHTTPSmoke(t *testing.T) {
	ctx := context.Background()

	pg, err := postgres.Run(ctx, "postgres:16-alpine",
		postgres.WithDatabase("registry"), postgres.WithUsername("registry"), postgres.WithPassword("registry"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("5432/tcp").WithStartupTimeout(60*time.Second)))
	if err != nil {
		t.Fatalf("postgres: %v", err)
	}
	defer func() { _ = pg.Terminate(ctx) }()
	dbURL, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}

	mio, err := minio.Run(ctx, "minio/minio:RELEASE.2024-07-16T23-46-41Z")
	if err != nil {
		t.Fatalf("minio: %v", err)
	}
	defer func() { _ = mio.Terminate(ctx) }()
	s3Endpoint, err := mio.ConnectionString(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s3Endpoint = "http://" + s3Endpoint

	if err := store.MigrateUp(ctx, dbURL); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	cfg := config.Config{
		APIAddr: "127.0.0.1:18080", AdminAddr: "127.0.0.1:19090",
		DatabaseURL:       dbURL,
		S3Endpoint:        s3Endpoint,
		S3Bucket:          "skills",
		S3Region:          "us-east-1",
		S3AccessKeyID:     mio.Username,
		S3SecretAccessKey: mio.Password,
		PresignTTL:        5 * time.Minute,
		RequestTimeout:    30 * time.Second,
		UploadTimeout:     60 * time.Second,
		ShutdownTimeout:   10 * time.Second,
		LogLevel:          "error",
	}
	ensureBucket(t, ctx, cfg)

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- serveHTTP(runCtx, cfg, newLogger(io.Discard, "error")) }()
	waitReady(t, "http://127.0.0.1:19090/readyz")

	// OpenAPI is public.
	if code := getCode(t, "http://127.0.0.1:18080/v1/openapi.yaml"); code != http.StatusOK {
		t.Fatalf("openapi status = %d, want 200", code)
	}
	// Reads require auth (anon disabled by default).
	if code := getCode(t, "http://127.0.0.1:18080/v1/packs"); code != http.StatusUnauthorized {
		t.Fatalf("packs status = %d, want 401", code)
	}
	// Liveness on the admin listener.
	if code := getCode(t, "http://127.0.0.1:19090/healthz"); code != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", code)
	}

	cancel() // triggers graceful drain
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serveHTTP returned: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serveHTTP did not drain in time")
	}
}

func ensureBucket(t *testing.T, ctx context.Context, cfg config.Config) {
	t.Helper()
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(cfg.S3Region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cfg.S3AccessKeyID, cfg.S3SecretAccessKey, "")))
	if err != nil {
		t.Fatal(err)
	}
	cli := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(cfg.S3Endpoint)
		o.UsePathStyle = true
	})
	if _, err := cli.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(cfg.S3Bucket)}); err != nil {
		t.Fatalf("create bucket: %v", err)
	}
}

func waitReady(t *testing.T, url string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url) //nolint:gosec // fixed localhost readiness URL
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("service not ready: %s", url)
}

func getCode(t *testing.T, url string) int {
	t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(url) //nolint:gosec // fixed localhost test URL
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode
}
