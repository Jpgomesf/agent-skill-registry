//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

func startPG(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	ctr, err := postgres.Run(ctx,
		"postgres:16-alpine",
		postgres.WithDatabase("registry"),
		postgres.WithUsername("registry"),
		postgres.WithPassword("registry"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(60*time.Second)),
	)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	t.Cleanup(func() { _ = ctr.Terminate(context.Background()) })
	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("dsn: %v", err)
	}
	return dsn
}

func TestRunMigrateUpDown(t *testing.T) {
	dsn := startPG(t)
	if err := runMigrate(context.Background(), []string{"up"}, dsn); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	if err := runMigrate(context.Background(), []string{"down"}, dsn); err != nil {
		t.Fatalf("migrate down: %v", err)
	}
}

func TestRunMigrateBadArg(t *testing.T) {
	if err := runMigrate(context.Background(), []string{"sideways"}, "postgres://x"); err == nil {
		t.Fatal("expected error for unknown migrate direction")
	}
	if err := runMigrate(context.Background(), nil, "postgres://x"); err == nil {
		t.Fatal("expected error for missing migrate direction")
	}
}
