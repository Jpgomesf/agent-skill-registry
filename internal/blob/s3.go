package blob

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	smithy "github.com/aws/smithy-go"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

// S3Store is the single Store implementation over aws-sdk-go-v2.
type S3Store struct {
	client  *s3.Client
	presign *s3.PresignClient
	bucket  string
}

// NewS3Store builds an S3Store. A non-empty S3_ENDPOINT (MinIO/local) switches
// to a custom base endpoint with path-style addressing; empty means real AWS.
func NewS3Store(ctx context.Context, cfg config.Config) (*S3Store, error) {
	opts := []func(*awsconfig.LoadOptions) error{
		awsconfig.WithRegion(cfg.S3Region),
	}
	if cfg.S3AccessKeyID != "" {
		opts = append(opts, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(
				cfg.S3AccessKeyID, cfg.S3SecretAccessKey, ""),
		))
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("blob: load aws config: %w", err)
	}
	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
		if cfg.S3Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.S3Endpoint)
			o.UsePathStyle = true
		}
	})
	return &S3Store{
		client:  client,
		presign: s3.NewPresignClient(client),
		bucket:  cfg.S3Bucket,
	}, nil
}

// Head reports whether the object for digest exists (dedup check).
func (s *S3Store) Head(ctx context.Context, digest string) (bool, error) {
	_, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(Key(digest)),
	})
	if err == nil {
		return true, nil
	}
	var notFound *types.NotFound
	if errors.As(err, &notFound) {
		return false, nil
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NotFound", "NoSuchKey":
			return false, nil
		}
	}
	return false, fmt.Errorf("blob: head %s: %w", digest, err)
}

// Put writes r under the content-addressed key for digest. Head-then-Put:
// an existing key is skipped (Deduped=true). size is the exact byte length;
// ChecksumSHA256 is set so S3 rejects a corrupted upload at write time.
func (s *S3Store) Put(ctx context.Context, digest string, size int64, r io.Reader) (PutResult, error) {
	key := Key(digest)
	exists, err := s.Head(ctx, digest)
	if err != nil {
		return PutResult{}, err
	}
	if exists {
		return PutResult{Key: key, Deduped: true}, nil
	}
	checksum, err := checksumSHA256(digest)
	if err != nil {
		return PutResult{}, err
	}
	_, err = s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:         aws.String(s.bucket),
		Key:            aws.String(key),
		Body:           r,
		ContentLength:  aws.Int64(size),
		ContentType:    aws.String("application/gzip"),
		ChecksumSHA256: aws.String(checksum),
	})
	if err != nil {
		return PutResult{}, fmt.Errorf("blob: put %s: %w", digest, err)
	}
	return PutResult{Key: key, Deduped: false}, nil
}

// PresignGet returns a short-lived GET URL (ttl) with
// response-content-type=application/gzip and
// response-content-disposition=attachment; filename=<filename>.
func (s *S3Store) PresignGet(ctx context.Context, digest, filename string, ttl time.Duration) (string, error) {
	req, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket:                     aws.String(s.bucket),
		Key:                        aws.String(Key(digest)),
		ResponseContentType:        aws.String("application/gzip"),
		ResponseContentDisposition: aws.String("attachment; filename=" + filename),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", fmt.Errorf("blob: presign %s: %w", digest, err)
	}
	return req.URL, nil
}

// HealthCheck does a HeadBucket for readiness (result cached ~5s by the caller).
func (s *S3Store) HealthCheck(ctx context.Context) error {
	_, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{
		Bucket: aws.String(s.bucket),
	})
	if err != nil {
		return fmt.Errorf("blob: head bucket %s: %w", s.bucket, err)
	}
	return nil
}

// checksumSHA256 converts a "sha256:<hex>" digest into the base64 form S3
// expects in ChecksumSHA256, so S3 rejects a corrupted upload at write time.
func checksumSHA256(digest string) (string, error) {
	hexPart := strings.TrimPrefix(digest, "sha256:")
	raw, err := hex.DecodeString(hexPart)
	if err != nil {
		return "", fmt.Errorf("blob: invalid digest %q: %w", digest, err)
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}
