package api

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func vkey(packID uuid.UUID, v string) string { return packID.String() + "@" + v }

type fakePacks struct {
	byName map[string]store.Pack
	list   []store.Pack
}

func (f *fakePacks) GetByName(_ context.Context, name string) (store.Pack, error) {
	p, ok := f.byName[name]
	if !ok {
		return store.Pack{}, store.ErrNotFound
	}
	return p, nil
}
func (f *fakePacks) Create(context.Context, string, string, uuid.UUID) (store.Pack, error) {
	return store.Pack{}, nil
}
func (f *fakePacks) UpdateDescription(context.Context, uuid.UUID, string) error { return nil }
func (f *fakePacks) List(_ context.Context, p store.PageParams, _ string) ([]store.Pack, error) {
	n := len(f.list)
	if p.Limit > 0 && p.Limit < n {
		n = p.Limit
	}
	return f.list[:n], nil
}

type fakeVersions struct {
	byVersion  map[string]store.Version
	forResolve map[uuid.UUID][]store.Version
	list       []store.Version
}

func (f *fakeVersions) GetByVersion(_ context.Context, packID uuid.UUID, v string) (store.Version, error) {
	x, ok := f.byVersion[vkey(packID, v)]
	if !ok {
		return store.Version{}, store.ErrNotFound
	}
	return x, nil
}
func (f *fakeVersions) Insert(context.Context, store.Version) error { return nil }
func (f *fakeVersions) ListForResolve(_ context.Context, packID uuid.UUID) ([]store.Version, error) {
	return f.forResolve[packID], nil
}
func (f *fakeVersions) List(_ context.Context, _ uuid.UUID, p store.PageParams, _ bool) ([]store.Version, error) {
	n := len(f.list)
	if p.Limit > 0 && p.Limit < n {
		n = p.Limit
	}
	return f.list[:n], nil
}
func (f *fakeVersions) SetYanked(context.Context, uuid.UUID, bool, *string) error { return nil }

type fakeBlob struct{ url string }

func (f *fakeBlob) Put(context.Context, string, int64, io.Reader) (blob.PutResult, error) {
	return blob.PutResult{}, nil
}
func (f *fakeBlob) Head(context.Context, string) (bool, error) { return true, nil }
func (f *fakeBlob) PresignGet(context.Context, string, string, time.Duration) (string, error) {
	return f.url, nil
}
func (f *fakeBlob) HealthCheck(context.Context) error { return nil }

// Repos required by registry.Deps but not exercised by read/resolve tests.
type fakeOwners struct{}

func (fakeOwners) Create(context.Context, string) (store.Owner, error)     { return store.Owner{}, nil }
func (fakeOwners) GetByID(context.Context, uuid.UUID) (store.Owner, error) { return store.Owner{}, nil }
func (fakeOwners) GetByName(context.Context, string) (store.Owner, error) {
	return store.Owner{}, store.ErrNotFound
}

type fakeKeys struct{}

func (fakeKeys) Create(context.Context, store.APIKey) error { return nil }
func (fakeKeys) GetByID(context.Context, string) (store.APIKey, error) {
	return store.APIKey{}, store.ErrNotFound
}
func (fakeKeys) TouchLastUsed(context.Context, string, time.Time) error { return nil }
func (fakeKeys) Revoke(context.Context, string, time.Time) error        { return nil }

type fakeBlobRepo struct{}

func (fakeBlobRepo) Get(context.Context, string) (store.Blob, error) {
	return store.Blob{}, store.ErrNotFound
}
func (fakeBlobRepo) Upsert(context.Context, store.Blob) error { return nil }

type fakeTx struct{}

func (fakeTx) RunTx(ctx context.Context, fn func(context.Context, registry.TxRepos) error) error {
	return fn(ctx, registry.TxRepos{})
}

// newTestService builds a real *registry.Service over the in-memory fakes.
func newTestService(packs *fakePacks, versions *fakeVersions, bl *fakeBlob) *registry.Service {
	if packs == nil {
		packs = &fakePacks{}
	}
	if versions == nil {
		versions = &fakeVersions{}
	}
	if bl == nil {
		bl = &fakeBlob{}
	}
	return registry.NewService(registry.Deps{
		Cfg:      registry.Config{PresignTTL: 5 * time.Minute},
		Packs:    packs,
		Versions: versions,
		Blobs:    fakeBlobRepo{},
		Owners:   fakeOwners{},
		Keys:     fakeKeys{},
		Blob:     bl,
		Tx:       fakeTx{},
		Metrics:  nil, // NewService substitutes nopMetrics
	})
}
