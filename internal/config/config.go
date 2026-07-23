package config

import (
	"fmt"
	"time"

	"github.com/caarlos0/env/v11"
)

// Config is the fully-parsed, validated 12-factor configuration. Field tags are
// the single authority for env-var names and defaults.
type Config struct {
	APIAddr   string `env:"API_ADDR"   envDefault:":8080"`
	AdminAddr string `env:"ADMIN_ADDR" envDefault:":9090"`

	DatabaseURL string `env:"DATABASE_URL,required,notEmpty"`

	S3Endpoint        string `env:"S3_ENDPOINT"`
	S3Bucket          string `env:"S3_BUCKET,required,notEmpty"`
	S3Region          string `env:"S3_REGION" envDefault:"us-east-1"`
	S3AccessKeyID     string `env:"S3_ACCESS_KEY_ID"`
	S3SecretAccessKey string `env:"S3_SECRET_ACCESS_KEY"`

	OTELExporterOTLPEndpoint string `env:"OTEL_EXPORTER_OTLP_ENDPOINT"`
	LogLevel                 string `env:"LOG_LEVEL" envDefault:"info"`

	MaxUploadBytes       int64 `env:"MAX_UPLOAD_BYTES"       envDefault:"10485760"`
	MaxUncompressedBytes int64 `env:"MAX_UNCOMPRESSED_BYTES" envDefault:"52428800"`
	MaxTarballFiles      int   `env:"MAX_TARBALL_FILES"      envDefault:"2000"`

	PresignTTL      time.Duration `env:"PRESIGN_TTL"      envDefault:"5m"`
	RequestTimeout  time.Duration `env:"REQUEST_TIMEOUT"  envDefault:"30s"`
	UploadTimeout   time.Duration `env:"UPLOAD_TIMEOUT"   envDefault:"60s"`
	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"15s"`

	AnonReadEnabled   bool   `env:"ANON_READ_ENABLED"   envDefault:"false"`
	AdminKeyBootstrap string `env:"ADMIN_KEY_BOOTSTRAP"`
}

// Load parses the environment into a Config and validates it. Fail-fast on
// missing/invalid values: it returns a non-nil error and the caller aborts boot.
func Load() (Config, error) {
	var c Config
	if err := env.Parse(&c); err != nil {
		return Config{}, fmt.Errorf("config: parse env: %w", err)
	}
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// Validate checks cross-field invariants. Filled in by Task 1.3.
func (c Config) Validate() error {
	return nil
}
