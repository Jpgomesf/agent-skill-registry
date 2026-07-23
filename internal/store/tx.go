package store

import "context"

// TxRepos bundles the repository handles passed to RunTx, all bound to the same
// transaction.
type TxRepos struct {
	Owners   *OwnerRepo
	Keys     *APIKeyRepo
	Packs    *PackRepo
	Blobs    *BlobRepo
	Versions *VersionRepo
}

// reposFor constructs a TxRepos whose repos share the given Queryer, reusing the
// exported free constructors.
func reposFor(q Queryer) TxRepos {
	return TxRepos{
		Owners:   NewOwnerRepo(q),
		Keys:     NewAPIKeyRepo(q),
		Packs:    NewPackRepo(q),
		Blobs:    NewBlobRepo(q),
		Versions: NewVersionRepo(q),
	}
}

// RunTx executes fn inside a transaction. fn's error (or a commit failure) rolls
// the transaction back; a nil error commits.
func (db *DB) RunTx(ctx context.Context, fn func(context.Context, TxRepos) error) error {
	tx, err := db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op after a successful Commit
	if err := fn(ctx, reposFor(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
