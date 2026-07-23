package main

import (
	"context"
	"fmt"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// runMigrate dispatches `registry migrate up|down` against databaseURL.
func runMigrate(ctx context.Context, args []string, databaseURL string) error {
	if len(args) == 0 {
		return fmt.Errorf("migrate: expected 'up' or 'down'")
	}
	switch args[0] {
	case "up":
		return store.MigrateUp(ctx, databaseURL)
	case "down":
		return store.MigrateDown(ctx, databaseURL)
	default:
		return fmt.Errorf("migrate: unknown direction %q (want up|down)", args[0])
	}
}
