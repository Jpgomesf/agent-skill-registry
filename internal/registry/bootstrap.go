package registry

import (
	"context"
	"errors"
	"fmt"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// Bootstrap seeds a single admin key from ADMIN_KEY_BOOTSTRAP on first boot.
// Empty adminKey => no-op. Idempotent: if the key id already exists it does
// nothing. Only the hash of the operator-supplied plaintext is stored. The
// owner+key rows are created atomically via tx.
func Bootstrap(ctx context.Context, owners OwnerRepo, keys APIKeyRepo, tx TxRunner, adminKey string) error {
	if adminKey == "" {
		return nil
	}
	parsed, err := auth.ParseKey(adminKey)
	if err != nil {
		return fmt.Errorf("bootstrap: invalid ADMIN_KEY_BOOTSTRAP: %w", err)
	}
	if _, err := keys.GetByID(ctx, parsed.ID); err == nil {
		return nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("bootstrap: lookup: %w", err)
	}
	return tx.RunTx(ctx, func(ctx context.Context, repos TxRepos) error {
		owner, err := repos.Owners.GetByName(ctx, "admin")
		if errors.Is(err, store.ErrNotFound) {
			owner, err = repos.Owners.Create(ctx, "admin")
		}
		if err != nil {
			return fmt.Errorf("bootstrap: owner: %w", err)
		}
		return repos.Keys.Create(ctx, store.APIKey{
			ID:      parsed.ID,
			OwnerID: owner.ID,
			KeyHash: auth.HashSecret(parsed.Secret),
			Name:    "bootstrap-admin",
			Scopes:  []string{string(auth.ScopeReader), string(auth.ScopePublisher), string(auth.ScopeAdmin)},
		})
	})
}
