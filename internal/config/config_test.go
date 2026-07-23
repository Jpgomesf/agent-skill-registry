package config

import (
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
