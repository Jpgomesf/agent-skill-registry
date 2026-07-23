package registry

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// Config is the registry-facing subset of config.Config.
type Config struct {
	MaxUploadBytes       int64
	MaxUncompressedBytes int64
	MaxTarballFiles      int
	PresignTTL           time.Duration
}

// OwnerRepo is the consumer seam for owner persistence.
type OwnerRepo interface {
	Create(ctx context.Context, name string) (store.Owner, error)
	GetByID(ctx context.Context, id uuid.UUID) (store.Owner, error)
	GetByName(ctx context.Context, name string) (store.Owner, error)
}

// APIKeyRepo is the consumer seam for API-key persistence.
type APIKeyRepo interface {
	Create(ctx context.Context, k store.APIKey) error
	GetByID(ctx context.Context, id string) (store.APIKey, error)
	TouchLastUsed(ctx context.Context, id string, at time.Time) error
	Revoke(ctx context.Context, id string, at time.Time) error
}

// PackRepo is the consumer seam for pack persistence.
type PackRepo interface {
	GetByName(ctx context.Context, name string) (store.Pack, error)
	Create(ctx context.Context, name, description string, ownerID uuid.UUID) (store.Pack, error)
	UpdateDescription(ctx context.Context, id uuid.UUID, description string) error
	List(ctx context.Context, p store.PageParams, q string) ([]store.Pack, error)
}

// BlobRepo is the consumer seam for blob-metadata persistence.
type BlobRepo interface {
	Get(ctx context.Context, digest string) (store.Blob, error)
	Upsert(ctx context.Context, b store.Blob) error
}

// VersionRepo is the consumer seam for version persistence.
type VersionRepo interface {
	GetByVersion(ctx context.Context, packID uuid.UUID, version string) (store.Version, error)
	Insert(ctx context.Context, v store.Version) error
	ListForResolve(ctx context.Context, packID uuid.UUID) ([]store.Version, error)
	List(ctx context.Context, packID uuid.UUID, p store.PageParams, includeYanked bool) ([]store.Version, error)
	SetYanked(ctx context.Context, id uuid.UUID, yanked bool, reason *string) error
}

// TxRepos bundles the transactional repository handles passed to RunTx.
type TxRepos struct {
	Owners   OwnerRepo
	Keys     APIKeyRepo
	Packs    PackRepo
	Blobs    BlobRepo
	Versions VersionRepo
}

// TxRunner executes fn inside a database transaction (consumer seam; the
// concrete implementation adapts *store.DB — see tx.go).
type TxRunner interface {
	RunTx(ctx context.Context, fn func(context.Context, TxRepos) error) error
}
