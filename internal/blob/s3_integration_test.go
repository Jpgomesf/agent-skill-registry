//go:build integration

package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/testcontainers/testcontainers-go/modules/minio"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

// newTestStore spins up a MinIO container, builds an S3Store against it, and
// creates the target bucket. The returned cleanup terminates the container.
func newTestStore(t *testing.T) (*S3Store, func()) {
	t.Helper()
	ctx := context.Background()
	const user, pass, bucket = "minioadmin", "minioadmin", "test-skills"

	c, err := minio.Run(ctx, "minio/minio:RELEASE.2024-07-16T23-46-41Z",
		minio.WithUsername(user), minio.WithPassword(pass))
	if err != nil {
		t.Fatalf("start minio: %v", err)
	}
	endpoint, err := c.ConnectionString(ctx)
	if err != nil {
		t.Fatalf("minio connection string: %v", err)
	}
	cfg := config.Config{
		S3Endpoint:        "http://" + endpoint,
		S3Bucket:          bucket,
		S3Region:          "us-east-1",
		S3AccessKeyID:     user,
		S3SecretAccessKey: pass,
	}
	store, err := NewS3Store(ctx, cfg)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	if _, err := store.client.CreateBucket(ctx, &s3.CreateBucketInput{
		Bucket: aws.String(bucket),
	}); err != nil {
		t.Fatalf("create bucket: %v", err)
	}
	return store, func() { _ = c.Terminate(ctx) }
}

func TestS3StoreHead(t *testing.T) {
	store, cleanup := newTestStore(t)
	defer cleanup()
	ctx := context.Background()

	const digest = "sha256:" +
		"1111111111111111111111111111111111111111111111111111111111111111"

	exists, err := store.Head(ctx, digest)
	if err != nil {
		t.Fatalf("Head on missing: %v", err)
	}
	if exists {
		t.Fatal("Head reported existing for absent object")
	}
}

func putFixture(t *testing.T) (digest string, size int64, body []byte) {
	t.Helper()
	body = []byte("hello skill pack")
	sum := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(sum[:]), int64(len(body)), body
}

func TestS3StorePutAndDedup(t *testing.T) {
	store, cleanup := newTestStore(t)
	defer cleanup()
	ctx := context.Background()
	digest, size, body := putFixture(t)

	res, err := store.Put(ctx, digest, size, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("first Put: %v", err)
	}
	if res.Deduped {
		t.Fatal("first Put should not be deduped")
	}
	if res.Key != Key(digest) {
		t.Fatalf("Put key = %q, want %q", res.Key, Key(digest))
	}

	exists, err := store.Head(ctx, digest)
	if err != nil || !exists {
		t.Fatalf("Head after Put: exists=%v err=%v", exists, err)
	}

	res2, err := store.Put(ctx, digest, size, bytes.NewReader(body))
	if err != nil {
		t.Fatalf("second Put: %v", err)
	}
	if !res2.Deduped {
		t.Fatal("second Put of identical bytes should be deduped")
	}
}
