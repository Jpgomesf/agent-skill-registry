package blob

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

// S3Store is the single Store implementation over aws-sdk-go-v2.
type S3Store struct {
	client *s3.Client
	bucket string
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
		client: client,
		bucket: cfg.S3Bucket,
	}, nil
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
