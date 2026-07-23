package main

import (
	"context"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// openStore opens the pgx pool from the configured DATABASE_URL.
func openStore(ctx context.Context, cfg config.Config) (*store.DB, error) {
	return store.Open(ctx, cfg.DatabaseURL)
}

// newService assembles the registry domain service from store free-constructor
// repos, the blob store, a metrics sink, and the config subset. A nil blob store
// / nil metrics are valid on paths that do not touch them (e.g. `keys create`);
// registry.NewService maps a nil Metrics to a no-op.
func newService(db *store.DB, bs blob.Store, m registry.Metrics, cfg config.Config) *registry.Service {
	return registry.NewService(registry.Deps{
		Cfg: registry.Config{
			MaxUploadBytes:       cfg.MaxUploadBytes,
			MaxUncompressedBytes: cfg.MaxUncompressedBytes,
			MaxTarballFiles:      cfg.MaxTarballFiles,
			PresignTTL:           cfg.PresignTTL,
		},
		Packs:    store.NewPackRepo(db.Pool),
		Versions: store.NewVersionRepo(db.Pool),
		Blobs:    store.NewBlobRepo(db.Pool),
		Owners:   store.NewOwnerRepo(db.Pool),
		Keys:     store.NewAPIKeyRepo(db.Pool),
		Blob:     bs,
		Tx:       registry.NewTxRunner(db),
		Metrics:  m,
	})
}

// newAuthenticator builds the bearer-token Authenticator over the api-keys repo.
// *store.APIKeyRepo satisfies auth.KeyStore structurally (GetByID + TouchLastUsed).
func newAuthenticator(db *store.DB) *auth.Authenticator {
	return auth.NewAuthenticator(store.NewAPIKeyRepo(db.Pool))
}
