// Package blob is the content-addressed blob store: a narrow Store interface
// consumed by internal/registry, and a single S3/MinIO implementation. The
// aws-sdk-go-v2 types never leak past this package.
package blob

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

// PutResult is returned by Put; Deduped is true when the object already existed.
type PutResult struct {
	Key     string // e.g. "skills/sha256/9f/9f2b...ec.tar.gz"
	Deduped bool
}

// Store is the content-addressed blob interface (consumer-defined shape).
type Store interface {
	// Put writes r under the content-addressed key derived from digest
	// ("sha256:<hex>"). Head-then-Put: an existing key is skipped (Deduped=true).
	// size is the exact byte length; ChecksumSHA256 is set so S3 rejects a
	// corrupted upload at write time.
	Put(ctx context.Context, digest string, size int64, r io.Reader) (PutResult, error)

	// Head reports whether the object for digest exists (dedup check).
	Head(ctx context.Context, digest string) (exists bool, err error)

	// PresignGet returns a short-lived GET URL (ttl) with
	// response-content-type=application/gzip and
	// response-content-disposition=attachment; filename=<filename>.
	PresignGet(ctx context.Context, digest, filename string, ttl time.Duration) (string, error)

	// HealthCheck does a HeadBucket for readiness (result cached ~5s by the caller).
	HealthCheck(ctx context.Context) error
}

// Key derives the sharded object key from a "sha256:<hex>" digest:
// "skills/sha256/<aa>/<full-64-hex>.tar.gz". The 2-char fan-out avoids hot
// prefixes (mirrors git/OCI). A missing "sha256:" prefix is tolerated.
func Key(digest string) string {
	hexPart := strings.TrimPrefix(digest, "sha256:")
	shard := hexPart
	if len(hexPart) >= 2 {
		shard = hexPart[:2]
	}
	return fmt.Sprintf("skills/sha256/%s/%s.tar.gz", shard, hexPart)
}
