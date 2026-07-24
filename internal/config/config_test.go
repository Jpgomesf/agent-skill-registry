package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoad_DefaultsAndOverrides(t *testing.T) {
	// Required vars must be set or Load fails.
	t.Setenv("DATABASE_URL", "postgres://localhost:5432/registry")
	t.Setenv("S3_BUCKET", "skills")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.APIAddr != ":8080" {
		t.Errorf("APIAddr default = %q, want :8080", cfg.APIAddr)
	}
	if cfg.AdminAddr != ":9090" {
		t.Errorf("AdminAddr default = %q, want :9090", cfg.AdminAddr)
	}
	if cfg.DatabaseURL != "postgres://localhost:5432/registry" {
		t.Errorf("DatabaseURL = %q", cfg.DatabaseURL)
	}
	if cfg.S3Region != "us-east-1" {
		t.Errorf("S3Region default = %q, want us-east-1", cfg.S3Region)
	}
	if cfg.MaxUploadBytes != 10485760 {
		t.Errorf("MaxUploadBytes default = %d, want 10485760", cfg.MaxUploadBytes)
	}
	if cfg.MaxUncompressedBytes != 52428800 {
		t.Errorf("MaxUncompressedBytes default = %d, want 52428800", cfg.MaxUncompressedBytes)
	}
	if cfg.MaxTarballFiles != 2000 {
		t.Errorf("MaxTarballFiles default = %d, want 2000", cfg.MaxTarballFiles)
	}
	if cfg.PresignTTL != 5*time.Minute {
		t.Errorf("PresignTTL default = %s, want 5m", cfg.PresignTTL)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel default = %q, want info", cfg.LogLevel)
	}
	if cfg.AnonReadEnabled {
		t.Errorf("AnonReadEnabled default = true, want false")
	}
}

func TestLoad_MissingRequired(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("S3_BUCKET", "")
	if _, err := Load(); err == nil {
		t.Fatal("Load() with no DATABASE_URL/S3_BUCKET = nil error, want error")
	}
}

func baseValidConfig() Config {
	return Config{
		APIAddr:              ":8080",
		AdminAddr:            ":9090",
		DatabaseURL:          "postgres://localhost/registry",
		S3Bucket:             "skills",
		S3Region:             "us-east-1",
		LogLevel:             "info",
		MaxUploadBytes:       10485760,
		MaxUncompressedBytes: 52428800,
		MaxTarballFiles:      2000,
		PresignTTL:           5 * time.Minute,
		RequestTimeout:       30 * time.Second,
		UploadTimeout:        60 * time.Second,
		ShutdownTimeout:      15 * time.Second,
	}
}

// TestValidate_ReportsFirstTimeoutViolationInOrder locks the map->ordered-slice
// refactor: when several timeouts are invalid at once, Validate must report the
// FIRST one in the documented order (PresignTTL -> RequestTimeout ->
// UploadTimeout -> ShutdownTimeout), deterministically, on every run.
func TestValidate_ReportsFirstTimeoutViolationInOrder(t *testing.T) {
	// All four timeout env names, in the documented evaluation order.
	allNames := []string{"PRESIGN_TTL", "REQUEST_TIMEOUT", "UPLOAD_TIMEOUT", "SHUTDOWN_TIMEOUT"}

	tests := []struct {
		name   string
		mutate func(*Config)
		want   string // the env name Validate must name first
	}{
		{
			"all four invalid -> PRESIGN_TTL",
			func(c *Config) { c.PresignTTL = 0; c.RequestTimeout = 0; c.UploadTimeout = 0; c.ShutdownTimeout = 0 },
			"PRESIGN_TTL",
		},
		{
			"presign ok, rest invalid -> REQUEST_TIMEOUT",
			func(c *Config) { c.RequestTimeout = -1; c.UploadTimeout = 0; c.ShutdownTimeout = 0 },
			"REQUEST_TIMEOUT",
		},
		{
			"first two ok, rest invalid -> UPLOAD_TIMEOUT",
			func(c *Config) { c.UploadTimeout = 0; c.ShutdownTimeout = -5 },
			"UPLOAD_TIMEOUT",
		},
		{
			"only shutdown invalid -> SHUTDOWN_TIMEOUT",
			func(c *Config) { c.ShutdownTimeout = 0 },
			"SHUTDOWN_TIMEOUT",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Run repeatedly: a map-based loop would surface a different name on
			// some iterations; the ordered slice must be stable every time.
			for i := 0; i < 50; i++ {
				c := baseValidConfig()
				tt.mutate(&c)
				err := c.Validate()
				if err == nil {
					t.Fatalf("Validate() = nil, want error naming %s", tt.want)
				}
				msg := err.Error()
				if !strings.Contains(msg, tt.want) {
					t.Fatalf("Validate() = %q, want it to name %s first", msg, tt.want)
				}
				// Exactly one violation is reported: no later timeout name leaks in.
				for _, other := range allNames {
					if other != tt.want && strings.Contains(msg, other) {
						t.Fatalf("Validate() = %q, expected only %s, but also named %s", msg, tt.want, other)
					}
				}
			}
		})
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr bool
	}{
		{"valid", func(c *Config) {}, false},
		{"bad api addr", func(c *Config) { c.APIAddr = "not-an-addr" }, true},
		{"bad admin addr", func(c *Config) { c.AdminAddr = "nope::" }, true},
		{"zero upload bytes", func(c *Config) { c.MaxUploadBytes = 0 }, true},
		{"negative uncompressed", func(c *Config) { c.MaxUncompressedBytes = -1 }, true},
		{"uncompressed under upload", func(c *Config) { c.MaxUncompressedBytes = 100; c.MaxUploadBytes = 200 }, true},
		{"zero files", func(c *Config) { c.MaxTarballFiles = 0 }, true},
		{"zero presign ttl", func(c *Config) { c.PresignTTL = 0 }, true},
		{"zero shutdown timeout", func(c *Config) { c.ShutdownTimeout = 0 }, true},
		{"bad log level", func(c *Config) { c.LogLevel = "trace" }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := baseValidConfig()
			tt.mutate(&c)
			err := c.Validate()
			if tt.wantErr && err == nil {
				t.Errorf("Validate() = nil, want error")
			}
			if !tt.wantErr && err != nil {
				t.Errorf("Validate() = %v, want nil", err)
			}
		})
	}
}
