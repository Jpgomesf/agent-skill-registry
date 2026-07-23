package registry

import (
	"context"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

type storeTxRunner struct{ db *store.DB }

// NewTxRunner adapts *store.DB into the registry.TxRunner seam.
func NewTxRunner(db *store.DB) TxRunner {
	return storeTxRunner{db: db}
}

func (t storeTxRunner) RunTx(ctx context.Context, fn func(context.Context, TxRepos) error) error {
	return t.db.RunTx(ctx, func(ctx context.Context, r store.TxRepos) error {
		return fn(ctx, TxRepos{
			Owners:   r.Owners,
			Keys:     r.Keys,
			Packs:    r.Packs,
			Blobs:    r.Blobs,
			Versions: r.Versions,
		})
	})
}
