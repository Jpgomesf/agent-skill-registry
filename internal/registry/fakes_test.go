package registry

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

type fakePackRepo struct {
	byName  map[string]store.Pack
	list    []store.Pack
	listErr error
}

func (f *fakePackRepo) GetByName(_ context.Context, name string) (store.Pack, error) {
	p, ok := f.byName[name]
	if !ok {
		return store.Pack{}, store.ErrNotFound
	}
	return p, nil
}
func (f *fakePackRepo) Create(context.Context, string, string, uuid.UUID) (store.Pack, error) {
	return store.Pack{}, nil
}
func (f *fakePackRepo) UpdateDescription(context.Context, uuid.UUID, string) error { return nil }
func (f *fakePackRepo) List(_ context.Context, p store.PageParams, _ string) ([]store.Pack, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	if p.Limit > 0 && len(f.list) > p.Limit {
		return f.list[:p.Limit], nil
	}
	return f.list, nil
}

type fakeVersionRepo struct {
	byVersion  map[string]store.Version // key: packID|version
	forResolve map[uuid.UUID][]store.Version
	list       []store.Version
}

func vkey(packID uuid.UUID, version string) string { return packID.String() + "|" + version }

func (f *fakeVersionRepo) GetByVersion(_ context.Context, packID uuid.UUID, version string) (store.Version, error) {
	v, ok := f.byVersion[vkey(packID, version)]
	if !ok {
		return store.Version{}, store.ErrNotFound
	}
	return v, nil
}
func (f *fakeVersionRepo) Insert(context.Context, store.Version) error { return nil }
func (f *fakeVersionRepo) ListForResolve(_ context.Context, packID uuid.UUID) ([]store.Version, error) {
	return f.forResolve[packID], nil
}
func (f *fakeVersionRepo) List(_ context.Context, _ uuid.UUID, p store.PageParams, _ bool) ([]store.Version, error) {
	if p.Limit > 0 && len(f.list) > p.Limit {
		return f.list[:p.Limit], nil
	}
	return f.list, nil
}
func (f *fakeVersionRepo) SetYanked(context.Context, uuid.UUID, bool, *string) error { return nil }

// fakeBlob satisfies blob.Store. Only PresignGet is exercised by the read/download
// service methods; the others are no-op stubs returning zero values.
type fakeBlob struct {
	url string
	err error
}

func (f *fakeBlob) Put(context.Context, string, int64, io.Reader) (blob.PutResult, error) {
	return blob.PutResult{}, nil
}
func (f *fakeBlob) Head(context.Context, string) (bool, error) { return false, nil }
func (f *fakeBlob) PresignGet(_ context.Context, _, _ string, _ time.Duration) (string, error) {
	return f.url, f.err
}
func (f *fakeBlob) HealthCheck(context.Context) error { return nil }

// Compile-time proofs the fakes satisfy the consumer interfaces.
var (
	_ PackRepo    = (*fakePackRepo)(nil)
	_ VersionRepo = (*fakeVersionRepo)(nil)
	_ blob.Store  = (*fakeBlob)(nil)
)
