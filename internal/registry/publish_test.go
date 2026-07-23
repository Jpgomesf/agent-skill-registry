package registry

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func wvkey(packID uuid.UUID, v string) string { return packID.String() + "@" + v }

// ---- wPacks: registry.PackRepo ----
type wPacks struct {
	byName    map[string]store.Pack
	createErr error  // e.g. store.ErrConflict to simulate a lost first-publish race
	onCreate  func() // hook: mutate byName between Create failing and the re-read
}

func (f *wPacks) GetByName(_ context.Context, name string) (store.Pack, error) {
	p, ok := f.byName[name]
	if !ok {
		return store.Pack{}, store.ErrNotFound
	}
	return p, nil
}
func (f *wPacks) Create(_ context.Context, name, desc string, owner uuid.UUID) (store.Pack, error) {
	if f.createErr != nil {
		if f.onCreate != nil {
			f.onCreate()
		}
		return store.Pack{}, f.createErr
	}
	p := store.Pack{ID: uuid.New(), Name: name, Description: desc, OwnerID: owner}
	if f.byName == nil {
		f.byName = map[string]store.Pack{}
	}
	f.byName[name] = p
	return p, nil
}
func (f *wPacks) UpdateDescription(context.Context, uuid.UUID, string) error { return nil }
func (f *wPacks) List(context.Context, store.PageParams, string) ([]store.Pack, error) {
	return nil, nil
}

// ---- wVersions: registry.VersionRepo (records SetYanked for yank tests) ----
type wVersions struct {
	byKey     map[string]store.Version
	insertErr error // store.ErrConflict to simulate concurrent same-version
	// yank recording:
	setYankCalled bool
	setYankValue  bool
	setYankReason *string
}

func (f *wVersions) GetByVersion(_ context.Context, packID uuid.UUID, v string) (store.Version, error) {
	row, ok := f.byKey[wvkey(packID, v)]
	if !ok {
		return store.Version{}, store.ErrNotFound
	}
	return row, nil
}
func (f *wVersions) Insert(_ context.Context, v store.Version) error {
	if f.insertErr != nil {
		return f.insertErr
	}
	if f.byKey == nil {
		f.byKey = map[string]store.Version{}
	}
	v.ID = uuid.New()
	v.PublishedAt = time.Unix(0, 0).UTC()
	f.byKey[wvkey(v.PackID, v.Version)] = v
	return nil
}
func (f *wVersions) ListForResolve(context.Context, uuid.UUID) ([]store.Version, error) {
	return nil, nil
}
func (f *wVersions) List(context.Context, uuid.UUID, store.PageParams, bool) ([]store.Version, error) {
	return nil, nil
}
func (f *wVersions) SetYanked(_ context.Context, _ uuid.UUID, yanked bool, reason *string) error {
	f.setYankCalled = true
	f.setYankValue = yanked
	f.setYankReason = reason
	return nil
}

// ---- wBlobs: registry.BlobRepo ----
type wBlobs struct{ upserts []store.Blob }

func (f *wBlobs) Get(context.Context, string) (store.Blob, error) {
	return store.Blob{}, store.ErrNotFound
}
func (f *wBlobs) Upsert(_ context.Context, b store.Blob) error {
	f.upserts = append(f.upserts, b)
	return nil
}

// ---- wBlobStore: blob.Store. puts counts REAL uploads (a deduped Put skips
// the object write, mirroring S3Store's internal head-then-put). ----
type wBlobStore struct {
	exists bool
	puts   int
}

func (f *wBlobStore) Put(_ context.Context, _ string, _ int64, r io.Reader) (blob.PutResult, error) {
	_, _ = io.Copy(io.Discard, r)
	if f.exists {
		return blob.PutResult{Deduped: true}, nil
	}
	f.puts++
	return blob.PutResult{Deduped: false}, nil
}
func (f *wBlobStore) Head(_ context.Context, _ string) (bool, error) { return f.exists, nil }
func (f *wBlobStore) PresignGet(context.Context, string, string, time.Duration) (string, error) {
	return "https://example/presigned", nil
}
func (f *wBlobStore) HealthCheck(context.Context) error { return nil }

// ---- wTx: registry.TxRunner over the same fakes ----
type wTx struct{ repos TxRepos }

func (f wTx) RunTx(ctx context.Context, fn func(context.Context, TxRepos) error) error {
	return fn(ctx, f.repos)
}

// ---- recMetrics: registry.Metrics recorder (proves the domain-metric seam fires) ----
type recMetrics struct {
	publish    []string
	resolve    []string
	download   []string
	validation []string
	dedup      int
	s3         map[string]int
}

func (m *recMetrics) ObservePublish(result string, _ time.Duration) {
	m.publish = append(m.publish, result)
}
func (m *recMetrics) IncResolve(result string)  { m.resolve = append(m.resolve, result) }
func (m *recMetrics) IncDownload(result string) { m.download = append(m.download, result) }
func (m *recMetrics) IncValidationFailure(r string) {
	m.validation = append(m.validation, r)
}
func (m *recMetrics) IncDedupHit() { m.dedup++ }
func (m *recMetrics) ObserveS3(op string, _ time.Duration) {
	if m.s3 == nil {
		m.s3 = map[string]int{}
	}
	m.s3[op]++
}

// ---- shared helpers ----
func pubCfg() Config {
	return Config{MaxUploadBytes: 10 << 20, MaxUncompressedBytes: 50 << 20, MaxTarballFiles: 2000, PresignTTL: 5 * time.Minute}
}

func pubPrincipal() auth.Principal {
	return auth.Principal{KeyID: "key_a1b2", OwnerID: uuid.New(), Scopes: []auth.Scope{auth.ScopePublisher}}
}

func newWriteService(cfg Config, packs *wPacks, vers *wVersions, blobs *wBlobs, bs *wBlobStore, m Metrics) *Service {
	return NewService(Deps{
		Cfg:      cfg,
		Packs:    packs,
		Versions: vers,
		Blobs:    blobs,
		Blob:     bs,
		Tx:       wTx{repos: TxRepos{Packs: packs, Versions: vers, Blobs: blobs}},
		Metrics:  m,
	})
}

func buildTarball(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func validTarball(t *testing.T) []byte {
	t.Helper()
	return buildTarball(t, map[string]string{
		"SKILL.md": "---\nname: web-scraper\ndescription: Scrape structured data from web pages.\n---\n# Web Scraper\n",
	})
}

func TestPublishForbiddenWithoutScope(t *testing.T) {
	s := newWriteService(pubCfg(), &wPacks{}, &wVersions{}, &wBlobs{}, &wBlobStore{}, nil)
	reader := auth.Principal{KeyID: "key_r", OwnerID: uuid.New(), Scopes: []auth.Scope{auth.ScopeReader}}
	_, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: reader, Body: bytes.NewReader(validTarball(t))})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeForbidden {
		t.Fatalf("want forbidden, got %v", err)
	}
}

func TestPublishInvalidVersion(t *testing.T) {
	s := newWriteService(pubCfg(), &wPacks{}, &wVersions{}, &wBlobs{}, &wBlobStore{}, nil)
	_, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "not-semver", Principal: pubPrincipal(), Body: bytes.NewReader(validTarball(t))})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeInvalidConstraint {
		t.Fatalf("want invalid_constraint, got %v", err)
	}
}

func TestPublishValidationFailure(t *testing.T) {
	bad := buildTarball(t, map[string]string{"README.md": "no skill here"})
	s := newWriteService(pubCfg(), &wPacks{}, &wVersions{}, &wBlobs{}, &wBlobStore{}, nil)
	_, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: pubPrincipal(), Body: bytes.NewReader(bad)})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeValidationFailed {
		t.Fatalf("want validation_failed, got %v", err)
	}
}

func TestPublishHappyPath(t *testing.T) {
	packs, vers, blobs, bs := &wPacks{}, &wVersions{}, &wBlobs{}, &wBlobStore{}
	s := newWriteService(pubCfg(), packs, vers, blobs, bs, nil)
	res, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.2.0", Principal: pubPrincipal(), Body: bytes.NewReader(validTarball(t))})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !res.Created || res.Version.Version != "1.2.0" || res.Version.Name != "web-scraper" {
		t.Fatalf("bad result: %+v", res)
	}
	if len(res.Version.Digest) < 8 || res.Version.Digest[:7] != "sha256:" {
		t.Fatalf("digest not set: %s", res.Version.Digest)
	}
	if bs.puts != 1 || len(blobs.upserts) != 1 {
		t.Fatalf("expected one blob put+upsert, got puts=%d upserts=%d", bs.puts, len(blobs.upserts))
	}
}

func TestPublishForbiddenWrongOwner(t *testing.T) {
	existing := store.Pack{ID: uuid.New(), Name: "web-scraper", OwnerID: uuid.New()}
	packs := &wPacks{byName: map[string]store.Pack{"web-scraper": existing}}
	s := newWriteService(pubCfg(), packs, &wVersions{}, &wBlobs{}, &wBlobStore{}, nil)
	_, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: pubPrincipal(), Body: bytes.NewReader(validTarball(t))})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeForbidden {
		t.Fatalf("want forbidden, got %v", err)
	}
}

func TestPublishDedupSkipsPut(t *testing.T) {
	bs := &wBlobStore{exists: true}
	s := newWriteService(pubCfg(), &wPacks{}, &wVersions{}, &wBlobs{}, bs, nil)
	_, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: pubPrincipal(), Body: bytes.NewReader(validTarball(t))})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if bs.puts != 0 {
		t.Fatalf("expected dedup skip (no real upload), got puts=%d", bs.puts)
	}
}

func TestPublishRecordsMetrics(t *testing.T) {
	rec := &recMetrics{}
	s := newWriteService(pubCfg(), &wPacks{}, &wVersions{}, &wBlobs{}, &wBlobStore{}, rec)
	if _, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: pubPrincipal(), Body: bytes.NewReader(validTarball(t))}); err != nil {
		t.Fatal(err)
	}
	if len(rec.publish) != 1 || rec.publish[0] != "success" {
		t.Fatalf("ObservePublish results = %v", rec.publish)
	}
	if rec.s3["put"] == 0 {
		t.Fatal("expected an S3 put observation")
	}
}

func TestPublishRecordsDedupMetric(t *testing.T) {
	rec := &recMetrics{}
	s := newWriteService(pubCfg(), &wPacks{}, &wVersions{}, &wBlobs{}, &wBlobStore{exists: true}, rec)
	if _, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: pubPrincipal(), Body: bytes.NewReader(validTarball(t))}); err != nil {
		t.Fatal(err)
	}
	if rec.dedup != 1 {
		t.Fatalf("expected one dedup hit, got %d", rec.dedup)
	}
}

func TestPublishIdempotentReplay(t *testing.T) {
	packs, vers, blobs, bs := &wPacks{}, &wVersions{}, &wBlobs{}, &wBlobStore{}
	s := newWriteService(pubCfg(), packs, vers, blobs, bs, nil)
	// One stable principal: a same-owner republish is the idempotent-replay path
	// (a different owner would be rejected by the ownership gate first).
	p := pubPrincipal()
	body := validTarball(t)
	first, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: p, Body: bytes.NewReader(body)})
	if err != nil || !first.Created {
		t.Fatalf("first publish: created=%v err=%v", first.Created, err)
	}
	second, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: p, Body: bytes.NewReader(body)})
	if err != nil {
		t.Fatalf("replay err: %v", err)
	}
	if second.Created {
		t.Fatal("expected idempotent replay (Created=false)")
	}
}

func TestPublishConflictDifferentBytes(t *testing.T) {
	packs, vers, blobs, bs := &wPacks{}, &wVersions{}, &wBlobs{}, &wBlobStore{}
	s := newWriteService(pubCfg(), packs, vers, blobs, bs, nil)
	// Same owner republishing DIFFERENT bytes to a pinned version → 409.
	p := pubPrincipal()
	if _, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: p, Body: bytes.NewReader(validTarball(t))}); err != nil {
		t.Fatal(err)
	}
	other := buildTarball(t, map[string]string{
		"SKILL.md":  "---\nname: web-scraper\ndescription: Scrape structured data from web pages.\n---\n",
		"extra.txt": "different",
	})
	_, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: p, Body: bytes.NewReader(other)})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeVersionConflict {
		t.Fatalf("want version_conflict, got %v", err)
	}
}

func TestPublishLostFirstPublishRaceOtherOwner(t *testing.T) {
	other := uuid.New()
	packs := &wPacks{createErr: store.ErrConflict}
	packs.onCreate = func() {
		packs.byName = map[string]store.Pack{"web-scraper": {ID: uuid.New(), Name: "web-scraper", OwnerID: other}}
	}
	s := newWriteService(pubCfg(), packs, &wVersions{}, &wBlobs{}, &wBlobStore{}, nil)
	_, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: pubPrincipal(), Body: bytes.NewReader(validTarball(t))})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeForbidden {
		t.Fatalf("want forbidden after lost race, got %v", err)
	}
}
