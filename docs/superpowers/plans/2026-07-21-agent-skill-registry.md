# agent-skill-registry Implementation Plan

> **For agentic workers:** Implement milestone-by-milestone. Each milestone builds on its own git worktree (`../asr-day-NN`) + feature branch by an opus implementer, checked by an opus validator before merge. Steps use `- [ ]` checkboxes. Use `subagent-driven-development` or `executing-plans`.

**Goal:** Ship a production-grade Go HTTP registry for versioned agent skill packs (publish / semver-resolve / presigned download) with Postgres + S3/MinIO, deep observability (metrics, traces, 3 SLIs with burn-rate alerts), and Kubernetes manifests — a first-public-Go portfolio piece where code quality is the deliverable.

**Architecture:** Three layers — `api -> registry -> {store, blob}` with consumer-defined interfaces and a pure `skillpack` validator. Uploads stream *through* the service (integrity gate: server computes sha256, validates the archive before any S3 write); downloads *redirect* to S3 via short-lived presigned URLs. Versions are immutable per `(pack, version)`; idempotency is by identity+digest.

**Tech Stack:** Go 1.26 · chi · pgx/v5 · aws-sdk-go-v2/s3 (MinIO local) · Masterminds/semver/v3 · golang-migrate · prometheus/client_golang · OpenTelemetry (OTLP → collector → Jaeger) · caarlos0/env/v11 · goccy/go-yaml · testcontainers-go + kin-openapi (test-only) · docker-compose + kustomize/kind · GitHub Actions.

**Build order & single-owner rule:** milestones are ordered so every identifier is created before it is consumed; each source file has exactly one creating milestone and is only *modified* thereafter.

---

## Build Order & File Ownership (anti-drift authority)

## Ownership map — every source file → sole creator + modifiers (anti-drift authority)

A file is CREATED by exactly one milestone; later milestones may only MODIFY it (anchored).

| File | Creator | Modifiers |
|---|---|---|
| go.mod / go.sum | 01 | 02,03,04,05,08,09,10 (add deps only; Day 09 adds chi + otelhttp) |
| Makefile | 01 | 10 |
| .golangci.yml | 01 | — |
| .github/workflows/ci.yaml | 01 | 10 |
| README.md | 01 | 10 |
| docker-compose.yaml | 01 | 10 |
| internal/config/config.go | 01 | — |
| cmd/registry/main.go | 01 | 02 (migrate case), 07 (keys case), 09 (serve→runServe) |
| cmd/registry/logging.go | 01 | — |
| cmd/registry/serve.go | 01 | 09 (minimal admin-only → full dual-listener composition) |
| internal/store/store.go (DB, Queryer, ErrNotFound, ErrConflict, mapErr) | 02 | — |
| internal/store/pagination.go | 02 | — |
| internal/store/migrate.go + migrations/*.sql | 02 | — |
| internal/store/owners.go / apikeys.go / packs.go / blobs.go / versions.go | 02 | — |
| internal/store/tx.go (RunTx, TxRepos) | 02 | — |
| cmd/registry/migrate.go | 02 | — |
| internal/blob/blob.go / s3.go | 03 | — |
| internal/skillpack/skillpack.go / validate.go | 04 | — |
| internal/auth/auth.go / authenticator.go | 05 | — |
| internal/registry/interfaces.go (repo ifaces, TxRunner, TxRepos, Config) | 06 | — |
| internal/registry/metrics.go (Metrics iface, nopMetrics) | 06 | — |
| internal/registry/service.go (Service, Deps, NewService, VersionView, downloadURL, view) | 06 | — |
| internal/registry/tx.go (storeTxRunner, NewTxRunner) | 06 | — |
| internal/registry/errors.go (Code, Error, HTTPStatus, constructors) | 06 | — |
| internal/registry/resolve.go (resolveConstraint, pickLatest, Resolve, ResolveRequest/Result) | 06 | — |
| internal/registry/reads.go (GetVersion, GetPack, GetDownload, ListPacks, ListVersions + req/result + PackView + DownloadResult + latestFor) | 06 | — |
| internal/registry/spool.go | 07 | — |
| internal/registry/publish.go (Publish, PublishRequest, PublishResult) | 07 | — |
| internal/registry/yank.go (Yank, YankRequest) | 07 | — |
| internal/registry/createkey.go (CreateKey, CreateKeyRequest/Result) | 07 | — |
| internal/registry/bootstrap.go (Bootstrap) | 07 | — |
| cmd/registry/wire.go (openStore, newService glue) | 07 | 09 (pass real blob + metrics + build Authenticator) |
| cmd/registry/keys.go (keys create) | 07 | — |
| internal/observability/metrics.go (Metrics, NewMetrics, HTTPMiddleware, SetBuildInfo, pool collector) | 08 | — |
| internal/observability/health.go (Health, HandleHealthz, HandleReadyz, poller) | 08 | — |
| internal/observability/admin.go (AdminHandler) | 08 | — |
| internal/observability/trace.go (NewTracerProvider) | 08 | — |
| internal/observability/logging.go (correlation slog handler) | 08 | — |
| internal/api/handlers.go (Handlers, NewHandlers) | 09 | — |
| internal/api/problem.go (Problem, writeProblem, writeJSON, titleFor, mapError, requestIDFrom) | 09 | — |
| internal/api/middleware.go (RequestID, Authenticate, RequireScope, WithTimeout, Recoverer) | 09 | — |
| internal/api/publish.go (HandlePublish) | 09 | — |
| internal/api/reads.go (HandleListPacks/GetPack/ListVersions/GetVersion) | 09 | — |
| internal/api/resolve_download.go (HandleResolve, HandleDownload) | 09 | — |
| internal/api/yank.go (HandleYank) | 09 | — |
| internal/api/keys.go (HandleCreateKey) | 09 | — |
| internal/api/openapi.go (HandleOpenAPI, embed) + internal/api/openapi.yaml | 09 | — |
| internal/api/router.go (NewRouter) | 09 | — |
| Dockerfile / .dockerignore / CLAUDE.md / CHANGELOG.md | 10 | — |
| docs/** (architecture, SLO, demo, adr) | 10 | — |
| deploy/** (k8s, prometheus, grafana) | 10 | — |
| scripts/demo.sh / examples/web-scraper/** | 10 | — |
| test/integration/** / test/openapi/** | 10 | — |

**Package co-ownership (allowed; enforced at file granularity):** `internal/registry` files split 06 (core+reads) / 07 (writes); `cmd/registry` files split 01/02/07/09; `internal/observability` all 08. No file appears under two creators.

---

## Type Registry (every exported identifier — the naming authority)

## Exhaustive type registry — exported identifiers, exact signatures, declaring file + milestone

No consuming milestone may reference an identifier not listed here. Row types are plain data structs; `internal/registry`, `internal/auth`, and `internal/observability` MAY import `internal/store` for these data types (allowed layer direction; no pgx/AWS types leak).

### internal/config — config.go (Day 01)
```go
type Config struct { /* verbatim contracts §2.1: APIAddr, AdminAddr, DatabaseURL, S3Endpoint, S3Bucket, S3Region, S3AccessKeyID, S3SecretAccessKey, OTELExporterOTLPEndpoint, LogLevel, MaxUploadBytes, MaxUncompressedBytes, MaxTarballFiles, PresignTTL, RequestTimeout, UploadTimeout, ShutdownTimeout, AnonReadEnabled, AdminKeyBootstrap */ }
func Load() (Config, error)
func (c Config) Validate() error
```

### internal/store (Day 02)
```go
// store.go
type Queryer interface { /* pgx Exec/Query/QueryRow subset; satisfied by *pgxpool.Pool and pgx.Tx */ }
type DB struct { Pool *pgxpool.Pool }
func Open(ctx context.Context, databaseURL string) (*DB, error)
func (db *DB) Close()
func (db *DB) Ping(ctx context.Context) error
var ErrNotFound = errors.New("store: not found")
var ErrConflict = errors.New("store: conflict")
// mapErr(err) error  — unexported: pgx.ErrNoRows→ErrNotFound, SQLSTATE 23505→ErrConflict

// pagination.go
type PageParams struct { Limit int; Cursor string }
func EncodeCursor(sortKey string, id uuid.UUID) string
func DecodeCursor(cursor string) (sortKey string, id uuid.UUID, err error)
// clampLimit(n int) int — unexported (default 50, max 100)

// migrate.go
func MigrateUp(ctx context.Context, databaseURL string) error
func MigrateDown(ctx context.Context, databaseURL string) error

// row types
type Owner struct { ID uuid.UUID; Name string; CreatedAt time.Time }
type APIKey struct { ID string; OwnerID uuid.UUID; KeyHash []byte; Name string; Scopes []string; CreatedAt time.Time; LastUsedAt *time.Time; RevokedAt *time.Time }
type Pack struct { ID uuid.UUID; Name, Description string; OwnerID uuid.UUID; CreatedAt, UpdatedAt time.Time }
type Blob struct { Digest string; SizeBytes int64; S3Key string; CreatedAt time.Time }
type Version struct { ID uuid.UUID; PackID uuid.UUID; Version string; Major, Minor, Patch int; Prerelease string; IsPrerelease bool; BlobDigest string; SizeBytes int64; Manifest, Files []byte; Yanked bool; YankedReason *string; PublishedBy string; PublishedAt time.Time }

// repos — FREE constructors (SOLE shape; no DB accessors)
type OwnerRepo struct{ /* q Queryer */ }
func NewOwnerRepo(q Queryer) *OwnerRepo
func (r *OwnerRepo) Create(ctx context.Context, name string) (Owner, error)
func (r *OwnerRepo) GetByID(ctx context.Context, id uuid.UUID) (Owner, error)
func (r *OwnerRepo) GetByName(ctx context.Context, name string) (Owner, error)
type APIKeyRepo struct{}
func NewAPIKeyRepo(q Queryer) *APIKeyRepo
func (r *APIKeyRepo) Create(ctx context.Context, k APIKey) error
func (r *APIKeyRepo) GetByID(ctx context.Context, id string) (APIKey, error)
func (r *APIKeyRepo) TouchLastUsed(ctx context.Context, id string, at time.Time) error
func (r *APIKeyRepo) Revoke(ctx context.Context, id string, at time.Time) error
type PackRepo struct{}
func NewPackRepo(q Queryer) *PackRepo
func (r *PackRepo) GetByName(ctx context.Context, name string) (Pack, error)
func (r *PackRepo) Create(ctx context.Context, name, description string, ownerID uuid.UUID) (Pack, error)
func (r *PackRepo) UpdateDescription(ctx context.Context, id uuid.UUID, description string) error
func (r *PackRepo) List(ctx context.Context, p PageParams, q string) ([]Pack, error)
type BlobRepo struct{}
func NewBlobRepo(q Queryer) *BlobRepo
func (r *BlobRepo) Get(ctx context.Context, digest string) (Blob, error)
func (r *BlobRepo) Upsert(ctx context.Context, b Blob) error
type VersionRepo struct{}
func NewVersionRepo(q Queryer) *VersionRepo
func (r *VersionRepo) GetByVersion(ctx context.Context, packID uuid.UUID, version string) (Version, error)
func (r *VersionRepo) Insert(ctx context.Context, v Version) error
func (r *VersionRepo) ListForResolve(ctx context.Context, packID uuid.UUID) ([]Version, error)
func (r *VersionRepo) List(ctx context.Context, packID uuid.UUID, p PageParams, includeYanked bool) ([]Version, error)
func (r *VersionRepo) SetYanked(ctx context.Context, id uuid.UUID, yanked bool, reason *string) error

// tx.go
type TxRepos struct { Owners *OwnerRepo; Keys *APIKeyRepo; Packs *PackRepo; Blobs *BlobRepo; Versions *VersionRepo }
func (db *DB) RunTx(ctx context.Context, fn func(context.Context, TxRepos) error) error
```

### internal/blob (Day 03)
```go
type PutResult struct { Key string; Deduped bool }
type Store interface {
    Put(ctx context.Context, digest string, size int64, r io.Reader) (PutResult, error)
    Head(ctx context.Context, digest string) (exists bool, err error)
    PresignGet(ctx context.Context, digest, filename string, ttl time.Duration) (string, error)
    HealthCheck(ctx context.Context) error
}
func Key(digest string) string
type S3Store struct{}
func NewS3Store(ctx context.Context, cfg config.Config) (*S3Store, error)
// (*S3Store) implements Store.
```

### internal/skillpack (Day 04)
```go
type Manifest struct { Name, Description string; Version, License string; Keywords []string /* json+yaml tags per contracts §2.6 */ }
type ValidateResult struct { Manifest Manifest; Files []string; Warnings []string }
type Limits struct { MaxUncompressedBytes int64; MaxTarballFiles int }
type FieldError struct { Field string `json:"field"`; Reason string `json:"reason"` }
type ValidationError struct { Errors []FieldError }
func (e *ValidationError) Error() string
func Validate(r io.Reader, packName, expectedVersion string, limits Limits) (ValidateResult, error)
// Reason token constants (path_traversal, too_large, too_many_files, missing_skill_md, bad_frontmatter, not_gzip, symlink) exported for metric mapping.
```

### internal/auth (Day 05)
```go
type Scope string
const ( ScopeReader Scope = "reader"; ScopePublisher Scope = "publisher"; ScopeAdmin Scope = "admin" )
type Principal struct { KeyID string; OwnerID uuid.UUID; Scopes []Scope }
func (p Principal) Has(s Scope) bool
func (p Principal) OwnsOrAdmin(packOwnerID uuid.UUID) bool
type ParsedKey struct { ID, Secret string }
func ParseKey(bearer string) (ParsedKey, error)
func HashSecret(secret string) []byte
func VerifyHash(stored, computed []byte) bool
func GenerateKey() (plaintext, id string, hash []byte, err error)
// KeyStore is auth's OWN consumer seam (not registry's), so auth precedes registry.
type KeyStore interface {
    GetByID(ctx context.Context, id string) (store.APIKey, error)
    TouchLastUsed(ctx context.Context, id string, at time.Time) error
}
type Authenticator struct{ /* keys KeyStore */ }
func NewAuthenticator(keys KeyStore) *Authenticator
func (a *Authenticator) Authenticate(ctx context.Context, bearer string) (Principal, error) // opens "auth.verify" span
var ( ErrMalformedKey; ErrRevokedKey; ErrUnknownKey error )
```

### internal/registry — CORE (Day 06)
```go
// interfaces.go
type Config struct { MaxUploadBytes, MaxUncompressedBytes int64; MaxTarballFiles int; PresignTTL time.Duration }
type OwnerRepo interface { Create(ctx, name string)(store.Owner,error); GetByID(ctx, uuid.UUID)(store.Owner,error); GetByName(ctx, string)(store.Owner,error) }
type APIKeyRepo interface { Create(ctx, store.APIKey)error; GetByID(ctx, string)(store.APIKey,error); TouchLastUsed(ctx, string, time.Time)error; Revoke(ctx, string, time.Time)error }
type PackRepo interface { GetByName(ctx, string)(store.Pack,error); Create(ctx, name,description string, ownerID uuid.UUID)(store.Pack,error); UpdateDescription(ctx, uuid.UUID, string)error; List(ctx, store.PageParams, string)([]store.Pack,error) }
type BlobRepo interface { Get(ctx, string)(store.Blob,error); Upsert(ctx, store.Blob)error }
type VersionRepo interface { GetByVersion(ctx, uuid.UUID, string)(store.Version,error); Insert(ctx, store.Version)error; ListForResolve(ctx, uuid.UUID)([]store.Version,error); List(ctx, uuid.UUID, store.PageParams, bool)([]store.Version,error); SetYanked(ctx, uuid.UUID, bool, *string)error }
type TxRepos struct { Owners OwnerRepo; Keys APIKeyRepo; Packs PackRepo; Blobs BlobRepo; Versions VersionRepo }
type TxRunner interface { RunTx(ctx context.Context, fn func(context.Context, TxRepos) error) error }

// metrics.go — the domain-metric seam (default no-op; observability injects the Prom impl)
type Metrics interface {
    ObservePublish(result string, dur time.Duration) // success|conflict|invalid|error
    IncResolve(result string)                        // hit|no_match|pack_not_found
    IncDownload(result string)                       // redirect|not_found|yanked
    IncValidationFailure(reason string)              // skillpack reason tokens
    IncDedupHit()
    ObserveS3(op string, dur time.Duration)          // put|head|presign
}
type nopMetrics struct{} // implements Metrics; used when Deps.Metrics == nil

// tx.go
func NewTxRunner(db *store.DB) TxRunner // storeTxRunner adapts store.DB.RunTx→registry.TxRepos

// service.go
type Deps struct { Cfg Config; Packs PackRepo; Versions VersionRepo; Blobs BlobRepo; Owners OwnerRepo; Keys APIKeyRepo; Blob blob.Store; Tx TxRunner; Metrics Metrics }
type Service struct { /* packs, versions, blobs, owners, keys, blob, tx, metrics, cfg — full field set declared here */ }
func NewService(d Deps) *Service // nil Metrics → nopMetrics
type VersionView struct { Name, Version, Digest string; SizeBytes int64; Manifest skillpack.Manifest; Files []string; Yanked bool; YankedReason string `json:",omitempty"`; PublishedAt time.Time; PublishedBy, DownloadURL string /* json tags per contracts §2.4 */ }
func (s *Service) view(name string, v store.Version) VersionView   // unexported
// downloadURL(name, version string) string — unexported

// errors.go
type Code string
const ( CodePackNotFound, CodeVersionNotFound, CodeNoMatchingVersion, CodeVersionConflict, CodeValidationFailed, CodeInvalidConstraint, CodePayloadTooLarge, CodeUnauthorized, CodeForbidden, CodeInternal Code = ... )
type Error struct { Code Code; Detail string; Fields []skillpack.FieldError; Err error }
func (e *Error) Error() string
func (e *Error) Unwrap() error
func (c Code) HTTPStatus() int
func NotFoundPack(name string) *Error
func NotFoundVersion(name, version string) *Error
func NoMatch(name, constraint string) *Error
func Conflict(name, version string) *Error
func Invalid(constraint string) *Error
func Unauthorized(detail string) *Error
func Forbidden(detail string) *Error
func Validation(fields []skillpack.FieldError) *Error
func Internal(err error) *Error

// resolve.go
type ResolveRequest struct { Name, Constraint string }
type ResolveResult struct { Constraint, Resolved, Digest, DownloadURL string `json:...` }
func (s *Service) Resolve(ctx context.Context, req ResolveRequest) (ResolveResult, error) // IncResolve + span

// reads.go
func (s *Service) GetVersion(ctx context.Context, name, version string) (VersionView, error)
type DownloadResult struct { URL string; Yanked bool; YankReason string }
func (s *Service) GetDownload(ctx context.Context, name, version string) (DownloadResult, error) // IncDownload + span
type PackView struct { Name, Description string; LatestVersion *string; CreatedAt time.Time `json:...` }
func (s *Service) GetPack(ctx context.Context, name string) (PackView, error)
type ListPacksRequest struct { Limit int; Cursor, Query string }
type ListPacksResult struct { Items []PackView; NextCursor *string `json:...` }
func (s *Service) ListPacks(ctx context.Context, req ListPacksRequest) (ListPacksResult, error)
type ListVersionsRequest struct { Name string; Limit int; Cursor string; IncludeYanked bool }
type ListVersionsResult struct { Items []VersionView; NextCursor *string `json:...` }
func (s *Service) ListVersions(ctx context.Context, req ListVersionsRequest) (ListVersionsResult, error)
```

### internal/registry — WRITES (Day 07, new files, no core redeclaration)
```go
// publish.go
type PublishRequest struct { Name, Version string; Principal auth.Principal; ClientSHA string; Body io.Reader }
type PublishResult struct { Version VersionView; Created bool }
func (s *Service) Publish(ctx context.Context, req PublishRequest) (PublishResult, error) // ObservePublish/IncDedupHit/IncValidationFailure/ObserveS3 + span

// yank.go
type YankRequest struct { Name, Version string; Yanked bool; Reason string; Principal auth.Principal }
func (s *Service) Yank(ctx context.Context, req YankRequest) (VersionView, error) // span

// createkey.go
type CreateKeyRequest struct { OwnerName, Name string; Scopes []auth.Scope }
type CreateKeyResult struct { Plaintext, KeyID string; Scopes []auth.Scope }
func (s *Service) CreateKey(ctx context.Context, req CreateKeyRequest) (CreateKeyResult, error)

// bootstrap.go
func Bootstrap(ctx context.Context, owners OwnerRepo, keys APIKeyRepo, tx TxRunner, adminKey string) error // no-op if adminKey==""

// spool.go — spoolAndHash(...) unexported
```

### internal/observability (Day 08)
```go
// metrics.go — method set structurally satisfies registry.Metrics (injected at boot; no import of registry)
type Metrics struct{}
func NewMetrics(reg *prometheus.Registry) *Metrics
func (m *Metrics) ObservePublish(result string, dur time.Duration)
func (m *Metrics) IncResolve(result string)
func (m *Metrics) IncDownload(result string)
func (m *Metrics) IncValidationFailure(reason string)
func (m *Metrics) IncDedupHit()
func (m *Metrics) ObserveS3(op string, dur time.Duration)
func (m *Metrics) HTTPMiddleware(next http.Handler) http.Handler // http_requests_total/duration/in_flight/http_upload_bytes; templated chi route
func (m *Metrics) SetBuildInfo(version, commit, goVersion string)
func NewPoolCollector(pool *pgxpool.Pool) prometheus.Collector

// health.go
type Health struct{}
func NewHealth(db *store.DB, bs blob.Store) *Health
func (h *Health) HandleHealthz(w http.ResponseWriter, r *http.Request) // process-only 200
func (h *Health) HandleReadyz(w http.ResponseWriter, r *http.Request)  // 250ms DB ping + cached blob head + drain
func (h *Health) Poll(ctx context.Context, interval time.Duration)      // readiness poller → registry_ready gauge
func (h *Health) SetDraining(v bool)

// admin.go
func AdminHandler(reg *prometheus.Registry, h *Health) http.Handler // /metrics, /healthz, /readyz

// trace.go
func NewTracerProvider(ctx context.Context, cfg config.Config) (*sdktrace.TracerProvider, error)

// logging.go
func NewCorrelationHandler(base slog.Handler) slog.Handler // injects trace_id/request_id
```

### internal/api (Day 09) — sole declarations (ends the triple build)
```go
// handlers.go
type Handlers struct { /* svc *registry.Service; auth *auth.Authenticator; cfg config.Config; openapi []byte */ }
func NewHandlers(svc *registry.Service, authr *auth.Authenticator, cfg config.Config, openapi []byte) *Handlers
func (h *Handlers) HandlePublish(w http.ResponseWriter, r *http.Request)      // MaxBytesReader(cfg.MaxUploadBytes); 201/200 + Location + ETag
func (h *Handlers) HandleListPacks(w, r)
func (h *Handlers) HandleGetPack(w, r)
func (h *Handlers) HandleListVersions(w, r)
func (h *Handlers) HandleGetVersion(w, r)
func (h *Handlers) HandleResolve(w, r)
func (h *Handlers) HandleDownload(w, r)   // 302 + Cache-Control: no-store; yanked → Warning: 299
func (h *Handlers) HandleYank(w, r)
func (h *Handlers) HandleCreateKey(w, r)
func (h *Handlers) HandleOpenAPI(w, r)    // serves embedded api/openapi.yaml

// problem.go
type Problem struct { Type, Title string; Status int; Detail, RequestID string; Errors []skillpack.FieldError /* json+omitempty per contracts §2.7 */ }
func writeProblem(w http.ResponseWriter, r *http.Request, err error) // maps *registry.Error via Code.HTTPStatus
func writeJSON(w http.ResponseWriter, status int, v any)
// titleFor(Code) string; mapError(error) *registry.Error; requestIDFrom(context.Context) string — unexported

// middleware.go
func RequestID(next http.Handler) http.Handler
func (h *Handlers) Authenticate(next http.Handler) http.Handler   // Authorization never logged
func (h *Handlers) RequireScope(s auth.Scope) func(http.Handler) http.Handler
func WithTimeout(d time.Duration) func(http.Handler) http.Handler // REQUEST_TIMEOUT default; UPLOAD_TIMEOUT on publish
func Recoverer(next http.Handler) http.Handler

// router.go — httpMetrics passed in to keep api decoupled from observability
func NewRouter(h *Handlers, cfg config.Config, httpMetrics func(http.Handler) http.Handler) http.Handler
```

### cmd/registry (composition root)
```go
// wire.go (Day 07; extended Day 09)
func openStore(ctx context.Context, cfg config.Config) (*store.DB, error)
func newService(db *store.DB, bs blob.Store, m registry.Metrics, cfg config.Config) *registry.Service
// serve.go runServe (Day 09): config→logger→NewTracerProvider→openStore→NewS3Store→NewMetrics→newService→NewAuthenticator→registry.Bootstrap→NewRouter(+otelhttp)→dual listeners(AdminHandler + Health.Poll)→graceful drain.
```

---

## Issue Resolutions (how this plan fixes the review's blocking findings)

**Issue 1 — Repo-constructor naming drift:** Resolved by fixing ONE shape in Day 02: free constructors `store.NewOwnerRepo/NewAPIKeyRepo/NewPackRepo/NewBlobRepo/NewVersionRepo(q store.Queryer)`. The DB-accessor alternative is deleted from the plan. Every downstream caller (cmd/registry/wire.go in Day 07, serve in Day 09, integration harnesses) uses these. Owner: Day 02 (store.go + per-repo files).

**Issue 2 — No task assembles `registry serve`:** Resolved by the explicit serve-bootstrap task in Day 09, which modifies cmd/registry/serve.go from the Day-01 admin-only stub into the full composition: config+logger+tracerprovider, store, blob, observability.Metrics, registry.Service (metrics injected), auth.Authenticator, registry.Bootstrap call, NewRouter mounted with the metrics HTTPMiddleware + otelhttp root span, dual :8080/:9090 listeners (admin = observability.AdminHandler + Health.Poll readiness poller), and graceful drain. A serve_http_integration_test.go smoke-tests it. Owner: Day 09.

**Issue 3 — Domain metrics never wired:** Resolved by defining the `registry.Metrics` seam (interface + nopMetrics default) in Day 06 and placing the CALL SITES in the domain methods themselves: IncResolve/IncDownload/IncValidationFailure in Day 06 resolve/reads; ObservePublish/IncDedupHit/ObserveS3/IncValidationFailure in Day 07 publish/yank. observability.Metrics (Day 08) structurally satisfies the interface; Day 09 serve injects it via NewService(Deps{Metrics: ...}) and mounts observability HTTPMiddleware on the business router. Series are non-zero in production. Owners: interface Day 06, calls Day 06/07, impl Day 08, injection Day 09.

**Issue 4 & GAP §1.10 — OpenAPI contract missing:** Resolved by Day 09 authoring the FULL internal/api/openapi.yaml (all 10 routes + RFC 9457 Problem schema), HandleOpenAPI, and the `GET /v1/openapi.yaml` route; and Day 10 adding vacuum OpenAPI lint + kin-openapi response-schema contract tests (test/openapi/openapi_contract_test.go) to CI. Owners: served contract Day 09; lint + contract tests Day 10.

**Issue 5 & GAP — Per-route context-timeout middleware:** Resolved by api.WithTimeout(d) in Day 09 middleware.go, mounted with cfg.RequestTimeout by default and cfg.UploadTimeout on the publish route, replacing any global WriteTimeout. Owner: Day 09.

**Issue 6 & GAP — registry.Bootstrap never invoked:** Resolved by the Day 09 serve-bootstrap calling registry.Bootstrap(ctx, owners, keys, tx, cfg.AdminKeyBootstrap) during runServe, before listeners come up. Day 07 owns the domain Bootstrap; no `// TODO(serve)` marker survives. Owner of call: Day 09.

**Issue 7 & GAP — Coverage gate:** Resolved by Day 10 adding a ~70% coverage gate on internal/registry, internal/skillpack, internal/api to ci.yaml (with a Makefile coverage target). Owner: Day 10.

**Issue 8 & 13 — Duplicate registry declarations:** Resolved by single-ownership: interfaces.go, service.go (Service+Deps+NewService+VersionView+downloadURL+view), errors.go (Code/Error/HTTPStatus/all constructors), metrics.go, tx.go are ALL created once in Day 06. Day 07 adds ONLY new files (publish/yank/createkey/bootstrap/spool) with methods on the already-declared Service and no re-declaration of the struct, interfaces, error model, VersionView, or downloadURL. The full Service field set + Deps are declared in Day 06 precisely so Day 07 needs no struct edit.

**Issue 9 — Ordering inversion (auth after consumers):** Resolved by moving auth to Day 05, before every consumer. Yank moves to Day 07 (its true home); nothing in Day 05/06 calls Yank. Dependency chain is now auth(05) → registry-core+reads(06) → registry-writes(07) → observability(08) → api+serve(09).

**Issue 10 — api-layer triple build:** Resolved by making Day 09 the SOLE owner of internal/api. Handlers, NewHandlers, NewRouter, Problem/writeProblem/titleFor, and the request-id/auth/timeout middleware each have exactly one declaration with one signature. The Day 04/05/06 api fragments are consolidated into Day 09 files (see prior_content_pointers).

**Issue 11 — Store constructor drift (blocking):** Same fix as Issue 1 — free constructors are the single exported shape, defined in Day 02; no accessor variant exists anywhere in the plan.

**Issue 12 & GAP — Undeclared request/result types:** Resolved by declaring ResolveRequest/Result, DownloadResult, ListPacksRequest/Result, PackView, ListVersionsRequest/Result in Day 06 (resolve.go/reads.go) and PublishRequest/Result, YankRequest, CreateKeyRequest/Result in Day 07. All are in the type registry with exact signatures; no milestone assumes a prior one silently built them.

**Issue 13 (downloadURL/VersionView/error-model) — Duplicate domain declarations:** downloadURL and VersionView are declared once in Day 06 service.go; the error model once in Day 06 errors.go. Day 07 references them. See Issue 8.

**Issue 14 & GAP — Branch/worktree name drift:** Branches realigned to day-NN slugs: 01-skeleton, 02-store-migrations, 03-blob-s3, 04-skillpack, 05-auth match contracts §7 verbatim. One deliberate documented change: Day 06/07 split the registry into core+reads / writes (feat/day-06-registry-core-reads, feat/day-07-registry-publish), and Days 08/09 SWAP contracts §7's api/observability order (08-observability, 09-api-http) because the serve-bootstrap needs observability's admin handler, health, tracer provider and metrics middleware. Day 10 stays deploy-docs. The swap is required for dependency-correctness and is noted in each milestone.

**Issue 15 & GAP — Missing api/openapi.yaml + HandleOpenAPI:** Same as Issue 4 — authored and served in Day 09; verified/linted in Day 10.

**GAP — auth.verify span:** Resolved by opening the auth.verify child span inside auth.Authenticator.Authenticate (Day 05) via the OTel global tracer (no-op until the provider is set by Day 09 serve). Owner: Day 05.

**GAP — docs/demo.md + repo-root CLAUDE.md:** Resolved by Day 10, which owns docs/demo.md (alongside scripts/demo.sh) and the repo-root CLAUDE.md. Owner: Day 10.

**GAP — registry.Bootstrap called at boot:** See Issue 6 (Day 09 serve).

**GAP — domain-metric seam invocation + HTTPMiddleware mount:** See Issue 3 (calls Day 06/07, middleware mount Day 09).

---

## Milestone: Day 01 — Skeleton, config & CI spine

**Worktree/branch setup:** `git worktree add ../asr-day-01 -b feat/day-01-skeleton` off `main`; do all work in `../asr-day-01`. Every commit must be `golangci-lint run ./...` clean; the milestone is done only when `go build ./...`, `go vet ./...`, `golangci-lint run ./...`, and `go test -race ./...` all pass green.

**Preconditions (already merged):** None — this is the first milestone. It consumes no identifiers from any earlier milestone. Every identifier declared here (`config.Config`, `config.Load`, `config.Config.Validate`, `parseLevel`, `newLogger`, `adminMux`, `serve`, `run`) is created and owned by Day 01. Module path is `github.com/Jpgomesf/agent-skill-registry`, Go 1.26.

**Ownership note (for the validator):** Day 01 creates `go.mod`, `go.sum`, `Makefile`, `.golangci.yml`, `.github/workflows/ci.yaml`, `README.md`, `docker-compose.yaml`, `internal/config/config.go`, `cmd/registry/main.go`, `cmd/registry/serve.go`, `cmd/registry/logging.go` (plus their `_test.go` peers). Downstream milestones only MODIFY these: `cmd/registry/main.go` gains a `migrate` case (Day 02) and a `keys` case (Day 07); `cmd/registry/serve.go`'s `serve` runner is renamed to `runServe` and grown into the full dual-listener composition (Day 09). Day 01 leaves `serve` named `serve` and admin-only. `.gitignore` is not claimed by any milestone; Day 01 creates it as a standard bootstrap file (the module is initialized off an empty `main`, so no prior `.gitignore` exists — this is a Create, not a Modify).

---

### Task 1.1 — Bootstrap module + lint/build tooling

**Files:**
- Create: `go.mod`
- Create: `.gitignore`
- Create: `.golangci.yml`
- Create: `Makefile`

- [ ] **Step 1: Initialize the Go module**

Run:
```bash
go mod init github.com/Jpgomesf/agent-skill-registry
go mod edit -go=1.26
```
Expected: `go.mod` created containing `module github.com/Jpgomesf/agent-skill-registry` and `go 1.26`.

- [ ] **Step 2: Write `.gitignore`** (fresh module — no prior `.gitignore` on `main`)

`.gitignore`:
```gitignore
/bin/
*.out
*.test
coverage.*
/vendor/
.DS_Store
```

- [ ] **Step 3: Write `.golangci.yml`** (golangci-lint v2 config format — the installed version is 2.x)

`.golangci.yml`:
```yaml
version: "2"
run:
  timeout: 5m
linters:
  enable:
    - bodyclose
    - errorlint
    - gocritic
    - misspell
    - revive
    - unconvert
    - unparam
  settings:
    revive:
      rules:
        - name: exported
          disabled: false
formatters:
  enable:
    - gofmt
    - goimports
  settings:
    goimports:
      local-prefixes:
        - github.com/Jpgomesf/agent-skill-registry
```

- [ ] **Step 4: Write `Makefile`** (tabs, not spaces, for recipe lines)

`Makefile`:
```makefile
.PHONY: build test lint vet tidy vulncheck ci

build:
	go build ./...

test:
	go test -race ./...

vet:
	go vet ./...

lint:
	golangci-lint run ./...

tidy:
	go mod tidy

vulncheck:
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

ci: lint vet build test vulncheck
```

- [ ] **Step 5: Verify the lint config parses** (no Go packages yet, so only the config/tools are checked)

Run: `golangci-lint config verify`
Expected: no error (config is valid). If `config verify` is unavailable on the installed version, run `golangci-lint run ./... ; echo done` — it prints `done` because there are no packages to lint yet.

- [ ] **Step 6: Commit**

```bash
git add go.mod .gitignore .golangci.yml Makefile
git commit -m "chore: bootstrap go module, golangci-lint, makefile"
```

---

### Task 1.2 — `config.Config` struct + `Load()`

**Files:**
- Create: `internal/config/config.go`
- Test: `internal/config/config_test.go`
- Modify: `go.mod` / `go.sum` (add `caarlos0/env/v11` dep only, via `go get`)

- [ ] **Step 1: Write the failing test** (`Load` reads env, applies defaults, honors overrides, fails on missing required)

`internal/config/config_test.go`:
```go
package config

import (
	"testing"
	"time"
)

func TestLoad_DefaultsAndOverrides(t *testing.T) {
	// Required vars must be set or Load fails.
	t.Setenv("DATABASE_URL", "postgres://localhost:5432/registry")
	t.Setenv("S3_BUCKET", "skills")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.APIAddr != ":8080" {
		t.Errorf("APIAddr default = %q, want :8080", cfg.APIAddr)
	}
	if cfg.AdminAddr != ":9090" {
		t.Errorf("AdminAddr default = %q, want :9090", cfg.AdminAddr)
	}
	if cfg.DatabaseURL != "postgres://localhost:5432/registry" {
		t.Errorf("DatabaseURL = %q", cfg.DatabaseURL)
	}
	if cfg.S3Region != "us-east-1" {
		t.Errorf("S3Region default = %q, want us-east-1", cfg.S3Region)
	}
	if cfg.MaxUploadBytes != 10485760 {
		t.Errorf("MaxUploadBytes default = %d, want 10485760", cfg.MaxUploadBytes)
	}
	if cfg.MaxUncompressedBytes != 52428800 {
		t.Errorf("MaxUncompressedBytes default = %d, want 52428800", cfg.MaxUncompressedBytes)
	}
	if cfg.MaxTarballFiles != 2000 {
		t.Errorf("MaxTarballFiles default = %d, want 2000", cfg.MaxTarballFiles)
	}
	if cfg.PresignTTL != 5*time.Minute {
		t.Errorf("PresignTTL default = %s, want 5m", cfg.PresignTTL)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel default = %q, want info", cfg.LogLevel)
	}
	if cfg.AnonReadEnabled {
		t.Errorf("AnonReadEnabled default = true, want false")
	}
}

func TestLoad_MissingRequired(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("S3_BUCKET", "")
	if _, err := Load(); err == nil {
		t.Fatal("Load() with no DATABASE_URL/S3_BUCKET = nil error, want error")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/config/ -run TestLoad -v`
Expected: FAIL — build error `undefined: Load` (package `config` has no source file yet).

- [ ] **Step 3: Add the `caarlos0/env` dependency**

Run:
```bash
go get github.com/caarlos0/env/v11@latest
```
Expected: `go.mod`/`go.sum` updated with `github.com/caarlos0/env/v11`.

- [ ] **Step 4: Write minimal implementation** (struct verbatim from contracts §2.1 + `Load`; `Validate` is a stub returning nil until Task 1.3)

`internal/config/config.go`:
```go
package config

import (
	"fmt"
	"time"

	"github.com/caarlos0/env/v11"
)

// Config is the fully-parsed, validated 12-factor configuration. Field tags are
// the single authority for env-var names and defaults.
type Config struct {
	APIAddr   string `env:"API_ADDR"   envDefault:":8080"`
	AdminAddr string `env:"ADMIN_ADDR" envDefault:":9090"`

	DatabaseURL string `env:"DATABASE_URL,required"`

	S3Endpoint        string `env:"S3_ENDPOINT"`
	S3Bucket          string `env:"S3_BUCKET,required"`
	S3Region          string `env:"S3_REGION" envDefault:"us-east-1"`
	S3AccessKeyID     string `env:"S3_ACCESS_KEY_ID"`
	S3SecretAccessKey string `env:"S3_SECRET_ACCESS_KEY"`

	OTELExporterOTLPEndpoint string `env:"OTEL_EXPORTER_OTLP_ENDPOINT"`
	LogLevel                 string `env:"LOG_LEVEL" envDefault:"info"`

	MaxUploadBytes       int64 `env:"MAX_UPLOAD_BYTES"       envDefault:"10485760"`
	MaxUncompressedBytes int64 `env:"MAX_UNCOMPRESSED_BYTES" envDefault:"52428800"`
	MaxTarballFiles      int   `env:"MAX_TARBALL_FILES"      envDefault:"2000"`

	PresignTTL      time.Duration `env:"PRESIGN_TTL"      envDefault:"5m"`
	RequestTimeout  time.Duration `env:"REQUEST_TIMEOUT"  envDefault:"30s"`
	UploadTimeout   time.Duration `env:"UPLOAD_TIMEOUT"   envDefault:"60s"`
	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"15s"`

	AnonReadEnabled   bool   `env:"ANON_READ_ENABLED"   envDefault:"false"`
	AdminKeyBootstrap string `env:"ADMIN_KEY_BOOTSTRAP"`
}

// Load parses the environment into a Config and validates it. Fail-fast on
// missing/invalid values: it returns a non-nil error and the caller aborts boot.
func Load() (Config, error) {
	var c Config
	if err := env.Parse(&c); err != nil {
		return Config{}, fmt.Errorf("config: parse env: %w", err)
	}
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// Validate checks cross-field invariants. Filled in by Task 1.3.
func (c Config) Validate() error {
	return nil
}
```

- [ ] **Step 5: Run test to verify it passes**

Run: `go test ./internal/config/ -run TestLoad -v`
Expected: PASS (`TestLoad_DefaultsAndOverrides`, `TestLoad_MissingRequired`).

- [ ] **Step 6: Tidy + lint + commit**

```bash
go mod tidy
golangci-lint run ./internal/config/
git add go.mod go.sum internal/config/config.go internal/config/config_test.go
git commit -m "feat(config): add Config struct and env-driven Load"
```

---

### Task 1.3 — `config.Config.Validate()` cross-field invariants

**Files:**
- Modify: `internal/config/config.go` — replace the stub `Validate` body (added in Task 1.2) with the real implementation, and add the `net` import.
- Modify: `internal/config/config_test.go` — append the table-driven `TestValidate` + `baseValidConfig` helper.

- [ ] **Step 1: Write the failing table-driven test** — append to `internal/config/config_test.go` after the existing `TestLoad_MissingRequired` function:

```go
func baseValidConfig() Config {
	return Config{
		APIAddr:              ":8080",
		AdminAddr:            ":9090",
		DatabaseURL:          "postgres://localhost/registry",
		S3Bucket:             "skills",
		S3Region:             "us-east-1",
		LogLevel:             "info",
		MaxUploadBytes:       10485760,
		MaxUncompressedBytes: 52428800,
		MaxTarballFiles:      2000,
		PresignTTL:           5 * time.Minute,
		RequestTimeout:       30 * time.Second,
		UploadTimeout:        60 * time.Second,
		ShutdownTimeout:      15 * time.Second,
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr bool
	}{
		{"valid", func(c *Config) {}, false},
		{"bad api addr", func(c *Config) { c.APIAddr = "not-an-addr" }, true},
		{"bad admin addr", func(c *Config) { c.AdminAddr = "nope::" }, true},
		{"zero upload bytes", func(c *Config) { c.MaxUploadBytes = 0 }, true},
		{"negative uncompressed", func(c *Config) { c.MaxUncompressedBytes = -1 }, true},
		{"uncompressed under upload", func(c *Config) { c.MaxUncompressedBytes = 100; c.MaxUploadBytes = 200 }, true},
		{"zero files", func(c *Config) { c.MaxTarballFiles = 0 }, true},
		{"zero presign ttl", func(c *Config) { c.PresignTTL = 0 }, true},
		{"zero shutdown timeout", func(c *Config) { c.ShutdownTimeout = 0 }, true},
		{"bad log level", func(c *Config) { c.LogLevel = "trace" }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := baseValidConfig()
			tt.mutate(&c)
			err := c.Validate()
			if tt.wantErr && err == nil {
				t.Errorf("Validate() = nil, want error")
			}
			if !tt.wantErr && err != nil {
				t.Errorf("Validate() = %v, want nil", err)
			}
		})
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/config/ -run TestValidate -v`
Expected: FAIL — most subtests fail because the stub `Validate` always returns nil (e.g. `"bad api addr": Validate() = nil, want error`).

- [ ] **Step 3: Replace the stub `Validate`** in `internal/config/config.go`.

First, add `"net"` to the import block so it reads:
```go
import (
	"fmt"
	"net"
	"time"

	"github.com/caarlos0/env/v11"
)
```
Then replace the entire stub `Validate` method (the `func (c Config) Validate() error { return nil }` block) with:
```go
// Validate checks cross-field invariants: parseable listen addrs, positive
// limits, a coherent compressed/uncompressed relationship, positive timeouts,
// and a known log level. Returns the first violation found.
func (c Config) Validate() error {
	if _, _, err := net.SplitHostPort(c.APIAddr); err != nil {
		return fmt.Errorf("config: invalid API_ADDR %q: %w", c.APIAddr, err)
	}
	if _, _, err := net.SplitHostPort(c.AdminAddr); err != nil {
		return fmt.Errorf("config: invalid ADMIN_ADDR %q: %w", c.AdminAddr, err)
	}
	if c.MaxUploadBytes <= 0 {
		return fmt.Errorf("config: MAX_UPLOAD_BYTES must be positive, got %d", c.MaxUploadBytes)
	}
	if c.MaxUncompressedBytes <= 0 {
		return fmt.Errorf("config: MAX_UNCOMPRESSED_BYTES must be positive, got %d", c.MaxUncompressedBytes)
	}
	if c.MaxUncompressedBytes < c.MaxUploadBytes {
		return fmt.Errorf("config: MAX_UNCOMPRESSED_BYTES (%d) must be >= MAX_UPLOAD_BYTES (%d)",
			c.MaxUncompressedBytes, c.MaxUploadBytes)
	}
	if c.MaxTarballFiles <= 0 {
		return fmt.Errorf("config: MAX_TARBALL_FILES must be positive, got %d", c.MaxTarballFiles)
	}
	for name, d := range map[string]time.Duration{
		"PRESIGN_TTL":      c.PresignTTL,
		"REQUEST_TIMEOUT":  c.RequestTimeout,
		"UPLOAD_TIMEOUT":   c.UploadTimeout,
		"SHUTDOWN_TIMEOUT": c.ShutdownTimeout,
	} {
		if d <= 0 {
			return fmt.Errorf("config: %s must be positive, got %s", name, d)
		}
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("config: invalid LOG_LEVEL %q (want debug|info|warn|error)", c.LogLevel)
	}
	return nil
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/config/ -v`
Expected: PASS — all `TestLoad*` and `TestValidate` subtests green.

- [ ] **Step 5: Lint + commit**

```bash
golangci-lint run ./internal/config/
git add internal/config/config.go internal/config/config_test.go
git commit -m "feat(config): validate addrs, limits, timeouts, log level"
```

---

### Task 1.4 — slog JSON logger helpers

**Files:**
- Create: `cmd/registry/logging.go`
- Test: `cmd/registry/logging_test.go`

> Package-`main` files compile under `go test ./cmd/registry` (the test binary supplies its own entrypoint), so no `func main` is needed until Task 1.6.

- [ ] **Step 1: Write the failing test** (level parsing + JSON output honoring the level)

`cmd/registry/logging_test.go`:
```go
package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
)

func TestParseLevel(t *testing.T) {
	cases := map[string]slog.Level{
		"debug":   slog.LevelDebug,
		"DEBUG":   slog.LevelDebug,
		"info":    slog.LevelInfo,
		"warn":    slog.LevelWarn,
		"error":   slog.LevelError,
		"unknown": slog.LevelInfo,
	}
	for in, want := range cases {
		if got := parseLevel(in); got != want {
			t.Errorf("parseLevel(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestNewLogger_JSONAndLevelFilter(t *testing.T) {
	var buf bytes.Buffer
	logger := newLogger(&buf, "info")

	logger.Debug("suppressed")
	if buf.Len() != 0 {
		t.Fatalf("debug line emitted at info level: %q", buf.String())
	}

	logger.Info("hello", "k", "v")
	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatalf("log line is not JSON: %v (%q)", err, buf.String())
	}
	if rec["msg"] != "hello" || rec["k"] != "v" {
		t.Errorf("unexpected log record: %v", rec)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./cmd/registry/ -run 'TestParseLevel|TestNewLogger' -v`
Expected: FAIL — build error `undefined: parseLevel`, `undefined: newLogger`.

- [ ] **Step 3: Write minimal implementation**

`cmd/registry/logging.go`:
```go
package main

import (
	"io"
	"log/slog"
	"strings"
)

// parseLevel maps a LOG_LEVEL string to a slog.Level; unknown values fall back
// to info.
func parseLevel(s string) slog.Level {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// newLogger builds a structured JSON logger writing to w at the given level.
func newLogger(w io.Writer, level string) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: parseLevel(level)}))
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./cmd/registry/ -run 'TestParseLevel|TestNewLogger' -v`
Expected: PASS.

- [ ] **Step 5: Lint + commit**

```bash
golangci-lint run ./cmd/registry/
git add cmd/registry/logging.go cmd/registry/logging_test.go
git commit -m "feat(cmd): add slog JSON logger helpers"
```

---

### Task 1.5 — Admin listener mux with `/healthz` + `serve` runner

**Files:**
- Create: `cmd/registry/serve.go`
- Test: `cmd/registry/serve_test.go`

> Day 01 owns `serve.go` in its minimal admin-only form. Day 09 renames `serve` → `runServe` and grows it into the full dual-listener composition. Keep the name `serve` and the admin-only mux here.

- [ ] **Step 1: Write the failing test** (`/healthz` returns 200 `ok`; unknown path 404)

`cmd/registry/serve_test.go`:
```go
package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdminMux_Healthz(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()

	adminMux().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != "ok" {
		t.Errorf("GET /healthz body = %q, want \"ok\"", got)
	}
}

func TestAdminMux_UnknownPath(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/nope", nil)
	rec := httptest.NewRecorder()

	adminMux().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("GET /nope status = %d, want 404", rec.Code)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./cmd/registry/ -run TestAdminMux -v`
Expected: FAIL — build error `undefined: adminMux`.

- [ ] **Step 3: Write minimal implementation** (mux + healthz handler + the `serve` runner used by Task 1.6)

`cmd/registry/serve.go`:
```go
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

// adminMux is the operational listener router. Day 01 exposes liveness only;
// /readyz and /metrics arrive with the observability milestone.
func adminMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	return mux
}

// serve runs the admin HTTP listener until SIGINT/SIGTERM, then drains within
// ShutdownTimeout. The business listener is added in a later milestone
// (Day 09 renames this to runServe and composes both listeners).
func serve(cfg config.Config, logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := &http.Server{
		Addr:              cfg.AdminAddr,
		Handler:           adminMux(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("admin listener starting", "addr", cfg.AdminAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("shutdown signal received, draining")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./cmd/registry/ -run TestAdminMux -v`
Expected: PASS (`TestAdminMux_Healthz`, `TestAdminMux_UnknownPath`).

- [ ] **Step 5: Lint + commit**

```bash
golangci-lint run ./cmd/registry/
git add cmd/registry/serve.go cmd/registry/serve_test.go
git commit -m "feat(cmd): add admin listener with /healthz"
```

---

### Task 1.6 — `main.go` subcommand dispatch

**Files:**
- Create: `cmd/registry/main.go`
- Test: `cmd/registry/main_test.go`

> Day 01 establishes the `switch args[0]` dispatch with only the `serve` case + default. Day 02 adds a `migrate` case; Day 07 adds a `keys` case. Leave the default arm naming all three (`serve|migrate|keys`) so downstream milestones only insert a `case`.

- [ ] **Step 1: Write the failing test** (`run` errors on empty args and unknown subcommand)

`cmd/registry/main_test.go`:
```go
package main

import (
	"io"
	"strings"
	"testing"
)

func TestRun_NoArgs(t *testing.T) {
	err := run(nil, io.Discard)
	if err == nil {
		t.Fatal("run(nil) = nil, want usage error")
	}
	if !strings.Contains(err.Error(), "usage") {
		t.Errorf("run(nil) error = %q, want it to mention usage", err.Error())
	}
}

func TestRun_UnknownSubcommand(t *testing.T) {
	err := run([]string{"frobnicate"}, io.Discard)
	if err == nil {
		t.Fatal("run([frobnicate]) = nil, want error")
	}
	if !strings.Contains(err.Error(), "frobnicate") {
		t.Errorf("run error = %q, want it to name the bad subcommand", err.Error())
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./cmd/registry/ -run TestRun -v`
Expected: FAIL — build error `undefined: run`.

- [ ] **Step 3: Write minimal implementation** (tiny dispatcher; `serve` loads config then calls the Task 1.5 runner)

`cmd/registry/main.go`:
```go
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "registry: "+err.Error())
		os.Exit(1)
	}
}

// run dispatches a subcommand. logOut is where the structured logger writes
// (os.Stdout in main; io.Discard in tests). Later milestones add "migrate" and
// "keys" arms to this switch — no cobra, just os.Args.
func run(args []string, logOut io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: registry <serve|migrate|keys>")
	}
	switch args[0] {
	case "serve":
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		logger := newLogger(logOut, cfg.LogLevel)
		return serve(cfg, logger)
	default:
		return fmt.Errorf("unknown subcommand %q (want serve|migrate|keys)", args[0])
	}
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./cmd/registry/ -run TestRun -v`
Expected: PASS.

- [ ] **Step 5: Verify the whole module builds and vets** (package main now has `func main`)

Run:
```bash
go build ./...
go vet ./...
go test -race ./...
```
Expected: build/vet succeed; all tests PASS.

- [ ] **Step 6: Lint + commit**

```bash
golangci-lint run ./...
git add cmd/registry/main.go cmd/registry/main_test.go
git commit -m "feat(cmd): dispatch subcommands and wire serve"
```

---

### Task 1.7 — docker-compose with Postgres + MinIO

**Files:**
- Create: `docker-compose.yaml`

- [ ] **Step 1: Write `docker-compose.yaml`** (the one-command reviewer path; Postgres + MinIO with healthchecks and an auto-created bucket)

`docker-compose.yaml`:
```yaml
services:
  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_USER: registry
      POSTGRES_PASSWORD: registry
      POSTGRES_DB: registry
    ports:
      - "5432:5432"
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U registry -d registry"]
      interval: 5s
      timeout: 3s
      retries: 10
    volumes:
      - pgdata:/var/lib/postgresql/data

  minio:
    image: minio/minio:latest
    command: server /data --console-address ":9001"
    environment:
      MINIO_ROOT_USER: minioadmin
      MINIO_ROOT_PASSWORD: minioadmin
    ports:
      - "9000:9000"
      - "9001:9001"
    healthcheck:
      test: ["CMD-SHELL", "mc ready local || exit 1"]
      interval: 5s
      timeout: 3s
      retries: 10
    volumes:
      - miniodata:/data

  createbucket:
    image: minio/mc:latest
    depends_on:
      minio:
        condition: service_healthy
    entrypoint: >
      /bin/sh -c "
      mc alias set local http://minio:9000 minioadmin minioadmin &&
      mc mb --ignore-existing local/skills &&
      echo 'bucket skills ready'
      "

volumes:
  pgdata:
  miniodata:
```

- [ ] **Step 2: Validate the compose file parses**

Run: `docker compose config -q`
Expected: exits 0 with no output (valid schema). If Docker is not running locally, at minimum `docker compose config` must not report a YAML/schema error.

- [ ] **Step 3: Commit**

```bash
git add docker-compose.yaml
git commit -m "chore: add docker-compose with postgres and minio"
```

---

### Task 1.8 — GitHub Actions CI (lint + vet + build + unit + govulncheck)

**Files:**
- Create: `.github/workflows/ci.yaml`

- [ ] **Step 1: Write `.github/workflows/ci.yaml`** (single Go 1.26 job; this is the reliability showcase and the source of the README badge)

`.github/workflows/ci.yaml`:
```yaml
name: CI

on:
  push:
    branches: [main]
  pull_request:

permissions:
  contents: read

concurrency:
  group: ci-${{ github.ref }}
  cancel-in-progress: true

jobs:
  build:
    name: lint / vet / build / test / vulncheck
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4

      - name: Set up Go
        uses: actions/setup-go@v5
        with:
          go-version: "1.26"
          cache: true

      - name: golangci-lint
        uses: golangci/golangci-lint-action@v6
        with:
          version: v2.10.1

      - name: go vet
        run: go vet ./...

      - name: build
        run: go build ./...

      - name: test (race)
        run: go test -race ./...

      - name: govulncheck
        run: go run golang.org/x/vuln/cmd/govulncheck@latest ./...
```

- [ ] **Step 2: Sanity-check the workflow YAML parses**

Run: `python3 -c "import yaml,sys; yaml.safe_load(open('.github/workflows/ci.yaml')); print('ok')"`
Expected: prints `ok`.

- [ ] **Step 3: Commit**

```bash
git add .github/workflows/ci.yaml
git commit -m "ci: add lint/vet/build/test/govulncheck workflow"
```

---

### Task 1.9 — README stub with CI badge

**Files:**
- Create: `README.md`

- [ ] **Step 1: Write `README.md`** (front-loads the CI + Go + license badges; full content fleshed out in the Day 10 docs milestone)

`README.md`:
```markdown
# agent-skill-registry

[![CI](https://github.com/Jpgomesf/agent-skill-registry/actions/workflows/ci.yaml/badge.svg)](https://github.com/Jpgomesf/agent-skill-registry/actions/workflows/ci.yaml)
[![Go 1.26](https://img.shields.io/badge/go-1.26-00ADD8?logo=go)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

A production-grade HTTP registry for versioned **agent skill packs** — publish, resolve, download. Postgres metadata + content-addressed S3/MinIO tarballs served via short-lived presigned GET URLs.

> Work in progress. Milestone 01 (skeleton & CI spine) is live: `registry serve` answers `GET /healthz` on the admin listener `:9090`.

## Quickstart (local deps)

\`\`\`bash
docker compose up -d          # Postgres + MinIO (bucket "skills" auto-created)
go run ./cmd/registry serve   # requires DATABASE_URL and S3_BUCKET set
curl -s localhost:9090/healthz  # -> ok
\`\`\`

## Development

\`\`\`bash
make lint    # golangci-lint
make vet     # go vet
make build   # go build ./...
make test    # go test -race ./...
make ci      # everything CI runs
\`\`\`
```

> Note: write the fenced code blocks in the actual `README.md` with real triple-backtick fences (the `\`\`\`` above is escaped only to embed the block inside this plan).

- [ ] **Step 2: Commit**

```bash
git add README.md
git commit -m "docs: add README stub with CI badge"
```

---

### Milestone exit — proof of green build

Run every gate from the worktree root and confirm each is clean:

- [ ] `cd ../asr-day-01`
- [ ] `go build ./...` — compiles with no output
- [ ] `go vet ./...` — no findings
- [ ] `golangci-lint run ./...` — `0 issues`
- [ ] `go test -race ./...` — all packages `ok` (`internal/config`, `cmd/registry`)
- [ ] `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` — `No vulnerabilities found`
- [ ] `docker compose config -q` — exits 0 (compose schema valid)
- [ ] `python3 -c "import yaml; yaml.safe_load(open('.github/workflows/ci.yaml'))"` — no error (CI workflow valid)
- [ ] Smoke the runtime: `DATABASE_URL=postgres://x S3_BUCKET=skills go run ./cmd/registry serve &` then `curl -s localhost:9090/healthz` returns `ok`; `kill %1`
- [ ] Confirm the public surface downstream milestones consume exists and matches the type registry: `config.Config`, `config.Load`, `config.Config.Validate` (grep: `git grep -n 'func Load\|func (c Config) Validate' internal/config`); `serve`, `adminMux`, `newLogger`, `parseLevel`, `run` in `cmd/registry`.
- [ ] `git status` — clean working tree; branch `feat/day-01-skeleton` ready for the validation agent to review before merge.


---

## Milestone: Day 02 — Data model, migrations & pgx repos

**Worktree/branch setup:** from an up-to-date `main` (Day 01 merged), run `git worktree add ../asr-day-02 -b feat/day-02-store-migrations && cd ../asr-day-02`. Every commit must be `golangci-lint run ./...` clean; the milestone is done only when `go build ./...`, `go vet ./...`, `golangci-lint run ./...`, unit tests (`go test ./...`), and integration tests (`go test -tags=integration -race ./...`, Docker required) all pass green.

### Preconditions (already merged — Day 01)

Reference these as already-existing; do not redeclare them.
- Module `github.com/Jpgomesf/agent-skill-registry` (Go 1.26) with `go.mod` / `go.sum`.
- `cmd/registry/main.go`: `func run(args []string, logOut io.Writer) error` containing `switch args[0]` with a `case "serve":` arm that ends `return serve(cfg, logger)`; imports `"fmt"`, `"io"`, `"os"`, and `github.com/Jpgomesf/agent-skill-registry/internal/config`.
- `internal/config`: `type Config struct{ … DatabaseURL string … }` and `func Load() (Config, error)`.
- `Makefile`, `.golangci.yml`, `.claude/lint.sh` (runs `golangci-lint run ./...`).

### Decisions that bind this milestone

- **FREE constructors are the sole repo shape.** `store.NewOwnerRepo/NewAPIKeyRepo/NewPackRepo/NewBlobRepo/NewVersionRepo(q store.Queryer) *XxxRepo`. There are **no** `db.Owners()/Keys()/Packs()/Blobs()/Versions()` accessors and no `db.Repos()`. `RunTx` builds `store.TxRepos` by binding those constructors to the `pgx.Tx`.
- **`ErrConflict` + `mapErr` are owned here** (alongside `ErrNotFound`), and every UNIQUE-guarded write funnels through `mapErr` (SQLSTATE `23505` → `ErrConflict`).
- **Cursor is `sortKey string`-based** per the type registry: `EncodeCursor(sortKey string, id uuid.UUID) string` / `DecodeCursor(cursor string) (sortKey string, id uuid.UUID, err error)`. Repo `List` methods format the ordering timestamp with `time.RFC3339Nano` when encoding and pass the decoded string back to SQL with an explicit `::timestamptz` cast.
- **Row types live in their repo files** (`Owner`→`owners.go`, `APIKey`→`apikeys.go`, `Pack`→`packs.go`, `Blob`→`blobs.go`, `Version`→`versions.go`); there is no `models.go` (not in the ownership map). `store.go` holds only `DB`, `Queryer`, `ErrNotFound`, `ErrConflict`, `mapErr`.
- **One integration test file** — `internal/store/repos_integration_test.go` (external `package store_test`, build tag `integration`) — carries the testcontainers harness and every store integration test; it is created in Task 2.3 and appended to by later tasks (sole owner: this milestone).

Test commands: unit (no Docker) `go test ./internal/store/`; integration (Docker) `go test -tags=integration -race ./internal/store/`.

---

### Task 2.1 — pgx pool wrapper, sentinels, `mapErr`, `Queryer`

**Files**
- Create: `internal/store/store.go`
- Test: `internal/store/store_test.go` (pure unit, `package store` — no build tag)
- Modify: `go.mod`, `go.sum`

- [ ] Add runtime + test dependencies (exact modules/majors from contracts §6):
  ```bash
  go get github.com/jackc/pgx/v5@latest
  go get github.com/google/uuid@latest
  go get github.com/golang-migrate/migrate/v4@latest
  go get github.com/testcontainers/testcontainers-go@latest
  go get github.com/testcontainers/testcontainers-go/modules/postgres@latest
  ```

- [ ] Write the FAILING pure unit test `internal/store/store_test.go` (tests the unexported `mapErr` + sentinel distinctness — no Docker):
  ```go
  package store

  import (
  	"errors"
  	"testing"

  	"github.com/jackc/pgx/v5/pgconn"
  )

  func TestMapErrTranslatesUniqueViolation(t *testing.T) {
  	got := mapErr(&pgconn.PgError{Code: "23505"})
  	if !errors.Is(got, ErrConflict) {
  		t.Fatalf("mapErr(23505) = %v, want ErrConflict", got)
  	}
  }

  func TestMapErrPassesOthersThrough(t *testing.T) {
  	if got := mapErr(nil); got != nil {
  		t.Fatalf("mapErr(nil) = %v, want nil", got)
  	}
  	boom := errors.New("boom")
  	if got := mapErr(boom); !errors.Is(got, boom) {
  		t.Fatalf("mapErr(boom) = %v, want boom", got)
  	}
  	// 23503 is a foreign-key violation, not a unique violation.
  	if errors.Is(mapErr(&pgconn.PgError{Code: "23503"}), ErrConflict) {
  		t.Fatal("mapErr must not translate non-23505 codes to ErrConflict")
  	}
  }

  func TestSentinelsAreDistinct(t *testing.T) {
  	if errors.Is(ErrNotFound, ErrConflict) {
  		t.Fatal("ErrNotFound and ErrConflict must be distinct sentinels")
  	}
  }
  ```

- [ ] Run it and watch it FAIL to compile:
  ```bash
  go test ./internal/store/
  ```
  Expected: `undefined: mapErr`, `undefined: ErrConflict`, `undefined: ErrNotFound`.

- [ ] Create `internal/store/store.go`:
  ```go
  package store

  import (
  	"context"
  	"errors"

  	"github.com/jackc/pgx/v5"
  	"github.com/jackc/pgx/v5/pgconn"
  	"github.com/jackc/pgx/v5/pgxpool"
  )

  // ErrNotFound is the sentinel every repo returns when a row is absent.
  var ErrNotFound = errors.New("store: not found")

  // ErrConflict is returned when a write violates a UNIQUE constraint (Postgres
  // SQLSTATE 23505) — e.g. duplicate owner name, api_key hash, pack name, or
  // (pack_id, version). The registry layer maps it to 409 version_conflict or an
  // ownership recheck; see the Day 07 publish pipeline.
  var ErrConflict = errors.New("store: conflict")

  // mapErr translates a Postgres unique-violation (23505) into ErrConflict and
  // passes every other error (including nil) through unchanged. Every repo write
  // guarded by a UNIQUE constraint funnels its result through mapErr so callers
  // branch on the sentinel rather than sniffing driver errors.
  func mapErr(err error) error {
  	if err == nil {
  		return nil
  	}
  	var pgErr *pgconn.PgError
  	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
  		return ErrConflict
  	}
  	return err
  }

  // DB wraps the pgx connection pool.
  type DB struct {
  	Pool *pgxpool.Pool
  }

  // Open dials Postgres and verifies connectivity with a Ping. Fail-fast: a bad
  // DSN or unreachable server returns a non-nil error and no open pool.
  func Open(ctx context.Context, databaseURL string) (*DB, error) {
  	pool, err := pgxpool.New(ctx, databaseURL)
  	if err != nil {
  		return nil, err
  	}
  	db := &DB{Pool: pool}
  	if err := db.Ping(ctx); err != nil {
  		pool.Close()
  		return nil, err
  	}
  	return db, nil
  }

  // Close releases the pool.
  func (db *DB) Close() { db.Pool.Close() }

  // Ping verifies the pool can reach the database.
  func (db *DB) Ping(ctx context.Context) error { return db.Pool.Ping(ctx) }

  // Queryer is the subset of pgx methods shared by *pgxpool.Pool and pgx.Tx, so
  // each repo runs unchanged against the pool or inside a transaction.
  type Queryer interface {
  	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
  	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
  	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
  }
  ```

- [ ] Tidy, run the unit test, watch it PASS:
  ```bash
  go mod tidy
  go test ./internal/store/
  ```
  Expected: `ok  github.com/Jpgomesf/agent-skill-registry/internal/store`.

- [ ] Lint and commit:
  ```bash
  golangci-lint run ./...
  git add go.mod go.sum internal/store/store.go internal/store/store_test.go
  git commit -m "feat(store): add pgx pool wrapper, sentinels, and mapErr"
  ```

---

### Task 2.2 — Pagination helpers (`PageParams`, `clampLimit`, `EncodeCursor`, `DecodeCursor`)

**Files**
- Create: `internal/store/pagination.go`
- Test: `internal/store/pagination_test.go` (pure unit, `package store` — no build tag)

- [ ] Write the FAILING unit test `internal/store/pagination_test.go`:
  ```go
  package store

  import (
  	"testing"

  	"github.com/google/uuid"
  )

  func TestClampLimit(t *testing.T) {
  	tests := []struct {
  		name string
  		in   int
  		want int
  	}{
  		{"zero -> default", 0, 50},
  		{"negative -> default", -3, 50},
  		{"in range", 25, 25},
  		{"at max", 100, 100},
  		{"over max -> clamp", 500, 100},
  	}
  	for _, tt := range tests {
  		t.Run(tt.name, func(t *testing.T) {
  			if got := clampLimit(tt.in); got != tt.want {
  				t.Fatalf("clampLimit(%d) = %d, want %d", tt.in, got, tt.want)
  			}
  		})
  	}
  }

  func TestCursorRoundTrip(t *testing.T) {
  	sortKey := "2026-07-21T14:02:11.123456789Z"
  	id := uuid.MustParse("11111111-2222-3333-4444-555555555555")

  	tok := EncodeCursor(sortKey, id)
  	if tok == "" {
  		t.Fatal("EncodeCursor returned empty token")
  	}

  	gotKey, gotID, err := DecodeCursor(tok)
  	if err != nil {
  		t.Fatalf("DecodeCursor: %v", err)
  	}
  	if gotKey != sortKey {
  		t.Fatalf("sortKey round-trip = %q, want %q", gotKey, sortKey)
  	}
  	if gotID != id {
  		t.Fatalf("id round-trip = %v, want %v", gotID, id)
  	}
  }

  func TestDecodeCursorRejectsGarbage(t *testing.T) {
  	// "aGVsbG8" decodes to "hello" (no '|' separator); the others are not base64
  	// or are empty.
  	for _, bad := range []string{"!!!not-base64!!!", "aGVsbG8", ""} {
  		if _, _, err := DecodeCursor(bad); err == nil {
  			t.Fatalf("DecodeCursor(%q) = nil error, want error", bad)
  		}
  	}
  }
  ```

- [ ] Run it and watch it FAIL to compile:
  ```bash
  go test ./internal/store/
  ```
  Expected: `undefined: clampLimit`, `undefined: EncodeCursor`, `undefined: DecodeCursor`.

- [ ] Implement `internal/store/pagination.go`:
  ```go
  package store

  import (
  	"encoding/base64"
  	"errors"
  	"strings"

  	"github.com/google/uuid"
  )

  // PageParams is the keyset-pagination cursor input.
  type PageParams struct {
  	Limit  int    // clamped: default 50, max 100
  	Cursor string // opaque base64 of (sort_key, id); "" == first page
  }

  const (
  	defaultLimit = 50
  	maxLimit     = 100
  )

  // clampLimit normalizes a caller-supplied limit into [1, maxLimit], defaulting
  // non-positive values to defaultLimit.
  func clampLimit(n int) int {
  	switch {
  	case n <= 0:
  		return defaultLimit
  	case n > maxLimit:
  		return maxLimit
  	default:
  		return n
  	}
  }

  // EncodeCursor packs a keyset position (a stringified ordering key plus its
  // tiebreak id) into an opaque base64 token handed back to clients as
  // next_cursor. Callers format the ordering column (e.g. a timestamp) with
  // time.RFC3339Nano before encoding.
  func EncodeCursor(sortKey string, id uuid.UUID) string {
  	raw := sortKey + "|" + id.String()
  	return base64.RawURLEncoding.EncodeToString([]byte(raw))
  }

  // DecodeCursor reverses EncodeCursor. A malformed token returns an error so the
  // API layer can map it to invalid_constraint / 400 rather than 500.
  func DecodeCursor(cursor string) (string, uuid.UUID, error) {
  	b, err := base64.RawURLEncoding.DecodeString(cursor)
  	if err != nil {
  		return "", uuid.Nil, err
  	}
  	parts := strings.SplitN(string(b), "|", 2)
  	if len(parts) != 2 {
  		return "", uuid.Nil, errors.New("store: malformed cursor")
  	}
  	id, err := uuid.Parse(parts[1])
  	if err != nil {
  		return "", uuid.Nil, err
  	}
  	return parts[0], id, nil
  }
  ```

- [ ] Run it and watch it PASS:
  ```bash
  go test ./internal/store/
  ```
  Expected: `ok`.

- [ ] Lint and commit:
  ```bash
  golangci-lint run ./...
  git add internal/store/pagination.go internal/store/pagination_test.go
  git commit -m "feat(store): add pagination helpers (clampLimit + cursor codec)"
  ```

---

### Task 2.3 — Embedded migrations + `MigrateUp`/`MigrateDown` + integration harness

**Files**
- Create: `internal/store/migrations/0001_init.up.sql`
- Create: `internal/store/migrations/0001_init.down.sql`
- Create: `internal/store/migrate.go`
- Create (Test): `internal/store/repos_integration_test.go` (external `package store_test`, build tag `integration`) — the shared harness + migrate/open tests; later tasks append to this same file.
- Modify: `go.mod`, `go.sum`

- [ ] Write the up migration `internal/store/migrations/0001_init.up.sql` (schema VERBATIM from contracts §3):
  ```sql
  CREATE TABLE owners (
      id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
      name       text NOT NULL UNIQUE,
      created_at timestamptz NOT NULL DEFAULT now()
  );

  CREATE TABLE api_keys (
      id           text PRIMARY KEY,
      owner_id     uuid NOT NULL REFERENCES owners(id),
      key_hash     bytea NOT NULL UNIQUE,
      name         text NOT NULL,
      scopes       text[] NOT NULL,
      created_at   timestamptz NOT NULL DEFAULT now(),
      last_used_at timestamptz,
      revoked_at   timestamptz
  );

  CREATE TABLE packs (
      id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
      name        text NOT NULL UNIQUE
                  CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$'),
      description text NOT NULL DEFAULT '',
      owner_id    uuid NOT NULL REFERENCES owners(id),
      created_at  timestamptz NOT NULL DEFAULT now(),
      updated_at  timestamptz NOT NULL DEFAULT now()
  );

  CREATE TABLE blobs (
      digest      text PRIMARY KEY,
      size_bytes  bigint NOT NULL,
      s3_key      text NOT NULL,
      created_at  timestamptz NOT NULL DEFAULT now()
  );

  CREATE TABLE versions (
      id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
      pack_id        uuid NOT NULL REFERENCES packs(id) ON DELETE CASCADE,
      version        text NOT NULL,
      major          int  NOT NULL,
      minor          int  NOT NULL,
      patch          int  NOT NULL,
      prerelease     text NOT NULL DEFAULT '',
      is_prerelease  boolean NOT NULL DEFAULT false,
      blob_digest    text NOT NULL REFERENCES blobs(digest),
      size_bytes     bigint NOT NULL,
      manifest       jsonb NOT NULL,
      files          jsonb NOT NULL,
      yanked         boolean NOT NULL DEFAULT false,
      yanked_reason  text,
      published_by   text NOT NULL REFERENCES api_keys(id),
      published_at   timestamptz NOT NULL DEFAULT now(),
      UNIQUE (pack_id, version)
  );

  CREATE INDEX idx_versions_resolve
      ON versions (pack_id, is_prerelease, major DESC, minor DESC, patch DESC);
  CREATE INDEX idx_versions_page ON versions (pack_id, published_at, id);
  CREATE INDEX idx_packs_page    ON packs (created_at, id);
  ```

- [ ] Write the down migration `internal/store/migrations/0001_init.down.sql` (reverse dependency order):
  ```sql
  DROP TABLE IF EXISTS versions;
  DROP TABLE IF EXISTS blobs;
  DROP TABLE IF EXISTS packs;
  DROP TABLE IF EXISTS api_keys;
  DROP TABLE IF EXISTS owners;
  ```

- [ ] Create the shared harness + FAILING integration test `internal/store/repos_integration_test.go`:
  ```go
  //go:build integration

  package store_test

  import (
  	"context"
  	"testing"
  	"time"

  	"github.com/jackc/pgx/v5/pgxpool"
  	"github.com/testcontainers/testcontainers-go"
  	"github.com/testcontainers/testcontainers-go/modules/postgres"
  	"github.com/testcontainers/testcontainers-go/wait"

  	"github.com/Jpgomesf/agent-skill-registry/internal/store"
  )

  // startPostgres boots a throwaway Postgres 16 container and returns its DSN.
  func startPostgres(t *testing.T) string {
  	t.Helper()
  	ctx := context.Background()
  	ctr, err := postgres.Run(ctx,
  		"postgres:16-alpine",
  		postgres.WithDatabase("registry"),
  		postgres.WithUsername("registry"),
  		postgres.WithPassword("registry"),
  		testcontainers.WithWaitStrategy(
  			wait.ForLog("database system is ready to accept connections").
  				WithOccurrence(2).
  				WithStartupTimeout(60*time.Second)),
  	)
  	if err != nil {
  		t.Fatalf("start postgres: %v", err)
  	}
  	t.Cleanup(func() {
  		if err := ctr.Terminate(context.Background()); err != nil {
  			t.Logf("terminate postgres: %v", err)
  		}
  	})
  	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
  	if err != nil {
  		t.Fatalf("connection string: %v", err)
  	}
  	return dsn
  }

  // newTestDB starts Postgres, applies migrations, and returns an open *store.DB.
  func newTestDB(t *testing.T) *store.DB {
  	t.Helper()
  	dsn := startPostgres(t)
  	ctx := context.Background()
  	if err := store.MigrateUp(ctx, dsn); err != nil {
  		t.Fatalf("migrate up: %v", err)
  	}
  	db, err := store.Open(ctx, dsn)
  	if err != nil {
  		t.Fatalf("open db: %v", err)
  	}
  	t.Cleanup(db.Close)
  	return db
  }

  func tableExists(t *testing.T, pool *pgxpool.Pool, name string) bool {
  	t.Helper()
  	var exists bool
  	err := pool.QueryRow(context.Background(),
  		`SELECT EXISTS (SELECT 1 FROM information_schema.tables
  		                WHERE table_schema = 'public' AND table_name = $1)`,
  		name,
  	).Scan(&exists)
  	if err != nil {
  		t.Fatalf("tableExists(%s): %v", name, err)
  	}
  	return exists
  }

  func TestOpenPingClose(t *testing.T) {
  	dsn := startPostgres(t)
  	ctx := context.Background()
  	db, err := store.Open(ctx, dsn)
  	if err != nil {
  		t.Fatalf("open: %v", err)
  	}
  	if err := db.Ping(ctx); err != nil {
  		t.Fatalf("ping: %v", err)
  	}
  	db.Close()
  }

  func TestMigrateUpDown(t *testing.T) {
  	dsn := startPostgres(t)
  	ctx := context.Background()

  	if err := store.MigrateUp(ctx, dsn); err != nil {
  		t.Fatalf("migrate up: %v", err)
  	}
  	// Idempotent: a second up is a no-op, not an error.
  	if err := store.MigrateUp(ctx, dsn); err != nil {
  		t.Fatalf("migrate up (second): %v", err)
  	}

  	db, err := store.Open(ctx, dsn)
  	if err != nil {
  		t.Fatalf("open: %v", err)
  	}
  	defer db.Close()

  	for _, tbl := range []string{"owners", "api_keys", "packs", "blobs", "versions"} {
  		if !tableExists(t, db.Pool, tbl) {
  			t.Fatalf("table %q missing after MigrateUp", tbl)
  		}
  	}

  	if err := store.MigrateDown(ctx, dsn); err != nil {
  		t.Fatalf("migrate down: %v", err)
  	}
  	if tableExists(t, db.Pool, "versions") {
  		t.Fatal("table versions still present after MigrateDown")
  	}
  }
  ```

- [ ] Run it and watch it FAIL to compile:
  ```bash
  go test -tags=integration ./internal/store/
  ```
  Expected: `undefined: store.MigrateUp`, `undefined: store.MigrateDown` — build fails before any container starts.

- [ ] Implement `internal/store/migrate.go`. golang-migrate's pgx/v5 driver takes a `pg_advisory_lock` for the migration run, so concurrent `registry migrate up` invocations serialize with no extra code:
  ```go
  package store

  import (
  	"context"
  	"embed"
  	"errors"
  	"strings"

  	"github.com/golang-migrate/migrate/v4"
  	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // registers the "pgx5" scheme (advisory-lock guarded)
  	"github.com/golang-migrate/migrate/v4/source/iofs"
  )

  //go:embed migrations/*.sql
  var migrationsFS embed.FS

  // newMigrator wires the embedded SQL source to the pgx/v5 migrate driver.
  func newMigrator(databaseURL string) (*migrate.Migrate, error) {
  	src, err := iofs.New(migrationsFS, "migrations")
  	if err != nil {
  		return nil, err
  	}
  	m, err := migrate.NewWithSourceInstance("iofs", src, toPgx5URL(databaseURL))
  	if err != nil {
  		_ = src.Close()
  		return nil, err
  	}
  	return m, nil
  }

  // toPgx5URL rewrites a postgres:// DSN to the pgx5:// scheme expected by the
  // golang-migrate pgx/v5 driver. Any other scheme is passed through unchanged.
  func toPgx5URL(databaseURL string) string {
  	for _, scheme := range []string{"postgres://", "postgresql://"} {
  		if strings.HasPrefix(databaseURL, scheme) {
  			return "pgx5://" + strings.TrimPrefix(databaseURL, scheme)
  		}
  	}
  	return databaseURL
  }

  // MigrateUp applies all pending migrations. A no-change run is not an error.
  func MigrateUp(_ context.Context, databaseURL string) error {
  	m, err := newMigrator(databaseURL)
  	if err != nil {
  		return err
  	}
  	defer func() { _, _ = m.Close() }()
  	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
  		return err
  	}
  	return nil
  }

  // MigrateDown rolls back all migrations. A no-change run is not an error.
  func MigrateDown(_ context.Context, databaseURL string) error {
  	m, err := newMigrator(databaseURL)
  	if err != nil {
  		return err
  	}
  	defer func() { _, _ = m.Close() }()
  	if err := m.Down(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
  		return err
  	}
  	return nil
  }
  ```

- [ ] Tidy modules (pulls the golang-migrate sub-packages) and run the integration test — watch it PASS:
  ```bash
  go mod tidy
  go test -tags=integration -race ./internal/store/
  ```
  Expected: `ok` — `TestMigrateUpDown` and `TestOpenPingClose` pass.

- [ ] Lint and commit:
  ```bash
  golangci-lint run ./...
  git add go.mod go.sum internal/store/migrate.go internal/store/migrations internal/store/repos_integration_test.go
  git commit -m "feat(store): embed schema migrations with migrate up/down"
  ```

---

### Task 2.4 — `Owner` row type + `OwnerRepo`

**Files**
- Create: `internal/store/owners.go`
- Modify (append): `internal/store/repos_integration_test.go` (after the closing brace of `TestMigrateUpDown`)

- [ ] **Modify** `internal/store/repos_integration_test.go` — after the closing `}` of `func TestMigrateUpDown`, append the FAILING owner tests (the file already imports `context`; add `errors` and `github.com/google/uuid` to its import block — gofmt/goimports will resolve ordering when you run lint):
  ```go
  func TestOwnerRepoRoundTrip(t *testing.T) {
  	db := newTestDB(t)
  	ctx := context.Background()
  	repo := store.NewOwnerRepo(db.Pool)

  	created, err := repo.Create(ctx, "acme")
  	if err != nil {
  		t.Fatalf("create: %v", err)
  	}
  	if created.ID == uuid.Nil {
  		t.Fatal("expected a generated owner id")
  	}
  	if created.Name != "acme" {
  		t.Fatalf("name = %q, want acme", created.Name)
  	}
  	if created.CreatedAt.IsZero() {
  		t.Fatal("created_at not populated")
  	}

  	byID, err := repo.GetByID(ctx, created.ID)
  	if err != nil {
  		t.Fatalf("get by id: %v", err)
  	}
  	if byID.ID != created.ID {
  		t.Fatalf("GetByID id = %v, want %v", byID.ID, created.ID)
  	}

  	byName, err := repo.GetByName(ctx, "acme")
  	if err != nil {
  		t.Fatalf("get by name: %v", err)
  	}
  	if byName.ID != created.ID {
  		t.Fatalf("GetByName id = %v, want %v", byName.ID, created.ID)
  	}
  }

  func TestOwnerRepoNotFound(t *testing.T) {
  	db := newTestDB(t)
  	ctx := context.Background()
  	repo := store.NewOwnerRepo(db.Pool)

  	if _, err := repo.GetByName(ctx, "ghost"); !errors.Is(err, store.ErrNotFound) {
  		t.Fatalf("GetByName err = %v, want ErrNotFound", err)
  	}
  	if _, err := repo.GetByID(ctx, uuid.New()); !errors.Is(err, store.ErrNotFound) {
  		t.Fatalf("GetByID err = %v, want ErrNotFound", err)
  	}
  }

  func TestOwnerRepoDuplicateNameConflict(t *testing.T) {
  	db := newTestDB(t)
  	ctx := context.Background()
  	repo := store.NewOwnerRepo(db.Pool)
  	if _, err := repo.Create(ctx, "acme"); err != nil {
  		t.Fatalf("first create: %v", err)
  	}
  	if _, err := repo.Create(ctx, "acme"); !errors.Is(err, store.ErrConflict) {
  		t.Fatalf("err = %v, want ErrConflict", err)
  	}
  }
  ```

- [ ] Run it and watch it FAIL to compile:
  ```bash
  go test -tags=integration ./internal/store/
  ```
  Expected: `undefined: store.NewOwnerRepo`.

- [ ] Create `internal/store/owners.go` (row type + repo; `Create` funnels through `mapErr`):
  ```go
  package store

  import (
  	"context"
  	"errors"
  	"time"

  	"github.com/google/uuid"
  	"github.com/jackc/pgx/v5"
  )

  // Owner is the owners row.
  type Owner struct {
  	ID        uuid.UUID
  	Name      string
  	CreatedAt time.Time
  }

  // OwnerRepo persists owners. Satisfies the consumer-defined registry.OwnerRepo
  // interface (Day 06) structurally.
  type OwnerRepo struct{ q Queryer }

  // NewOwnerRepo binds an OwnerRepo to any Queryer (pool or tx).
  func NewOwnerRepo(q Queryer) *OwnerRepo { return &OwnerRepo{q: q} }

  func (r *OwnerRepo) Create(ctx context.Context, name string) (Owner, error) {
  	var o Owner
  	err := r.q.QueryRow(ctx,
  		`INSERT INTO owners (name) VALUES ($1)
  		 RETURNING id, name, created_at`,
  		name,
  	).Scan(&o.ID, &o.Name, &o.CreatedAt)
  	return o, mapErr(err)
  }

  func (r *OwnerRepo) GetByID(ctx context.Context, id uuid.UUID) (Owner, error) {
  	return r.getBy(ctx, `id = $1`, id)
  }

  func (r *OwnerRepo) GetByName(ctx context.Context, name string) (Owner, error) {
  	return r.getBy(ctx, `name = $1`, name)
  }

  func (r *OwnerRepo) getBy(ctx context.Context, where string, arg any) (Owner, error) {
  	var o Owner
  	err := r.q.QueryRow(ctx,
  		`SELECT id, name, created_at FROM owners WHERE `+where, arg,
  	).Scan(&o.ID, &o.Name, &o.CreatedAt)
  	if errors.Is(err, pgx.ErrNoRows) {
  		return Owner{}, ErrNotFound
  	}
  	return o, err
  }
  ```

- [ ] Run it and watch it PASS:
  ```bash
  go test -tags=integration -race ./internal/store/
  ```
  Expected: `ok` — owner tests pass.

- [ ] Lint and commit:
  ```bash
  golangci-lint run ./...
  git add internal/store/owners.go internal/store/repos_integration_test.go
  git commit -m "feat(store): add owner row type and repository"
  ```

---

### Task 2.5 — `APIKey` row type + `APIKeyRepo`

**Files**
- Create: `internal/store/apikeys.go`
- Modify (append): `internal/store/repos_integration_test.go`

- [ ] **Modify** `internal/store/repos_integration_test.go` — after the closing `}` of `TestOwnerRepoDuplicateNameConflict`, append (add `time` to the import block):
  ```go
  func TestAPIKeyRepoRoundTrip(t *testing.T) {
  	db := newTestDB(t)
  	ctx := context.Background()

  	owner, err := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
  	if err != nil {
  		t.Fatalf("owner create: %v", err)
  	}

  	keys := store.NewAPIKeyRepo(db.Pool)
  	in := store.APIKey{
  		ID:      "key_a1b2",
  		OwnerID: owner.ID,
  		KeyHash: []byte("hash-bytes-32"),
  		Name:    "ci",
  		Scopes:  []string{"reader", "publisher"},
  	}
  	if err := keys.Create(ctx, in); err != nil {
  		t.Fatalf("key create: %v", err)
  	}

  	got, err := keys.GetByID(ctx, "key_a1b2")
  	if err != nil {
  		t.Fatalf("get by id: %v", err)
  	}
  	if got.OwnerID != owner.ID {
  		t.Fatalf("owner id = %v, want %v", got.OwnerID, owner.ID)
  	}
  	if len(got.Scopes) != 2 || got.Scopes[0] != "reader" || got.Scopes[1] != "publisher" {
  		t.Fatalf("scopes = %v, want [reader publisher]", got.Scopes)
  	}
  	if got.LastUsedAt != nil || got.RevokedAt != nil {
  		t.Fatalf("last_used_at/revoked_at should be nil, got %v / %v", got.LastUsedAt, got.RevokedAt)
  	}

  	now := time.Now().UTC().Truncate(time.Millisecond)
  	if err := keys.TouchLastUsed(ctx, "key_a1b2", now); err != nil {
  		t.Fatalf("touch: %v", err)
  	}
  	if err := keys.Revoke(ctx, "key_a1b2", now); err != nil {
  		t.Fatalf("revoke: %v", err)
  	}

  	got, err = keys.GetByID(ctx, "key_a1b2")
  	if err != nil {
  		t.Fatalf("get by id (2): %v", err)
  	}
  	if got.LastUsedAt == nil || !got.LastUsedAt.Equal(now) {
  		t.Fatalf("last_used_at = %v, want %v", got.LastUsedAt, now)
  	}
  	if got.RevokedAt == nil || !got.RevokedAt.Equal(now) {
  		t.Fatalf("revoked_at = %v, want %v", got.RevokedAt, now)
  	}
  }

  func TestAPIKeyRepoNotFound(t *testing.T) {
  	db := newTestDB(t)
  	_, err := store.NewAPIKeyRepo(db.Pool).GetByID(context.Background(), "key_missing")
  	if !errors.Is(err, store.ErrNotFound) {
  		t.Fatalf("err = %v, want ErrNotFound", err)
  	}
  }

  func TestAPIKeyRepoDuplicateHashConflict(t *testing.T) {
  	db := newTestDB(t)
  	ctx := context.Background()
  	owner, _ := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
  	keys := store.NewAPIKeyRepo(db.Pool)
  	base := store.APIKey{
  		ID: "key_a1b2", OwnerID: owner.ID, KeyHash: []byte("same-hash"),
  		Name: "ci", Scopes: []string{"reader"},
  	}
  	if err := keys.Create(ctx, base); err != nil {
  		t.Fatalf("first create: %v", err)
  	}
  	dup := base
  	dup.ID = "key_c3d4" // different id, same key_hash (UNIQUE)
  	if err := keys.Create(ctx, dup); !errors.Is(err, store.ErrConflict) {
  		t.Fatalf("err = %v, want ErrConflict", err)
  	}
  }
  ```

- [ ] Run it and watch it FAIL to compile:
  ```bash
  go test -tags=integration ./internal/store/
  ```
  Expected: `undefined: store.NewAPIKeyRepo`.

- [ ] Create `internal/store/apikeys.go` (row type + repo; `Create` maps a duplicate `key_hash` to `ErrConflict`):
  ```go
  package store

  import (
  	"context"
  	"errors"
  	"time"

  	"github.com/google/uuid"
  	"github.com/jackc/pgx/v5"
  )

  // APIKey is the api_keys row.
  type APIKey struct {
  	ID         string
  	OwnerID    uuid.UUID
  	KeyHash    []byte
  	Name       string
  	Scopes     []string
  	CreatedAt  time.Time
  	LastUsedAt *time.Time
  	RevokedAt  *time.Time
  }

  type APIKeyRepo struct{ q Queryer }

  // NewAPIKeyRepo binds an APIKeyRepo to any Queryer (pool or tx).
  func NewAPIKeyRepo(q Queryer) *APIKeyRepo { return &APIKeyRepo{q: q} }

  func (r *APIKeyRepo) Create(ctx context.Context, k APIKey) error {
  	_, err := r.q.Exec(ctx,
  		`INSERT INTO api_keys (id, owner_id, key_hash, name, scopes)
  		 VALUES ($1, $2, $3, $4, $5)`,
  		k.ID, k.OwnerID, k.KeyHash, k.Name, k.Scopes,
  	)
  	return mapErr(err)
  }

  func (r *APIKeyRepo) GetByID(ctx context.Context, id string) (APIKey, error) {
  	var k APIKey
  	err := r.q.QueryRow(ctx,
  		`SELECT id, owner_id, key_hash, name, scopes,
  		        created_at, last_used_at, revoked_at
  		 FROM api_keys WHERE id = $1`, id,
  	).Scan(&k.ID, &k.OwnerID, &k.KeyHash, &k.Name, &k.Scopes,
  		&k.CreatedAt, &k.LastUsedAt, &k.RevokedAt)
  	if errors.Is(err, pgx.ErrNoRows) {
  		return APIKey{}, ErrNotFound
  	}
  	return k, err
  }

  func (r *APIKeyRepo) TouchLastUsed(ctx context.Context, id string, at time.Time) error {
  	_, err := r.q.Exec(ctx,
  		`UPDATE api_keys SET last_used_at = $2 WHERE id = $1`, id, at)
  	return err
  }

  func (r *APIKeyRepo) Revoke(ctx context.Context, id string, at time.Time) error {
  	_, err := r.q.Exec(ctx,
  		`UPDATE api_keys SET revoked_at = $2 WHERE id = $1`, id, at)
  	return err
  }
  ```

- [ ] Run it and watch it PASS:
  ```bash
  go test -tags=integration -race ./internal/store/
  ```
  Expected: `ok` — API key tests pass.

- [ ] Lint and commit:
  ```bash
  golangci-lint run ./...
  git add internal/store/apikeys.go internal/store/repos_integration_test.go
  git commit -m "feat(store): add api-key row type and repository"
  ```

---

### Task 2.6 — `Pack` row type + `PackRepo` (keyset pagination)

**Files**
- Create: `internal/store/packs.go`
- Modify (append): `internal/store/repos_integration_test.go`

- [ ] **Modify** `internal/store/repos_integration_test.go` — after the closing `}` of `TestAPIKeyRepoDuplicateHashConflict`, append (uses `time.RFC3339Nano` to build the next-page cursor from the last row's `created_at`):
  ```go
  func TestPackRepoCreateGetUpdate(t *testing.T) {
  	db := newTestDB(t)
  	ctx := context.Background()
  	owner, err := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
  	if err != nil {
  		t.Fatalf("owner: %v", err)
  	}
  	packs := store.NewPackRepo(db.Pool)

  	created, err := packs.Create(ctx, "web-scraper", "scrape things", owner.ID)
  	if err != nil {
  		t.Fatalf("create: %v", err)
  	}
  	if created.Name != "web-scraper" || created.Description != "scrape things" {
  		t.Fatalf("unexpected pack: %+v", created)
  	}
  	if created.OwnerID != owner.ID {
  		t.Fatalf("owner id = %v, want %v", created.OwnerID, owner.ID)
  	}

  	if err := packs.UpdateDescription(ctx, created.ID, "scrape better"); err != nil {
  		t.Fatalf("update desc: %v", err)
  	}
  	got, err := packs.GetByName(ctx, "web-scraper")
  	if err != nil {
  		t.Fatalf("get by name: %v", err)
  	}
  	if got.Description != "scrape better" {
  		t.Fatalf("description = %q, want %q", got.Description, "scrape better")
  	}
  }

  func TestPackRepoGetByNameNotFound(t *testing.T) {
  	db := newTestDB(t)
  	_, err := store.NewPackRepo(db.Pool).GetByName(context.Background(), "nope")
  	if !errors.Is(err, store.ErrNotFound) {
  		t.Fatalf("err = %v, want ErrNotFound", err)
  	}
  }

  func TestPackRepoDuplicateNameConflict(t *testing.T) {
  	db := newTestDB(t)
  	ctx := context.Background()
  	owner, _ := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
  	packs := store.NewPackRepo(db.Pool)
  	if _, err := packs.Create(ctx, "dup", "", owner.ID); err != nil {
  		t.Fatalf("first create: %v", err)
  	}
  	if _, err := packs.Create(ctx, "dup", "", owner.ID); !errors.Is(err, store.ErrConflict) {
  		t.Fatalf("err = %v, want ErrConflict on duplicate name", err)
  	}
  }

  func TestPackRepoListPaginatesByKeyset(t *testing.T) {
  	db := newTestDB(t)
  	ctx := context.Background()
  	owner, _ := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
  	packs := store.NewPackRepo(db.Pool)
  	for _, n := range []string{"alpha", "bravo", "charlie", "delta"} {
  		if _, err := packs.Create(ctx, n, "", owner.ID); err != nil {
  			t.Fatalf("seed %s: %v", n, err)
  		}
  	}

  	page1, err := packs.List(ctx, store.PageParams{Limit: 2}, "")
  	if err != nil {
  		t.Fatalf("page1: %v", err)
  	}
  	if len(page1) != 2 {
  		t.Fatalf("page1 len = %d, want 2", len(page1))
  	}
  	last := page1[len(page1)-1]
  	cursor := store.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID)

  	page2, err := packs.List(ctx, store.PageParams{Limit: 2, Cursor: cursor}, "")
  	if err != nil {
  		t.Fatalf("page2: %v", err)
  	}
  	if len(page2) != 2 {
  		t.Fatalf("page2 len = %d, want 2", len(page2))
  	}
  	for _, a := range page1 {
  		for _, b := range page2 {
  			if a.ID == b.ID {
  				t.Fatalf("pack %q appeared on both pages", a.Name)
  			}
  		}
  	}

  	filtered, err := packs.List(ctx, store.PageParams{Limit: 50}, "har")
  	if err != nil {
  		t.Fatalf("filtered: %v", err)
  	}
  	if len(filtered) != 1 || filtered[0].Name != "charlie" {
  		t.Fatalf("q=har returned %+v, want [charlie]", filtered)
  	}
  }
  ```

- [ ] Run it and watch it FAIL to compile:
  ```bash
  go test -tags=integration ./internal/store/
  ```
  Expected: `undefined: store.NewPackRepo`.

- [ ] Create `internal/store/packs.go`. `Create` maps a duplicate `packs.name` to `ErrConflict`; `List` keyset-paginates on `(created_at, id)` (matching `idx_packs_page`), casting the decoded string sort key to `timestamptz`:
  ```go
  package store

  import (
  	"context"
  	"errors"
  	"time"

  	"github.com/google/uuid"
  	"github.com/jackc/pgx/v5"
  )

  // Pack is the packs row.
  type Pack struct {
  	ID          uuid.UUID
  	Name        string
  	Description string
  	OwnerID     uuid.UUID
  	CreatedAt   time.Time
  	UpdatedAt   time.Time
  }

  type PackRepo struct{ q Queryer }

  // NewPackRepo binds a PackRepo to any Queryer (pool or tx).
  func NewPackRepo(q Queryer) *PackRepo { return &PackRepo{q: q} }

  const selectPack = `SELECT id, name, description, owner_id, created_at, updated_at FROM packs`

  func scanPack(row pgx.Row) (Pack, error) {
  	var p Pack
  	err := row.Scan(&p.ID, &p.Name, &p.Description, &p.OwnerID, &p.CreatedAt, &p.UpdatedAt)
  	return p, err
  }

  func (r *PackRepo) GetByName(ctx context.Context, name string) (Pack, error) {
  	p, err := scanPack(r.q.QueryRow(ctx, selectPack+` WHERE name = $1`, name))
  	if errors.Is(err, pgx.ErrNoRows) {
  		return Pack{}, ErrNotFound
  	}
  	return p, err
  }

  func (r *PackRepo) Create(ctx context.Context, name, description string, ownerID uuid.UUID) (Pack, error) {
  	p, err := scanPack(r.q.QueryRow(ctx,
  		`INSERT INTO packs (name, description, owner_id) VALUES ($1, $2, $3)
  		 RETURNING id, name, description, owner_id, created_at, updated_at`,
  		name, description, ownerID))
  	return p, mapErr(err)
  }

  func (r *PackRepo) UpdateDescription(ctx context.Context, id uuid.UUID, description string) error {
  	_, err := r.q.Exec(ctx,
  		`UPDATE packs SET description = $2, updated_at = now() WHERE id = $1`,
  		id, description)
  	return err
  }

  func (r *PackRepo) List(ctx context.Context, p PageParams, q string) ([]Pack, error) {
  	limit := clampLimit(p.Limit)
  	var (
  		rows pgx.Rows
  		err  error
  	)
  	if p.Cursor == "" {
  		rows, err = r.q.Query(ctx,
  			selectPack+`
  			 WHERE ($1 = '' OR name ILIKE '%' || $1 || '%')
  			 ORDER BY created_at, id
  			 LIMIT $2`,
  			q, limit)
  	} else {
  		sortKey, id, derr := DecodeCursor(p.Cursor)
  		if derr != nil {
  			return nil, derr
  		}
  		rows, err = r.q.Query(ctx,
  			selectPack+`
  			 WHERE ($1 = '' OR name ILIKE '%' || $1 || '%')
  			   AND (created_at, id) > ($3::timestamptz, $4)
  			 ORDER BY created_at, id
  			 LIMIT $2`,
  			q, limit, sortKey, id)
  	}
  	if err != nil {
  		return nil, err
  	}
  	defer rows.Close()

  	var out []Pack
  	for rows.Next() {
  		pk, serr := scanPack(rows)
  		if serr != nil {
  			return nil, serr
  		}
  		out = append(out, pk)
  	}
  	return out, rows.Err()
  }
  ```

- [ ] Run it and watch it PASS:
  ```bash
  go test -tags=integration -race ./internal/store/
  ```
  Expected: `ok` — all pack tests pass.

- [ ] Lint and commit:
  ```bash
  golangci-lint run ./...
  git add internal/store/packs.go internal/store/repos_integration_test.go
  git commit -m "feat(store): add pack row type and repository with keyset pagination"
  ```

---

### Task 2.7 — `Blob` row type + `BlobRepo` (`ON CONFLICT DO NOTHING`)

**Files**
- Create: `internal/store/blobs.go`
- Modify (append): `internal/store/repos_integration_test.go`

- [ ] **Modify** `internal/store/repos_integration_test.go` — after the closing `}` of `TestPackRepoListPaginatesByKeyset`, append:
  ```go
  func TestBlobRepoUpsertDedup(t *testing.T) {
  	db := newTestDB(t)
  	ctx := context.Background()
  	blobs := store.NewBlobRepo(db.Pool)

  	b := store.Blob{
  		Digest:    "sha256:aaaa",
  		SizeBytes: 40213,
  		S3Key:     "skills/sha256/aa/aaaa.tar.gz",
  	}
  	if err := blobs.Upsert(ctx, b); err != nil {
  		t.Fatalf("first upsert: %v", err)
  	}
  	// Second upsert of the same digest is a no-op, never an error (dedup).
  	dup := b
  	dup.S3Key = "skills/sha256/aa/DIFFERENT.tar.gz"
  	if err := blobs.Upsert(ctx, dup); err != nil {
  		t.Fatalf("dedup upsert: %v", err)
  	}

  	got, err := blobs.Get(ctx, "sha256:aaaa")
  	if err != nil {
  		t.Fatalf("get: %v", err)
  	}
  	if got.SizeBytes != 40213 {
  		t.Fatalf("size = %d, want 40213", got.SizeBytes)
  	}
  	// DO NOTHING => original row wins, second S3Key ignored.
  	if got.S3Key != "skills/sha256/aa/aaaa.tar.gz" {
  		t.Fatalf("s3_key = %q, want original", got.S3Key)
  	}
  }

  func TestBlobRepoGetNotFound(t *testing.T) {
  	db := newTestDB(t)
  	_, err := store.NewBlobRepo(db.Pool).Get(context.Background(), "sha256:missing")
  	if !errors.Is(err, store.ErrNotFound) {
  		t.Fatalf("err = %v, want ErrNotFound", err)
  	}
  }
  ```

- [ ] Run it and watch it FAIL to compile:
  ```bash
  go test -tags=integration ./internal/store/
  ```
  Expected: `undefined: store.NewBlobRepo`.

- [ ] Create `internal/store/blobs.go`. `Upsert` uses `ON CONFLICT (digest) DO NOTHING`, so a repeat digest is a dedup no-op rather than a conflict — no `mapErr` needed:
  ```go
  package store

  import (
  	"context"
  	"errors"
  	"time"

  	"github.com/jackc/pgx/v5"
  )

  // Blob is the blobs row.
  type Blob struct {
  	Digest    string
  	SizeBytes int64
  	S3Key     string
  	CreatedAt time.Time
  }

  type BlobRepo struct{ q Queryer }

  // NewBlobRepo binds a BlobRepo to any Queryer (pool or tx).
  func NewBlobRepo(q Queryer) *BlobRepo { return &BlobRepo{q: q} }

  func (r *BlobRepo) Get(ctx context.Context, digest string) (Blob, error) {
  	var b Blob
  	err := r.q.QueryRow(ctx,
  		`SELECT digest, size_bytes, s3_key, created_at FROM blobs WHERE digest = $1`,
  		digest,
  	).Scan(&b.Digest, &b.SizeBytes, &b.S3Key, &b.CreatedAt)
  	if errors.Is(err, pgx.ErrNoRows) {
  		return Blob{}, ErrNotFound
  	}
  	return b, err
  }

  func (r *BlobRepo) Upsert(ctx context.Context, b Blob) error {
  	_, err := r.q.Exec(ctx,
  		`INSERT INTO blobs (digest, size_bytes, s3_key) VALUES ($1, $2, $3)
  		 ON CONFLICT (digest) DO NOTHING`,
  		b.Digest, b.SizeBytes, b.S3Key,
  	)
  	return err
  }
  ```

- [ ] Run it and watch it PASS:
  ```bash
  go test -tags=integration -race ./internal/store/
  ```
  Expected: `ok` — blob tests pass.

- [ ] Lint and commit:
  ```bash
  golangci-lint run ./...
  git add internal/store/blobs.go internal/store/repos_integration_test.go
  git commit -m "feat(store): add content-addressed blob row type and repository"
  ```

---

### Task 2.8 — `Version` row type + `VersionRepo` (`Insert`, `GetByVersion`, `ListForResolve`, `List`, `SetYanked`)

**Files**
- Create: `internal/store/versions.go`
- Modify (append): `internal/store/repos_integration_test.go` (seed helpers + version tests)

- [ ] **Modify** `internal/store/repos_integration_test.go` — after the closing `}` of `TestBlobRepoGetNotFound`, append the seed helpers and FAILING version tests. Versions carry FKs to `packs`, `blobs`, `api_keys`, so the helper seeds those first:
  ```go
  // seedVersionDeps creates an owner, key, pack, and blob so versions can be
  // inserted. Returns the pack id, blob digest, and key id.
  func seedVersionDeps(t *testing.T, db *store.DB) (packID uuid.UUID, digest, keyID string) {
  	t.Helper()
  	ctx := context.Background()
  	owner, err := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
  	if err != nil {
  		t.Fatalf("owner: %v", err)
  	}
  	keyID = "key_a1b2"
  	if err := store.NewAPIKeyRepo(db.Pool).Create(ctx, store.APIKey{
  		ID: keyID, OwnerID: owner.ID, KeyHash: []byte("h"), Name: "ci",
  		Scopes: []string{"publisher"},
  	}); err != nil {
  		t.Fatalf("key: %v", err)
  	}
  	pack, err := store.NewPackRepo(db.Pool).Create(ctx, "web-scraper", "", owner.ID)
  	if err != nil {
  		t.Fatalf("pack: %v", err)
  	}
  	digest = "sha256:aaaa"
  	if err := store.NewBlobRepo(db.Pool).Upsert(ctx, store.Blob{
  		Digest: digest, SizeBytes: 10, S3Key: "skills/sha256/aa/aaaa.tar.gz",
  	}); err != nil {
  		t.Fatalf("blob: %v", err)
  	}
  	return pack.ID, digest, keyID
  }

  func mkVersion(packID uuid.UUID, digest, keyID, v string, maj, minr, pat int, pre string) store.Version {
  	return store.Version{
  		PackID:       packID,
  		Version:      v,
  		Major:        maj,
  		Minor:        minr,
  		Patch:        pat,
  		Prerelease:   pre,
  		IsPrerelease: pre != "",
  		BlobDigest:   digest,
  		SizeBytes:    10,
  		Manifest:     []byte(`{"name":"web-scraper","description":"x"}`),
  		Files:        []byte(`["SKILL.md"]`),
  		PublishedBy:  keyID,
  	}
  }

  func TestVersionRepoInsertGet(t *testing.T) {
  	db := newTestDB(t)
  	ctx := context.Background()
  	packID, digest, keyID := seedVersionDeps(t, db)
  	vers := store.NewVersionRepo(db.Pool)

  	if err := vers.Insert(ctx, mkVersion(packID, digest, keyID, "1.2.0", 1, 2, 0, "")); err != nil {
  		t.Fatalf("insert: %v", err)
  	}

  	got, err := vers.GetByVersion(ctx, packID, "1.2.0")
  	if err != nil {
  		t.Fatalf("get: %v", err)
  	}
  	if got.Major != 1 || got.Minor != 2 || got.Patch != 0 {
  		t.Fatalf("semver cols = %d.%d.%d, want 1.2.0", got.Major, got.Minor, got.Patch)
  	}
  	if got.ID == uuid.Nil {
  		t.Fatal("expected generated version id")
  	}
  	if string(got.Manifest) == "" || string(got.Files) == "" {
  		t.Fatal("manifest/files jsonb did not round-trip")
  	}

  	// UNIQUE(pack_id, version) rejects a re-insert, surfaced as ErrConflict.
  	if err := vers.Insert(ctx, mkVersion(packID, digest, keyID, "1.2.0", 1, 2, 0, "")); !errors.Is(err, store.ErrConflict) {
  		t.Fatalf("err = %v, want ErrConflict on duplicate (pack_id, version)", err)
  	}
  }

  func TestVersionRepoGetNotFound(t *testing.T) {
  	db := newTestDB(t)
  	packID, _, _ := seedVersionDeps(t, db)
  	_, err := store.NewVersionRepo(db.Pool).GetByVersion(context.Background(), packID, "9.9.9")
  	if !errors.Is(err, store.ErrNotFound) {
  		t.Fatalf("err = %v, want ErrNotFound", err)
  	}
  }

  func TestVersionRepoListForResolveExcludesYanked(t *testing.T) {
  	db := newTestDB(t)
  	ctx := context.Background()
  	packID, digest, keyID := seedVersionDeps(t, db)
  	vers := store.NewVersionRepo(db.Pool)

  	must := func(v store.Version) {
  		if err := vers.Insert(ctx, v); err != nil {
  			t.Fatalf("insert %s: %v", v.Version, err)
  		}
  	}
  	must(mkVersion(packID, digest, keyID, "1.0.0", 1, 0, 0, ""))
  	must(mkVersion(packID, digest, keyID, "1.1.0", 1, 1, 0, ""))
  	must(mkVersion(packID, digest, keyID, "1.2.0-rc.1", 1, 2, 0, "rc.1"))

  	v110, err := vers.GetByVersion(ctx, packID, "1.1.0")
  	if err != nil {
  		t.Fatalf("get 1.1.0: %v", err)
  	}
  	reason := "bad build"
  	if err := vers.SetYanked(ctx, v110.ID, true, &reason); err != nil {
  		t.Fatalf("set yanked: %v", err)
  	}

  	cands, err := vers.ListForResolve(ctx, packID)
  	if err != nil {
  		t.Fatalf("list for resolve: %v", err)
  	}
  	if len(cands) != 2 {
  		t.Fatalf("candidate count = %d, want 2 (yanked excluded)", len(cands))
  	}
  	// Coarse order: stable ranks above prerelease.
  	if cands[0].IsPrerelease {
  		t.Fatal("expected a stable version first (coarse index order)")
  	}
  	if !cands[len(cands)-1].IsPrerelease {
  		t.Fatal("expected the prerelease last")
  	}
  }

  func TestVersionRepoListPagination(t *testing.T) {
  	db := newTestDB(t)
  	ctx := context.Background()
  	packID, digest, keyID := seedVersionDeps(t, db)
  	vers := store.NewVersionRepo(db.Pool)
  	for _, v := range []struct {
  		s      string
  		ma, mi int
  	}{{"1.0.0", 1, 0}, {"1.1.0", 1, 1}, {"1.2.0", 1, 2}} {
  		if err := vers.Insert(ctx, mkVersion(packID, digest, keyID, v.s, v.ma, v.mi, 0, "")); err != nil {
  			t.Fatalf("insert %s: %v", v.s, err)
  		}
  	}

  	page1, err := vers.List(ctx, packID, store.PageParams{Limit: 2}, false)
  	if err != nil {
  		t.Fatalf("page1: %v", err)
  	}
  	if len(page1) != 2 {
  		t.Fatalf("page1 len = %d, want 2", len(page1))
  	}
  	last := page1[len(page1)-1]
  	page2, err := vers.List(ctx, packID,
  		store.PageParams{Limit: 2, Cursor: store.EncodeCursor(last.PublishedAt.UTC().Format(time.RFC3339Nano), last.ID)}, false)
  	if err != nil {
  		t.Fatalf("page2: %v", err)
  	}
  	if len(page2) != 1 {
  		t.Fatalf("page2 len = %d, want 1", len(page2))
  	}
  }
  ```

- [ ] Run it and watch it FAIL to compile:
  ```bash
  go test -tags=integration ./internal/store/
  ```
  Expected: `undefined: store.NewVersionRepo`.

- [ ] Create `internal/store/versions.go`. `Insert` maps a duplicate `(pack_id, version)` to `ErrConflict` — the immutability/concurrency arbiter the publish pipeline branches on. `manifest`/`files` are jsonb — pass them as strings with an explicit `::jsonb` cast so pgx does not encode `[]byte` as `bytea`. `ListForResolve` uses `idx_versions_resolve`'s coarse order; `List` keyset-paginates on `(published_at, id)` (matching `idx_versions_page`), casting the decoded string sort key to `timestamptz`:
  ```go
  package store

  import (
  	"context"
  	"errors"
  	"time"

  	"github.com/google/uuid"
  	"github.com/jackc/pgx/v5"
  )

  // Version is the versions row. Manifest/Files are raw jsonb payloads.
  type Version struct {
  	ID           uuid.UUID
  	PackID       uuid.UUID
  	Version      string
  	Major        int
  	Minor        int
  	Patch        int
  	Prerelease   string
  	IsPrerelease bool
  	BlobDigest   string
  	SizeBytes    int64
  	Manifest     []byte
  	Files        []byte
  	Yanked       bool
  	YankedReason *string
  	PublishedBy  string
  	PublishedAt  time.Time
  }

  type VersionRepo struct{ q Queryer }

  // NewVersionRepo binds a VersionRepo to any Queryer (pool or tx).
  func NewVersionRepo(q Queryer) *VersionRepo { return &VersionRepo{q: q} }

  const selectVersion = `SELECT id, pack_id, version, major, minor, patch, prerelease,
  	is_prerelease, blob_digest, size_bytes, manifest, files, yanked, yanked_reason,
  	published_by, published_at FROM versions`

  func scanVersion(row pgx.Row) (Version, error) {
  	var v Version
  	err := row.Scan(&v.ID, &v.PackID, &v.Version, &v.Major, &v.Minor, &v.Patch,
  		&v.Prerelease, &v.IsPrerelease, &v.BlobDigest, &v.SizeBytes, &v.Manifest,
  		&v.Files, &v.Yanked, &v.YankedReason, &v.PublishedBy, &v.PublishedAt)
  	return v, err
  }

  func (r *VersionRepo) Insert(ctx context.Context, v Version) error {
  	_, err := r.q.Exec(ctx,
  		`INSERT INTO versions
  		   (pack_id, version, major, minor, patch, prerelease, is_prerelease,
  		    blob_digest, size_bytes, manifest, files, yanked, yanked_reason, published_by)
  		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,$11::jsonb,$12,$13,$14)`,
  		v.PackID, v.Version, v.Major, v.Minor, v.Patch, v.Prerelease, v.IsPrerelease,
  		v.BlobDigest, v.SizeBytes, string(v.Manifest), string(v.Files),
  		v.Yanked, v.YankedReason, v.PublishedBy,
  	)
  	return mapErr(err)
  }

  func (r *VersionRepo) GetByVersion(ctx context.Context, packID uuid.UUID, version string) (Version, error) {
  	v, err := scanVersion(r.q.QueryRow(ctx,
  		selectVersion+` WHERE pack_id = $1 AND version = $2`, packID, version))
  	if errors.Is(err, pgx.ErrNoRows) {
  		return Version{}, ErrNotFound
  	}
  	return v, err
  }

  func (r *VersionRepo) ListForResolve(ctx context.Context, packID uuid.UUID) ([]Version, error) {
  	rows, err := r.q.Query(ctx,
  		selectVersion+`
  		 WHERE pack_id = $1 AND yanked = false
  		 ORDER BY is_prerelease, major DESC, minor DESC, patch DESC`, packID)
  	if err != nil {
  		return nil, err
  	}
  	return collectVersions(rows)
  }

  func (r *VersionRepo) List(ctx context.Context, packID uuid.UUID, p PageParams, includeYanked bool) ([]Version, error) {
  	limit := clampLimit(p.Limit)
  	var (
  		rows pgx.Rows
  		err  error
  	)
  	if p.Cursor == "" {
  		rows, err = r.q.Query(ctx,
  			selectVersion+`
  			 WHERE pack_id = $1 AND ($3 OR yanked = false)
  			 ORDER BY published_at, id
  			 LIMIT $2`,
  			packID, limit, includeYanked)
  	} else {
  		sortKey, id, derr := DecodeCursor(p.Cursor)
  		if derr != nil {
  			return nil, derr
  		}
  		rows, err = r.q.Query(ctx,
  			selectVersion+`
  			 WHERE pack_id = $1 AND ($3 OR yanked = false)
  			   AND (published_at, id) > ($4::timestamptz, $5)
  			 ORDER BY published_at, id
  			 LIMIT $2`,
  			packID, limit, includeYanked, sortKey, id)
  	}
  	if err != nil {
  		return nil, err
  	}
  	return collectVersions(rows)
  }

  func (r *VersionRepo) SetYanked(ctx context.Context, id uuid.UUID, yanked bool, reason *string) error {
  	_, err := r.q.Exec(ctx,
  		`UPDATE versions SET yanked = $2, yanked_reason = $3 WHERE id = $1`,
  		id, yanked, reason)
  	return err
  }

  func collectVersions(rows pgx.Rows) ([]Version, error) {
  	defer rows.Close()
  	var out []Version
  	for rows.Next() {
  		v, err := scanVersion(rows)
  		if err != nil {
  			return nil, err
  		}
  		out = append(out, v)
  	}
  	return out, rows.Err()
  }
  ```

- [ ] Run it and watch it PASS:
  ```bash
  go test -tags=integration -race ./internal/store/
  ```
  Expected: `ok` — all version tests pass.

- [ ] Lint and commit:
  ```bash
  golangci-lint run ./...
  git add internal/store/versions.go internal/store/repos_integration_test.go
  git commit -m "feat(store): add version row type and repository (resolve, list, yank)"
  ```

---

### Task 2.9 — `RunTx` + `TxRepos` (transactional publish path)

**Files**
- Create: `internal/store/tx.go`
- Modify (append): `internal/store/repos_integration_test.go`

- [ ] **Modify** `internal/store/repos_integration_test.go` — after the closing `}` of `TestVersionRepoListPagination`, append the FAILING tx tests (commit persists the full tuple; a returned error rolls it back):
  ```go
  func TestRunTxCommitsPublishTuple(t *testing.T) {
  	db := newTestDB(t)
  	ctx := context.Background()

  	// Seed owner + key + pack outside the tx (publish reuses these).
  	owner, _ := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
  	_ = store.NewAPIKeyRepo(db.Pool).Create(ctx, store.APIKey{
  		ID: "key_a1b2", OwnerID: owner.ID, KeyHash: []byte("h"),
  		Name: "ci", Scopes: []string{"publisher"},
  	})
  	pack, _ := store.NewPackRepo(db.Pool).Create(ctx, "web-scraper", "", owner.ID)

  	err := db.RunTx(ctx, func(ctx context.Context, tr store.TxRepos) error {
  		if err := tr.Blobs.Upsert(ctx, store.Blob{
  			Digest: "sha256:bbbb", SizeBytes: 10, S3Key: "skills/sha256/bb/bbbb.tar.gz",
  		}); err != nil {
  			return err
  		}
  		return tr.Versions.Insert(ctx, store.Version{
  			PackID: pack.ID, Version: "1.0.0", Major: 1, Minor: 0, Patch: 0,
  			BlobDigest: "sha256:bbbb", SizeBytes: 10,
  			Manifest: []byte(`{"name":"web-scraper","description":"x"}`),
  			Files:    []byte(`["SKILL.md"]`), PublishedBy: "key_a1b2",
  		})
  	})
  	if err != nil {
  		t.Fatalf("RunTx: %v", err)
  	}

  	if _, err := store.NewVersionRepo(db.Pool).GetByVersion(ctx, pack.ID, "1.0.0"); err != nil {
  		t.Fatalf("version not committed: %v", err)
  	}
  	if _, err := store.NewBlobRepo(db.Pool).Get(ctx, "sha256:bbbb"); err != nil {
  		t.Fatalf("blob not committed: %v", err)
  	}
  }

  func TestRunTxRollsBackOnError(t *testing.T) {
  	db := newTestDB(t)
  	ctx := context.Background()
  	owner, _ := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")

  	sentinel := errors.New("boom")
  	err := db.RunTx(ctx, func(ctx context.Context, tr store.TxRepos) error {
  		if _, cerr := tr.Packs.Create(ctx, "rolled-back", "", owner.ID); cerr != nil {
  			return cerr
  		}
  		return sentinel // force rollback
  	})
  	if !errors.Is(err, sentinel) {
  		t.Fatalf("RunTx err = %v, want sentinel", err)
  	}

  	if _, err := store.NewPackRepo(db.Pool).GetByName(ctx, "rolled-back"); !errors.Is(err, store.ErrNotFound) {
  		t.Fatalf("pack should have rolled back, got err = %v", err)
  	}
  }
  ```

- [ ] Run it and watch it FAIL to compile:
  ```bash
  go test -tags=integration ./internal/store/
  ```
  Expected: `undefined: store.TxRepos`, `db.RunTx undefined`.

- [ ] Create `internal/store/tx.go`. `TxRepos` bundles the concrete repos bound to a single `pgx.Tx` via the same free constructors:
  ```go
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
  ```

- [ ] Run it and watch it PASS:
  ```bash
  go test -tags=integration -race ./internal/store/
  ```
  Expected: `ok` — `TestRunTxCommitsPublishTuple`, `TestRunTxRollsBackOnError` pass.

- [ ] Lint and commit:
  ```bash
  golangci-lint run ./...
  git add internal/store/tx.go internal/store/repos_integration_test.go
  git commit -m "feat(store): add RunTx and transactional repo bundle"
  ```

---

### Task 2.10 — `registry migrate up|down` subcommand

**Files**
- Create: `cmd/registry/migrate.go`
- Modify: `cmd/registry/main.go` (add `context` import + `case "migrate"` arm)
- Create (Test): `cmd/registry/migrate_integration_test.go` (build tag `integration`, `package main`)

- [ ] Write the FAILING integration test `cmd/registry/migrate_integration_test.go`. It drives the handler directly against a throwaway Postgres (its own helper, `startPG`, since `cmd/registry` is a separate package from the store harness):
  ```go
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
  ```

- [ ] Run it and watch it FAIL to compile:
  ```bash
  go test -tags=integration ./cmd/registry/
  ```
  Expected: `undefined: runMigrate`.

- [ ] Create the handler `cmd/registry/migrate.go` (takes the DSN explicitly so the test needs no env vars; `main.go` passes `cfg.DatabaseURL`):
  ```go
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
  ```

- [ ] **Modify** `cmd/registry/main.go` — after the line `import (`, add the `context` import:
  ```go
  	"context"
  ```
  (gofmt/goimports keeps the block sorted; `context` sorts before `fmt`.)

- [ ] **Modify** `cmd/registry/main.go` — after the line `		return serve(cfg, logger)`, add the migrate dispatch arm inside the `switch args[0]` block:
  ```go
  	case "migrate":
  		cfg, err := config.Load()
  		if err != nil {
  			return err
  		}
  		return runMigrate(context.Background(), args[1:], cfg.DatabaseURL)
  ```

- [ ] Run the subcommand test and watch it PASS:
  ```bash
  go test -tags=integration -race ./cmd/registry/
  ```
  Expected: `ok  github.com/Jpgomesf/agent-skill-registry/cmd/registry`.

- [ ] Confirm the whole module still builds and vets:
  ```bash
  go build ./... && go vet ./...
  ```

- [ ] Lint and commit:
  ```bash
  golangci-lint run ./...
  git add cmd/registry/migrate.go cmd/registry/main.go cmd/registry/migrate_integration_test.go
  git commit -m "feat(cmd): add registry migrate up/down subcommand"
  ```

---

### Milestone exit — prove the green build

Run every gate from the worktree root (`../asr-day-02`) and confirm each is green:

- [ ] Build: `go build ./...` — exit 0.
- [ ] Vet: `go vet ./...` — no findings.
- [ ] Lint: `golangci-lint run ./...` — clean.
- [ ] Unit tests (no Docker): `go test ./...` — `internal/store` `mapErr`/pagination tests pass; other packages `ok`/`no test files`.
- [ ] Integration tests under race (Docker required): `go test -tags=integration -race ./...` — `internal/store` and `cmd/registry` both `ok`. Exercises: migrate up/down (idempotent + advisory-lock guarded), owner/apikey/pack/blob/version round-trips via the free `store.NewXxxRepo(db.Pool)` constructors, keyset pagination (packs + versions) with the string-cursor codec, blob dedup (`ON CONFLICT DO NOTHING`), yank-excludes-from-resolve, `UNIQUE(name)`/`UNIQUE(key_hash)`/`UNIQUE(pack_id, version)` violations mapping to `store.ErrConflict`, `RunTx` commit + rollback, and the `registry migrate` subcommand.
- [ ] Tidy check: `go mod tidy && git diff --exit-code go.mod go.sum` — no drift.
- [ ] Downstream surface exists: `git grep -n 'func New.*Repo' internal/store` shows exactly five free constructors (`NewOwnerRepo`/`NewAPIKeyRepo`/`NewPackRepo`/`NewBlobRepo`/`NewVersionRepo`); `store.ErrNotFound`, `store.ErrConflict`, `store.TxRepos`, `store.PageParams`, `store.EncodeCursor`, `store.DecodeCursor`, `store.MigrateUp`, `store.MigrateDown` all exported. No `db.Owners()`-style accessor exists (`git grep -n 'func (db \*DB) Owners' internal/store` returns nothing).
- [ ] Commit series is clean: `git log --oneline feat/day-02-store-migrations` shows the ten Conventional Commits with no `Co-Authored-By` lines.
- [ ] Hand off to the validation agent before merging `feat/day-02-store-migrations` into `main`; remove the worktree post-merge with `git worktree remove ../asr-day-02`.

---

## Milestone: Day 03 — Blob store (S3/MinIO, content-addressed)

> **Worktree/branch setup:** from the integrated base (Day 01 merged) run `git worktree add ../asr-day-03 -b feat/day-03-blob-s3` and do all work in `../asr-day-03`. Module path `github.com/Jpgomesf/agent-skill-registry`, Go 1.26. This milestone builds `internal/blob` end-to-end: the consumer-shaped `blob.Store` interface, `PutResult`, the content-addressed `Key` deriver (all pure, in `blob.go`), and the single `*S3Store` implementation over `aws-sdk-go-v2` (in `s3.go`) with `NewS3Store`, Head-then-Put dedup, `ChecksumSHA256` integrity, and presigned GET. The `aws-sdk-go-v2` types NEVER leak past this package. Unit tests (`blob_test.go`) cover `Key` + checksum; MinIO integration tests (`s3_integration_test.go`, behind `//go:build integration`) cover Head/Put/PresignGet/HealthCheck via testcontainers. Every task ends on green: default build/vet/lint/unit tests stay green at every commit; the integration suite (Docker required) is green by milestone exit.

### Preconditions (already merged) — do NOT rebuild
Consumed from **Day 01** (`internal/config`):
- `config.Config` with fields `S3Endpoint string`, `S3Bucket string`, `S3Region string`, `S3AccessKeyID string`, `S3SecretAccessKey string`, `PresignTTL time.Duration` (plus the rest of the struct; only these are read here).
- `config.Load() (config.Config, error)` (not called by this package; listed for context).

Files this milestone OWNS (creates; sole creator): `internal/blob/blob.go`, `internal/blob/blob_test.go`, `internal/blob/s3.go`, `internal/blob/s3_integration_test.go`. It also adds dependencies to `go.mod`/`go.sum` (add-deps-only, via `go get`). It modifies NO source file owned by an earlier milestone.

Identifiers this milestone DECLARES (must match the type registry verbatim): `blob.PutResult{Key string; Deduped bool}`, `blob.Store` interface (`Put/Head/PresignGet/HealthCheck`), `func Key(digest string) string`, `type S3Store struct{}`, `func NewS3Store(ctx context.Context, cfg config.Config) (*S3Store, error)`, and the four methods on `*S3Store`. `checksumSHA256` is unexported (internal helper).

---

### Task 3.1 — Add AWS SDK + testcontainers-MinIO dependencies

**Files:** Modify `go.mod`, `go.sum` (add-deps-only; use `go get`, never hand-edit).

- [ ] Add the runtime AWS SDK deps and the direct smithy import used by `Head`:
  ```sh
  cd ../asr-day-03 && \
  go get github.com/aws/aws-sdk-go-v2/aws && \
  go get github.com/aws/aws-sdk-go-v2/config && \
  go get github.com/aws/aws-sdk-go-v2/credentials && \
  go get github.com/aws/aws-sdk-go-v2/service/s3 && \
  go get github.com/aws/smithy-go
  ```
- [ ] Add the test-only MinIO module:
  ```sh
  cd ../asr-day-03 && go get github.com/testcontainers/testcontainers-go/modules/minio
  ```
- [ ] Tidy and confirm the module graph resolves: `cd ../asr-day-03 && go mod tidy && go build ./...` → exits 0 (no `internal/blob` files yet, so the tree still builds).
- [ ] Commit: `git commit -am "chore(blob): add aws-sdk-go-v2 + testcontainers minio deps"`

---

### Task 3.2 — `blob.go`: `PutResult`, `Store` interface, content-addressed `Key` (pure)

**Files:** Create `internal/blob/blob.go`, `internal/blob/blob_test.go`.

- [ ] Write the FAILING test `internal/blob/blob_test.go`:
  ```go
  package blob

  import "testing"

  func TestKey(t *testing.T) {
  	const hex64 = "9f2b1c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f9"
  	tests := []struct {
  		name   string
  		digest string
  		want   string
  	}{
  		{
  			"with sha256 prefix",
  			"sha256:" + hex64,
  			"skills/sha256/9f/" + hex64 + ".tar.gz",
  		},
  		{
  			"without prefix",
  			hex64,
  			"skills/sha256/9f/" + hex64 + ".tar.gz",
  		},
  	}
  	for _, tt := range tests {
  		t.Run(tt.name, func(t *testing.T) {
  			if got := Key(tt.digest); got != tt.want {
  				t.Fatalf("Key(%q) = %q, want %q", tt.digest, got, tt.want)
  			}
  		})
  	}
  }
  ```
- [ ] Run it, expect a compile failure: `cd ../asr-day-03 && go test ./internal/blob/ -run TestKey` → `undefined: Key` / `[build failed]`.
- [ ] Implement `internal/blob/blob.go` (the pure, consumer-shaped interface + key deriver; NO aws imports):
  ```go
  // Package blob is the content-addressed blob store: a narrow Store interface
  // consumed by internal/registry, and a single S3/MinIO implementation. The
  // aws-sdk-go-v2 types never leak past this package.
  package blob

  import (
  	"context"
  	"fmt"
  	"io"
  	"strings"
  	"time"
  )

  // PutResult is returned by Put; Deduped is true when the object already existed.
  type PutResult struct {
  	Key     string // e.g. "skills/sha256/9f/9f2b...ec.tar.gz"
  	Deduped bool
  }

  // Store is the content-addressed blob interface (consumer-defined shape).
  type Store interface {
  	// Put writes r under the content-addressed key derived from digest
  	// ("sha256:<hex>"). Head-then-Put: an existing key is skipped (Deduped=true).
  	// size is the exact byte length; ChecksumSHA256 is set so S3 rejects a
  	// corrupted upload at write time.
  	Put(ctx context.Context, digest string, size int64, r io.Reader) (PutResult, error)

  	// Head reports whether the object for digest exists (dedup check).
  	Head(ctx context.Context, digest string) (exists bool, err error)

  	// PresignGet returns a short-lived GET URL (ttl) with
  	// response-content-type=application/gzip and
  	// response-content-disposition=attachment; filename=<filename>.
  	PresignGet(ctx context.Context, digest, filename string, ttl time.Duration) (string, error)

  	// HealthCheck does a HeadBucket for readiness (result cached ~5s by the caller).
  	HealthCheck(ctx context.Context) error
  }

  // Key derives the sharded object key from a "sha256:<hex>" digest:
  // "skills/sha256/<aa>/<full-64-hex>.tar.gz". The 2-char fan-out avoids hot
  // prefixes (mirrors git/OCI). A missing "sha256:" prefix is tolerated.
  func Key(digest string) string {
  	hexPart := strings.TrimPrefix(digest, "sha256:")
  	shard := hexPart
  	if len(hexPart) >= 2 {
  		shard = hexPart[:2]
  	}
  	return fmt.Sprintf("skills/sha256/%s/%s.tar.gz", shard, hexPart)
  }
  ```
- [ ] Run tests, expect PASS: `cd ../asr-day-03 && go test ./internal/blob/ -run TestKey -v` → `ok`.
- [ ] Lint the package: `cd ../asr-day-03 && go vet ./internal/blob/... && golangci-lint run ./internal/blob/...` → no output (the exported `Store` interface being not-yet-implemented is fine; unused exported types are not flagged).
- [ ] Commit: `git commit -am "feat(blob): Store interface, PutResult, content-addressed Key"`

---

### Task 3.3 — `s3.go`: `S3Store`, `NewS3Store`, `checksumSHA256` helper

**Files:** Create `internal/blob/s3.go`; Modify `internal/blob/blob_test.go`.

- [ ] Add the FAILING unit tests for the checksum helper to `internal/blob/blob_test.go` — after the closing `}` of `TestKey`, append:
  ```go
  func TestChecksumSHA256(t *testing.T) {
  	// sha256 of the empty string.
  	const emptyHex = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
  	got, err := checksumSHA256("sha256:" + emptyHex)
  	if err != nil {
  		t.Fatalf("unexpected err: %v", err)
  	}
  	// base64(std) of the raw 32 empty-string digest bytes.
  	const want = "47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="
  	if got != want {
  		t.Fatalf("checksumSHA256 = %q, want %q", got, want)
  	}
  }

  func TestChecksumSHA256BadHex(t *testing.T) {
  	if _, err := checksumSHA256("sha256:zzzz"); err == nil {
  		t.Fatal("expected error for non-hex digest")
  	}
  }
  ```
- [ ] Run it, expect a compile failure: `cd ../asr-day-03 && go test ./internal/blob/ -run TestChecksum` → `undefined: checksumSHA256` / `[build failed]`.
- [ ] Implement `internal/blob/s3.go` (constructor + checksum helper only; the four `Store` methods land in Tasks 3.4–3.7). `RequestChecksumCalculationWhenRequired` keeps the SDK from injecting a default CRC trailing checksum that older MinIO images reject, while still honoring the explicit `ChecksumSHA256` we set in `Put`:
  ```go
  package blob

  import (
  	"context"
  	"encoding/base64"
  	"encoding/hex"
  	"fmt"
  	"strings"

  	"github.com/aws/aws-sdk-go-v2/aws"
  	awsconfig "github.com/aws/aws-sdk-go-v2/config"
  	"github.com/aws/aws-sdk-go-v2/credentials"
  	"github.com/aws/aws-sdk-go-v2/service/s3"

  	"github.com/Jpgomesf/agent-skill-registry/internal/config"
  )

  // S3Store is the single Store implementation over aws-sdk-go-v2.
  type S3Store struct {
  	client *s3.Client
  	bucket string
  }

  // NewS3Store builds an S3Store. A non-empty S3_ENDPOINT (MinIO/local) switches
  // to a custom base endpoint with path-style addressing; empty means real AWS.
  func NewS3Store(ctx context.Context, cfg config.Config) (*S3Store, error) {
  	opts := []func(*awsconfig.LoadOptions) error{
  		awsconfig.WithRegion(cfg.S3Region),
  	}
  	if cfg.S3AccessKeyID != "" {
  		opts = append(opts, awsconfig.WithCredentialsProvider(
  			credentials.NewStaticCredentialsProvider(
  				cfg.S3AccessKeyID, cfg.S3SecretAccessKey, ""),
  		))
  	}
  	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
  	if err != nil {
  		return nil, fmt.Errorf("blob: load aws config: %w", err)
  	}
  	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
  		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
  		if cfg.S3Endpoint != "" {
  			o.BaseEndpoint = aws.String(cfg.S3Endpoint)
  			o.UsePathStyle = true
  		}
  	})
  	return &S3Store{
  		client: client,
  		bucket: cfg.S3Bucket,
  	}, nil
  }

  // checksumSHA256 converts a "sha256:<hex>" digest into the base64 form S3
  // expects in ChecksumSHA256, so S3 rejects a corrupted upload at write time.
  func checksumSHA256(digest string) (string, error) {
  	hexPart := strings.TrimPrefix(digest, "sha256:")
  	raw, err := hex.DecodeString(hexPart)
  	if err != nil {
  		return "", fmt.Errorf("blob: invalid digest %q: %w", digest, err)
  	}
  	return base64.StdEncoding.EncodeToString(raw), nil
  }
  ```
- [ ] Run the unit tests, expect PASS: `cd ../asr-day-03 && go test ./internal/blob/ -run 'TestKey|TestChecksum' -v` → `ok`. (`checksumSHA256` is exercised by the test, so staticcheck does not flag it as unused; `S3Store` does not yet satisfy `Store`, and nothing asserts it, so the default build stays green.)
- [ ] Lint: `cd ../asr-day-03 && go vet ./internal/blob/... && golangci-lint run ./internal/blob/...` → no output.
- [ ] Commit: `git commit -am "feat(blob): S3Store, NewS3Store, checksumSHA256 helper"`

---

### Task 3.4 — `S3Store.Head` + MinIO integration harness

**Files:** Create `internal/blob/s3_integration_test.go`; Modify `internal/blob/s3.go`.

- [ ] Write the FAILING integration test `internal/blob/s3_integration_test.go` (the shared harness + the Head case):
  ```go
  //go:build integration

  package blob

  import (
  	"context"
  	"testing"

  	"github.com/aws/aws-sdk-go-v2/aws"
  	"github.com/aws/aws-sdk-go-v2/service/s3"
  	"github.com/testcontainers/testcontainers-go/modules/minio"

  	"github.com/Jpgomesf/agent-skill-registry/internal/config"
  )

  // newTestStore spins up a MinIO container, builds an S3Store against it, and
  // creates the target bucket. The returned cleanup terminates the container.
  func newTestStore(t *testing.T) (*S3Store, func()) {
  	t.Helper()
  	ctx := context.Background()
  	const user, pass, bucket = "minioadmin", "minioadmin", "test-skills"

  	c, err := minio.Run(ctx, "minio/minio:RELEASE.2024-07-16T23-46-41Z",
  		minio.WithUsername(user), minio.WithPassword(pass))
  	if err != nil {
  		t.Fatalf("start minio: %v", err)
  	}
  	endpoint, err := c.ConnectionString(ctx)
  	if err != nil {
  		t.Fatalf("minio connection string: %v", err)
  	}
  	cfg := config.Config{
  		S3Endpoint:        "http://" + endpoint,
  		S3Bucket:          bucket,
  		S3Region:          "us-east-1",
  		S3AccessKeyID:     user,
  		S3SecretAccessKey: pass,
  	}
  	store, err := NewS3Store(ctx, cfg)
  	if err != nil {
  		t.Fatalf("new store: %v", err)
  	}
  	if _, err := store.client.CreateBucket(ctx, &s3.CreateBucketInput{
  		Bucket: aws.String(bucket),
  	}); err != nil {
  		t.Fatalf("create bucket: %v", err)
  	}
  	return store, func() { _ = c.Terminate(ctx) }
  }

  func TestS3StoreHead(t *testing.T) {
  	store, cleanup := newTestStore(t)
  	defer cleanup()
  	ctx := context.Background()

  	const digest = "sha256:" +
  		"1111111111111111111111111111111111111111111111111111111111111111"

  	exists, err := store.Head(ctx, digest)
  	if err != nil {
  		t.Fatalf("Head on missing: %v", err)
  	}
  	if exists {
  		t.Fatal("Head reported existing for absent object")
  	}
  }
  ```
- [ ] Run it, expect a compile failure: `cd ../asr-day-03 && go test -tags=integration ./internal/blob/ -run TestS3StoreHead` → `store.Head undefined (type *S3Store has no field or method Head)` / `[build failed]`.
- [ ] Add `Head` to `internal/blob/s3.go`. First extend the import block — after the line `	"encoding/hex"`, add:
  ```go
  	"errors"
  ```
  and after the line `	"github.com/aws/aws-sdk-go-v2/service/s3"`, add:
  ```go
  	"github.com/aws/aws-sdk-go-v2/service/s3/types"
  	smithy "github.com/aws/smithy-go"
  ```
  Then, after the closing `}` of `NewS3Store`, add the method:
  ```go
  // Head reports whether the object for digest exists (dedup check).
  func (s *S3Store) Head(ctx context.Context, digest string) (bool, error) {
  	_, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
  		Bucket: aws.String(s.bucket),
  		Key:    aws.String(Key(digest)),
  	})
  	if err == nil {
  		return true, nil
  	}
  	var notFound *types.NotFound
  	if errors.As(err, &notFound) {
  		return false, nil
  	}
  	var apiErr smithy.APIError
  	if errors.As(err, &apiErr) {
  		switch apiErr.ErrorCode() {
  		case "NotFound", "NoSuchKey":
  			return false, nil
  		}
  	}
  	return false, fmt.Errorf("blob: head %s: %w", digest, err)
  }
  ```
- [ ] Verify the default (non-integration) unit build still passes: `cd ../asr-day-03 && go test ./internal/blob/ -v` → `ok`.
- [ ] Run the integration test, expect PASS (Docker required): `cd ../asr-day-03 && go test -tags=integration ./internal/blob/ -run TestS3StoreHead -v` → `ok`.
- [ ] Lint including the integration build tag: `cd ../asr-day-03 && go vet -tags=integration ./internal/blob/... && golangci-lint run --build-tags=integration ./internal/blob/...` → no output.
- [ ] Commit: `git commit -am "feat(blob): S3Store.Head with MinIO integration harness"`

---

### Task 3.5 — `S3Store.Put` (Head-then-Put dedup + `ChecksumSHA256`)

**Files:** Modify `internal/blob/s3.go`, `internal/blob/s3_integration_test.go`.

- [ ] Append the FAILING integration test to `internal/blob/s3_integration_test.go`. Extend its import block — after the line `	"context"`, add:
  ```go
  	"bytes"
  	"crypto/sha256"
  	"encoding/hex"
  ```
  Then, after the closing `}` of `TestS3StoreHead`, append:
  ```go
  func putFixture(t *testing.T) (digest string, size int64, body []byte) {
  	t.Helper()
  	body = []byte("hello skill pack")
  	sum := sha256.Sum256(body)
  	return "sha256:" + hex.EncodeToString(sum[:]), int64(len(body)), body
  }

  func TestS3StorePutAndDedup(t *testing.T) {
  	store, cleanup := newTestStore(t)
  	defer cleanup()
  	ctx := context.Background()
  	digest, size, body := putFixture(t)

  	res, err := store.Put(ctx, digest, size, bytes.NewReader(body))
  	if err != nil {
  		t.Fatalf("first Put: %v", err)
  	}
  	if res.Deduped {
  		t.Fatal("first Put should not be deduped")
  	}
  	if res.Key != Key(digest) {
  		t.Fatalf("Put key = %q, want %q", res.Key, Key(digest))
  	}

  	exists, err := store.Head(ctx, digest)
  	if err != nil || !exists {
  		t.Fatalf("Head after Put: exists=%v err=%v", exists, err)
  	}

  	res2, err := store.Put(ctx, digest, size, bytes.NewReader(body))
  	if err != nil {
  		t.Fatalf("second Put: %v", err)
  	}
  	if !res2.Deduped {
  		t.Fatal("second Put of identical bytes should be deduped")
  	}
  }
  ```
- [ ] Run it, expect a compile failure: `cd ../asr-day-03 && go test -tags=integration ./internal/blob/ -run TestS3StorePutAndDedup` → `store.Put undefined` / `[build failed]`.
- [ ] Add `Put` to `internal/blob/s3.go`. First extend the import block — after the line `	"fmt"`, add:
  ```go
  	"io"
  ```
  Then, after the closing `}` of `Head`, add the method:
  ```go
  // Put writes r under the content-addressed key for digest. Head-then-Put:
  // an existing key is skipped (Deduped=true). size is the exact byte length;
  // ChecksumSHA256 is set so S3 rejects a corrupted upload at write time.
  func (s *S3Store) Put(ctx context.Context, digest string, size int64, r io.Reader) (PutResult, error) {
  	key := Key(digest)
  	exists, err := s.Head(ctx, digest)
  	if err != nil {
  		return PutResult{}, err
  	}
  	if exists {
  		return PutResult{Key: key, Deduped: true}, nil
  	}
  	checksum, err := checksumSHA256(digest)
  	if err != nil {
  		return PutResult{}, err
  	}
  	_, err = s.client.PutObject(ctx, &s3.PutObjectInput{
  		Bucket:         aws.String(s.bucket),
  		Key:            aws.String(key),
  		Body:           r,
  		ContentLength:  aws.Int64(size),
  		ContentType:    aws.String("application/gzip"),
  		ChecksumSHA256: aws.String(checksum),
  	})
  	if err != nil {
  		return PutResult{}, fmt.Errorf("blob: put %s: %w", digest, err)
  	}
  	return PutResult{Key: key, Deduped: false}, nil
  }
  ```
- [ ] Run it, expect PASS: `cd ../asr-day-03 && go test -tags=integration ./internal/blob/ -run TestS3StorePutAndDedup -v` → `ok`.
- [ ] Verify default unit build still green: `cd ../asr-day-03 && go test ./internal/blob/` → `ok`.
- [ ] Commit: `git commit -am "feat(blob): S3Store.Put with Head-then-Put dedup and ChecksumSHA256"`

---

### Task 3.6 — `S3Store.PresignGet` (presigned download, round-trip verify)

**Files:** Modify `internal/blob/s3.go`, `internal/blob/s3_integration_test.go`.

- [ ] Append the FAILING integration test to `internal/blob/s3_integration_test.go`. Extend its import block — after the line `	"encoding/hex"`, add:
  ```go
  	"io"
  	"net/http"
  	"time"
  ```
  Then, after the closing `}` of `TestS3StorePutAndDedup`, append:
  ```go
  func TestS3StorePresignGetRoundTrip(t *testing.T) {
  	store, cleanup := newTestStore(t)
  	defer cleanup()
  	ctx := context.Background()
  	digest, size, body := putFixture(t)

  	if _, err := store.Put(ctx, digest, size, bytes.NewReader(body)); err != nil {
  		t.Fatalf("Put: %v", err)
  	}

  	url, err := store.PresignGet(ctx, digest, "web-scraper-1.0.0.tar.gz", 5*time.Minute)
  	if err != nil {
  		t.Fatalf("PresignGet: %v", err)
  	}

  	resp, err := http.Get(url) //nolint:gosec // presigned test URL
  	if err != nil {
  		t.Fatalf("GET presigned url: %v", err)
  	}
  	defer resp.Body.Close()
  	if resp.StatusCode != http.StatusOK {
  		t.Fatalf("status = %d, want 200", resp.StatusCode)
  	}
  	if ct := resp.Header.Get("Content-Type"); ct != "application/gzip" {
  		t.Fatalf("Content-Type = %q, want application/gzip", ct)
  	}
  	if cd := resp.Header.Get("Content-Disposition"); cd != "attachment; filename=web-scraper-1.0.0.tar.gz" {
  		t.Fatalf("Content-Disposition = %q", cd)
  	}
  	got, err := io.ReadAll(resp.Body)
  	if err != nil {
  		t.Fatalf("read body: %v", err)
  	}
  	sum := sha256.Sum256(got)
  	if "sha256:"+hex.EncodeToString(sum[:]) != digest {
  		t.Fatalf("downloaded bytes digest mismatch")
  	}
  }
  ```
- [ ] Run it, expect a compile failure: `cd ../asr-day-03 && go test -tags=integration ./internal/blob/ -run TestS3StorePresignGetRoundTrip` → `store.PresignGet undefined` / `[build failed]`.
- [ ] Add the presign client + `PresignGet` to `internal/blob/s3.go`. First extend the import block — after the line `	"fmt"`, add:
  ```go
  	"time"
  ```
  Add the `presign` field to the struct — replace the block:
  ```go
  type S3Store struct {
  	client *s3.Client
  	bucket string
  }
  ```
  with:
  ```go
  type S3Store struct {
  	client  *s3.Client
  	presign *s3.PresignClient
  	bucket  string
  }
  ```
  Populate it in the `NewS3Store` return — replace the block:
  ```go
  	return &S3Store{
  		client: client,
  		bucket: cfg.S3Bucket,
  	}, nil
  ```
  with:
  ```go
  	return &S3Store{
  		client:  client,
  		presign: s3.NewPresignClient(client),
  		bucket:  cfg.S3Bucket,
  	}, nil
  ```
  Then, after the closing `}` of `Put`, add the method:
  ```go
  // PresignGet returns a short-lived GET URL (ttl) with
  // response-content-type=application/gzip and
  // response-content-disposition=attachment; filename=<filename>.
  func (s *S3Store) PresignGet(ctx context.Context, digest, filename string, ttl time.Duration) (string, error) {
  	req, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{
  		Bucket:                     aws.String(s.bucket),
  		Key:                        aws.String(Key(digest)),
  		ResponseContentType:        aws.String("application/gzip"),
  		ResponseContentDisposition: aws.String("attachment; filename=" + filename),
  	}, s3.WithPresignExpires(ttl))
  	if err != nil {
  		return "", fmt.Errorf("blob: presign %s: %w", digest, err)
  	}
  	return req.URL, nil
  }
  ```
- [ ] Run it, expect PASS: `cd ../asr-day-03 && go test -tags=integration ./internal/blob/ -run TestS3StorePresignGetRoundTrip -v` → `ok`.
- [ ] Verify default unit build still green: `cd ../asr-day-03 && go test ./internal/blob/` → `ok`.
- [ ] Commit: `git commit -am "feat(blob): S3Store.PresignGet with content-type/disposition"`

---

### Task 3.7 — `S3Store.HealthCheck` + compile-time `Store` satisfaction + full green

**Files:** Modify `internal/blob/s3.go`, `internal/blob/s3_integration_test.go`, `internal/blob/blob_test.go`.

- [ ] Append the FAILING integration test to `internal/blob/s3_integration_test.go` — after the closing `}` of `TestS3StorePresignGetRoundTrip`, append:
  ```go
  func TestS3StoreHealthCheck(t *testing.T) {
  	store, cleanup := newTestStore(t)
  	defer cleanup()
  	ctx := context.Background()

  	if err := store.HealthCheck(ctx); err != nil {
  		t.Fatalf("HealthCheck on existing bucket: %v", err)
  	}

  	store.bucket = "does-not-exist"
  	if err := store.HealthCheck(ctx); err == nil {
  		t.Fatal("HealthCheck should fail for a missing bucket")
  	}
  }
  ```
- [ ] Run it, expect a compile failure: `cd ../asr-day-03 && go test -tags=integration ./internal/blob/ -run TestS3StoreHealthCheck` → `store.HealthCheck undefined` / `[build failed]`.
- [ ] Add `HealthCheck` to `internal/blob/s3.go` — after the closing `}` of `PresignGet`, add:
  ```go
  // HealthCheck does a HeadBucket for readiness (result cached ~5s by the caller).
  func (s *S3Store) HealthCheck(ctx context.Context) error {
  	_, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{
  		Bucket: aws.String(s.bucket),
  	})
  	if err != nil {
  		return fmt.Errorf("blob: head bucket %s: %w", s.bucket, err)
  	}
  	return nil
  }
  ```
- [ ] Now that all four methods exist, add the compile-time interface assertion to `internal/blob/blob_test.go` — after the line `import "testing"`, add:
  ```go

  // Compile-time assertion that *S3Store implements Store.
  var _ Store = (*S3Store)(nil)
  ```
- [ ] Run the default unit suite (includes the new `var _ Store` assertion), expect PASS: `cd ../asr-day-03 && go test -race ./internal/blob/ -v` → `ok`.
- [ ] Run the full blob integration suite, expect PASS (Docker required): `cd ../asr-day-03 && go test -tags=integration -race ./internal/blob/... -v` → `ok`.
- [ ] Commit: `git commit -am "feat(blob): S3Store.HealthCheck via HeadBucket + Store assertion"`

---

### Milestone exit — prove green
- [ ] `cd ../asr-day-03 && go build ./...` → exits 0
- [ ] `cd ../asr-day-03 && go vet ./...` → no findings
- [ ] `cd ../asr-day-03 && go vet -tags=integration ./...` → no findings
- [ ] `cd ../asr-day-03 && golangci-lint run ./...` → no findings
- [ ] `cd ../asr-day-03 && golangci-lint run --build-tags=integration ./...` → no findings
- [ ] `cd ../asr-day-03 && go test -race ./internal/blob/...` → `ok` (unit: `Key`, `checksumSHA256`, `var _ Store` interface satisfaction)
- [ ] `cd ../asr-day-03 && go test -tags=integration -race ./internal/blob/...` → `ok` (MinIO: Head, Put/dedup, PresignGet round-trip + sha256 verify, HealthCheck) — requires Docker
- [ ] All commits are Conventional Commits with NO `Co-Authored-By` line.
- [ ] Contract fidelity confirmed: `blob.PutResult`, `blob.Store` (`Put/Head/PresignGet/HealthCheck`), `func Key(digest string) string`, `type S3Store struct`, `func NewS3Store(ctx context.Context, cfg config.Config) (*S3Store, error)` match the type registry verbatim; `aws-sdk-go-v2` imports appear ONLY in `s3.go` / `s3_integration_test.go` (never in `blob.go`, and no AWS type is exported).
- [ ] Hand off to the validation agent for review before merging `feat/day-03-blob-s3`.

---

## Milestone: Day 04 — Skillpack validator (pure)

Worktree/branch setup (run once from merged `main`): `git worktree add ../asr-day-04 -b feat/day-04-skillpack && cd ../asr-day-04`. All commands below run inside `../asr-day-04`.

**Scope:** build `internal/skillpack` — a pure, zero-I/O package that streams a gzip tarball through a zip-bomb guard, a path-traversal/symlink guard, and entry classification, then extracts and validates the `SKILL.md` YAML frontmatter. No dependency on any other internal package. Consolidated into exactly four owned files: core types in `skillpack.go`, all guard/parse/walk logic in `validate.go`, and their tests.

### Preconditions (already merged)
Day 04 depends only on **Day 01**. The following are assumed present and are **not** created or modified here (beyond adding two deps):

- Go module `github.com/Jpgomesf/agent-skill-registry` (Go 1.26) with `go.mod` / `go.sum`, `Makefile`, `.golangci.yml`, and CI shell — all created in Day 01.
- `internal/skillpack` references **no** exported identifier from any other milestone. `Manifest`, `ValidateResult`, `Limits`, `FieldError`, `ValidationError`, and the seven reason tokens are **declared here** (contracts §2.6) — downstream milestones (registry Day 06/07, api Day 09) consume them; nothing upstream provides them.
- New third-party deps added by this milestone (go.mod modifiers list includes 04 — add-deps only): `github.com/goccy/go-yaml`, `github.com/Masterminds/semver/v3`.

**Files owned (created here, sole owner):** `internal/skillpack/skillpack.go`, `internal/skillpack/validate.go`, `internal/skillpack/skillpack_test.go`, `internal/skillpack/validate_test.go`.
**Files modified (add-deps only):** `go.mod`, `go.sum`.

---

### Task 4.0 — Add milestone dependencies

**Files:** Modify `go.mod`, `go.sum` (add deps only; both created by Day 01).

- [ ] Add the frontmatter + semver deps (from `../asr-day-04`):
  ```bash
  go get github.com/goccy/go-yaml
  go get github.com/Masterminds/semver/v3
  ```
- [ ] Tidy and confirm the module still builds (no skillpack source yet, only the module graph updates):
  ```bash
  go mod tidy && go build ./...
  ```
  Expected: exits 0.
- [ ] Commit: `git commit -am "chore(skillpack): add go-yaml and semver deps"`

---

### Task 4.1 — Core types, reason tokens, ValidationError

**Files:** Create `internal/skillpack/skillpack.go`, `internal/skillpack/skillpack_test.go`.

- [ ] Write the FAILING test `internal/skillpack/skillpack_test.go`:
  ```go
  package skillpack

  import "testing"

  func TestValidationErrorError(t *testing.T) {
      err := &ValidationError{Errors: []FieldError{
          {Field: "name", Reason: ReasonBadFrontmatter},
          {Field: "archive", Reason: ReasonTooLarge},
      }}
      got := err.Error()
      want := "validation failed: name: bad_frontmatter; archive: too_large"
      if got != want {
          t.Fatalf("Error() = %q, want %q", got, want)
      }
  }

  func TestReasonTokensAreStable(t *testing.T) {
      cases := map[string]string{
          ReasonPathTraversal:  "path_traversal",
          ReasonTooLarge:       "too_large",
          ReasonTooManyFiles:   "too_many_files",
          ReasonMissingSkillMD: "missing_skill_md",
          ReasonBadFrontmatter: "bad_frontmatter",
          ReasonNotGzip:        "not_gzip",
          ReasonSymlink:        "symlink",
      }
      for got, want := range cases {
          if got != want {
              t.Errorf("reason token = %q, want %q", got, want)
          }
      }
  }
  ```
- [ ] Run it, expect a COMPILE FAILURE:
  ```bash
  go test ./internal/skillpack/ -run 'TestValidationErrorError|TestReasonTokensAreStable'
  ```
  Expected: FAIL — `undefined: ValidationError` / `undefined: FieldError` / `[build failed]`.
- [ ] Implement `internal/skillpack/skillpack.go` (core types only; all logic lives in `validate.go`):
  ```go
  // Package skillpack provides pure (zero-I/O) validation of skill-pack
  // tarballs and their SKILL.md YAML frontmatter. It has no dependency on any
  // other internal package.
  package skillpack

  import "strings"

  // Manifest is the parsed SKILL.md frontmatter. json tags feed the versions
  // manifest jsonb column; yaml tags drive frontmatter unmarshaling.
  type Manifest struct {
      Name        string   `json:"name"                yaml:"name"`
      Description string   `json:"description"         yaml:"description"`
      Version     string   `json:"version,omitempty"   yaml:"version"`
      License     string   `json:"license,omitempty"   yaml:"license"`
      Keywords    []string `json:"keywords,omitempty"  yaml:"keywords"`
  }

  // ValidateResult carries the manifest, the sorted regular-file list, and
  // non-fatal forward-compat warnings (unknown frontmatter keys, etc.).
  type ValidateResult struct {
      Manifest Manifest
      Files    []string
      Warnings []string
  }

  // Limits carries the size/count caps applied during validation. The caller
  // (registry) builds these from config; skillpack never reads config itself.
  type Limits struct {
      MaxUncompressedBytes int64
      MaxTarballFiles      int
  }

  // FieldError is a single per-field validation failure. Reason is one of the
  // stable metric reason tokens below.
  type FieldError struct {
      Field  string `json:"field"`
      Reason string `json:"reason"`
  }

  // ValidationError aggregates per-field failures for problem+json errors[].
  type ValidationError struct {
      Errors []FieldError
  }

  func (e *ValidationError) Error() string {
      parts := make([]string, len(e.Errors))
      for i, fe := range e.Errors {
          parts[i] = fe.Field + ": " + fe.Reason
      }
      return "validation failed: " + strings.Join(parts, "; ")
  }

  // Reason tokens — MUST match the registry_validation_failures_total{reason}
  // label set (contracts §5.1). Do not add values outside that bounded set.
  const (
      ReasonPathTraversal  = "path_traversal"
      ReasonTooLarge       = "too_large"
      ReasonTooManyFiles   = "too_many_files"
      ReasonMissingSkillMD = "missing_skill_md"
      ReasonBadFrontmatter = "bad_frontmatter"
      ReasonNotGzip        = "not_gzip"
      ReasonSymlink        = "symlink"
  )
  ```
- [ ] Run tests, expect PASS:
  ```bash
  go test ./internal/skillpack/ -run 'TestValidationErrorError|TestReasonTokensAreStable' -v
  ```
  Expected: PASS — both `ok`.
- [ ] Commit: `git commit -am "feat(skillpack): core types, reason tokens, ValidationError"`

---

### Task 4.2 — limitedReader zip-bomb guard

**Files:** Create `internal/skillpack/validate.go`; Create `internal/skillpack/validate_test.go`.

- [ ] Write the FAILING test `internal/skillpack/validate_test.go`:
  ```go
  package skillpack

  import (
      "bytes"
      "errors"
      "io"
      "testing"
  )

  func TestLimitedReaderUnderCap(t *testing.T) {
      src := bytes.NewReader(bytes.Repeat([]byte("a"), 100))
      lr := &limitedReader{r: src, max: 100}
      n, err := io.Copy(io.Discard, lr)
      if err != nil {
          t.Fatalf("unexpected err: %v", err)
      }
      if n != 100 {
          t.Fatalf("copied %d bytes, want 100", n)
      }
  }

  func TestLimitedReaderOverCap(t *testing.T) {
      src := bytes.NewReader(bytes.Repeat([]byte("a"), 101))
      lr := &limitedReader{r: src, max: 100}
      _, err := io.Copy(io.Discard, lr)
      if !errors.Is(err, errTooLarge) {
          t.Fatalf("err = %v, want errTooLarge", err)
      }
  }
  ```
- [ ] Run it, expect a COMPILE FAILURE:
  ```bash
  go test ./internal/skillpack/ -run TestLimitedReader
  ```
  Expected: FAIL — `undefined: limitedReader` / `undefined: errTooLarge` / `[build failed]`.
- [ ] Implement `internal/skillpack/validate.go` (guard + shared error constructor; logic accretes across Tasks 4.2–4.8):
  ```go
  package skillpack

  import (
      "errors"
      "io"
  )

  // errTooLarge trips once cumulative decompressed bytes exceed the cap.
  var errTooLarge = errors.New("skillpack: uncompressed size exceeds limit")

  // validationErr builds a single-field *ValidationError.
  func validationErr(field, reason string) *ValidationError {
      return &ValidationError{Errors: []FieldError{{Field: field, Reason: reason}}}
  }

  // limitedReader counts decompressed bytes flowing through it and fails as soon
  // as the running total exceeds max. Wrapping the gzip stream (not each entry)
  // means a zip bomb can never force the tar reader to pull more than max+chunk
  // bytes before the guard trips.
  type limitedReader struct {
      r   io.Reader
      n   int64
      max int64
  }

  func (l *limitedReader) Read(p []byte) (int, error) {
      n, err := l.r.Read(p)
      l.n += int64(n)
      if l.n > l.max {
          return n, errTooLarge
      }
      return n, err
  }
  ```
- [ ] Run tests, expect PASS:
  ```bash
  go test ./internal/skillpack/ -run TestLimitedReader -v
  ```
  Expected: PASS — `ok`.
- [ ] Commit: `git commit -am "feat(skillpack): decompressed-size limitedReader guard"`

---

### Task 4.3 — safePath traversal guard

**Files:** Modify `internal/skillpack/validate.go`; Modify `internal/skillpack/validate_test.go`.

- [ ] Append the FAILING test to `internal/skillpack/validate_test.go`:
  ```go
  func TestSafePath(t *testing.T) {
      tests := []struct {
          name     string
          in       string
          wantOK   bool
          wantPath string
      }{
          {"root file", "SKILL.md", true, "SKILL.md"},
          {"nested file", "scripts/scrape.py", true, "scripts/scrape.py"},
          {"dot-slash prefix", "./SKILL.md", true, "SKILL.md"},
          {"absolute", "/etc/passwd", false, ""},
          {"parent traversal", "../evil", false, ""},
          {"embedded traversal", "a/../../evil", false, ""},
          {"trailing traversal", "a/..", false, ""},
          {"empty", "", false, ""},
      }
      for _, tt := range tests {
          t.Run(tt.name, func(t *testing.T) {
              got, ok := safePath(tt.in)
              if ok != tt.wantOK {
                  t.Fatalf("safePath(%q) ok = %v, want %v", tt.in, ok, tt.wantOK)
              }
              if ok && got != tt.wantPath {
                  t.Fatalf("safePath(%q) = %q, want %q", tt.in, got, tt.wantPath)
              }
          })
      }
  }
  ```
- [ ] Run it, expect a COMPILE FAILURE:
  ```bash
  go test ./internal/skillpack/ -run TestSafePath
  ```
  Expected: FAIL — `undefined: safePath` / `[build failed]`.
- [ ] In `internal/skillpack/validate.go`, update the import block to add `path` and `strings`:
  ```go
  import (
      "errors"
      "io"
      "path"
      "strings"
  )
  ```
- [ ] Append `safePath` to `internal/skillpack/validate.go`:
  ```go
  // safePath cleans a tar entry name (tar uses forward slashes) and rejects
  // absolute paths and any ".." traversal. Returns the cleaned relative path and
  // true when the name is safe.
  func safePath(name string) (string, bool) {
      if name == "" {
          return "", false
      }
      if strings.HasPrefix(name, "/") {
          return "", false
      }
      clean := path.Clean(name)
      if clean == ".." || clean == "." ||
          strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
          return "", false
      }
      if strings.HasPrefix(clean, "/") {
          return "", false
      }
      return clean, true
  }
  ```
- [ ] Run tests, expect PASS:
  ```bash
  go test ./internal/skillpack/ -run TestSafePath -v
  ```
  Expected: PASS — `ok`.
- [ ] Commit: `git commit -am "feat(skillpack): safePath traversal/absolute-path guard"`

---

### Task 4.4 — isRegular entry classification

**Files:** Modify `internal/skillpack/validate.go`; Modify `internal/skillpack/validate_test.go`.

- [ ] Append the FAILING test to `internal/skillpack/validate_test.go`:
  ```go
  func TestIsRegular(t *testing.T) {
      if !isRegular(tar.TypeReg) {
          t.Error("TypeReg should be regular")
      }
      if !isRegular(tar.TypeRegA) {
          t.Error("TypeRegA should be regular")
      }
      for _, flag := range []byte{
          tar.TypeSymlink, tar.TypeLink, tar.TypeChar, tar.TypeBlock, tar.TypeFifo,
      } {
          if isRegular(flag) {
              t.Errorf("typeflag %q should not be regular", flag)
          }
      }
  }
  ```
  Also add `"archive/tar"` to the imports of `internal/skillpack/validate_test.go` (import block becomes `"archive/tar"`, `"bytes"`, `"errors"`, `"io"`, `"testing"`).
- [ ] Run it, expect a COMPILE FAILURE:
  ```bash
  go test ./internal/skillpack/ -run TestIsRegular
  ```
  Expected: FAIL — `undefined: isRegular` / `[build failed]`.
- [ ] In `internal/skillpack/validate.go`, update the import block to add `archive/tar`:
  ```go
  import (
      "archive/tar"
      "errors"
      "io"
      "path"
      "strings"
  )
  ```
- [ ] Append `isRegular` to `internal/skillpack/validate.go`:
  ```go
  // isRegular reports whether a tar typeflag denotes a regular file. Everything
  // that is not a regular file or a directory (symlink, hardlink, char/block
  // device, fifo) is rejected by the caller with the "symlink" reason token.
  func isRegular(typeflag byte) bool {
      return typeflag == tar.TypeReg || typeflag == tar.TypeRegA
  }
  ```
- [ ] Run tests, expect PASS:
  ```bash
  go test ./internal/skillpack/ -run TestIsRegular -v
  ```
  Expected: PASS — `ok`.
- [ ] Commit: `git commit -am "feat(skillpack): regular-file entry classification"`

---

### Task 4.5 — frontmatterBlock extraction

**Files:** Modify `internal/skillpack/validate.go`; Modify `internal/skillpack/validate_test.go`.

- [ ] Append the FAILING test to `internal/skillpack/validate_test.go`:
  ```go
  func TestFrontmatterBlock(t *testing.T) {
      tests := []struct {
          name    string
          in      string
          wantOK  bool
          wantYML string
      }{
          {
              "well formed",
              "---\nname: web-scraper\ndescription: hi\n---\n# body\n",
              true,
              "name: web-scraper\ndescription: hi\n",
          },
          {
              "crlf line endings",
              "---\r\nname: x\r\n---\r\nbody\r\n",
              true,
              "name: x\n",
          },
          {"no opening delimiter", "name: x\n", false, ""},
          {"no closing delimiter", "---\nname: x\n", false, ""},
      }
      for _, tt := range tests {
          t.Run(tt.name, func(t *testing.T) {
              got, ok := frontmatterBlock([]byte(tt.in))
              if ok != tt.wantOK {
                  t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
              }
              if ok && string(got) != tt.wantYML {
                  t.Fatalf("block = %q, want %q", got, tt.wantYML)
              }
          })
      }
  }
  ```
- [ ] Run it, expect a COMPILE FAILURE:
  ```bash
  go test ./internal/skillpack/ -run TestFrontmatterBlock
  ```
  Expected: FAIL — `undefined: frontmatterBlock` / `[build failed]`.
- [ ] Append `frontmatterBlock` to `internal/skillpack/validate.go` (uses the already-imported `strings`; no import change):
  ```go
  // frontmatterBlock extracts the YAML between the leading "---" line and the
  // next "---" line. Returns the raw YAML (with a trailing newline) and true when
  // both delimiters are present.
  func frontmatterBlock(data []byte) ([]byte, bool) {
      s := strings.ReplaceAll(string(data), "\r\n", "\n")
      const open = "---\n"
      if !strings.HasPrefix(s, open) {
          return nil, false
      }
      rest := s[len(open):]
      idx := strings.Index(rest, "\n---")
      if idx < 0 {
          return nil, false
      }
      return []byte(rest[:idx+1]), true
  }
  ```
- [ ] Run tests, expect PASS:
  ```bash
  go test ./internal/skillpack/ -run TestFrontmatterBlock -v
  ```
  Expected: PASS — `ok`.
- [ ] Commit: `git commit -am "feat(skillpack): SKILL.md frontmatter block extraction"`

---

### Task 4.6 — parseManifest field validation + warnings

**Files:** Modify `internal/skillpack/validate.go`; Modify `internal/skillpack/validate_test.go`.

- [ ] Append the FAILING test to `internal/skillpack/validate_test.go`:
  ```go
  func TestParseManifest(t *testing.T) {
      good := "---\nname: web-scraper\ndescription: Scrape stuff\nversion: 1.2.0\n---\nbody\n"

      tests := []struct {
          name          string
          doc           string
          pack          string
          expectVersion string
          wantReasons   []string // Reason of each FieldError, in order
          wantWarnings  []string
      }{
          {"happy", good, "web-scraper", "1.2.0", nil, nil},
          {"no delimiters", "name: x\n", "web-scraper", "", []string{ReasonBadFrontmatter}, nil},
          {"malformed yaml", "---\nname: [unclosed\n---\n", "web-scraper", "", []string{ReasonBadFrontmatter}, nil},
          {"name mismatch", good, "other", "1.2.0", []string{ReasonBadFrontmatter}, nil},
          {
              "empty description",
              "---\nname: web-scraper\ndescription: \"\"\n---\n",
              "web-scraper", "",
              []string{ReasonBadFrontmatter}, nil,
          },
          {
              "version mismatch",
              good, "web-scraper", "9.9.9",
              []string{ReasonBadFrontmatter}, nil,
          },
          {
              "invalid semver version",
              "---\nname: web-scraper\ndescription: ok\nversion: not-semver\n---\n",
              "web-scraper", "",
              []string{ReasonBadFrontmatter}, nil,
          },
          {
              "too many keywords",
              "---\nname: web-scraper\ndescription: ok\nkeywords: " +
                  "[a,b,c,d,e,f,g,h,i,j,k,l,m,n,o,p,q,r,s,t,u]\n---\n",
              "web-scraper", "",
              []string{ReasonBadFrontmatter}, nil,
          },
          {
              "unknown key warns not fails",
              "---\nname: web-scraper\ndescription: ok\nauthor: joao\n---\n",
              "web-scraper", "",
              nil, []string{"unknown frontmatter key: author"},
          },
      }
      for _, tt := range tests {
          t.Run(tt.name, func(t *testing.T) {
              _, warnings, errs := parseManifest([]byte(tt.doc), tt.pack, tt.expectVersion)
              gotReasons := make([]string, len(errs))
              for i, e := range errs {
                  gotReasons[i] = e.Reason
              }
              if len(gotReasons) != len(tt.wantReasons) {
                  t.Fatalf("reasons = %v, want %v", gotReasons, tt.wantReasons)
              }
              for i := range gotReasons {
                  if gotReasons[i] != tt.wantReasons[i] {
                      t.Fatalf("reasons = %v, want %v", gotReasons, tt.wantReasons)
                  }
              }
              if len(warnings) != len(tt.wantWarnings) {
                  t.Fatalf("warnings = %v, want %v", warnings, tt.wantWarnings)
              }
              for i := range warnings {
                  if warnings[i] != tt.wantWarnings[i] {
                      t.Fatalf("warnings = %v, want %v", warnings, tt.wantWarnings)
                  }
              }
          })
      }
  }
  ```
- [ ] Run it, expect a COMPILE FAILURE:
  ```bash
  go test ./internal/skillpack/ -run TestParseManifest
  ```
  Expected: FAIL — `undefined: parseManifest` / `[build failed]`.
- [ ] In `internal/skillpack/validate.go`, update the import block to add `sort`, `semver`, and `go-yaml`:
  ```go
  import (
      "archive/tar"
      "errors"
      "io"
      "path"
      "sort"
      "strings"

      "github.com/Masterminds/semver/v3"
      "github.com/goccy/go-yaml"
  )
  ```
- [ ] Append `knownKeys` + `parseManifest` to `internal/skillpack/validate.go`:
  ```go
  var knownKeys = map[string]bool{
      "name": true, "description": true, "version": true,
      "license": true, "keywords": true,
  }

  // parseManifest extracts and validates the SKILL.md frontmatter. It returns the
  // manifest, sorted forward-compat warnings, and a slice of FieldErrors (empty
  // when the manifest is valid). packName must equal manifest.name; a present
  // version must be valid semver and, when expectedVersion != "", equal it.
  func parseManifest(data []byte, packName, expectedVersion string) (Manifest, []string, []FieldError) {
      block, ok := frontmatterBlock(data)
      if !ok {
          return Manifest{}, nil, []FieldError{{Field: "SKILL.md", Reason: ReasonBadFrontmatter}}
      }

      var raw map[string]any
      if err := yaml.Unmarshal(block, &raw); err != nil {
          return Manifest{}, nil, []FieldError{{Field: "frontmatter", Reason: ReasonBadFrontmatter}}
      }
      var m Manifest
      if err := yaml.Unmarshal(block, &m); err != nil {
          return Manifest{}, nil, []FieldError{{Field: "frontmatter", Reason: ReasonBadFrontmatter}}
      }

      var warnings []string
      for k := range raw {
          if !knownKeys[k] {
              warnings = append(warnings, "unknown frontmatter key: "+k)
          }
      }
      sort.Strings(warnings)

      var errs []FieldError
      if m.Name == "" || m.Name != packName {
          errs = append(errs, FieldError{Field: "name", Reason: ReasonBadFrontmatter})
      }
      if l := len(strings.TrimSpace(m.Description)); l < 1 || len(m.Description) > 500 {
          errs = append(errs, FieldError{Field: "description", Reason: ReasonBadFrontmatter})
      }
      if m.Version != "" {
          mv, err := semver.NewVersion(m.Version)
          switch {
          case err != nil:
              errs = append(errs, FieldError{Field: "version", Reason: ReasonBadFrontmatter})
          case expectedVersion != "":
              ev, everr := semver.NewVersion(expectedVersion)
              if everr != nil || !mv.Equal(ev) {
                  errs = append(errs, FieldError{Field: "version", Reason: ReasonBadFrontmatter})
              }
          }
      }
      if len(m.Keywords) > 20 {
          errs = append(errs, FieldError{Field: "keywords", Reason: ReasonBadFrontmatter})
      }
      return m, warnings, errs
  }
  ```
- [ ] Run tests, expect PASS:
  ```bash
  go test ./internal/skillpack/ -run TestParseManifest -v
  ```
  Expected: PASS — `ok`.
- [ ] Commit: `git commit -am "feat(skillpack): manifest field validation and forward-compat warnings"`

---

### Task 4.7 — walkTarball assembly + test helper

**Files:** Modify `internal/skillpack/validate.go`; Modify `internal/skillpack/validate_test.go`.

- [ ] Append the tar-building helper and walk-level FAILING tests to `internal/skillpack/validate_test.go`. First add `"compress/gzip"` to the test import block (becomes `"archive/tar"`, `"bytes"`, `"compress/gzip"`, `"errors"`, `"io"`, `"testing"`), then append:
  ```go
  var testLimits = Limits{MaxUncompressedBytes: 1 << 20, MaxTarballFiles: 100}

  type tarEntry struct {
      name     string
      typeflag byte
      content  string
      linkname string
  }

  // makeTarGz builds a gzip-compressed tar archive from the given entries.
  func makeTarGz(t *testing.T, entries []tarEntry) []byte {
      t.Helper()
      var buf bytes.Buffer
      gz := gzip.NewWriter(&buf)
      tw := tar.NewWriter(gz)
      for _, e := range entries {
          flag := e.typeflag
          if flag == 0 {
              flag = tar.TypeReg
          }
          hdr := &tar.Header{
              Name:     e.name,
              Typeflag: flag,
              Mode:     0o644,
              Size:     int64(len(e.content)),
              Linkname: e.linkname,
          }
          if flag == tar.TypeDir {
              hdr.Mode = 0o755
          }
          if err := tw.WriteHeader(hdr); err != nil {
              t.Fatalf("write header %q: %v", e.name, err)
          }
          if len(e.content) > 0 {
              if _, err := tw.Write([]byte(e.content)); err != nil {
                  t.Fatalf("write body %q: %v", e.name, err)
              }
          }
      }
      if err := tw.Close(); err != nil {
          t.Fatalf("close tar: %v", err)
      }
      if err := gz.Close(); err != nil {
          t.Fatalf("close gzip: %v", err)
      }
      return buf.Bytes()
  }

  func validSkillMD(name string) string {
      return "---\nname: " + name + "\ndescription: A valid pack\n---\n# " + name + "\n"
  }

  func firstReason(t *testing.T, err error) string {
      t.Helper()
      var ve *ValidationError
      if !errors.As(err, &ve) {
          t.Fatalf("err type = %T, want *ValidationError (%v)", err, err)
      }
      if len(ve.Errors) == 0 {
          t.Fatal("ValidationError has no field errors")
      }
      return ve.Errors[0].Reason
  }

  func TestWalkTarballRejections(t *testing.T) {
      tests := []struct {
          name       string
          body       []byte
          wantReason string
      }{
          {"not gzip", []byte("this is not gzip"), ReasonNotGzip},
          {
              "path traversal",
              makeTarGz(t, []tarEntry{{name: "../evil.sh", content: "x"}}),
              ReasonPathTraversal,
          },
          {
              "absolute path",
              makeTarGz(t, []tarEntry{{name: "/etc/passwd", content: "x"}}),
              ReasonPathTraversal,
          },
          {
              "symlink",
              makeTarGz(t, []tarEntry{
                  {name: "SKILL.md", content: validSkillMD("web-scraper")},
                  {name: "link", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"},
              }),
              ReasonSymlink,
          },
          {
              "missing SKILL.md",
              makeTarGz(t, []tarEntry{{name: "README.md", content: "hi"}}),
              ReasonMissingSkillMD,
          },
      }
      for _, tt := range tests {
          t.Run(tt.name, func(t *testing.T) {
              _, _, verr := walkTarball(bytes.NewReader(tt.body), testLimits)
              if verr == nil {
                  t.Fatal("expected a validation error, got nil")
              }
              if got := firstReason(t, verr); got != tt.wantReason {
                  t.Fatalf("reason = %q, want %q", got, tt.wantReason)
              }
          })
      }
  }

  func TestWalkTarballTooManyFiles(t *testing.T) {
      limits := Limits{MaxUncompressedBytes: 1 << 20, MaxTarballFiles: 2}
      body := makeTarGz(t, []tarEntry{
          {name: "SKILL.md", content: validSkillMD("web-scraper")},
          {name: "a.txt", content: "a"},
          {name: "b.txt", content: "b"},
      })
      _, _, verr := walkTarball(bytes.NewReader(body), limits)
      if verr == nil || verr.Errors[0].Reason != ReasonTooManyFiles {
          t.Fatalf("verr = %v, want too_many_files", verr)
      }
  }

  func TestWalkTarballTooLarge(t *testing.T) {
      limits := Limits{MaxUncompressedBytes: 64, MaxTarballFiles: 100}
      body := makeTarGz(t, []tarEntry{
          {name: "SKILL.md", content: validSkillMD("web-scraper")},
          {name: "big.txt", content: string(bytes.Repeat([]byte("x"), 4096))},
      })
      _, _, verr := walkTarball(bytes.NewReader(body), limits)
      if verr == nil || verr.Errors[0].Reason != ReasonTooLarge {
          t.Fatalf("verr = %v, want too_large", verr)
      }
  }

  func TestWalkTarballHappyFilesSorted(t *testing.T) {
      body := makeTarGz(t, []tarEntry{
          {name: "scripts/", typeflag: tar.TypeDir},
          {name: "scripts/scrape.py", content: "print(1)"},
          {name: "SKILL.md", content: validSkillMD("web-scraper")},
      })
      files, skillMD, verr := walkTarball(bytes.NewReader(body), testLimits)
      if verr != nil {
          t.Fatalf("unexpected verr: %v", verr)
      }
      want := []string{"SKILL.md", "scripts/scrape.py"}
      if len(files) != len(want) || files[0] != want[0] || files[1] != want[1] {
          t.Fatalf("files = %v, want %v", files, want)
      }
      if len(skillMD) == 0 {
          t.Fatal("skillMD content not captured")
      }
  }
  ```
- [ ] Run it, expect a COMPILE FAILURE:
  ```bash
  go test ./internal/skillpack/ -run TestWalkTarball
  ```
  Expected: FAIL — `undefined: walkTarball` / `[build failed]`.
- [ ] In `internal/skillpack/validate.go`, update the import block to add `compress/gzip`:
  ```go
  import (
      "archive/tar"
      "compress/gzip"
      "errors"
      "io"
      "path"
      "sort"
      "strings"

      "github.com/Masterminds/semver/v3"
      "github.com/goccy/go-yaml"
  )
  ```
- [ ] Append `walkTarball` to `internal/skillpack/validate.go`:
  ```go
  // walkTarball streams the gzip tarball through the safety guards, returning the
  // sorted regular-file list and the raw SKILL.md bytes. Any guard failure yields
  // a *ValidationError with a single field error (streaming cannot continue).
  func walkTarball(r io.Reader, limits Limits) ([]string, []byte, *ValidationError) {
      gz, err := gzip.NewReader(r)
      if err != nil {
          return nil, nil, validationErr("archive", ReasonNotGzip)
      }
      defer gz.Close()

      lr := &limitedReader{r: gz, max: limits.MaxUncompressedBytes}
      tr := tar.NewReader(lr)

      var files []string
      var skillMD []byte
      count := 0

      for {
          hdr, err := tr.Next()
          if errors.Is(err, io.EOF) {
              break
          }
          if err != nil {
              if errors.Is(err, errTooLarge) {
                  return nil, nil, validationErr("archive", ReasonTooLarge)
              }
              return nil, nil, validationErr("archive", ReasonNotGzip)
          }

          count++
          if count > limits.MaxTarballFiles {
              return nil, nil, validationErr("archive", ReasonTooManyFiles)
          }

          clean, ok := safePath(hdr.Name)
          if !ok {
              return nil, nil, validationErr(hdr.Name, ReasonPathTraversal)
          }
          if hdr.Typeflag == tar.TypeDir {
              continue
          }
          if !isRegular(hdr.Typeflag) {
              return nil, nil, validationErr(hdr.Name, ReasonSymlink)
          }

          if clean == "SKILL.md" {
              data, err := io.ReadAll(tr)
              if err != nil {
                  if errors.Is(err, errTooLarge) {
                      return nil, nil, validationErr("archive", ReasonTooLarge)
                  }
                  return nil, nil, validationErr("archive", ReasonNotGzip)
              }
              skillMD = data
          } else if _, err := io.Copy(io.Discard, tr); err != nil {
              if errors.Is(err, errTooLarge) {
                  return nil, nil, validationErr("archive", ReasonTooLarge)
              }
              return nil, nil, validationErr("archive", ReasonNotGzip)
          }
          files = append(files, clean)
      }

      if skillMD == nil {
          return nil, nil, validationErr("SKILL.md", ReasonMissingSkillMD)
      }
      sort.Strings(files)
      return files, skillMD, nil
  }
  ```
- [ ] Run tests, expect PASS:
  ```bash
  go test ./internal/skillpack/ -run TestWalkTarball -v
  ```
  Expected: PASS — all four `TestWalkTarball*` subtests `ok`.
- [ ] Commit: `git commit -am "feat(skillpack): tarball walk with archive-safety guards"`

---

### Task 4.8 — public Validate wiring + end-to-end

**Files:** Modify `internal/skillpack/validate.go`; Modify `internal/skillpack/validate_test.go`.

- [ ] Append the end-to-end FAILING tests to `internal/skillpack/validate_test.go`:
  ```go
  func TestValidateHappyPath(t *testing.T) {
      body := makeTarGz(t, []tarEntry{
          {name: "SKILL.md", content: "---\nname: web-scraper\ndescription: Scrape data\n" +
              "version: 1.2.0\nauthor: joao\n---\n# web-scraper\n"},
          {name: "scripts/scrape.py", content: "print(1)"},
      })
      res, err := Validate(bytes.NewReader(body), "web-scraper", "1.2.0", testLimits)
      if err != nil {
          t.Fatalf("unexpected err: %v", err)
      }
      if res.Manifest.Name != "web-scraper" || res.Manifest.Description != "Scrape data" {
          t.Fatalf("manifest = %+v", res.Manifest)
      }
      wantFiles := []string{"SKILL.md", "scripts/scrape.py"}
      if len(res.Files) != 2 || res.Files[0] != wantFiles[0] || res.Files[1] != wantFiles[1] {
          t.Fatalf("files = %v, want %v", res.Files, wantFiles)
      }
      if len(res.Warnings) != 1 || res.Warnings[0] != "unknown frontmatter key: author" {
          t.Fatalf("warnings = %v", res.Warnings)
      }
  }

  func TestValidateFrontmatterFailurePropagates(t *testing.T) {
      body := makeTarGz(t, []tarEntry{
          {name: "SKILL.md", content: validSkillMD("wrong-name")},
      })
      _, err := Validate(bytes.NewReader(body), "web-scraper", "", testLimits)
      if got := firstReason(t, err); got != ReasonBadFrontmatter {
          t.Fatalf("reason = %q, want bad_frontmatter", got)
      }
  }

  func TestValidateArchiveFailureSkipsManifest(t *testing.T) {
      _, err := Validate(bytes.NewReader([]byte("nope")), "web-scraper", "", testLimits)
      if got := firstReason(t, err); got != ReasonNotGzip {
          t.Fatalf("reason = %q, want not_gzip", got)
      }
  }
  ```
- [ ] Run it, expect a COMPILE FAILURE:
  ```bash
  go test ./internal/skillpack/ -run 'TestValidateHappyPath|TestValidateFrontmatter|TestValidateArchive'
  ```
  Expected: FAIL — `undefined: Validate` / `[build failed]`.
- [ ] Append the public `Validate` to `internal/skillpack/validate.go` (uses already-imported `io`; no import change):
  ```go
  // Validate streams a gzip tarball through the archive-safety guards and parses
  // SKILL.md. r is the spooled gzip copy; packName and expectedVersion come from
  // the request. Returns a *ValidationError (=> HTTP 422) on any failure.
  func Validate(r io.Reader, packName, expectedVersion string, limits Limits) (ValidateResult, error) {
      files, skillMD, verr := walkTarball(r, limits)
      if verr != nil {
          return ValidateResult{}, verr
      }
      manifest, warnings, ferrs := parseManifest(skillMD, packName, expectedVersion)
      if len(ferrs) > 0 {
          return ValidateResult{}, &ValidationError{Errors: ferrs}
      }
      return ValidateResult{Manifest: manifest, Files: files, Warnings: warnings}, nil
  }
  ```
- [ ] Run the whole package under the race detector, expect PASS:
  ```bash
  go test -race ./internal/skillpack/... -v
  ```
  Expected: PASS — every test `ok`.
- [ ] Commit: `git commit -am "feat(skillpack): public Validate wiring (archive + frontmatter)"`

---

### Milestone exit — green build checklist

Run from `../asr-day-04`; every command must succeed before the branch is handed to the validator:

- [ ] `go build ./...` → exits 0.
- [ ] `go vet ./...` → no output.
- [ ] `golangci-lint run ./internal/skillpack/...` → no findings.
- [ ] `go test -race ./internal/skillpack/...` → `ok` (all tasks 4.1–4.8 green).
- [ ] `git status` → clean; only the four owned files (`internal/skillpack/skillpack.go`, `internal/skillpack/validate.go`, `internal/skillpack/skillpack_test.go`, `internal/skillpack/validate_test.go`) plus `go.mod`/`go.sum` changed. No other package touched. No file owned by another milestone modified.
- [ ] Confirm `internal/skillpack` imports **no** `internal/*` package (pure): `go list -deps ./internal/skillpack | grep 'Jpgomesf/agent-skill-registry/internal'` prints only `.../internal/skillpack` itself.
- [ ] Exported surface matches contracts §2.6 verbatim: `Manifest`, `ValidateResult`, `Limits`, `FieldError`, `ValidationError` (+`Error()`), the seven `Reason*` tokens, and `Validate(r io.Reader, packName, expectedVersion string, limits Limits) (ValidateResult, error)`.

---

## Milestone: Day 05 — Auth: keys, scopes, principals

**Worktree/branch setup:** `git worktree add -b feat/day-05-auth ../asr-day-05 <trunk>` off the merged Day-01..04 trunk, then `cd ../asr-day-05`. All commands below run inside `../asr-day-05`.

This milestone builds `internal/auth` end-to-end and precedes every consumer of `auth.Principal`/`auth.Scope`/`auth.Authenticator` (resolves the ordering inversion). The `registry keys create` CLI is intentionally NOT here — it needs `registry.CreateKey` and moves to Day 07.

### Preconditions (already merged — consumed verbatim, never re-declared)
- `internal/store` (Day 02): row type `store.APIKey struct { ID string; OwnerID uuid.UUID; KeyHash []byte; Name string; Scopes []string; CreatedAt time.Time; LastUsedAt *time.Time; RevokedAt *time.Time }`; sentinel `var store.ErrNotFound`; the repo methods `(*store.APIKeyRepo).GetByID(ctx, id string) (store.APIKey, error)` and `(*store.APIKeyRepo).TouchLastUsed(ctx, id string, at time.Time) error` (these structurally satisfy the `KeyStore` seam declared here).
- `internal/config` (Day 01): `config.Config` (not directly imported by auth, but present in the module).
- Module path: `github.com/Jpgomesf/agent-skill-registry`. Go 1.26. `github.com/google/uuid` (v1) already in go.mod.
- Files OWNED (create, sole owner): `internal/auth/auth.go`, `internal/auth/auth_test.go`, `internal/auth/authenticator.go`, `internal/auth/authenticator_test.go`. No files owned by other milestones are modified. The only shared-file touch is a **dep-only** addition of `go.opentelemetry.io/otel` to `go.mod`/`go.sum` in Task 5.5 (explicitly permitted for Day 05 by the ownership map).

---

### Task 5.1 — Scope constants + Principal (Has, OwnsOrAdmin)

**Files**
- Create: `internal/auth/auth.go`
- Create: `internal/auth/auth_test.go`

- [ ] Write the FAILING test `internal/auth/auth_test.go`:
```go
package auth

import (
	"testing"

	"github.com/google/uuid"
)

func TestPrincipalHas(t *testing.T) {
	owner := uuid.New()
	tests := []struct {
		name   string
		scopes []Scope
		want   Scope
		ok     bool
	}{
		{"has reader", []Scope{ScopeReader}, ScopeReader, true},
		{"missing publisher", []Scope{ScopeReader}, ScopePublisher, false},
		{"admin does not implicitly grant reader", []Scope{ScopeAdmin}, ScopeReader, false},
		{"multiple", []Scope{ScopeReader, ScopePublisher}, ScopePublisher, true},
		{"empty", nil, ScopeReader, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := Principal{OwnerID: owner, Scopes: tt.scopes}
			if got := p.Has(tt.want); got != tt.ok {
				t.Fatalf("Has(%s) = %v, want %v", tt.want, got, tt.ok)
			}
		})
	}
}

func TestPrincipalOwnsOrAdmin(t *testing.T) {
	owner := uuid.New()
	other := uuid.New()
	tests := []struct {
		name      string
		principal Principal
		packOwner uuid.UUID
		want      bool
	}{
		{"same owner", Principal{OwnerID: owner, Scopes: []Scope{ScopePublisher}}, owner, true},
		{"different owner no admin", Principal{OwnerID: other, Scopes: []Scope{ScopePublisher}}, owner, false},
		{"different owner but admin", Principal{OwnerID: other, Scopes: []Scope{ScopeAdmin}}, owner, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.principal.OwnsOrAdmin(tt.packOwner); got != tt.want {
				t.Fatalf("OwnsOrAdmin = %v, want %v", got, tt.want)
			}
		})
	}
}
```
- [ ] Run `go test ./internal/auth/` — expect FAIL: `undefined: Scope`, `undefined: Principal`, `undefined: ScopeReader`.
- [ ] Implement `internal/auth/auth.go` (scope + principal only for now):
```go
// Package auth implements API-key parsing, hashing, scopes, owner-principal
// checks, and the bearer-token Authenticator. Ownership always resolves
// through OwnerID (the stable principal), never through the key.
package auth

import "github.com/google/uuid"

// Scope is a bounded authorization scope carried by an API key.
type Scope string

const (
	ScopeReader    Scope = "reader"
	ScopePublisher Scope = "publisher"
	ScopeAdmin     Scope = "admin"
)

// Principal is the authenticated caller.
type Principal struct {
	KeyID   string
	OwnerID uuid.UUID
	Scopes  []Scope
}

// Has reports whether the principal carries scope s (literal membership; admin
// is NOT an implicit superset — admin keys are minted with all scopes).
func (p Principal) Has(s Scope) bool {
	for _, have := range p.Scopes {
		if have == s {
			return true
		}
	}
	return false
}

// OwnsOrAdmin reports whether the principal owns the pack or holds admin.
func (p Principal) OwnsOrAdmin(packOwnerID uuid.UUID) bool {
	return p.OwnerID == packOwnerID || p.Has(ScopeAdmin)
}
```
- [ ] Run `go test ./internal/auth/` — expect PASS.
- [ ] Run `golangci-lint run ./internal/auth/` — expect clean.
- [ ] Commit: `git commit -am "feat(auth): scope constants and principal ownership checks"`

---

### Task 5.2 — Sentinel errors + ParseKey (skr_live grammar)

**Files**
- Modify: `internal/auth/auth.go`
- Modify: `internal/auth/auth_test.go`

- [ ] Add the FAILING test to `internal/auth/auth_test.go` (add `"errors"` to its import block):
```go
func TestParseKey(t *testing.T) {
	tests := []struct {
		name    string
		bearer  string
		wantID  string
		wantSec string
		wantErr error
	}{
		{"valid", "skr_live_key_a1b2_deadbeefcafe", "key_a1b2", "deadbeefcafe", nil},
		{"missing prefix", "key_a1b2_deadbeef", "", "", ErrMalformedKey},
		{"wrong prefix", "skr_test_key_a1b2_secret", "", "", ErrMalformedKey},
		{"no secret", "skr_live_key_a1b2_", "", "", ErrMalformedKey},
		{"not a key id", "skr_live_tok_a1b2_secret", "", "", ErrMalformedKey},
		{"empty", "", "", "", ErrMalformedKey},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseKey(tt.bearer)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil {
				if got.ID != tt.wantID || got.Secret != tt.wantSec {
					t.Fatalf("got %+v, want id=%s secret=%s", got, tt.wantID, tt.wantSec)
				}
			}
		})
	}
}
```
- [ ] Run `go test ./internal/auth/` — expect FAIL: `undefined: ParseKey`, `undefined: ErrMalformedKey`.
- [ ] Add to `internal/auth/auth.go` — change the import line `import "github.com/google/uuid"` to a grouped block and append the errors + ParseKey below `OwnsOrAdmin`:
```go
import (
	"errors"
	"strings"

	"github.com/google/uuid"
)

var (
	ErrMalformedKey = errors.New("auth: malformed key")
	ErrRevokedKey   = errors.New("auth: key revoked")
	ErrUnknownKey   = errors.New("auth: unknown key")
)

// ParsedKey is the split form of "skr_live_<publicid>_<secret>", where the
// public id is itself "key_<rand>". The secret is opaque and underscore-free.
type ParsedKey struct {
	ID     string // public id, e.g. "key_a1b2"
	Secret string
}

const keyPrefix = "skr_live_"

// ParseKey splits a bearer token into its public id and secret.
// Returns ErrMalformedKey on any shape violation.
func ParseKey(bearer string) (ParsedKey, error) {
	rest, ok := strings.CutPrefix(bearer, keyPrefix)
	if !ok {
		return ParsedKey{}, ErrMalformedKey
	}
	// rest == "key_<rand>_<secret>"; keep the secret intact via SplitN(_, 3).
	parts := strings.SplitN(rest, "_", 3)
	if len(parts) != 3 || parts[0] != "key" || parts[1] == "" || parts[2] == "" {
		return ParsedKey{}, ErrMalformedKey
	}
	return ParsedKey{ID: parts[0] + "_" + parts[1], Secret: parts[2]}, nil
}
```
- [ ] Run `go test ./internal/auth/` — expect PASS.
- [ ] Run `golangci-lint run ./internal/auth/` — expect clean.
- [ ] Commit: `git commit -am "feat(auth): parse skr_live bearer tokens with sentinel errors"`

---

### Task 5.3 — HashSecret + VerifyHash (sha256, constant-time)

**Files**
- Modify: `internal/auth/auth.go`
- Modify: `internal/auth/auth_test.go`

- [ ] Add the FAILING test to `internal/auth/auth_test.go`:
```go
func TestHashAndVerify(t *testing.T) {
	h1 := HashSecret("deadbeefcafe")
	h2 := HashSecret("deadbeefcafe")
	if len(h1) != 32 {
		t.Fatalf("hash length = %d, want 32", len(h1))
	}
	if !VerifyHash(h1, h2) {
		t.Fatal("identical secrets must verify")
	}
	if VerifyHash(h1, HashSecret("other")) {
		t.Fatal("different secrets must not verify")
	}
	if VerifyHash([]byte("short"), h1) {
		t.Fatal("length-mismatched inputs must not verify")
	}
}
```
- [ ] Run `go test ./internal/auth/` — expect FAIL: `undefined: HashSecret`, `undefined: VerifyHash`.
- [ ] Add to `internal/auth/auth.go` (extend the import block with `"crypto/sha256"` and `"crypto/subtle"`) below `ParseKey`:
```go
// HashSecret returns sha256(secret). sha256 (not bcrypt) is correct here: the
// secret is 256-bit high-entropy random, so there is nothing to brute-force.
func HashSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// VerifyHash compares two hashes in constant time.
func VerifyHash(stored, computed []byte) bool {
	return subtle.ConstantTimeCompare(stored, computed) == 1
}
```
- [ ] Run `go test ./internal/auth/` — expect PASS.
- [ ] Run `golangci-lint run ./internal/auth/` — expect clean.
- [ ] Commit: `git commit -am "feat(auth): constant-time sha256 secret hashing"`

---

### Task 5.4 — GenerateKey (round-trips through ParseKey)

**Files**
- Modify: `internal/auth/auth.go`
- Modify: `internal/auth/auth_test.go`

- [ ] Add the FAILING test to `internal/auth/auth_test.go`:
```go
func TestGenerateKey(t *testing.T) {
	plaintext, id, hash, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	if len(hash) != 32 {
		t.Fatalf("hash length = %d, want 32", len(hash))
	}
	parsed, err := ParseKey(plaintext)
	if err != nil {
		t.Fatalf("generated key must parse: %v", err)
	}
	if parsed.ID != id {
		t.Fatalf("parsed id %s != returned id %s", parsed.ID, id)
	}
	if !VerifyHash(hash, HashSecret(parsed.Secret)) {
		t.Fatal("returned hash must match the plaintext secret")
	}
	// uniqueness sanity
	p2, _, _, _ := GenerateKey()
	if p2 == plaintext {
		t.Fatal("two generated keys collided")
	}
}
```
- [ ] Run `go test ./internal/auth/` — expect FAIL: `undefined: GenerateKey`.
- [ ] Add to `internal/auth/auth.go` (extend the import block with `"crypto/rand"` and `"encoding/hex"`) below `VerifyHash`:
```go
// GenerateKey mints a new key: it returns the one-time plaintext
// "skr_live_<id>_<secret>", the public id, and the stored sha256(secret) hash.
func GenerateKey() (plaintext, id string, hash []byte, err error) {
	idBytes := make([]byte, 4)
	if _, err = rand.Read(idBytes); err != nil {
		return "", "", nil, err
	}
	secretBytes := make([]byte, 32)
	if _, err = rand.Read(secretBytes); err != nil {
		return "", "", nil, err
	}
	id = "key_" + hex.EncodeToString(idBytes)
	secret := hex.EncodeToString(secretBytes)
	plaintext = keyPrefix + id + "_" + secret
	return plaintext, id, HashSecret(secret), nil
}
```
- [ ] Run `go test ./internal/auth/` — expect PASS.
- [ ] Run `golangci-lint run ./internal/auth/` — expect clean.
- [ ] Commit: `git commit -am "feat(auth): mint new api keys"`

---

### Task 5.5 — Authenticator (bearer → Principal) with auth.verify span

**Files**
- Create: `internal/auth/authenticator.go`
- Create: `internal/auth/authenticator_test.go`
- Modify (dep-only, permitted for Day 05): `go.mod` / `go.sum`

- [ ] Add the OTel global-tracer dependency (dep-only go.mod change, allowed by the ownership map). Run: `go get go.opentelemetry.io/otel` — expect go.mod/go.sum to gain `go.opentelemetry.io/otel` (OTel v1). The span is a no-op until Day 09 serve installs a TracerProvider, so no test setup is needed.
- [ ] Write the FAILING test `internal/auth/authenticator_test.go`:
```go
package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

type fakeKeyRepo struct {
	key     store.APIKey
	touched bool
	getErr  error
}

func (f *fakeKeyRepo) GetByID(_ context.Context, id string) (store.APIKey, error) {
	if f.getErr != nil {
		return store.APIKey{}, f.getErr
	}
	if id != f.key.ID {
		return store.APIKey{}, store.ErrNotFound
	}
	return f.key, nil
}

func (f *fakeKeyRepo) TouchLastUsed(_ context.Context, _ string, _ time.Time) error {
	f.touched = true
	return nil
}

func newAuthFixture(t *testing.T) (*Authenticator, string, uuid.UUID) {
	t.Helper()
	plaintext, id, hash, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	owner := uuid.New()
	repo := &fakeKeyRepo{key: store.APIKey{
		ID: id, OwnerID: owner, KeyHash: hash,
		Name: "ci", Scopes: []string{"reader", "publisher"},
	}}
	return NewAuthenticator(repo), plaintext, owner
}

func TestAuthenticateSuccess(t *testing.T) {
	a, plaintext, owner := newAuthFixture(t)
	p, err := a.Authenticate(context.Background(), plaintext)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if p.OwnerID != owner {
		t.Fatalf("owner = %s, want %s", p.OwnerID, owner)
	}
	if !p.Has(ScopePublisher) {
		t.Fatal("expected publisher scope")
	}
	if !a.keys.(*fakeKeyRepo).touched {
		t.Fatal("TouchLastUsed should have been called")
	}
}

func TestAuthenticateErrors(t *testing.T) {
	a, plaintext, _ := newAuthFixture(t)

	if _, err := a.Authenticate(context.Background(), "garbage"); !errors.Is(err, ErrMalformedKey) {
		t.Fatalf("malformed: got %v", err)
	}

	// unknown id -> ErrUnknownKey
	unknown := "skr_live_key_ffff_" + plaintext[len(plaintext)-16:]
	if _, err := a.Authenticate(context.Background(), unknown); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("unknown: got %v", err)
	}

	// wrong secret, right id -> ErrUnknownKey (constant-time miss)
	wrong := plaintext[:len(plaintext)-4] + "0000"
	if _, err := a.Authenticate(context.Background(), wrong); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("wrong secret: got %v", err)
	}
}

func TestAuthenticateRevoked(t *testing.T) {
	a, plaintext, _ := newAuthFixture(t)
	now := time.Now()
	a.keys.(*fakeKeyRepo).key.RevokedAt = &now
	if _, err := a.Authenticate(context.Background(), plaintext); !errors.Is(err, ErrRevokedKey) {
		t.Fatalf("revoked: got %v", err)
	}
}
```
- [ ] Run `go test ./internal/auth/` — expect FAIL: `undefined: Authenticator`, `undefined: NewAuthenticator`.
- [ ] Implement `internal/auth/authenticator.go`:
```go
package auth

import (
	"context"
	"errors"
	"time"

	"go.opentelemetry.io/otel"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// KeyStore is auth's own narrow, consumer-defined seam over the api-key
// repository: exactly the two methods authentication needs. Implemented by
// internal/store (*store.APIKeyRepo). Declaring it here (not depending on
// internal/registry) is why auth precedes every registry consumer cleanly.
type KeyStore interface {
	GetByID(ctx context.Context, id string) (store.APIKey, error)
	TouchLastUsed(ctx context.Context, id string, at time.Time) error
}

// Authenticator resolves a bearer token to a Principal.
type Authenticator struct {
	keys KeyStore
}

func NewAuthenticator(keys KeyStore) *Authenticator {
	return &Authenticator{keys: keys}
}

// Authenticate parses the bearer token, looks up the key, verifies the secret
// in constant time, rejects revoked keys, and returns the owner Principal.
// It opens an "auth.verify" child span via the OTel global tracer (a no-op
// until a TracerProvider is installed at boot). TouchLastUsed is best-effort
// and never fails the request. The Authorization header value is never logged.
func (a *Authenticator) Authenticate(ctx context.Context, bearer string) (Principal, error) {
	ctx, span := otel.Tracer("auth").Start(ctx, "auth.verify")
	defer span.End()

	parsed, err := ParseKey(bearer)
	if err != nil {
		return Principal{}, err
	}
	key, err := a.keys.GetByID(ctx, parsed.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return Principal{}, ErrUnknownKey
		}
		return Principal{}, err
	}
	if key.RevokedAt != nil {
		return Principal{}, ErrRevokedKey
	}
	if !VerifyHash(key.KeyHash, HashSecret(parsed.Secret)) {
		return Principal{}, ErrUnknownKey
	}
	scopes := make([]Scope, len(key.Scopes))
	for i, s := range key.Scopes {
		scopes[i] = Scope(s)
	}
	_ = a.keys.TouchLastUsed(ctx, key.ID, time.Now())
	return Principal{KeyID: key.ID, OwnerID: key.OwnerID, Scopes: scopes}, nil
}
```
- [ ] Run `go test -race ./internal/auth/` — expect PASS.
- [ ] Run `golangci-lint run ./internal/auth/` — expect clean.
- [ ] Commit: `git commit -am "feat(auth): authenticator resolves bearer tokens to principals with auth.verify span"`

---

### Milestone exit — green-build checklist (run in `../asr-day-05`)
- [ ] `go build ./...` — passes (auth compiles; go.mod tidy after the otel dep add: `go mod tidy` then confirm no diff churn beyond otel).
- [ ] `go vet ./...` — clean.
- [ ] `golangci-lint run` — clean (no unused imports; the reassigned `ctx` from span Start is consumed by GetByID/TouchLastUsed).
- [ ] `go test -race ./internal/auth/` — all auth unit tests PASS.
- [ ] `go test ./...` — whole module still builds and passes (no other package references auth yet).
- [ ] Confirm exported surface matches the type registry exactly: `Scope`/`ScopeReader`/`ScopePublisher`/`ScopeAdmin`, `Principal`+`Has`+`OwnsOrAdmin`, `ParsedKey`+`ParseKey`, `HashSecret`, `VerifyHash`, `GenerateKey`, `KeyStore`, `Authenticator`+`NewAuthenticator`+`Authenticate`, `ErrMalformedKey`/`ErrRevokedKey`/`ErrUnknownKey`. No `registry keys create` here (moved to Day 07).
- [ ] Open a PR from `feat/day-05-auth`; hand to the validation agent. On approval, `git worktree remove ../asr-day-05`.

---

## Milestone: Day 06 — Registry core + resolve + reads

**Worktree/branch setup:** from the integrated base (Days 02–05 merged) run `git worktree add ../asr-day-06 -b feat/day-06-registry-core-reads`, then `cd ../asr-day-06` and do all work there. Every task ends green: `go build ./... && go vet ./... && golangci-lint run ./... && go test -race ./internal/registry/`.

This milestone CREATES `internal/registry` and owns its shared core exactly once (interfaces, metrics seam, Service, tx adapter, error model), then implements the read domain (resolve + reads). Day 07 adds write methods (publish/yank/createkey/bootstrap) in NEW files with zero redeclaration — the full Service field set + Deps are declared here so Day 07 needs no struct edit.

### Preconditions (already merged — reference verbatim, do NOT rebuild)
- **`internal/store`** (Day 02): row types `store.Owner`, `store.APIKey`, `store.Pack`, `store.Blob`, `store.Version`; `store.PageParams{Limit int; Cursor string}`; `store.ErrNotFound`, `store.ErrConflict`; `store.DB` with `RunTx(ctx, func(context.Context, store.TxRepos) error) error`; `store.TxRepos{Owners *OwnerRepo; Keys *APIKeyRepo; Packs *PackRepo; Blobs *BlobRepo; Versions *VersionRepo}` whose concrete repos satisfy the registry consumer interfaces declared here; cursor codec `store.EncodeCursor(sortKey string, id uuid.UUID) string` / `store.DecodeCursor(cursor string) (sortKey string, id uuid.UUID, err error)`. **Note the `sortKey string` signature** — Day 06 formats the ordering timestamp as `RFC3339Nano` when encoding a cursor; the store's `List` SQL parses that string back for keyset comparison.
- **`internal/blob`** (Day 03): `blob.Store` interface (`Put(ctx, digest string, size int64, r io.Reader) (blob.PutResult, error)`, `Head(ctx, digest string) (bool, error)`, `PresignGet(ctx, digest, filename string, ttl time.Duration) (string, error)`, `HealthCheck(ctx) error`); `blob.PutResult{Key string; Deduped bool}`.
- **`internal/skillpack`** (Day 04): `skillpack.Manifest`, `skillpack.FieldError{Field, Reason string}`, `*skillpack.ValidationError`.
- **`internal/auth`** (Day 05): consumed only indirectly here; not imported by Day 06 core.
- **go.mod deps present** (seeded by Days 02–05; Day 06 is NOT a go.mod modifier and adds NO deps): `github.com/Masterminds/semver/v3`, `github.com/google/uuid`, `go.opentelemetry.io/otel` (the global tracer, first used by the Day 05 `auth.verify` span). If `go build` reports either module missing, that is an earlier-milestone go.mod gap — flag it, do not `go get` it here.

Module path: `github.com/Jpgomesf/agent-skill-registry`. Run `git commit` after each task's tests are green; never commit red; run `golangci-lint run ./...` before each commit.

> **Lint discipline (applies to every commit in this milestone):** golangci-lint v2's `standard` set includes `unused`, which flags any unexported package-level var/func/method that is not read at the current commit. This milestone therefore introduces each unexported helper (`tracer`, `latestFor`, `clampLimit`, `downloadFilename`) in the task that first *uses* it — never earlier — so no commit ever leaves an unused unexported identifier. Do not hoist these declarations forward.

---

### Task 6.1 — Error model: `Code`, `HTTPStatus`, `Error`
**Files**
- Create: `internal/registry/errors.go`
- Test: `internal/registry/errors_test.go`

- [ ] Write the FAILING test `internal/registry/errors_test.go`:
```go
package registry

import (
	"errors"
	"net/http"
	"testing"
)

func TestCodeHTTPStatus(t *testing.T) {
	tests := []struct {
		code Code
		want int
	}{
		{CodePackNotFound, http.StatusNotFound},
		{CodeVersionNotFound, http.StatusNotFound},
		{CodeNoMatchingVersion, http.StatusNotFound},
		{CodeVersionConflict, http.StatusConflict},
		{CodeValidationFailed, http.StatusUnprocessableEntity},
		{CodeInvalidConstraint, http.StatusBadRequest},
		{CodePayloadTooLarge, http.StatusRequestEntityTooLarge},
		{CodeUnauthorized, http.StatusUnauthorized},
		{CodeForbidden, http.StatusForbidden},
		{CodeInternal, http.StatusInternalServerError},
	}
	for _, tt := range tests {
		if got := tt.code.HTTPStatus(); got != tt.want {
			t.Errorf("%s: got %d want %d", tt.code, got, tt.want)
		}
	}
}

func TestErrorUnwrap(t *testing.T) {
	cause := errors.New("boom")
	e := &Error{Code: CodeInternal, Detail: "x", Err: cause}
	if !errors.Is(e, cause) {
		t.Fatal("expected errors.Is to find wrapped cause")
	}
	if e.Error() == "" {
		t.Fatal("Error() must be non-empty")
	}
}
```
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run 'TestCode|TestErrorUnwrap'` — expect FAIL: `undefined: Code` / `undefined: Error`.
- [ ] Implement `internal/registry/errors.go`:
```go
package registry

import (
	"net/http"

	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
)

// Code is the stable machine code = last path segment of the problem+json "type".
type Code string

const (
	CodePackNotFound      Code = "pack_not_found"
	CodeVersionNotFound   Code = "version_not_found"
	CodeNoMatchingVersion Code = "no_matching_version"
	CodeVersionConflict   Code = "version_conflict"
	CodeValidationFailed  Code = "validation_failed"
	CodeInvalidConstraint Code = "invalid_constraint"
	CodePayloadTooLarge   Code = "payload_too_large"
	CodeUnauthorized      Code = "unauthorized"
	CodeForbidden         Code = "forbidden"
	CodeInternal          Code = "internal"
)

// HTTPStatus maps a Code to its HTTP status (single source of truth for the mapper).
func (c Code) HTTPStatus() int {
	switch c {
	case CodePackNotFound, CodeVersionNotFound, CodeNoMatchingVersion:
		return http.StatusNotFound
	case CodeVersionConflict:
		return http.StatusConflict
	case CodeValidationFailed:
		return http.StatusUnprocessableEntity
	case CodeInvalidConstraint:
		return http.StatusBadRequest
	case CodePayloadTooLarge:
		return http.StatusRequestEntityTooLarge
	case CodeUnauthorized:
		return http.StatusUnauthorized
	case CodeForbidden:
		return http.StatusForbidden
	default:
		return http.StatusInternalServerError
	}
}

// Error is the domain error carrying a Code + human detail + optional field errors.
type Error struct {
	Code   Code
	Detail string
	Fields []skillpack.FieldError // populated for validation_failed
	Err    error                  // wrapped cause
}

func (e *Error) Error() string { return string(e.Code) + ": " + e.Detail }

func (e *Error) Unwrap() error { return e.Err }
```
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run 'TestCode|TestErrorUnwrap'` — expect PASS.
- [ ] `golangci-lint run ./...` then commit: `git commit -am "feat(registry): add domain error codes and Error type"`

---

### Task 6.2 — Error constructors
**Files**
- Modify: `internal/registry/errors.go` — after the `func (e *Error) Unwrap()` line, add the constructors below.
- Test: `internal/registry/errors_test.go`

- [ ] Append the FAILING test to `internal/registry/errors_test.go`:
```go
func TestConstructors(t *testing.T) {
	if got := Conflict("web-scraper", "1.2.0").Code; got != CodeVersionConflict {
		t.Errorf("Conflict code = %s", got)
	}
	if got := Forbidden("nope").Code; got != CodeForbidden {
		t.Errorf("Forbidden code = %s", got)
	}
	if got := Invalid("^x").Code; got != CodeInvalidConstraint {
		t.Errorf("Invalid code = %s", got)
	}
	if got := NotFoundPack("p").Code; got != CodePackNotFound {
		t.Errorf("NotFoundPack code = %s", got)
	}
	if got := NotFoundVersion("p", "1.0.0").Code; got != CodeVersionNotFound {
		t.Errorf("NotFoundVersion code = %s", got)
	}
	if got := NoMatch("p", "^9").Code; got != CodeNoMatchingVersion {
		t.Errorf("NoMatch code = %s", got)
	}
	if got := Unauthorized("x").Code; got != CodeUnauthorized {
		t.Errorf("Unauthorized code = %s", got)
	}
	v := Validation([]skillpack.FieldError{{Field: "name", Reason: "bad"}})
	if v.Code != CodeValidationFailed || len(v.Fields) != 1 {
		t.Errorf("Validation = %+v", v)
	}
	if got := Internal(errors.New("x")).Code; got != CodeInternal {
		t.Errorf("Internal code = %s", got)
	}
}
```
> Add `"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"` to the test file's import block.
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestConstructors` — expect FAIL: `undefined: Conflict`.
- [ ] **Modify** `internal/registry/errors.go` — change the import block to add `"fmt"` (alongside `net/http` and `skillpack`), then after the `func (e *Error) Unwrap() error { return e.Err }` line, add:
```go
func NotFoundPack(name string) *Error {
	return &Error{Code: CodePackNotFound, Detail: fmt.Sprintf("pack %q not found", name)}
}

func NotFoundVersion(name, version string) *Error {
	return &Error{Code: CodeVersionNotFound, Detail: fmt.Sprintf("%s@%s not found", name, version)}
}

func NoMatch(name, constraint string) *Error {
	return &Error{Code: CodeNoMatchingVersion, Detail: fmt.Sprintf("no version of %s satisfies %q", name, constraint)}
}

func Conflict(name, version string) *Error {
	return &Error{Code: CodeVersionConflict, Detail: fmt.Sprintf("%s@%s is already published and versions are immutable", name, version)}
}

func Invalid(constraint string) *Error {
	return &Error{Code: CodeInvalidConstraint, Detail: fmt.Sprintf("%q is not a valid version or constraint", constraint)}
}

func Unauthorized(detail string) *Error {
	return &Error{Code: CodeUnauthorized, Detail: detail}
}

func Forbidden(detail string) *Error {
	return &Error{Code: CodeForbidden, Detail: detail}
}

func Validation(fields []skillpack.FieldError) *Error {
	return &Error{Code: CodeValidationFailed, Detail: "the uploaded skill pack failed validation", Fields: fields}
}

func Internal(err error) *Error {
	return &Error{Code: CodeInternal, Detail: "internal error", Err: err}
}
```
> `CodePayloadTooLarge` has no constructor by design (payload limits are enforced by the API-layer `MaxBytesReader` in Day 09, which builds the `*Error` inline). Do not add a `TooLarge` constructor — it is not in the type registry.
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestConstructors` — expect PASS.
- [ ] `golangci-lint run ./...` then commit: `git commit -am "feat(registry): add domain error constructors"`

---

### Task 6.3 — Consumer repo interfaces + `TxRunner`/`TxRepos` + `Config` subset
**Files**
- Create: `internal/registry/interfaces.go`
- Test: (compile-checked; no standalone test)

> **Ownership:** these consumer seams are declared here ONCE. `PackRepo` carries its full method set (`GetByName`/`Create`/`UpdateDescription`/`List`) and `VersionRepo` its full set so Day 07 writes need no wider redeclaration.
- [ ] Implement `internal/registry/interfaces.go` (returns `store` row types — `registry → store` is the allowed layer direction; plain data structs, no pgx/AWS types leak):
```go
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

type OwnerRepo interface {
	Create(ctx context.Context, name string) (store.Owner, error)
	GetByID(ctx context.Context, id uuid.UUID) (store.Owner, error)
	GetByName(ctx context.Context, name string) (store.Owner, error)
}

type APIKeyRepo interface {
	Create(ctx context.Context, k store.APIKey) error
	GetByID(ctx context.Context, id string) (store.APIKey, error)
	TouchLastUsed(ctx context.Context, id string, at time.Time) error
	Revoke(ctx context.Context, id string, at time.Time) error
}

type PackRepo interface {
	GetByName(ctx context.Context, name string) (store.Pack, error)
	Create(ctx context.Context, name, description string, ownerID uuid.UUID) (store.Pack, error)
	UpdateDescription(ctx context.Context, id uuid.UUID, description string) error
	List(ctx context.Context, p store.PageParams, q string) ([]store.Pack, error)
}

type BlobRepo interface {
	Get(ctx context.Context, digest string) (store.Blob, error)
	Upsert(ctx context.Context, b store.Blob) error
}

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
```
- [ ] Run `cd ../asr-day-06 && go build ./internal/registry/` — expect PASS (compiles).
- [ ] `golangci-lint run ./...` then commit: `git commit -am "feat(registry): declare consumer repo interfaces and tx seam"`

---

### Task 6.4 — Metrics seam interface + `nopMetrics` default
**Files**
- Create: `internal/registry/metrics.go`
- Test: (compile-time interface assertion in the file itself)

> **Ownership:** this is the domain-metric seam. Call sites live in the domain methods (Resolve/GetDownload here in Day 06; publish/yank in Day 07). `observability.Metrics` (Day 08) structurally satisfies this interface and is injected at boot (Day 09). Default is the no-op so unit tests and any nil-Metrics `Service` never panic.
- [ ] Implement `internal/registry/metrics.go`:
```go
package registry

import "time"

// Metrics is the domain-metric seam. The default is nopMetrics; the Prometheus
// implementation in internal/observability structurally satisfies it and is
// injected via Deps.Metrics at boot.
type Metrics interface {
	ObservePublish(result string, dur time.Duration) // success|conflict|invalid|error
	IncResolve(result string)                         // hit|no_match|pack_not_found
	IncDownload(result string)                        // redirect|not_found|yanked
	IncValidationFailure(reason string)               // skillpack reason tokens
	IncDedupHit()
	ObserveS3(op string, dur time.Duration) // put|head|presign
}

// nopMetrics is the zero-cost default used when Deps.Metrics is nil.
type nopMetrics struct{}

func (nopMetrics) ObservePublish(string, time.Duration) {}
func (nopMetrics) IncResolve(string)                    {}
func (nopMetrics) IncDownload(string)                   {}
func (nopMetrics) IncValidationFailure(string)          {}
func (nopMetrics) IncDedupHit()                         {}
func (nopMetrics) ObserveS3(string, time.Duration)      {}

// Compile-time proof nopMetrics satisfies Metrics.
var _ Metrics = nopMetrics{}
```
- [ ] Run `cd ../asr-day-06 && go build ./internal/registry/` — expect PASS.
- [ ] `golangci-lint run ./...` then commit: `git commit -am "feat(registry): add domain metrics seam with no-op default"`

---

### Task 6.5 — `Service` + `Deps` + `NewService` + `VersionView` + `downloadURL` + `view`
**Files**
- Create: `internal/registry/service.go`
- Test: `internal/registry/service_test.go`

> **Ownership:** the `Service` struct with its FULL field set (`packs/versions/blobs/owners/keys/blob/tx/metrics/cfg`), `Deps`, `NewService(Deps)`, `VersionView`, `downloadURL`, and `view` are declared here ONCE. Day 07 adds write methods in new files against this already-declared struct — no struct edit, no redeclaration. The nil-safe `mx()` accessor also lives here.
> **Deliberately NOT declared here:** the package `tracer` var. An unread package-level var would trip the `unused` linter at *this* commit (nothing reads it until `Resolve` in Task 6.9). It is introduced in `resolve.go` at its first use (Task 6.9). `service.go` therefore does not import `go.opentelemetry.io/otel`.
- [ ] Write the FAILING test `internal/registry/service_test.go`:
```go
package registry

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func TestViewFromRow(t *testing.T) {
	manifest, _ := json.Marshal(skillpack.Manifest{Name: "web-scraper", Description: "scrape"})
	files, _ := json.Marshal([]string{"SKILL.md", "scripts/scrape.py"})
	reason := "security issue"
	row := store.Version{
		Version:      "1.2.0",
		BlobDigest:   "sha256:abc",
		SizeBytes:    42,
		Manifest:     manifest,
		Files:        files,
		Yanked:       true,
		YankedReason: &reason,
		PublishedBy:  "key_a1b2",
		PublishedAt:  time.Unix(0, 0).UTC(),
	}
	s := &Service{}
	got := s.view("web-scraper", row)
	if got.Name != "web-scraper" || got.Version != "1.2.0" || got.Digest != "sha256:abc" {
		t.Fatalf("view basic fields wrong: %+v", got)
	}
	if got.Manifest.Name != "web-scraper" || len(got.Files) != 2 {
		t.Fatalf("view manifest/files wrong: %+v", got)
	}
	if got.DownloadURL != "/v1/packs/web-scraper/versions/1.2.0/download" {
		t.Fatalf("download url = %s", got.DownloadURL)
	}
	if !got.Yanked || got.YankedReason != "security issue" {
		t.Fatalf("yank fields wrong: %+v", got)
	}
}

func TestNewServiceDefaultsMetrics(t *testing.T) {
	s := NewService(Deps{})
	if s.metrics == nil {
		t.Fatal("NewService must default nil Metrics to nopMetrics")
	}
	// mx() on a struct literal with nil metrics must not panic.
	(&Service{}).mx().IncResolve("hit")
}
```
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run 'TestViewFromRow|TestNewServiceDefaultsMetrics'` — expect FAIL: `undefined: Service`.
- [ ] Implement `internal/registry/service.go`:
```go
package registry

import (
	"encoding/json"
	"time"

	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// Service is the pure domain layer. No HTTP, no SQL, no AWS types.
type Service struct {
	packs    PackRepo
	versions VersionRepo
	blobs    BlobRepo
	owners   OwnerRepo
	keys     APIKeyRepo
	blob     blob.Store
	tx       TxRunner
	metrics  Metrics
	cfg      Config
}

// Deps carries the constructor dependencies for NewService.
type Deps struct {
	Cfg      Config
	Packs    PackRepo
	Versions VersionRepo
	Blobs    BlobRepo
	Owners   OwnerRepo
	Keys     APIKeyRepo
	Blob     blob.Store
	Tx       TxRunner
	Metrics  Metrics
}

// NewService wires the domain service. A nil Metrics defaults to nopMetrics.
func NewService(d Deps) *Service {
	m := d.Metrics
	if m == nil {
		m = nopMetrics{}
	}
	return &Service{
		packs:    d.Packs,
		versions: d.Versions,
		blobs:    d.Blobs,
		owners:   d.Owners,
		keys:     d.Keys,
		blob:     d.Blob,
		tx:       d.Tx,
		metrics:  m,
		cfg:      d.Cfg,
	}
}

// mx returns the service metrics, defending against a nil field on struct
// literals built directly in tests.
func (s *Service) mx() Metrics {
	if s.metrics == nil {
		return nopMetrics{}
	}
	return s.metrics
}

// VersionView is the canonical JSON body for a version.
type VersionView struct {
	Name         string             `json:"name"`
	Version      string             `json:"version"`
	Digest       string             `json:"digest"`
	SizeBytes    int64              `json:"size_bytes"`
	Manifest     skillpack.Manifest `json:"manifest"`
	Files        []string           `json:"files"`
	Yanked       bool               `json:"yanked"`
	YankedReason string             `json:"yanked_reason,omitempty"`
	PublishedAt  time.Time          `json:"published_at"`
	PublishedBy  string             `json:"published_by"`
	DownloadURL  string             `json:"download_url"`
}

// downloadURL is the canonical relative download path for a (name, version).
func downloadURL(name, version string) string {
	return "/v1/packs/" + name + "/versions/" + version + "/download"
}

// view maps a persisted version row into the wire view. Manifest and Files are
// jsonb we wrote at publish time, so decode errors are treated as empty.
func (s *Service) view(name string, v store.Version) VersionView {
	var m skillpack.Manifest
	_ = json.Unmarshal(v.Manifest, &m)
	var files []string
	_ = json.Unmarshal(v.Files, &files)
	vv := VersionView{
		Name:        name,
		Version:     v.Version,
		Digest:      v.BlobDigest,
		SizeBytes:   v.SizeBytes,
		Manifest:    m,
		Files:       files,
		Yanked:      v.Yanked,
		PublishedAt: v.PublishedAt,
		PublishedBy: v.PublishedBy,
		DownloadURL: downloadURL(name, v.Version),
	}
	if v.YankedReason != nil {
		vv.YankedReason = *v.YankedReason
	}
	return vv
}
```
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run 'TestViewFromRow|TestNewServiceDefaultsMetrics'` — expect PASS.
- [ ] `golangci-lint run ./...` then commit: `git commit -am "feat(registry): add Service, Deps, NewService and VersionView mapping"`

---

### Task 6.6 — `TxRunner` adapter over `*store.DB`
**Files**
- Create: `internal/registry/tx.go`
- Test: (compile-checked; behavior covered by Day 07 integration)

- [ ] Implement `internal/registry/tx.go` (bridges `store.DB.RunTx`/`store.TxRepos` — whose concrete repos already satisfy the registry interfaces — into `registry.TxRunner`, keeping `store` free of any import of `registry`, so no import cycle):
```go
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
```
- [ ] Run `cd ../asr-day-06 && go build ./internal/registry/` — expect PASS.
- [ ] `golangci-lint run ./...` then commit: `git commit -am "feat(registry): adapt store.DB to registry.TxRunner"`

---

### Task 6.7 — Pure semver resolution core (`resolveConstraint` + `pickLatest`)
**Files**
- Create: `internal/registry/resolve.go`
- Test: `internal/registry/resolve_test.go`

The flex of the milestone: a pure, DB-free matcher whose prerelease rule is proven exhaustively. `Masterminds/semver/v3` `Constraint.Check` already excludes a prerelease unless the constraint carries a prerelease at the same `[major,minor,patch]` tuple (`^1.0.0` rejects `1.3.0-rc.1`; `^1.3.0-0` and `>=1.3.0-0 <1.4.0` accept it; `*` excludes prereleases).

- [ ] Write the FAILING table test `internal/registry/resolve_test.go`:
```go
package registry

import (
	"errors"
	"testing"

	"github.com/Masterminds/semver/v3"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func mkVersions(specs ...string) []store.Version {
	out := make([]store.Version, 0, len(specs))
	for _, s := range specs {
		v := semver.MustParse(s)
		out = append(out, store.Version{
			Version:      v.String(),
			IsPrerelease: v.Prerelease() != "",
			BlobDigest:   "sha256:" + s,
		})
	}
	return out
}

func TestResolveConstraint(t *testing.T) {
	all := mkVersions("0.9.0", "1.0.0", "1.1.0", "1.2.0", "1.2.1", "1.3.0-rc.1", "2.0.0")
	onlyPre := mkVersions("1.0.0-alpha.1", "1.0.0-alpha.2")

	tests := []struct {
		name       string
		constraint string
		versions   []store.Version
		want       string // "" => expect no match
		wantErr    bool   // true => unparseable constraint
	}{
		{"exact", "1.2.0", all, "1.2.0", false},
		{"caret major", "^1.0.0", all, "1.2.1", false},
		{"caret minor", "^1.2.0", all, "1.2.1", false},
		{"tilde", "~1.2.0", all, "1.2.1", false},
		{"range", ">=1.2.0 <2.0.0", all, "1.2.1", false},
		{"x-range minor", "1.x", all, "1.2.1", false},
		{"x-range patch", "1.2.x", all, "1.2.1", false},
		{"wildcard excludes prerelease", "*", all, "2.0.0", false},
		{"caret excludes prerelease", "^1.3.0", all, "", false},
		{"prerelease constraint includes prerelease", "^1.3.0-0", all, "1.3.0-rc.1", false},
		{"prerelease range includes prerelease", ">=1.3.0-0 <1.4.0", all, "1.3.0-rc.1", false},
		{"latest picks highest stable", "latest", all, "2.0.0", false},
		{"caret two", "^2.0.0", all, "2.0.0", false},
		{"no match above range", "^3.0.0", all, "", false},
		{"unparseable", "not-a-range", all, "", true},
		{"latest only prereleases", "latest", onlyPre, "", false},
		{"exact prerelease", "1.0.0-alpha.1", onlyPre, "1.0.0-alpha.1", false},
		{"empty pack", "^1.0.0", nil, "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveConstraint(tt.constraint, tt.versions)
			if tt.wantErr {
				if !errors.Is(err, errUnparseableConstraint) {
					t.Fatalf("want errUnparseableConstraint, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.want == "" {
				if got != nil {
					t.Fatalf("want no match, got %s", got.Version)
				}
				return
			}
			if got == nil {
				t.Fatalf("want %s, got no match", tt.want)
			}
			if got.Version != tt.want {
				t.Fatalf("want %s, got %s", tt.want, got.Version)
			}
		})
	}
}
```
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestResolveConstraint` — expect FAIL: `undefined: resolveConstraint` / `undefined: errUnparseableConstraint`.
- [ ] Implement `internal/registry/resolve.go` (core only; `tracer` + `Resolve` added in Task 6.9):
```go
package registry

import (
	"context"
	"errors"

	"github.com/Masterminds/semver/v3"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// errUnparseableConstraint marks a syntactically invalid constraint string so
// the caller maps it to CodeInvalidConstraint (400) rather than a 404.
var errUnparseableConstraint = errors.New("registry: unparseable constraint")

// pickLatest returns the highest non-prerelease candidate, or nil if none exists.
func pickLatest(candidates []store.Version) *store.Version {
	var best *store.Version
	var bestV *semver.Version
	for i := range candidates {
		if candidates[i].IsPrerelease {
			continue
		}
		v, err := semver.NewVersion(candidates[i].Version)
		if err != nil {
			continue
		}
		if bestV == nil || v.GreaterThan(bestV) {
			bestV = v
			best = &candidates[i]
		}
	}
	return best
}

// resolveConstraint returns the highest candidate satisfying constraint.
// "latest" selects the highest non-prerelease. Prerelease eligibility is
// delegated to Masterminds/semver's Constraint.Check (node-semver semantics:
// a prerelease matches only when the constraint carries a prerelease at the
// same major.minor.patch tuple). Returns (nil, errUnparseableConstraint) on a
// bad expression, or (nil, nil) when nothing matches.
func resolveConstraint(constraint string, candidates []store.Version) (*store.Version, error) {
	if constraint == "latest" {
		return pickLatest(candidates), nil
	}
	c, err := semver.NewConstraint(constraint)
	if err != nil {
		return nil, errUnparseableConstraint
	}
	var best *store.Version
	var bestV *semver.Version
	for i := range candidates {
		v, err := semver.NewVersion(candidates[i].Version)
		if err != nil {
			continue
		}
		if !c.Check(v) {
			continue
		}
		if bestV == nil || v.GreaterThan(bestV) {
			bestV = v
			best = &candidates[i]
		}
	}
	return best, nil
}

// ResolveRequest is the input to Resolve.
type ResolveRequest struct {
	Name       string
	Constraint string
}

// ResolveResult is the resolved coordinate returned to the client.
type ResolveResult struct {
	Constraint  string `json:"constraint"`
	Resolved    string `json:"resolved"`
	Digest      string `json:"digest"`
	DownloadURL string `json:"download_url"`
}

// (Resolve method is added in the next task; the context import above is used there.)
var _ = context.Background
```
> The trailing `var _ = context.Background` keeps the `context` import live until Task 6.9 wires `Resolve`; delete it in Task 6.9 when the method is added. (This is a blank-identifier *use* of an existing import — it does not trip the `unused` linter, which fires only on unread unexported *declarations*.)
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestResolveConstraint` — expect PASS (18 subtests).
- [ ] `golangci-lint run ./...` then commit: `git commit -am "feat(registry): pure semver resolution core with prerelease rule"`

---

### Task 6.8 — Shared in-memory fakes for service tests
**Files**
- Test: `internal/registry/fakes_test.go`

One reusable set of fakes so every service method is unit-tested without Postgres/S3. `fakeBlob` satisfies `blob.Store` verbatim (matching the Day-03 signatures exactly).

- [ ] Create `internal/registry/fakes_test.go`:
```go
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
```
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestResolveConstraint` — expect PASS (fakes compile clean; interface assertions hold).
- [ ] `golangci-lint run ./...` then commit: `git commit -am "test(registry): shared in-memory repo/blob fakes"`

---

### Task 6.9 — package `tracer` + `Service.Resolve` (metrics.IncResolve + span)
**Files**
- Modify: `internal/registry/resolve.go` — add the `go.opentelemetry.io/otel` import, delete the `var _ = context.Background` placeholder, then append the package `tracer` var and the `Resolve` method.
- Test: `internal/registry/resolve_test.go`

> **Ownership:** the package `tracer` var lives in `resolve.go` and is introduced HERE — the first task that reads it (`Resolve` calls `tracer.Start`) — so the `unused` linter stays clean. Every later domain method that opens a span (`GetVersion`, `GetDownload` here; publish/yank in Day 07) references this same package-level var; none redeclares it.
- [ ] Append the FAILING test to `internal/registry/resolve_test.go`:
```go
func newResolveService(pack store.Pack, versions []store.Version) *Service {
	return &Service{
		packs:    &fakePackRepo{byName: map[string]store.Pack{pack.Name: pack}},
		versions: &fakeVersionRepo{forResolve: map[uuid.UUID][]store.Version{pack.ID: versions}},
	}
}

func TestResolve(t *testing.T) {
	pack := store.Pack{ID: uuid.New(), Name: "web-scraper"}
	vs := mkVersions("1.0.0", "1.1.0", "1.2.0")

	t.Run("hit", func(t *testing.T) {
		s := newResolveService(pack, vs)
		got, err := s.Resolve(context.Background(), ResolveRequest{Name: "web-scraper", Constraint: "^1.0.0"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Resolved != "1.2.0" || got.Digest != "sha256:1.2.0" {
			t.Fatalf("resolved/digest = %s / %s", got.Resolved, got.Digest)
		}
		if got.DownloadURL != "/v1/packs/web-scraper/versions/1.2.0/download" {
			t.Fatalf("download_url = %s", got.DownloadURL)
		}
		if got.Constraint != "^1.0.0" {
			t.Fatalf("constraint = %s", got.Constraint)
		}
	})

	t.Run("no match", func(t *testing.T) {
		s := newResolveService(pack, vs)
		_, err := s.Resolve(context.Background(), ResolveRequest{Name: "web-scraper", Constraint: "^3.0.0"})
		var de *Error
		if !errors.As(err, &de) || de.Code != CodeNoMatchingVersion {
			t.Fatalf("want no_matching_version, got %v", err)
		}
	})

	t.Run("invalid constraint", func(t *testing.T) {
		s := newResolveService(pack, vs)
		_, err := s.Resolve(context.Background(), ResolveRequest{Name: "web-scraper", Constraint: "nope"})
		var de *Error
		if !errors.As(err, &de) || de.Code != CodeInvalidConstraint {
			t.Fatalf("want invalid_constraint, got %v", err)
		}
	})

	t.Run("pack not found", func(t *testing.T) {
		s := newResolveService(pack, vs)
		_, err := s.Resolve(context.Background(), ResolveRequest{Name: "ghost", Constraint: "^1.0.0"})
		var de *Error
		if !errors.As(err, &de) || de.Code != CodePackNotFound {
			t.Fatalf("want pack_not_found, got %v", err)
		}
	})
}
```
> Add imports `"context"` and `"github.com/google/uuid"` to `resolve_test.go`.
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestResolve` — expect FAIL: `s.Resolve undefined`.
- [ ] **Modify** `internal/registry/resolve.go` — change the import block to add `"go.opentelemetry.io/otel"` (as its own grouped import alongside `semver` and `store`), delete the placeholder line `var _ = context.Background` (and its comment), then append the package `tracer` var followed by the `Resolve` method:
```go
// tracer is the package tracer from the OTel global provider. It is a no-op
// until the provider is installed at boot (Day 09), after which spans record.
// Every domain method that opens a span references this single package-level var.
var tracer = otel.Tracer("github.com/Jpgomesf/agent-skill-registry/internal/registry")

// Resolve maps a constraint to the highest satisfying, non-yanked version.
func (s *Service) Resolve(ctx context.Context, req ResolveRequest) (ResolveResult, error) {
	ctx, span := tracer.Start(ctx, "registry.Resolve")
	defer span.End()

	pack, err := s.packs.GetByName(ctx, req.Name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.mx().IncResolve("pack_not_found")
			return ResolveResult{}, NotFoundPack(req.Name)
		}
		return ResolveResult{}, Internal(err)
	}
	candidates, err := s.versions.ListForResolve(ctx, pack.ID)
	if err != nil {
		return ResolveResult{}, Internal(err)
	}
	best, err := resolveConstraint(req.Constraint, candidates)
	if err != nil {
		return ResolveResult{}, Invalid(req.Constraint)
	}
	if best == nil {
		s.mx().IncResolve("no_match")
		return ResolveResult{}, NoMatch(req.Name, req.Constraint)
	}
	s.mx().IncResolve("hit")
	return ResolveResult{
		Constraint:  req.Constraint,
		Resolved:    best.Version,
		Digest:      best.BlobDigest,
		DownloadURL: downloadURL(req.Name, best.Version),
	}, nil
}
```
> Invalid constraint is a 400 client error, not one of the `hit|no_match|pack_not_found` resolve outcomes, so it is intentionally not counted.
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestResolve` — expect PASS.
- [ ] `golangci-lint run ./...` then commit: `git commit -am "feat(registry): Resolve with metrics and tracing"`

---

### Task 6.10 — `Service.GetVersion` (span)
**Files**
- Create: `internal/registry/reads.go`
- Test: `internal/registry/reads_test.go`

> **Ownership / lint discipline:** only `GetVersion` lands in this commit. The pagination/download helpers (`latestFor`, `clampLimit`, `downloadFilename`) are NOT declared here — each is introduced in the task that first calls it (`latestFor` → 6.11, `clampLimit` → 6.12, `downloadFilename` → 6.14) so no commit leaves an unused unexported func for the `unused` linter. `reads.go`'s import block therefore starts minimal (`context`, `errors`, `store`) and grows as later tasks add methods.
- [ ] Write the FAILING test `internal/registry/reads_test.go`:
```go
package registry

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func TestGetVersion(t *testing.T) {
	pack := store.Pack{ID: uuid.New(), Name: "web-scraper"}
	reason := "cve"
	v := store.Version{
		PackID:       pack.ID,
		Version:      "1.2.0",
		BlobDigest:   "sha256:abc",
		SizeBytes:    40213,
		Manifest:     []byte(`{"name":"web-scraper","description":"Scrape data."}`),
		Files:        []byte(`["SKILL.md","scripts/scrape.py"]`),
		Yanked:       true,
		YankedReason: &reason,
		PublishedBy:  "key_a1b2",
	}
	s := &Service{
		packs:    &fakePackRepo{byName: map[string]store.Pack{pack.Name: pack}},
		versions: &fakeVersionRepo{byVersion: map[string]store.Version{vkey(pack.ID, "1.2.0"): v}},
	}

	got, err := s.GetVersion(context.Background(), "web-scraper", "1.2.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Manifest.Name != "web-scraper" || got.Manifest.Description != "Scrape data." {
		t.Fatalf("manifest = %+v", got.Manifest)
	}
	if len(got.Files) != 2 || got.Files[0] != "SKILL.md" {
		t.Fatalf("files = %v", got.Files)
	}
	if !got.Yanked || got.YankedReason != "cve" {
		t.Fatalf("yank state = %v %q", got.Yanked, got.YankedReason)
	}
	if got.DownloadURL != "/v1/packs/web-scraper/versions/1.2.0/download" {
		t.Fatalf("download_url = %s", got.DownloadURL)
	}

	_, err = s.GetVersion(context.Background(), "web-scraper", "9.9.9")
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeVersionNotFound {
		t.Fatalf("want version_not_found, got %v", err)
	}
	_ = time.Now
}
```
> The `_ = time.Now` keeps `time` imported in this test file for the later cursor tests appended in Tasks 6.12/6.13; delete it in Task 6.12 once `TestListPacks` references `time` directly.
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestGetVersion` — expect FAIL: `s.GetVersion undefined`.
- [ ] Implement `internal/registry/reads.go` (GetVersion only — helpers arrive in later tasks):
```go
package registry

import (
	"context"
	"errors"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// GetVersion returns the metadata view for an exact (name, version).
func (s *Service) GetVersion(ctx context.Context, name, version string) (VersionView, error) {
	ctx, span := tracer.Start(ctx, "registry.GetVersion")
	defer span.End()

	pack, err := s.packs.GetByName(ctx, name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return VersionView{}, NotFoundPack(name)
		}
		return VersionView{}, Internal(err)
	}
	v, err := s.versions.GetByVersion(ctx, pack.ID, version)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return VersionView{}, NotFoundVersion(name, version)
		}
		return VersionView{}, Internal(err)
	}
	return s.view(name, v), nil
}
```
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestGetVersion` — expect PASS.
- [ ] `golangci-lint run ./...` then commit: `git commit -am "feat(registry): GetVersion metadata view"`

---

### Task 6.11 — `latestFor` + `Service.GetPack` + `PackView` (computed latest, null when all yanked)
**Files**
- Modify: `internal/registry/reads.go` — add `time` and `uuid` to the import block; append `latestFor`, `PackView`, and `GetPack`.
- Test: `internal/registry/reads_test.go`

> **Lint discipline:** `latestFor` is introduced here — this is the first commit that calls it (from `GetPack`). It is reused by `ListPacks` in Task 6.12; do not declare it earlier.
- [ ] Append the FAILING test to `internal/registry/reads_test.go`:
```go
func TestGetPack(t *testing.T) {
	pack := store.Pack{ID: uuid.New(), Name: "web-scraper", Description: "scraper"}
	t.Run("computes latest stable", func(t *testing.T) {
		s := &Service{
			packs: &fakePackRepo{byName: map[string]store.Pack{pack.Name: pack}},
			versions: &fakeVersionRepo{forResolve: map[uuid.UUID][]store.Version{
				pack.ID: mkVersions("1.0.0", "1.2.0", "1.3.0-rc.1"),
			}},
		}
		got, err := s.GetPack(context.Background(), "web-scraper")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.LatestVersion == nil || *got.LatestVersion != "1.2.0" {
			t.Fatalf("latest = %v, want 1.2.0", got.LatestVersion)
		}
	})
	t.Run("latest null when no stable remains", func(t *testing.T) {
		s := &Service{
			packs: &fakePackRepo{byName: map[string]store.Pack{pack.Name: pack}},
			versions: &fakeVersionRepo{forResolve: map[uuid.UUID][]store.Version{
				pack.ID: mkVersions("1.0.0-rc.1"),
			}},
		}
		got, err := s.GetPack(context.Background(), "web-scraper")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.LatestVersion != nil {
			t.Fatalf("latest = %v, want nil", *got.LatestVersion)
		}
	})
	t.Run("pack not found", func(t *testing.T) {
		s := &Service{packs: &fakePackRepo{byName: map[string]store.Pack{}}}
		_, err := s.GetPack(context.Background(), "ghost")
		var de *Error
		if !errors.As(err, &de) || de.Code != CodePackNotFound {
			t.Fatalf("want pack_not_found, got %v", err)
		}
	})
}
```
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestGetPack` — expect FAIL: `s.GetPack undefined`.
- [ ] **Modify** `internal/registry/reads.go` — change the import block to add `"time"` and `"github.com/google/uuid"`, giving:
```go
import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)
```
Then append:
```go
// latestFor computes the highest non-prerelease, non-yanked version string for a
// pack, or nil when none exists. ListForResolve already excludes yanked rows.
func (s *Service) latestFor(ctx context.Context, packID uuid.UUID) (*string, error) {
	candidates, err := s.versions.ListForResolve(ctx, packID)
	if err != nil {
		return nil, err
	}
	best := pickLatest(candidates)
	if best == nil {
		return nil, nil
	}
	v := best.Version
	return &v, nil
}

// PackView is the metadata view for a pack (GET /v1/packs and /v1/packs/{name}).
type PackView struct {
	Name          string    `json:"name"`
	Description   string    `json:"description"`
	LatestVersion *string   `json:"latest_version"`
	CreatedAt     time.Time `json:"created_at"`
}

// GetPack returns pack metadata plus the computed latest version.
func (s *Service) GetPack(ctx context.Context, name string) (PackView, error) {
	pack, err := s.packs.GetByName(ctx, name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return PackView{}, NotFoundPack(name)
		}
		return PackView{}, Internal(err)
	}
	latest, err := s.latestFor(ctx, pack.ID)
	if err != nil {
		return PackView{}, Internal(err)
	}
	return PackView{
		Name:          pack.Name,
		Description:   pack.Description,
		LatestVersion: latest,
		CreatedAt:     pack.CreatedAt,
	}, nil
}
```
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestGetPack` — expect PASS.
- [ ] `golangci-lint run ./...` then commit: `git commit -am "feat(registry): GetPack with computed latest version"`

---

### Task 6.12 — `clampLimit` + `Service.ListPacks` (limit clamp + keyset next_cursor + per-item latest)
**Files**
- Modify: `internal/registry/reads.go` — append `clampLimit`, `ListPacksRequest`/`ListPacksResult`/`ListPacks` (no import change: `time` and `store` are already imported).
- Test: `internal/registry/reads_test.go`

> **Lint discipline:** `clampLimit` is introduced here — the first commit that calls it (from `ListPacks`). It is reused by `ListVersions` in Task 6.13.
- [ ] Append the FAILING test to `internal/registry/reads_test.go`:
```go
func TestListPacks(t *testing.T) {
	id1, id2 := uuid.New(), uuid.New()
	p1 := store.Pack{ID: id1, Name: "aaa", CreatedAt: time.Unix(1, 0)}
	p2 := store.Pack{ID: id2, Name: "bbb", CreatedAt: time.Unix(2, 0)}
	s := &Service{
		packs: &fakePackRepo{list: []store.Pack{p1, p2}},
		versions: &fakeVersionRepo{forResolve: map[uuid.UUID][]store.Version{
			id1: mkVersions("1.0.0"),
			id2: nil,
		}},
	}
	// Limit 1 -> service requests limit+1=2 rows, fake returns 2, service trims to 1 and sets a cursor.
	got, err := s.ListPacks(context.Background(), ListPacksRequest{Limit: 1})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].Name != "aaa" {
		t.Fatalf("items = %+v", got.Items)
	}
	if got.Items[0].LatestVersion == nil || *got.Items[0].LatestVersion != "1.0.0" {
		t.Fatalf("latest = %v", got.Items[0].LatestVersion)
	}
	if got.NextCursor == nil {
		t.Fatal("want a next_cursor when more rows exist")
	}
	// No overflow -> no cursor.
	got2, _ := s.ListPacks(context.Background(), ListPacksRequest{Limit: 50})
	if got2.NextCursor != nil {
		t.Fatalf("want nil next_cursor, got %v", *got2.NextCursor)
	}
}
```
> Now that `time.Unix` is referenced directly, delete the `_ = time.Now` placeholder line from `TestGetVersion`.
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestListPacks` — expect FAIL: `s.ListPacks undefined`.
- [ ] **Modify** `internal/registry/reads.go` — append (import block unchanged; `time.RFC3339Nano` is used for the first time here, `clampLimit` needs no imports):
```go
// clampLimit applies the default (50) and hard cap (100) from the spec.
func clampLimit(n int) int {
	const (
		defaultPageLimit = 50
		maxPageLimit     = 100
	)
	if n <= 0 {
		return defaultPageLimit
	}
	if n > maxPageLimit {
		return maxPageLimit
	}
	return n
}

// ListPacksRequest is the input to ListPacks.
type ListPacksRequest struct {
	Limit  int
	Cursor string
	Query  string
}

// ListPacksResult is a keyset page of packs.
type ListPacksResult struct {
	Items      []PackView `json:"items"`
	NextCursor *string    `json:"next_cursor"`
}

// ListPacks returns a keyset page of packs, each with its computed latest.
// The store's EncodeCursor takes a string sort key, so the ordering timestamp
// is formatted as RFC3339Nano; the store's List SQL parses it back.
func (s *Service) ListPacks(ctx context.Context, req ListPacksRequest) (ListPacksResult, error) {
	limit := clampLimit(req.Limit)
	rows, err := s.packs.List(ctx, store.PageParams{Limit: limit + 1, Cursor: req.Cursor}, req.Query)
	if err != nil {
		return ListPacksResult{}, Internal(err)
	}
	var next *string
	if len(rows) > limit {
		last := rows[limit-1]
		cur := store.EncodeCursor(last.CreatedAt.Format(time.RFC3339Nano), last.ID)
		next = &cur
		rows = rows[:limit]
	}
	items := make([]PackView, 0, len(rows))
	for _, p := range rows {
		latest, err := s.latestFor(ctx, p.ID)
		if err != nil {
			return ListPacksResult{}, Internal(err)
		}
		items = append(items, PackView{
			Name:          p.Name,
			Description:   p.Description,
			LatestVersion: latest,
			CreatedAt:     p.CreatedAt,
		})
	}
	return ListPacksResult{Items: items, NextCursor: next}, nil
}
```
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestListPacks` — expect PASS.
- [ ] `golangci-lint run ./...` then commit: `git commit -am "feat(registry): ListPacks with keyset pagination"`

---

### Task 6.13 — `Service.ListVersions` (include_yanked + keyset next_cursor)
**Files**
- Modify: `internal/registry/reads.go` — append `ListVersionsRequest`/`ListVersionsResult`/`ListVersions` (no import change).
- Test: `internal/registry/reads_test.go`

- [ ] Append the FAILING test to `internal/registry/reads_test.go`:
```go
func TestListVersions(t *testing.T) {
	pack := store.Pack{ID: uuid.New(), Name: "web-scraper"}
	rows := []store.Version{
		{PackID: pack.ID, ID: uuid.New(), Version: "1.0.0", Manifest: []byte(`{"name":"web-scraper","description":"d"}`), Files: []byte(`["SKILL.md"]`), PublishedAt: time.Unix(1, 0)},
		{PackID: pack.ID, ID: uuid.New(), Version: "1.1.0", Manifest: []byte(`{"name":"web-scraper","description":"d"}`), Files: []byte(`["SKILL.md"]`), PublishedAt: time.Unix(2, 0)},
	}
	s := &Service{
		packs:    &fakePackRepo{byName: map[string]store.Pack{pack.Name: pack}},
		versions: &fakeVersionRepo{list: rows},
	}
	got, err := s.ListVersions(context.Background(), ListVersionsRequest{Name: "web-scraper", Limit: 1})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].Version != "1.0.0" {
		t.Fatalf("items = %+v", got.Items)
	}
	if got.NextCursor == nil {
		t.Fatal("want next_cursor")
	}

	_, err = s.ListVersions(context.Background(), ListVersionsRequest{Name: "ghost"})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodePackNotFound {
		t.Fatalf("want pack_not_found, got %v", err)
	}
}
```
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestListVersions` — expect FAIL: `s.ListVersions undefined`.
- [ ] **Modify** `internal/registry/reads.go` — after `ListPacks`, append:
```go
// ListVersionsRequest is the input to ListVersions.
type ListVersionsRequest struct {
	Name          string
	Limit         int
	Cursor        string
	IncludeYanked bool
}

// ListVersionsResult is a keyset page of versions.
type ListVersionsResult struct {
	Items      []VersionView `json:"items"`
	NextCursor *string       `json:"next_cursor"`
}

// ListVersions returns a keyset page of versions for a pack. Yanked versions are
// included only when req.IncludeYanked is true (enforced in the repo query).
func (s *Service) ListVersions(ctx context.Context, req ListVersionsRequest) (ListVersionsResult, error) {
	pack, err := s.packs.GetByName(ctx, req.Name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ListVersionsResult{}, NotFoundPack(req.Name)
		}
		return ListVersionsResult{}, Internal(err)
	}
	limit := clampLimit(req.Limit)
	rows, err := s.versions.List(ctx, pack.ID, store.PageParams{Limit: limit + 1, Cursor: req.Cursor}, req.IncludeYanked)
	if err != nil {
		return ListVersionsResult{}, Internal(err)
	}
	var next *string
	if len(rows) > limit {
		last := rows[limit-1]
		cur := store.EncodeCursor(last.PublishedAt.Format(time.RFC3339Nano), last.ID)
		next = &cur
		rows = rows[:limit]
	}
	items := make([]VersionView, 0, len(rows))
	for _, v := range rows {
		items = append(items, s.view(req.Name, v))
	}
	return ListVersionsResult{Items: items, NextCursor: next}, nil
}
```
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestListVersions` — expect PASS.
- [ ] `golangci-lint run ./...` then commit: `git commit -am "feat(registry): ListVersions with keyset pagination"`

---

### Task 6.14 — `downloadFilename` + `Service.GetDownload` + `DownloadResult` (metrics.IncDownload + span)
**Files**
- Modify: `internal/registry/reads.go` — add `fmt` to the import block; append `downloadFilename`, `DownloadResult` and `GetDownload`.
- Test: `internal/registry/reads_test.go`

> **Lint discipline:** `downloadFilename` is introduced here — the first (and only) commit that calls it (from `GetDownload`).
- [ ] Append the FAILING test to `internal/registry/reads_test.go`:
```go
func TestGetDownload(t *testing.T) {
	pack := store.Pack{ID: uuid.New(), Name: "web-scraper"}
	reason := "cve-2026"
	v := store.Version{PackID: pack.ID, Version: "1.2.0", BlobDigest: "sha256:abc", Yanked: true, YankedReason: &reason}
	s := &Service{
		packs:    &fakePackRepo{byName: map[string]store.Pack{pack.Name: pack}},
		versions: &fakeVersionRepo{byVersion: map[string]store.Version{vkey(pack.ID, "1.2.0"): v}},
		blob:     &fakeBlob{url: "https://minio.local/presigned"},
		cfg:      Config{PresignTTL: 5 * time.Minute},
	}
	got, err := s.GetDownload(context.Background(), "web-scraper", "1.2.0")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.URL != "https://minio.local/presigned" {
		t.Fatalf("url = %s", got.URL)
	}
	if !got.Yanked || got.YankReason != "cve-2026" {
		t.Fatalf("yank state = %v %q", got.Yanked, got.YankReason)
	}

	_, err = s.GetDownload(context.Background(), "web-scraper", "9.9.9")
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeVersionNotFound {
		t.Fatalf("want version_not_found, got %v", err)
	}
}
```
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestGetDownload` — expect FAIL: `s.GetDownload undefined`.
- [ ] **Modify** `internal/registry/reads.go` — change the import block to add `"fmt"`, giving:
```go
import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)
```
Then at the end of the file, append:
```go
// downloadFilename is the attachment name presented to the client.
func downloadFilename(name, version string) string {
	return fmt.Sprintf("%s-%s.tar.gz", name, version)
}

// DownloadResult carries the presigned URL plus the yank state for the 302 handler.
type DownloadResult struct {
	URL        string
	Yanked     bool
	YankReason string
}

// GetDownload returns a short-lived presigned GET URL for an exact version.
// Yanked versions remain downloadable by exact coordinate (lockfiles keep
// working); the caller surfaces the yank state as a Warning header.
func (s *Service) GetDownload(ctx context.Context, name, version string) (DownloadResult, error) {
	ctx, span := tracer.Start(ctx, "registry.GetDownload")
	defer span.End()

	pack, err := s.packs.GetByName(ctx, name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.mx().IncDownload("not_found")
			return DownloadResult{}, NotFoundPack(name)
		}
		return DownloadResult{}, Internal(err)
	}
	v, err := s.versions.GetByVersion(ctx, pack.ID, version)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.mx().IncDownload("not_found")
			return DownloadResult{}, NotFoundVersion(name, version)
		}
		return DownloadResult{}, Internal(err)
	}
	url, err := s.blob.PresignGet(ctx, v.BlobDigest, downloadFilename(name, version), s.cfg.PresignTTL)
	if err != nil {
		return DownloadResult{}, Internal(err)
	}
	res := DownloadResult{URL: url, Yanked: v.Yanked}
	if v.YankedReason != nil {
		res.YankReason = *v.YankedReason
	}
	if v.Yanked {
		s.mx().IncDownload("yanked")
	} else {
		s.mx().IncDownload("redirect")
	}
	return res, nil
}
```
- [ ] Run `cd ../asr-day-06 && go test ./internal/registry/ -run TestGetDownload` — expect PASS.
- [ ] `golangci-lint run ./...` then commit: `git commit -am "feat(registry): GetDownload presigned URL with metrics and tracing"`

---

### Milestone exit — prove the green build
- [ ] `cd ../asr-day-06 && go build ./...` — expect PASS (whole module compiles).
- [ ] `go vet ./...` — expect no findings.
- [ ] `golangci-lint run ./...` — expect clean (in particular the `unused` linter: every unexported helper — `tracer`, `latestFor`, `clampLimit`, `downloadFilename` — was introduced in the task that first reads it, so no intermediate commit ever left one unused).
- [ ] `go test -race ./internal/registry/` — expect PASS for `TestCode*`, `TestErrorUnwrap`, `TestConstructors`, `TestViewFromRow`, `TestNewServiceDefaultsMetrics`, `TestResolveConstraint` (18 subtests), `TestResolve`, `TestGetVersion`, `TestGetPack`, `TestListPacks`, `TestListVersions`, `TestGetDownload`.
- [ ] Confirm files created match ownership exactly: `errors.go`, `interfaces.go`, `metrics.go`, `service.go`, `tx.go`, `resolve.go`, `reads.go` (+ `errors_test.go`, `service_test.go`, `resolve_test.go`, `reads_test.go`, `fakes_test.go`). No `read.go`/`download.go`/`view.go`, no redeclared `Service`/`VersionView`/`downloadURL`/error model, no go.mod edits.
- [ ] Verify no leftover placeholder lines remain: `var _ = context.Background` in `resolve.go` was deleted in Task 6.9; `_ = time.Now` in `reads_test.go` was deleted in Task 6.12. `reads.go` uses no import placeholder at any commit — each import (`time`/`uuid` at 6.11, `fmt` at 6.14) arrives in the task whose appended code first uses it. Confirm the package `tracer` var is declared exactly once, in `resolve.go` (Task 6.9), and that `service.go` does NOT import `go.opentelemetry.io/otel`.
- [ ] Open a PR from `feat/day-06-registry-core-reads`; hand off to the Day-06 validator.

---

## Milestone: Day 07 — Registry publish, yank, keys & bootstrap

**Worktree/branch setup:** from the integrated base branch (Days 01–06 merged and green) run `git worktree add ../asr-day-07 -b feat/day-07-registry-publish` and do all work in `../asr-day-07`. This milestone EXTENDS `internal/registry` with the WRITE domain in NEW files only (no redeclaration of any Day-06 core type) and adds the `cmd/registry` composition glue (`wire.go`) plus the `keys create` subcommand. Every task ends green: `go build ./... && go vet ./... && golangci-lint run ./... && go test -race ./...`.

### Preconditions (already merged) — reference verbatim, never redeclare

- **`internal/config`** (Day 01): `config.Config` (fields `DatabaseURL`, `MaxUploadBytes int64`, `MaxUncompressedBytes int64`, `MaxTarballFiles int`, `PresignTTL time.Duration`, `AdminKeyBootstrap string`, …), `config.Load() (Config, error)`.
- **`internal/store`** (Day 02): `store.DB{Pool *pgxpool.Pool}`, `store.Open(ctx, dbURL) (*DB, error)`, `(*DB).Close()`, `store.MigrateUp(ctx, dbURL) error`. Row types `store.Owner{ID uuid.UUID; Name string}`, `store.APIKey{ID string; OwnerID uuid.UUID; KeyHash []byte; Name string; Scopes []string}`, `store.Pack{ID uuid.UUID; Name, Description string; OwnerID uuid.UUID}`, `store.Blob{Digest string; SizeBytes int64; S3Key string}`, `store.Version{ID, PackID uuid.UUID; Version string; Major, Minor, Patch int; Prerelease string; IsPrerelease bool; BlobDigest string; SizeBytes int64; Manifest, Files []byte; Yanked bool; YankedReason *string; PublishedBy string; PublishedAt time.Time}`. Sentinels `store.ErrNotFound`, `store.ErrConflict` (unique-violation `23505` already mapped internally — Day-04-draft "harden mapErr" is a NO-OP here, the mapping ships in Day 02). **FREE constructors (the single exported shape, Issue 1/11):** `store.NewOwnerRepo(q store.Queryer) *store.OwnerRepo`, `store.NewAPIKeyRepo(q) *store.APIKeyRepo`, `store.NewPackRepo(q) *store.PackRepo`, `store.NewBlobRepo(q) *store.BlobRepo`, `store.NewVersionRepo(q) *store.VersionRepo` (`*pgxpool.Pool` satisfies `store.Queryer`). `store.TxRepos`, `(*DB).RunTx(ctx, func(ctx, store.TxRepos) error) error`.
- **`internal/blob`** (Day 03): `blob.Store` interface (`Put(ctx, digest string, size int64, r io.Reader) (blob.PutResult, error)`, `Head`, `PresignGet`, `HealthCheck`), `blob.PutResult{Key string; Deduped bool}`, `blob.Key(digest string) string`, `blob.NewS3Store(ctx, cfg config.Config) (*blob.S3Store, error)`.
- **`internal/skillpack`** (Day 04): `skillpack.Validate(r io.Reader, packName, expectedVersion string, limits skillpack.Limits) (skillpack.ValidateResult, error)`, `skillpack.Limits{MaxUncompressedBytes int64; MaxTarballFiles int}`, `skillpack.ValidateResult{Manifest skillpack.Manifest; Files []string; Warnings []string}`, `skillpack.Manifest`, `skillpack.ValidationError{Errors []skillpack.FieldError}` (pointer implements `error`), `skillpack.FieldError{Field, Reason string}`.
- **`internal/auth`** (Day 05): `auth.Principal{KeyID string; OwnerID uuid.UUID; Scopes []auth.Scope}` with `Has(auth.Scope) bool` and `OwnsOrAdmin(uuid.UUID) bool`; `auth.Scope` consts `ScopeReader/ScopePublisher/ScopeAdmin`; `auth.ParseKey(bearer string) (auth.ParsedKey, error)` (`ParsedKey{ID, Secret string}`); `auth.HashSecret(secret string) []byte`; `auth.VerifyHash(stored, computed []byte) bool`; `auth.GenerateKey() (plaintext, id string, hash []byte, err error)`.
- **`internal/registry` CORE (Day 06)** — declared once, EXTENDED here, never re-declared:
  - `interfaces.go`: `PackRepo`, `VersionRepo`, `BlobRepo`, `OwnerRepo`, `APIKeyRepo` (consumer interfaces over `store` row types), `TxRepos{Owners OwnerRepo; Keys APIKeyRepo; Packs PackRepo; Blobs BlobRepo; Versions VersionRepo}`, `TxRunner` (`RunTx(ctx, func(ctx, TxRepos) error) error`), `Config{MaxUploadBytes, MaxUncompressedBytes int64; MaxTarballFiles int; PresignTTL time.Duration}`.
  - `metrics.go`: `Metrics` interface (`ObservePublish(result string, dur time.Duration)`, `IncResolve(result string)`, `IncDownload(result string)`, `IncValidationFailure(reason string)`, `IncDedupHit()`, `ObserveS3(op string, dur time.Duration)`) + unexported `nopMetrics`.
  - `service.go`: `Service` (FULL field set incl. `packs, versions, blobs, owners, keys, blob, tx, metrics, cfg`), `Deps{Cfg Config; Packs PackRepo; Versions VersionRepo; Blobs BlobRepo; Owners OwnerRepo; Keys APIKeyRepo; Blob blob.Store; Tx TxRunner; Metrics Metrics}`, `NewService(d Deps) *Service` (nil `Metrics` → `nopMetrics`), `VersionView`, unexported `func (s *Service) view(name string, v store.Version) VersionView` and `downloadURL(name, version string) string`.
  - `errors.go`: `Code` + consts `CodePackNotFound/CodeVersionNotFound/CodeNoMatchingVersion/CodeVersionConflict/CodeValidationFailed/CodeInvalidConstraint/CodePayloadTooLarge/CodeUnauthorized/CodeForbidden/CodeInternal`; `Error{Code Code; Detail string; Fields []skillpack.FieldError; Err error}` (`*Error` implements `error`); constructors `NotFoundPack`, `NotFoundVersion`, `Conflict(name, version)`, `Invalid(constraint)`, `Forbidden(detail)`, `Validation([]skillpack.FieldError)`, `Internal(err)`. **Note: there is NO `TooLarge(...)` constructor** — construct the payload-too-large error as a struct literal `&Error{Code: CodePayloadTooLarge, Detail: "…"}`.
  - `tx.go`: `NewTxRunner(db *store.DB) TxRunner`.
  - `fakes_test.go` (Day-06 test-only): shared fakes `fakePackRepo`, `fakeVersionRepo`, `fakeBlob`, and helper `vkey` already exist in package `registry` test scope. **Day 07 tests MUST NOT redeclare these names** — the write-path fakes below use the distinct `w*` prefix and `wvkey`.

Spans use the OTel global tracer inline (`otel.Tracer("github.com/Jpgomesf/agent-skill-registry/internal/registry")`), so Day 07 introduces no package-level tracer var (avoids any redeclaration) and adds no `go.mod` dependency (`go.opentelemetry.io/otel` already present from Day 05's `auth.verify` span).

---

### Task 07.1 — `spoolAndHash`: bounded stream → temp spool + sha256 digest (spool.go)

**Files**
- Create: `internal/registry/spool.go`
- Test: `internal/registry/spool_test.go`

- [ ] Write the FAILING test `internal/registry/spool_test.go`:
```go
package registry

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestSpoolAndHash(t *testing.T) {
	payload := []byte("hello gzip bytes")
	sum := sha256.Sum256(payload)
	wantDigest := "sha256:" + hex.EncodeToString(sum[:])

	f, digest, size, err := spoolAndHash(bytes.NewReader(payload), 1024)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	defer cleanupSpool(f)

	if digest != wantDigest {
		t.Errorf("digest = %s want %s", digest, wantDigest)
	}
	if size != int64(len(payload)) {
		t.Errorf("size = %d want %d", size, len(payload))
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(f)
	if !bytes.Equal(got, payload) {
		t.Errorf("spooled bytes differ")
	}
}

func TestSpoolAndHashTooLarge(t *testing.T) {
	big := strings.NewReader(strings.Repeat("x", 2048))
	f, _, _, err := spoolAndHash(big, 1024)
	if f != nil {
		cleanupSpool(f)
	}
	if !errors.Is(err, errTooLarge) {
		t.Fatalf("expected errTooLarge, got %v", err)
	}
}
```
- [ ] Run `cd ../asr-day-07 && go test ./internal/registry/ -run TestSpoolAndHash` — expect FAIL: `undefined: spoolAndHash`.
- [ ] Implement `internal/registry/spool.go`:
```go
package registry

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

// errTooLarge signals the compressed upload exceeded MaxUploadBytes.
var errTooLarge = errors.New("registry: upload too large")

// cleanupSpool closes and removes a spool temp file. Safe on nil.
func cleanupSpool(f *os.File) {
	if f == nil {
		return
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
}

// spoolAndHash streams r (bounded to maxBytes) into a temp file while computing
// the sha256 digest. Returns the seekable spool, "sha256:<hex>" digest and the
// exact byte count. Callers must cleanupSpool the returned file.
func spoolAndHash(r io.Reader, maxBytes int64) (*os.File, string, int64, error) {
	f, err := os.CreateTemp("", "asr-upload-*.gz")
	if err != nil {
		return nil, "", 0, err
	}
	h := sha256.New()
	limited := io.LimitReader(r, maxBytes+1)
	n, err := io.Copy(io.MultiWriter(f, h), limited)
	if err != nil {
		cleanupSpool(f)
		return nil, "", 0, err
	}
	if n > maxBytes {
		cleanupSpool(f)
		return nil, "", 0, errTooLarge
	}
	digest := "sha256:" + hex.EncodeToString(h.Sum(nil))
	return f, digest, n, nil
}
```
- [ ] Run `cd ../asr-day-07 && go test ./internal/registry/ -run TestSpoolAndHash` — expect PASS.
- [ ] `golangci-lint run ./internal/registry/` — clean.
- [ ] Commit: `git commit -am "feat(registry): add bounded spool-and-hash upload helper"`

---

### Task 07.2 — Write-path fakes + `Publish` scope/version/spool/validate gate (publish.go)

**Files**
- Create: `internal/registry/publish.go`
- Test: `internal/registry/publish_test.go` (declares ALL shared `w*` write fakes + helpers reused by yank/createkey/bootstrap tests)

- [ ] Create `internal/registry/publish_test.go` with the shared write fakes, helpers, and the FAILING gate tests. Fake names use the `w` (write) prefix and `wvkey` so they never collide with Day-06 `fakes_test.go` (`fakePackRepo`/`fakeVersionRepo`/`fakeBlob`/`vkey`):
```go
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
func (m *recMetrics) IncResolve(result string)   { m.resolve = append(m.resolve, result) }
func (m *recMetrics) IncDownload(result string)  { m.download = append(m.download, result) }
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
```
- [ ] Run `cd ../asr-day-07 && go test ./internal/registry/ -run TestPublish` — expect FAIL: `undefined: PublishRequest` / `s.Publish`.
- [ ] Implement `internal/registry/publish.go` with the request/result types, the metric-instrumented gate half of `Publish`, and a temporary `persist` stub (fleshed out in Task 07.3):
```go
package registry

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"

	"github.com/Masterminds/semver/v3"
	"go.opentelemetry.io/otel"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
)

// PublishRequest is the publish command (contracts §2.4). Body is the gzip
// stream (already MaxBytesReader-wrapped by the HTTP handler).
type PublishRequest struct {
	Name      string
	Version   string
	Principal auth.Principal
	ClientSHA string
	Body      io.Reader
}

// PublishResult reports the persisted view and whether a new version was
// created (201) versus an idempotent replay (200).
type PublishResult struct {
	Version VersionView
	Created bool
}

// publishResultLabel classifies an error into the registry_publish_total
// result label (success|conflict|invalid|error).
func publishResultLabel(err error) string {
	if err == nil {
		return "success"
	}
	var de *Error
	if errors.As(err, &de) {
		switch de.Code {
		case CodeVersionConflict:
			return "conflict"
		case CodeValidationFailed, CodeInvalidConstraint, CodePayloadTooLarge:
			return "invalid"
		}
	}
	return "error"
}

// Publish validates scope+version, spools+hashes the upload under the
// compressed cap, runs the skillpack safety/frontmatter gate, then persists
// (immutability + dedup + transactional insert) in persist.
func (s *Service) Publish(ctx context.Context, req PublishRequest) (res PublishResult, err error) {
	ctx, span := otel.Tracer("github.com/Jpgomesf/agent-skill-registry/internal/registry").Start(ctx, "registry.publish")
	defer span.End()
	start := time.Now()
	defer func() { s.metrics.ObservePublish(publishResultLabel(err), time.Since(start)) }()

	if !req.Principal.Has(auth.ScopePublisher) {
		return PublishResult{}, Forbidden("publisher scope required")
	}
	sv, err := semver.NewVersion(req.Version)
	if err != nil {
		return PublishResult{}, Invalid(req.Version)
	}
	canonical := sv.String()

	spool, digest, size, err := spoolAndHash(req.Body, s.cfg.MaxUploadBytes)
	if errors.Is(err, errTooLarge) {
		return PublishResult{}, &Error{Code: CodePayloadTooLarge, Detail: "compressed upload exceeds the maximum allowed size"}
	}
	if err != nil {
		return PublishResult{}, Internal(err)
	}
	defer cleanupSpool(spool)

	if req.ClientSHA != "" && req.ClientSHA != digest {
		return PublishResult{}, Validation([]skillpack.FieldError{{
			Field:  "X-Content-SHA256",
			Reason: "client digest does not match the uploaded content",
		}})
	}

	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return PublishResult{}, Internal(err)
	}
	vr, verr := skillpack.Validate(spool, req.Name, req.Version, skillpack.Limits{
		MaxUncompressedBytes: s.cfg.MaxUncompressedBytes,
		MaxTarballFiles:      s.cfg.MaxTarballFiles,
	})
	var ve *skillpack.ValidationError
	if errors.As(verr, &ve) {
		for _, fe := range ve.Errors {
			s.metrics.IncValidationFailure(fe.Reason)
		}
		return PublishResult{}, Validation(ve.Errors)
	}
	if verr != nil {
		return PublishResult{}, Internal(verr)
	}

	return s.persist(ctx, req, sv, canonical, digest, size, spool, vr)
}

// persist is completed in Task 07.3; the stub keeps the package compiling.
func (s *Service) persist(_ context.Context, _ PublishRequest, _ *semver.Version, _, digest string, size int64, spool *os.File, vr skillpack.ValidateResult) (PublishResult, error) {
	_, _, _, _ = digest, size, spool, vr
	_, _ = json.Marshal(vr.Files) // json used in Task 07.3
	return PublishResult{}, Internal(errors.New("persist not implemented"))
}
```
- [ ] Run `cd ../asr-day-07 && go test ./internal/registry/ -run 'TestPublishForbidden|TestPublishInvalid|TestPublishValidation'` — expect PASS (the three gate tests return before `persist`).
- [ ] `go vet ./internal/registry/ && golangci-lint run ./internal/registry/` — clean.
- [ ] Commit: `git commit -am "feat(registry): add Publish scope/version/validate gate with metrics"`

---

### Task 07.3 — `Publish` persist: pack claim, ownership, immutability, blob dedup, tx insert (publish.go)

**Files**
- Modify: `internal/registry/publish.go`
- Test: `internal/registry/publish_test.go`

- [ ] Append the FAILING tests to `internal/registry/publish_test.go`:
```go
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
```
- [ ] Run `cd ../asr-day-07 && go test ./internal/registry/ -run 'TestPublishHappy|TestPublishForbiddenWrong|TestPublishDedup|TestPublishRecords'` — expect FAIL: `persist not implemented`.
- [ ] Replace the `persist` stub in `internal/registry/publish.go` with the real implementation plus a `claimPack` helper. Add imports `github.com/Jpgomesf/agent-skill-registry/internal/blob` and `github.com/Jpgomesf/agent-skill-registry/internal/store` (keep `encoding/json`):
```go
// claimPack resolves the pack, creating it on first publish. A lost first-publish
// race (UNIQUE(name) → ErrConflict) is repaired by re-reading, then the caller's
// ownership is (re)checked — never a 500.
func (s *Service) claimPack(ctx context.Context, name string, p auth.Principal) (store.Pack, error) {
	pack, err := s.packs.GetByName(ctx, name)
	if errors.Is(err, store.ErrNotFound) {
		pack, err = s.packs.Create(ctx, name, "", p.OwnerID)
		if errors.Is(err, store.ErrConflict) {
			pack, err = s.packs.GetByName(ctx, name)
		}
	}
	if err != nil {
		return store.Pack{}, Internal(err)
	}
	if !p.OwnsOrAdmin(pack.OwnerID) {
		return store.Pack{}, Forbidden("you do not own pack " + name)
	}
	return pack, nil
}

func (s *Service) persist(ctx context.Context, req PublishRequest, sv *semver.Version, canonical, digest string, size int64, spool *os.File, vr skillpack.ValidateResult) (PublishResult, error) {
	pack, err := s.claimPack(ctx, req.Name, req.Principal)
	if err != nil {
		return PublishResult{}, err
	}

	// Immutability pre-check: same digest → idempotent replay (200); different → 409.
	if existing, gerr := s.versions.GetByVersion(ctx, pack.ID, canonical); gerr == nil {
		if existing.BlobDigest == digest {
			return PublishResult{Version: s.view(req.Name, existing), Created: false}, nil
		}
		return PublishResult{}, Conflict(req.Name, canonical)
	} else if !errors.Is(gerr, store.ErrNotFound) {
		return PublishResult{}, Internal(gerr)
	}

	// Blob PUT (Store head-then-puts internally; dedup returns Deduped=true).
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return PublishResult{}, Internal(err)
	}
	putStart := time.Now()
	pr, err := s.blob.Put(ctx, digest, size, spool)
	s.metrics.ObserveS3("put", time.Since(putStart))
	if err != nil {
		return PublishResult{}, Internal(err)
	}
	if pr.Deduped {
		s.metrics.IncDedupHit()
	}

	manifestJSON, err := json.Marshal(vr.Manifest)
	if err != nil {
		return PublishResult{}, Internal(err)
	}
	filesJSON, err := json.Marshal(vr.Files)
	if err != nil {
		return PublishResult{}, Internal(err)
	}
	row := store.Version{
		PackID:       pack.ID,
		Version:      canonical,
		Major:        int(sv.Major()),
		Minor:        int(sv.Minor()),
		Patch:        int(sv.Patch()),
		Prerelease:   sv.Prerelease(),
		IsPrerelease: sv.Prerelease() != "",
		BlobDigest:   digest,
		SizeBytes:    size,
		Manifest:     manifestJSON,
		Files:        filesJSON,
		PublishedBy:  req.Principal.KeyID,
	}

	var result PublishResult
	txErr := s.tx.RunTx(ctx, func(ctx context.Context, repos TxRepos) error {
		if err := repos.Blobs.Upsert(ctx, store.Blob{Digest: digest, SizeBytes: size, S3Key: blob.Key(digest)}); err != nil {
			return err
		}
		if err := repos.Versions.Insert(ctx, row); err != nil {
			if errors.Is(err, store.ErrConflict) {
				// Concurrent same-version publisher won the race; re-arbitrate.
				existing, gerr := repos.Versions.GetByVersion(ctx, pack.ID, canonical)
				if gerr != nil {
					return gerr
				}
				if existing.BlobDigest == digest {
					result = PublishResult{Version: s.view(req.Name, existing), Created: false}
					return nil
				}
				return Conflict(req.Name, canonical)
			}
			return err
		}
		inserted, gerr := repos.Versions.GetByVersion(ctx, pack.ID, canonical)
		if gerr != nil {
			return gerr
		}
		result = PublishResult{Version: s.view(req.Name, inserted), Created: true}
		return nil
	})
	if txErr != nil {
		var de *Error
		if errors.As(txErr, &de) {
			return PublishResult{}, de
		}
		return PublishResult{}, Internal(txErr)
	}
	return result, nil
}
```
- [ ] Remove the throwaway `_, _ = json.Marshal(vr.Files)` line and the placeholder blank identifiers that were only in the stub (the real `persist` now uses every parameter).
- [ ] Run `cd ../asr-day-07 && go test ./internal/registry/ -run 'TestPublishHappy|TestPublishForbiddenWrong|TestPublishDedup|TestPublishRecords'` — expect PASS.
- [ ] `go vet ./internal/registry/ && golangci-lint run ./internal/registry/` — clean.
- [ ] Commit: `git commit -am "feat(registry): implement publish persist with dedup, ownership and immutability"`

---

### Task 07.4 — `Publish` concurrency arbiter unit tests (idempotent replay + conflict + lost race)

**Files**
- Test: `internal/registry/publish_test.go`

- [ ] Append the FAILING tests exercising the immutability + tx-conflict + lost-race branches:
```go
func TestPublishIdempotentReplay(t *testing.T) {
	packs, vers, blobs, bs := &wPacks{}, &wVersions{}, &wBlobs{}, &wBlobStore{}
	s := newWriteService(pubCfg(), packs, vers, blobs, bs, nil)
	body := validTarball(t)
	first, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: pubPrincipal(), Body: bytes.NewReader(body)})
	if err != nil || !first.Created {
		t.Fatalf("first publish: created=%v err=%v", first.Created, err)
	}
	second, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: pubPrincipal(), Body: bytes.NewReader(body)})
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
	if _, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: pubPrincipal(), Body: bytes.NewReader(validTarball(t))}); err != nil {
		t.Fatal(err)
	}
	other := buildTarball(t, map[string]string{
		"SKILL.md":  "---\nname: web-scraper\ndescription: Scrape structured data from web pages.\n---\n",
		"extra.txt": "different",
	})
	_, err := s.Publish(context.Background(), PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: pubPrincipal(), Body: bytes.NewReader(other)})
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
```
- [ ] Run `cd ../asr-day-07 && go test ./internal/registry/ -run 'TestPublishIdempotent|TestPublishConflict|TestPublishLostFirst'` — expect PASS (these branches already exist from Task 07.3; if any fail, fix `persist`/`claimPack`, never the tests).
- [ ] Run the package under race: `cd ../asr-day-07 && go test -race ./internal/registry/` — expect PASS.
- [ ] Commit: `git commit -am "test(registry): cover idempotent replay, conflict and lost-race publish paths"`

---

### Task 07.5 — `Yank` (ownership + crates.io semantics) (yank.go)

**Files**
- Create: `internal/registry/yank.go`
- Test: `internal/registry/yank_test.go`

- [ ] Write the FAILING test `internal/registry/yank_test.go`. It reuses the shared `wPacks`/`wVersions` fakes and `pubCfg` from `publish_test.go` (same package):
```go
package registry

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func yankFixture(owner uuid.UUID) (*Service, *wVersions) {
	packID := uuid.New()
	packs := &wPacks{byName: map[string]store.Pack{"web-scraper": {ID: packID, Name: "web-scraper", OwnerID: owner}}}
	versions := &wVersions{byKey: map[string]store.Version{
		wvkey(packID, "1.2.0"): {
			ID: uuid.New(), PackID: packID, Version: "1.2.0", BlobDigest: "sha256:abc",
			Manifest:    []byte(`{"name":"web-scraper","description":"x"}`),
			Files:       []byte(`["SKILL.md"]`),
			PublishedAt: time.Unix(0, 0).UTC(), PublishedBy: "key_a1b2",
		},
	}}
	svc := NewService(Deps{Cfg: pubCfg(), Packs: packs, Versions: versions})
	return svc, versions
}

func TestYankSuccess(t *testing.T) {
	owner := uuid.New()
	svc, versions := yankFixture(owner)
	p := auth.Principal{OwnerID: owner, Scopes: []auth.Scope{auth.ScopePublisher}}
	view, err := svc.Yank(context.Background(), YankRequest{Name: "web-scraper", Version: "1.2.0", Yanked: true, Reason: "security", Principal: p})
	if err != nil {
		t.Fatalf("Yank: %v", err)
	}
	if !view.Yanked || view.YankedReason != "security" {
		t.Fatalf("view = %+v", view)
	}
	if !versions.setYankCalled || !versions.setYankValue || versions.setYankReason == nil || *versions.setYankReason != "security" {
		t.Fatalf("SetYanked not called correctly: %+v", versions)
	}
}

func TestYankUnyankClearsReason(t *testing.T) {
	owner := uuid.New()
	svc, versions := yankFixture(owner)
	p := auth.Principal{OwnerID: owner, Scopes: []auth.Scope{auth.ScopePublisher}}
	view, err := svc.Yank(context.Background(), YankRequest{Name: "web-scraper", Version: "1.2.0", Yanked: false, Reason: "ignored", Principal: p})
	if err != nil {
		t.Fatalf("Yank: %v", err)
	}
	if view.Yanked || view.YankedReason != "" {
		t.Fatalf("unyank must clear: %+v", view)
	}
	if versions.setYankReason != nil {
		t.Fatalf("unyank reason must be nil, got %v", versions.setYankReason)
	}
}

func TestYankForbiddenNotOwner(t *testing.T) {
	owner := uuid.New()
	svc, _ := yankFixture(owner)
	p := auth.Principal{OwnerID: uuid.New(), Scopes: []auth.Scope{auth.ScopePublisher}}
	_, err := svc.Yank(context.Background(), YankRequest{Name: "web-scraper", Version: "1.2.0", Yanked: true, Principal: p})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeForbidden {
		t.Fatalf("want forbidden, got %v", err)
	}
}

func TestYankForbiddenNoPublisher(t *testing.T) {
	owner := uuid.New()
	svc, _ := yankFixture(owner)
	p := auth.Principal{OwnerID: owner, Scopes: []auth.Scope{auth.ScopeReader}}
	_, err := svc.Yank(context.Background(), YankRequest{Name: "web-scraper", Version: "1.2.0", Yanked: true, Principal: p})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeForbidden {
		t.Fatalf("want forbidden, got %v", err)
	}
}

func TestYankAdminOverridesOwner(t *testing.T) {
	owner := uuid.New()
	svc, _ := yankFixture(owner)
	p := auth.Principal{OwnerID: uuid.New(), Scopes: []auth.Scope{auth.ScopePublisher, auth.ScopeAdmin}}
	if _, err := svc.Yank(context.Background(), YankRequest{Name: "web-scraper", Version: "1.2.0", Yanked: true, Principal: p}); err != nil {
		t.Fatalf("admin must yank any pack: %v", err)
	}
}

func TestYankPackNotFound(t *testing.T) {
	svc, _ := yankFixture(uuid.New())
	p := auth.Principal{Scopes: []auth.Scope{auth.ScopePublisher}}
	_, err := svc.Yank(context.Background(), YankRequest{Name: "missing", Version: "1.2.0", Yanked: true, Principal: p})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodePackNotFound {
		t.Fatalf("want pack_not_found, got %v", err)
	}
}

func TestYankVersionNotFound(t *testing.T) {
	owner := uuid.New()
	svc, _ := yankFixture(owner)
	p := auth.Principal{OwnerID: owner, Scopes: []auth.Scope{auth.ScopePublisher}}
	_, err := svc.Yank(context.Background(), YankRequest{Name: "web-scraper", Version: "9.9.9", Yanked: true, Principal: p})
	var de *Error
	if !errors.As(err, &de) || de.Code != CodeVersionNotFound {
		t.Fatalf("want version_not_found, got %v", err)
	}
}
```
- [ ] Run `cd ../asr-day-07 && go test ./internal/registry/ -run TestYank` — expect FAIL: `undefined: (*Service).Yank`, `undefined: YankRequest`.
- [ ] Implement `internal/registry/yank.go` (uses the Day-06 unexported `s.view`, not a new mapper; opens a `registry.yank` span):
```go
package registry

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// YankRequest is the yank/unyank command (contracts §2.4).
type YankRequest struct {
	Name      string
	Version   string
	Yanked    bool
	Reason    string
	Principal auth.Principal
}

// Yank flips the yanked flag on an exact (pack, version). Authorization:
// publisher scope AND owner-or-admin. Yanking excludes the version from resolve
// and default listings but never deletes bytes; unyank clears the reason.
func (s *Service) Yank(ctx context.Context, req YankRequest) (VersionView, error) {
	ctx, span := otel.Tracer("github.com/Jpgomesf/agent-skill-registry/internal/registry").Start(ctx, "registry.yank")
	defer span.End()

	pack, err := s.packs.GetByName(ctx, req.Name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return VersionView{}, NotFoundPack(req.Name)
		}
		return VersionView{}, Internal(err)
	}
	if !req.Principal.Has(auth.ScopePublisher) {
		return VersionView{}, Forbidden("publisher scope required to yank")
	}
	if !req.Principal.OwnsOrAdmin(pack.OwnerID) {
		return VersionView{}, Forbidden("only the pack owner may yank this version")
	}
	v, err := s.versions.GetByVersion(ctx, pack.ID, req.Version)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return VersionView{}, NotFoundVersion(req.Name, req.Version)
		}
		return VersionView{}, Internal(err)
	}
	var reason *string
	if req.Yanked && req.Reason != "" {
		r := req.Reason
		reason = &r
	}
	if err := s.versions.SetYanked(ctx, v.ID, req.Yanked, reason); err != nil {
		return VersionView{}, Internal(err)
	}
	v.Yanked = req.Yanked
	v.YankedReason = reason
	return s.view(req.Name, v), nil
}
```
- [ ] Run `cd ../asr-day-07 && go test -race ./internal/registry/ -run TestYank` — expect PASS.
- [ ] `go vet ./internal/registry/ && golangci-lint run ./internal/registry/` — clean.
- [ ] Commit: `git commit -am "feat(registry): yank/unyank with ownership enforcement"`

---

### Task 07.6 — `CreateKey` (mint + owner autovivify) (createkey.go)

**Files**
- Create: `internal/registry/createkey.go`
- Test: `internal/registry/createkey_test.go` (declares the shared `wOwners`/`wKeys` fakes reused by bootstrap_test)

- [ ] Write the FAILING test `internal/registry/createkey_test.go`. `CreateKeyRequest` field is `Name` and `CreateKeyResult` carries `Plaintext`, `KeyID`, `Scopes` only (no `OwnerID`) — per the type registry:
```go
package registry

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// ---- wOwners: registry.OwnerRepo (Create, GetByID, GetByName) ----
type wOwners struct{ owners map[string]store.Owner }

func (f *wOwners) GetByName(_ context.Context, name string) (store.Owner, error) {
	o, ok := f.owners[name]
	if !ok {
		return store.Owner{}, store.ErrNotFound
	}
	return o, nil
}
func (f *wOwners) GetByID(_ context.Context, id uuid.UUID) (store.Owner, error) {
	for _, o := range f.owners {
		if o.ID == id {
			return o, nil
		}
	}
	return store.Owner{}, store.ErrNotFound
}
func (f *wOwners) Create(_ context.Context, name string) (store.Owner, error) {
	o := store.Owner{ID: uuid.New(), Name: name}
	if f.owners == nil {
		f.owners = map[string]store.Owner{}
	}
	f.owners[name] = o
	return o, nil
}

// ---- wKeys: registry.APIKeyRepo (Create, GetByID, TouchLastUsed, Revoke) ----
type wKeys struct{ created map[string]store.APIKey }

func (f *wKeys) Create(_ context.Context, k store.APIKey) error {
	if f.created == nil {
		f.created = map[string]store.APIKey{}
	}
	f.created[k.ID] = k
	return nil
}
func (f *wKeys) GetByID(_ context.Context, id string) (store.APIKey, error) {
	k, ok := f.created[id]
	if !ok {
		return store.APIKey{}, store.ErrNotFound
	}
	return k, nil
}
func (f *wKeys) TouchLastUsed(context.Context, string, time.Time) error { return nil }
func (f *wKeys) Revoke(context.Context, string, time.Time) error        { return nil }

func TestCreateKeyNewOwner(t *testing.T) {
	owners := &wOwners{owners: map[string]store.Owner{}}
	keys := &wKeys{created: map[string]store.APIKey{}}
	svc := NewService(Deps{Owners: owners, Keys: keys})

	res, err := svc.CreateKey(context.Background(), CreateKeyRequest{
		OwnerName: "acme", Name: "ci", Scopes: []auth.Scope{auth.ScopePublisher},
	})
	if err != nil {
		t.Fatalf("CreateKey: %v", err)
	}
	parsed, err := auth.ParseKey(res.Plaintext)
	if err != nil {
		t.Fatalf("plaintext must parse: %v", err)
	}
	if res.KeyID != parsed.ID {
		t.Fatalf("KeyID = %s want %s", res.KeyID, parsed.ID)
	}
	stored, ok := keys.created[parsed.ID]
	if !ok {
		t.Fatal("key not persisted")
	}
	if !auth.VerifyHash(stored.KeyHash, auth.HashSecret(parsed.Secret)) {
		t.Fatal("stored hash must match plaintext")
	}
	if stored.OwnerID != owners.owners["acme"].ID {
		t.Fatal("key must bind to the (auto-created) owner")
	}
	if len(stored.Scopes) != 1 || stored.Scopes[0] != "publisher" {
		t.Fatalf("scopes = %v", stored.Scopes)
	}
}

func TestCreateKeyExistingOwner(t *testing.T) {
	existing := store.Owner{ID: uuid.New(), Name: "acme"}
	owners := &wOwners{owners: map[string]store.Owner{"acme": existing}}
	keys := &wKeys{created: map[string]store.APIKey{}}
	svc := NewService(Deps{Owners: owners, Keys: keys})

	res, err := svc.CreateKey(context.Background(), CreateKeyRequest{
		OwnerName: "acme", Name: "ci", Scopes: []auth.Scope{auth.ScopeReader},
	})
	if err != nil {
		t.Fatalf("CreateKey: %v", err)
	}
	parsed, _ := auth.ParseKey(res.Plaintext)
	if keys.created[parsed.ID].OwnerID != existing.ID {
		t.Fatalf("key must bind to existing owner %s", existing.ID)
	}
	if len(owners.owners) != 1 {
		t.Fatalf("must not create a second owner, have %d", len(owners.owners))
	}
}
```
- [ ] Add `"time"` to the import block (used by `wKeys.TouchLastUsed`/`Revoke`).
- [ ] Run `cd ../asr-day-07 && go test ./internal/registry/ -run TestCreateKey` — expect FAIL: `undefined: (*Service).CreateKey`, `undefined: CreateKeyRequest`.
- [ ] Implement `internal/registry/createkey.go`:
```go
package registry

import (
	"context"
	"errors"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// CreateKeyRequest mints a new API key for an owner (creating the owner if new).
type CreateKeyRequest struct {
	OwnerName string
	Name      string
	Scopes    []auth.Scope
}

// CreateKeyResult carries the one-time plaintext key (never persisted).
type CreateKeyResult struct {
	Plaintext string
	KeyID     string
	Scopes    []auth.Scope
}

// CreateKey resolves-or-creates the owner, mints a key, and persists only its hash.
func (s *Service) CreateKey(ctx context.Context, req CreateKeyRequest) (CreateKeyResult, error) {
	owner, err := s.owners.GetByName(ctx, req.OwnerName)
	if errors.Is(err, store.ErrNotFound) {
		owner, err = s.owners.Create(ctx, req.OwnerName)
	}
	if err != nil {
		return CreateKeyResult{}, Internal(err)
	}
	plaintext, id, hash, err := auth.GenerateKey()
	if err != nil {
		return CreateKeyResult{}, Internal(err)
	}
	scopes := make([]string, len(req.Scopes))
	for i, sc := range req.Scopes {
		scopes[i] = string(sc)
	}
	if err := s.keys.Create(ctx, store.APIKey{
		ID:      id,
		OwnerID: owner.ID,
		KeyHash: hash,
		Name:    req.Name,
		Scopes:  scopes,
	}); err != nil {
		return CreateKeyResult{}, Internal(err)
	}
	return CreateKeyResult{Plaintext: plaintext, KeyID: id, Scopes: req.Scopes}, nil
}
```
- [ ] Run `cd ../asr-day-07 && go test ./internal/registry/ -run TestCreateKey` — expect PASS.
- [ ] `go vet ./internal/registry/ && golangci-lint run ./internal/registry/` — clean.
- [ ] Commit: `git commit -am "feat(registry): mint api keys for owners"`

---

### Task 07.7 — `Bootstrap` admin key from ADMIN_KEY_BOOTSTRAP (bootstrap.go)

**Files**
- Create: `internal/registry/bootstrap.go`
- Test: `internal/registry/bootstrap_test.go`

> `Bootstrap` takes a `TxRunner` (type-registry signature) so the owner+key seed is atomic. The bootstrap_test reuses `wOwners`/`wKeys` (from createkey_test.go) and `wTx` (from publish_test.go). The **boot-time call** lands in Day 09's serve-bootstrap; here we only prove the domain function green.

- [ ] Write the FAILING test `internal/registry/bootstrap_test.go`:
```go
package registry

import (
	"context"
	"testing"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func bootstrapDeps() (*wOwners, *wKeys, wTx) {
	owners := &wOwners{owners: map[string]store.Owner{}}
	keys := &wKeys{created: map[string]store.APIKey{}}
	tx := wTx{repos: TxRepos{Owners: owners, Keys: keys}}
	return owners, keys, tx
}

func TestBootstrapSeedsAdmin(t *testing.T) {
	owners, keys, tx := bootstrapDeps()
	plaintext, _, _, err := auth.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), owners, keys, tx, plaintext); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	parsed, _ := auth.ParseKey(plaintext)
	seeded, ok := keys.created[parsed.ID]
	if !ok {
		t.Fatal("admin key not seeded")
	}
	if !auth.VerifyHash(seeded.KeyHash, auth.HashSecret(parsed.Secret)) {
		t.Fatal("seeded hash mismatch")
	}
	want := map[string]bool{"reader": true, "publisher": true, "admin": true}
	for _, s := range seeded.Scopes {
		delete(want, s)
	}
	if len(want) != 0 {
		t.Fatalf("admin must hold all scopes, missing %v", want)
	}
}

func TestBootstrapIdempotent(t *testing.T) {
	owners, keys, tx := bootstrapDeps()
	plaintext, _, _, _ := auth.GenerateKey()
	if err := Bootstrap(context.Background(), owners, keys, tx, plaintext); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), owners, keys, tx, plaintext); err != nil {
		t.Fatalf("second Bootstrap must be a no-op: %v", err)
	}
	if len(keys.created) != 1 {
		t.Fatalf("expected exactly one key, got %d", len(keys.created))
	}
}

func TestBootstrapEmptyIsNoop(t *testing.T) {
	owners, keys, tx := bootstrapDeps()
	if err := Bootstrap(context.Background(), owners, keys, tx, ""); err != nil {
		t.Fatalf("empty bootstrap must succeed: %v", err)
	}
	if len(keys.created) != 0 {
		t.Fatal("empty bootstrap must create nothing")
	}
}

func TestBootstrapRejectsMalformed(t *testing.T) {
	owners, keys, tx := bootstrapDeps()
	if err := Bootstrap(context.Background(), owners, keys, tx, "not-a-key"); err == nil {
		t.Fatal("malformed bootstrap key must error")
	}
}
```
- [ ] Run `cd ../asr-day-07 && go test ./internal/registry/ -run TestBootstrap` — expect FAIL: `undefined: Bootstrap`.
- [ ] Implement `internal/registry/bootstrap.go`:
```go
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
```
- [ ] Run `cd ../asr-day-07 && go test -race ./internal/registry/ -run TestBootstrap` — expect PASS.
- [ ] `go vet ./internal/registry/ && golangci-lint run ./internal/registry/` — clean.
- [ ] Commit: `git commit -am "feat(registry): bootstrap admin key from env on first boot"`

---

### Task 07.8 — cmd/registry composition glue: `wire.go` (openStore + newService)

**Files**
- Create: `cmd/registry/wire.go`
- Test: (compile-checked here; exercised by `keys_test.go` in Task 07.9 and the Day-09 serve)

> `newService` is the single place that builds the domain `*registry.Service` from `store` free constructors + `registry.NewTxRunner`. Day 09 EXTENDS this file (passes a real `blob.Store` + `observability.Metrics`) — it is created here.

- [ ] Create `cmd/registry/wire.go`:
```go
package main

import (
	"context"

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
```
- [ ] Run `cd ../asr-day-07 && go build ./cmd/... && go vet ./cmd/...` — expect PASS.
- [ ] Commit: `git commit -am "feat(cmd): wire store repos into registry service (openStore/newService)"`

---

### Task 07.9 — `keys create` subcommand + main.go dispatch (keys.go)

**Files**
- Create: `cmd/registry/keys.go`
- Test: `cmd/registry/keys_test.go`
- Modify: `cmd/registry/main.go` (add the `keys` dispatch arm)

- [ ] Write the FAILING test `cmd/registry/keys_test.go` (`CreateKeyResult` has no `OwnerID`; `CreateKeyRequest.Name` is the label field):
```go
package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
)

type fakeKeyCreator struct {
	req registry.CreateKeyRequest
	res registry.CreateKeyResult
}

func (f *fakeKeyCreator) CreateKey(_ context.Context, req registry.CreateKeyRequest) (registry.CreateKeyResult, error) {
	f.req = req
	return f.res, nil
}

func TestRunKeysCreate(t *testing.T) {
	fake := &fakeKeyCreator{res: registry.CreateKeyResult{
		Plaintext: "skr_live_key_a1b2_secret", KeyID: "key_a1b2",
	}}
	var out bytes.Buffer
	err := runKeysCreate(context.Background(), fake, []string{"--owner", "acme", "--scopes", "reader,publisher"}, &out)
	if err != nil {
		t.Fatalf("runKeysCreate: %v", err)
	}
	if fake.req.OwnerName != "acme" {
		t.Fatalf("owner = %s", fake.req.OwnerName)
	}
	if len(fake.req.Scopes) != 2 || fake.req.Scopes[0] != auth.ScopeReader || fake.req.Scopes[1] != auth.ScopePublisher {
		t.Fatalf("scopes = %v", fake.req.Scopes)
	}
	if !strings.Contains(out.String(), "skr_live_key_a1b2_secret") {
		t.Fatal("plaintext key must be printed once")
	}
}

func TestRunKeysCreateRequiresOwner(t *testing.T) {
	if err := runKeysCreate(context.Background(), &fakeKeyCreator{}, nil, &bytes.Buffer{}); err == nil {
		t.Fatal("missing --owner must error")
	}
}
```
- [ ] Run `cd ../asr-day-07 && go test ./cmd/registry/ -run TestRunKeys` — expect FAIL: `undefined: runKeysCreate`.
- [ ] Implement `cmd/registry/keys.go` (the `runKeys` dispatcher builds the service via `openStore`+`newService` from Task 07.8; `runKeysCreate` is dependency-injected on the `keyCreator` seam for testability):
```go
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
)

// keyCreator is the subset of *registry.Service the subcommand needs.
type keyCreator interface {
	CreateKey(ctx context.Context, req registry.CreateKeyRequest) (registry.CreateKeyResult, error)
}

// runKeys dispatches `registry keys <sub>`. Only `create` is supported.
func runKeys(args []string, out io.Writer) error {
	if len(args) < 1 || args[0] != "create" {
		return errors.New("usage: registry keys create --owner <name> [--name <label>] [--scopes reader,publisher,admin]")
	}
	ctx := context.Background()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	db, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	// CreateKey touches only owners+keys; blob store and metrics are unused here.
	svc := newService(db, nil, nil, cfg)
	return runKeysCreate(ctx, svc, args[1:], out)
}

// runKeysCreate parses `keys create` flags, mints a key, and prints the
// one-time plaintext.
func runKeysCreate(ctx context.Context, svc keyCreator, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("keys create", flag.ContinueOnError)
	owner := fs.String("owner", "", "owner name (created if new)")
	name := fs.String("name", "default", "human label for the key")
	scopes := fs.String("scopes", "reader", "comma-separated scopes: reader,publisher,admin")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *owner == "" {
		return errors.New("keys create: --owner is required")
	}
	parsed := make([]auth.Scope, 0)
	for _, s := range strings.Split(*scopes, ",") {
		if s = strings.TrimSpace(s); s != "" {
			parsed = append(parsed, auth.Scope(s))
		}
	}
	res, err := svc.CreateKey(ctx, registry.CreateKeyRequest{
		OwnerName: *owner, Name: *name, Scopes: parsed,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "API key created (store securely — shown once):\n  id:  %s\n  key: %s\n", res.KeyID, res.Plaintext)
	return nil
}
```
- [ ] Run `cd ../asr-day-07 && go test ./cmd/registry/ -run TestRunKeys` — expect PASS.
- [ ] **Modify** `cmd/registry/main.go` — after the line `return serve(cfg, logger)` (the last statement of the `case "serve":` arm), add the `keys` dispatch arm (this is additive; leave the `serve`/`migrate` arms and the `default:` arm untouched):
```go
	case "keys":
		return runKeys(args[1:], logOut)
```
- [ ] Run `cd ../asr-day-07 && go build ./... && go test ./cmd/registry/` — expect PASS.
- [ ] `go vet ./... && golangci-lint run ./cmd/...` — clean.
- [ ] Commit: `git commit -am "feat(cmd): registry keys create subcommand"`

---

### Task 07.10 — Publish integration: happy/idempotent/conflict/dedup/concurrency (real Postgres + MinIO)

**Files**
- Create: `internal/registry/publish_integration_test.go` (self-contained `//go:build integration` harness + tests, external `package registry_test`)

> Uses testcontainers Postgres + MinIO (already in `go.mod` from Days 02/03 — no new dependency). Repos are built with the FREE constructors `store.NewOwnerRepo`/`store.NewAPIKeyRepo`/… and the service via `registry.NewService(registry.Deps{…})`. An `api_keys` row is seeded so `versions.published_by` FK holds.

- [ ] Create `internal/registry/publish_integration_test.go`:
```go
//go:build integration

package registry_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/google/uuid"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/minio"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

type harness struct {
	svc       *registry.Service
	principal auth.Principal
	db        *store.DB
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	ctx := context.Background()

	pg, err := tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("registry"),
		tcpostgres.WithUsername("registry"),
		tcpostgres.WithPassword("registry"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(pg) })
	dbURL, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}

	mc, err := minio.Run(ctx, "minio/minio:latest")
	if err != nil {
		t.Fatalf("start minio: %v", err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(mc) })
	s3Endpoint, err := mc.ConnectionString(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if err := store.MigrateUp(ctx, dbURL); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	db, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)

	cfg := config.Config{
		S3Endpoint:           "http://" + s3Endpoint,
		S3Bucket:             "skills",
		S3Region:             "us-east-1",
		S3AccessKeyID:        mc.Username,
		S3SecretAccessKey:    mc.Password,
		MaxUploadBytes:       10 << 20,
		MaxUncompressedBytes: 50 << 20,
		MaxTarballFiles:      2000,
		PresignTTL:           5 * time.Minute,
	}
	ensureBucket(t, ctx, cfg)
	bs, err := blob.NewS3Store(ctx, cfg)
	if err != nil {
		t.Fatalf("blob store: %v", err)
	}

	owner, err := store.NewOwnerRepo(db.Pool).Create(ctx, "acme")
	if err != nil {
		t.Fatal(err)
	}
	principal := auth.Principal{KeyID: "key_test", OwnerID: owner.ID, Scopes: []auth.Scope{auth.ScopePublisher}}
	if err := store.NewAPIKeyRepo(db.Pool).Create(ctx, store.APIKey{
		ID: principal.KeyID, OwnerID: owner.ID, KeyHash: []byte("test-hash"), Name: "test", Scopes: []string{"publisher"},
	}); err != nil {
		t.Fatalf("seed api key: %v", err)
	}

	svc := registry.NewService(registry.Deps{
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
	})
	return &harness{svc: svc, principal: principal, db: db}
}

func ensureBucket(t *testing.T, ctx context.Context, cfg config.Config) {
	t.Helper()
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(cfg.S3Region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cfg.S3AccessKeyID, cfg.S3SecretAccessKey, "")),
	)
	if err != nil {
		t.Fatalf("aws config: %v", err)
	}
	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(cfg.S3Endpoint)
		o.UsePathStyle = true
	})
	if _, err = client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(cfg.S3Bucket)}); err != nil {
		var owned *s3types.BucketAlreadyOwnedByYou
		var exists *s3types.BucketAlreadyExists
		if errors.As(err, &owned) || errors.As(err, &exists) {
			return
		}
		t.Fatalf("create bucket: %v", err)
	}
}

func gzTar(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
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

func skill(name string) map[string]string {
	return map[string]string{
		"SKILL.md": "---\nname: " + name + "\ndescription: Scrape structured data from web pages.\n---\n# " + name + "\n",
	}
}

func TestIntegrationPublishHappyThenIdempotentThenConflict(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	body := gzTar(t, skill("web-scraper"))

	res, err := h.svc.Publish(ctx, registry.PublishRequest{Name: "web-scraper", Version: "1.2.0", Principal: h.principal, Body: bytes.NewReader(body)})
	if err != nil || !res.Created {
		t.Fatalf("publish: created=%v err=%v", res.Created, err)
	}
	replay, err := h.svc.Publish(ctx, registry.PublishRequest{Name: "web-scraper", Version: "1.2.0", Principal: h.principal, Body: bytes.NewReader(body)})
	if err != nil || replay.Created {
		t.Fatalf("replay: created=%v err=%v", replay.Created, err)
	}
	other := gzTar(t, map[string]string{"SKILL.md": "---\nname: web-scraper\ndescription: Scrape structured data from web pages.\n---\n", "x.txt": "diff"})
	_, err = h.svc.Publish(ctx, registry.PublishRequest{Name: "web-scraper", Version: "1.2.0", Principal: h.principal, Body: bytes.NewReader(other)})
	var de *registry.Error
	if !errors.As(err, &de) || de.Code != registry.CodeVersionConflict {
		t.Fatalf("want version_conflict, got %v", err)
	}
}

func TestIntegrationPublishDedupOneBlobTwoVersions(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	body := gzTar(t, skill("web-scraper"))
	if _, err := h.svc.Publish(ctx, registry.PublishRequest{Name: "web-scraper", Version: "1.0.0", Principal: h.principal, Body: bytes.NewReader(body)}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Publish(ctx, registry.PublishRequest{Name: "web-scraper", Version: "1.0.1", Principal: h.principal, Body: bytes.NewReader(body)}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := h.db.Pool.QueryRow(ctx, "SELECT count(*) FROM blobs").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected 1 deduped blob, got %d", count)
	}
}

func TestIntegrationConcurrentSameVersion(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	body := gzTar(t, skill("web-scraper"))
	var wg sync.WaitGroup
	results := make([]registry.PublishResult, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = h.svc.Publish(ctx, registry.PublishRequest{Name: "web-scraper", Version: "2.0.0", Principal: h.principal, Body: bytes.NewReader(body)})
		}(i)
	}
	wg.Wait()
	for i := 0; i < 2; i++ {
		if errs[i] != nil {
			t.Fatalf("goroutine %d errored: %v", i, errs[i])
		}
	}
	if results[0].Created == results[1].Created {
		t.Fatalf("expected exactly one Created=true, got %v/%v", results[0].Created, results[1].Created)
	}
}

func TestIntegrationConcurrentFirstPublishSameName(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	body := gzTar(t, skill("brand-new"))
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = h.svc.Publish(ctx, registry.PublishRequest{Name: "brand-new", Version: "1.0.0", Principal: h.principal, Body: bytes.NewReader(body)})
		}(i)
	}
	wg.Wait()
	for i := 0; i < 2; i++ {
		if errs[i] != nil {
			t.Fatalf("first-publish race goroutine %d errored (must not 500): %v", i, errs[i])
		}
	}
	var packs int
	if err := h.db.Pool.QueryRow(ctx, "SELECT count(*) FROM packs WHERE name='brand-new'").Scan(&packs); err != nil {
		t.Fatal(err)
	}
	if packs != 1 {
		t.Fatalf("expected exactly one pack row, got %d", packs)
	}
}
```
- [ ] `cd ../asr-day-07 && go vet -tags=integration ./internal/registry/` — expect PASS (compiles; `mc.Username`/`mc.Password` are the minio module's provisioned root creds).
- [ ] Run (Docker required): `cd ../asr-day-07 && go test -race -tags=integration ./internal/registry/ -run TestIntegration` — expect PASS (containers boot; all publish paths verified end-to-end).
- [ ] `golangci-lint run --build-tags=integration ./internal/registry/` — clean.
- [ ] Commit: `git commit -am "test(registry): integration cover publish happy/idempotent/conflict/dedup/concurrency"`

---

### Milestone exit — proof of green build

- [ ] `cd ../asr-day-07 && go build ./...` — compiles; NO redeclaration in package `registry` (single `Service`/`Deps`/interfaces/error-model/`VersionView`/`downloadURL`/`view` from Day 06; Day 07 added only new files: `spool.go`, `publish.go`, `yank.go`, `createkey.go`, `bootstrap.go`).
- [ ] `go vet ./...` — clean.
- [ ] `golangci-lint run ./...` — zero findings.
- [ ] `go test -race ./internal/registry/... ./cmd/...` — all PASS, no data races (unit: spool, publish gate/persist/idempotent/conflict/lost-race/metrics/dedup, yank, createkey, bootstrap; cmd: keys create).
- [ ] Integration (Docker): `go test -race -tags=integration ./internal/registry/ -run TestIntegration` — PASS.
- [ ] Deliverables verified present and green:
  - `spoolAndHash`/`cleanupSpool`/`errTooLarge` (spool.go); bounded stream + sha256, server-computed digest never trusts `X-Content-SHA256`.
  - `Publish`/`PublishRequest`/`PublishResult` (publish.go): scope gate, semver canonicalization, validate gate, immutability arbiter (same digest→200, different→409), blob dedup PUT, transactional persist, first-publish ownership race repaired via `UNIQUE(name)`→re-read→ownership recheck (never 500).
  - Domain-metric seam invoked at call sites: `ObservePublish` (result label), `IncValidationFailure` (skillpack reason tokens), `IncDedupHit`, `ObserveS3("put", …)` — proven by `TestPublishRecordsMetrics`/`TestPublishRecordsDedupMetric` (resolves Issue 3 at the domain layer). `registry.publish`/`registry.yank` spans opened via the OTel global tracer.
  - `Yank`/`YankRequest` (yank.go): publisher+owner-or-admin authorization, crates.io semantics (flag toggle, unyank clears reason), reuses Day-06 `s.view`.
  - `CreateKey`/`CreateKeyRequest`/`CreateKeyResult` (createkey.go): owner autovivify, one-time plaintext, only hash persisted.
  - `Bootstrap(ctx, owners, keys, tx, adminKey)` (bootstrap.go): env-seeded admin key, idempotent, atomic owner+key create, malformed-key rejection. **Boot-time invocation is handed to Day 09 serve-bootstrap** — no `// TODO(serve)` placeholder left in the tree.
  - `cmd/registry/wire.go` (`openStore`, `newService` via `store.NewXRepo` + `registry.NewTxRunner`) and `cmd/registry/keys.go` (`registry keys create`) with the `main.go` `keys` dispatch arm.
- [ ] Hand off to the validation agent; merge `feat/day-07-registry-publish` only after review passes and the branch is green.

---

## Milestone: Day 08 — Observability (metrics, health, traces)

**Worktree/branch setup:** from the repo root on the latest merged milestone (Day 07), run `git worktree add ../asr-day-08 -b feat/day-08-observability` and do all work in `../asr-day-08`. Package is `package observability`; all tests are white-box (same package) so they may touch unexported helpers. Strict TDD every task. Per repo policy: **never** add `Co-Authored-By`; Conventional Commits; run `golangci-lint run ./internal/observability/...` before each commit. Expected first-run failures are compile errors (`undefined: <symbol>`) because the impl does not exist yet.

**Scope note (one deliberate swap):** this milestone is placed BEFORE the api milestone (contracts §7 lists api first) because the Day-09 serve-bootstrap needs this package's admin handler, health, tracer provider, and metrics middleware. I build `internal/observability` as the building blocks the serve-bootstrap will mount; I do **not** touch `cmd/registry`, `internal/api`, or `internal/registry` here (their call-sites/injection are Day 06/07/09).

**Consolidation note:** the ownership map gives me exactly five source files. All Prometheus code (metric surface, RED middleware, `build_info`, pgx pool collector) lives in `metrics.go`; all health + the readiness poller live in `health.go`; the admin mux in `admin.go`; the tracer provider in `trace.go`; the correlation slog handler in `logging.go`. I create each file once and extend it across tasks within this milestone (that is not the anchored "modify" rule — that rule only governs files owned by other milestones, of which I have none).

**registry.Metrics is satisfied structurally** — `metrics.go` never imports `internal/registry`. A test asserts the method set matches via a local mirror interface.

### Preconditions (already merged — reference as already-existing, do not redeclare)

- `config.Config` with field `OTELExporterOTLPEndpoint string` — `internal/config/config.go` (Day 01).
- `store.DB` with `func (db *DB) Ping(ctx context.Context) error` — `internal/store/store.go` (Day 02).
- `blob.Store` interface with `HealthCheck(ctx context.Context) error` — `internal/blob/blob.go` (Day 03).
- `*pgxpool.Pool` (`github.com/jackc/pgx/v5/pgxpool`) exposed as `store.DB.Pool`, with `Stat()` returning `*pgxpool.Stat` (methods `AcquiredConns() int32`, `IdleConns() int32`, `AcquireCount() int64`, `AcquireDuration() time.Duration`).
- `registry.Metrics` interface (Day 06, `internal/registry/metrics.go`) — the structural target: `ObservePublish(string, time.Duration)`, `IncResolve(string)`, `IncDownload(string)`, `IncValidationFailure(string)`, `IncDedupHit()`, `ObserveS3(string, time.Duration)`. **Not imported here**; satisfied structurally and injected by Day 09.
- Dependencies. `github.com/jackc/pgx/v5/pgxpool` was added Day 02 and is reused here. Three dependencies are consumed **for the first time in this milestone** and must be `go get`'d here (Day 08 is an allowed go.mod modifier): `github.com/prometheus/client_golang` (added in Task 8.1), `github.com/go-chi/chi/v5` (added in Task 8.2 — Day 01's `serve.go` uses stdlib `net/http` ServeMux, so chi is absent through Day 07 and Day 08 is its first consumer), and the OTel deps including `otelhttp` (added in Task 8.7).

**Surface addition flagged for Day 09 (the type registry is silent on the request-id seam):** `logging.go` exports `ContextWithRequestID(ctx, id) context.Context` and `RequestIDFromContext(ctx) string` in addition to the registry-listed `NewCorrelationHandler`. The registry promises `NewCorrelationHandler` "injects trace_id/request_id" but lists no shared context-key seam, so these two helpers are that seam, owned by `observability` (the lowest package common to `api` and `observability`). **Day 09 wiring:** `api.RequestID` must call `observability.ContextWithRequestID`, and `api.requestIDFrom` must delegate to `observability.RequestIDFromContext`, so the request_id half of the handler is actually populated.

---

### Task 8.1 — Prometheus metric surface + domain-metric methods + build_info

**Files**
- Create: `internal/observability/metrics.go`
- Create: `internal/observability/metrics_test.go`
- Modify: `go.mod`, `go.sum` (add `github.com/prometheus/client_golang`)

- [ ] Add the dep: `cd ../asr-day-08 && go get github.com/prometheus/client_golang@latest`.
- [ ] Write the FAILING test `internal/observability/metrics_test.go`:
```go
package observability

import (
	"runtime"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

// registryMetrics mirrors registry.Metrics so we assert structural satisfaction
// without importing internal/registry (which would invert the layer direction).
type registryMetrics interface {
	ObservePublish(result string, dur time.Duration)
	IncResolve(result string)
	IncDownload(result string)
	IncValidationFailure(reason string)
	IncDedupHit()
	ObserveS3(op string, dur time.Duration)
}

var _ registryMetrics = (*Metrics)(nil)

func TestNewMetricsRegistersAllAndIsIdempotentlyStrict(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)
	if m == nil {
		t.Fatal("NewMetrics returned nil")
	}
	// A second NewMetrics on the same registry must panic (duplicate registration).
	defer func() {
		if recover() == nil {
			t.Fatal("expected duplicate-registration panic")
		}
	}()
	NewMetrics(reg)
}

func TestDomainMetricsRecord(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)

	m.ObservePublish("success", 42*time.Millisecond)
	m.IncResolve("hit")
	m.IncDownload("redirect")
	m.IncValidationFailure("path_traversal")
	m.IncDedupHit()
	m.ObserveS3("put", 10*time.Millisecond)

	if got := testutil.ToFloat64(m.publishTotal.WithLabelValues("success")); got != 1 {
		t.Fatalf("publish_total=%v", got)
	}
	if got := testutil.ToFloat64(m.resolveTotal.WithLabelValues("hit")); got != 1 {
		t.Fatalf("resolve_total=%v", got)
	}
	if got := testutil.ToFloat64(m.downloadTotal.WithLabelValues("redirect")); got != 1 {
		t.Fatalf("download_total=%v", got)
	}
	if got := testutil.ToFloat64(m.validationFails.WithLabelValues("path_traversal")); got != 1 {
		t.Fatalf("validation_failures=%v", got)
	}
	if got := testutil.ToFloat64(m.dedupHits); got != 1 {
		t.Fatalf("dedup_hits=%v", got)
	}
	if n := testutil.CollectAndCount(m.publishDuration); n != 1 {
		t.Fatalf("publish_duration series=%d", n)
	}
	if n := testutil.CollectAndCount(m.s3Duration); n != 1 {
		t.Fatalf("s3_duration series=%d", n)
	}
}

func TestSetBuildInfo(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)
	m.SetBuildInfo("1.4.2", "abc123", runtime.Version())
	if got := testutil.ToFloat64(m.buildInfo.WithLabelValues("1.4.2", "abc123", runtime.Version())); got != 1 {
		t.Fatalf("build_info=%v, want 1", got)
	}
}
```
- [ ] Run it, expect FAIL: `go test ./internal/observability/ 2>&1 | head` → `undefined: NewMetrics`, `undefined: Metrics` (compile failure).
- [ ] Write the MINIMAL impl `internal/observability/metrics.go`:
```go
// Package observability holds the registry's Prometheus metrics, the HTTP RED
// middleware, the pgx-pool collector, build info, liveness/readiness handlers,
// the OTLP tracer provider, and the trace/request-id slog correlation handler.
package observability

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Metrics owns every Prometheus collector the registry exports. Construct once at
// boot with NewMetrics and share the pointer; all methods are goroutine-safe. Its
// ObservePublish/IncResolve/IncDownload/IncValidationFailure/IncDedupHit/ObserveS3
// method set structurally satisfies registry.Metrics, so the domain service
// records through this type without observability importing registry.
type Metrics struct {
	httpRequests    *prometheus.CounterVec
	httpDuration    *prometheus.HistogramVec
	httpInFlight    *prometheus.GaugeVec
	httpUploadBytes prometheus.Histogram

	publishTotal    *prometheus.CounterVec
	publishDuration prometheus.Histogram
	resolveTotal    *prometheus.CounterVec
	downloadTotal   *prometheus.CounterVec
	validationFails *prometheus.CounterVec
	dedupHits       prometheus.Counter
	s3Duration      *prometheus.HistogramVec

	buildInfo *prometheus.GaugeVec
}

// NewMetrics builds and registers every spec §5.1 collector on reg. It panics
// (via MustRegister) if a collector is already registered — a boot-time
// programming error, not a runtime condition.
func NewMetrics(reg *prometheus.Registry) *Metrics {
	m := &Metrics{
		httpRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total HTTP requests by method, templated route, and status.",
		}, []string{"method", "route", "status"}),
		httpDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request latency by method and templated route.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),
		httpInFlight: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "http_requests_in_flight",
			Help: "In-flight HTTP requests by templated route.",
		}, []string{"route"}),
		httpUploadBytes: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "http_upload_bytes",
			Help:    "Compressed upload payload size in bytes.",
			Buckets: prometheus.ExponentialBuckets(1024, 4, 8),
		}),
		publishTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "registry_publish_total",
			Help: "Publish outcomes (success|conflict|invalid|error).",
		}, []string{"result"}),
		publishDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "registry_publish_duration_seconds",
			Help:    "Full server-side publish latency in seconds.",
			Buckets: prometheus.DefBuckets,
		}),
		resolveTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "registry_resolve_total",
			Help: "Resolve outcomes (hit|no_match|pack_not_found).",
		}, []string{"result"}),
		downloadTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "registry_download_total",
			Help: "Download outcomes (redirect|not_found|yanked).",
		}, []string{"result"}),
		validationFails: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "registry_validation_failures_total",
			Help: "Publish validation failures by reason.",
		}, []string{"reason"}),
		dedupHits: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "registry_blob_dedup_hits_total",
			Help: "Blob dedup hits (upload skipped, object already present).",
		}),
		s3Duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "s3_request_duration_seconds",
			Help:    "Blob-store request latency by operation (put|head|presign).",
			Buckets: prometheus.DefBuckets,
		}, []string{"op"}),
		buildInfo: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "build_info",
			Help: "Build metadata; value is always 1.",
		}, []string{"version", "commit", "go_version"}),
	}
	reg.MustRegister(
		m.httpRequests, m.httpDuration, m.httpInFlight, m.httpUploadBytes,
		m.publishTotal, m.publishDuration, m.resolveTotal, m.downloadTotal,
		m.validationFails, m.dedupHits, m.s3Duration, m.buildInfo,
	)
	return m
}

// ObservePublish records a publish outcome and its full server-side latency.
func (m *Metrics) ObservePublish(result string, dur time.Duration) {
	m.publishTotal.WithLabelValues(result).Inc()
	m.publishDuration.Observe(dur.Seconds())
}

// IncResolve counts a resolve outcome (hit|no_match|pack_not_found).
func (m *Metrics) IncResolve(result string) { m.resolveTotal.WithLabelValues(result).Inc() }

// IncDownload counts a download outcome (redirect|not_found|yanked).
func (m *Metrics) IncDownload(result string) { m.downloadTotal.WithLabelValues(result).Inc() }

// IncValidationFailure counts a publish-time validation failure by reason token.
func (m *Metrics) IncValidationFailure(reason string) {
	m.validationFails.WithLabelValues(reason).Inc()
}

// IncDedupHit counts a blob dedup hit (content already present in the store).
func (m *Metrics) IncDedupHit() { m.dedupHits.Inc() }

// ObserveS3 records blob-store call latency for an op (put|head|presign).
func (m *Metrics) ObserveS3(op string, dur time.Duration) {
	m.s3Duration.WithLabelValues(op).Observe(dur.Seconds())
}

// SetBuildInfo stamps the build_info gauge (constant 1) with the binary's
// version, git commit, and Go version. Call once at boot with runtime.Version().
func (m *Metrics) SetBuildInfo(version, commit, goVersion string) {
	m.buildInfo.WithLabelValues(version, commit, goVersion).Set(1)
}
```
- [ ] Run it, expect PASS: `go test ./internal/observability/` → `ok`.
- [ ] Lint + commit:
```
golangci-lint run ./internal/observability/...
git add go.mod go.sum internal/observability/metrics.go internal/observability/metrics_test.go
git commit -m "feat(observability): prometheus metric surface + build_info"
```

---

### Task 8.2 — HTTP RED middleware (templated route + in-flight + upload bytes)

**Files**
- Modify (extend my own): `internal/observability/metrics.go` — append middleware + helpers; grow the import block.
- Modify: `internal/observability/metrics_test.go` — append the middleware tests.
- Modify: `go.mod`, `go.sum` (add `github.com/go-chi/chi/v5` — Day 08 is its first consumer in the project).

Design note: the mandated signature is `HTTPMiddleware(next http.Handler) http.Handler` (a plain middleware, passed directly to `api.NewRouter`'s `httpMetrics func(http.Handler) http.Handler`). chi sets `RouteContext().Routes` on the request context **before** the middleware chain runs, so the templated pattern is resolved at entry by pre-matching against that routing tree — giving all three HTTP metrics a bounded `route` label (unmatched → `"unmatched"`).

- [ ] Add the dep (Day 08 is the first project consumer of chi): `cd ../asr-day-08 && go get github.com/go-chi/chi/v5@latest`.
- [ ] Append the FAILING tests to `internal/observability/metrics_test.go` (add imports `net/http`, `net/http/httptest`, `github.com/go-chi/chi/v5`):
```go
func TestHTTPMiddlewareRecordsTemplatedRoute(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)

	r := chi.NewRouter()
	r.Use(m.HTTPMiddleware)
	r.Get("/v1/packs/{name}/resolve", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	r.ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, "/v1/packs/web-scraper/resolve", nil))

	if got := testutil.ToFloat64(
		m.httpRequests.WithLabelValues("GET", "/v1/packs/{name}/resolve", "200")); got != 1 {
		t.Fatalf("requests_total=%v", got)
	}
	if got := testutil.CollectAndCount(m.httpDuration); got != 1 {
		t.Fatalf("duration series=%d", got)
	}
	// in-flight must be back to zero once the request completes.
	if got := testutil.ToFloat64(
		m.httpInFlight.WithLabelValues("/v1/packs/{name}/resolve")); got != 0 {
		t.Fatalf("in_flight=%v", got)
	}
}

func TestHTTPMiddlewareUnmatchedBucketsCardinality(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)

	r := chi.NewRouter()
	r.Use(m.HTTPMiddleware)
	r.Get("/x", func(http.ResponseWriter, *http.Request) {})

	r.ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodGet, "/no/such/path", nil))

	if got := testutil.ToFloat64(
		m.httpRequests.WithLabelValues("GET", "unmatched", "404")); got != 1 {
		t.Fatalf("unmatched requests_total=%v", got)
	}
}

func TestHTTPMiddlewareRecordsUploadBytes(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)

	r := chi.NewRouter()
	r.Use(m.HTTPMiddleware)
	r.Post("/v1/packs/{name}/versions/{version}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})

	req := httptest.NewRequest(http.MethodPost, "/v1/packs/x/versions/1.0.0",
		strings.NewReader("payload-bytes"))
	req.ContentLength = int64(len("payload-bytes"))
	r.ServeHTTP(httptest.NewRecorder(), req)

	if n := testutil.CollectAndCount(m.httpUploadBytes); n != 1 {
		t.Fatalf("upload_bytes series=%d, want 1", n)
	}
}
```
(add `"strings"` to the test import block.)
- [ ] Run it, expect FAIL: `go test -run HTTPMiddleware ./internal/observability/` → `undefined: (*Metrics).HTTPMiddleware` (chi now resolves because the dep was added above; the failure is the missing method).
- [ ] Extend `internal/observability/metrics.go`: add `"net/http"`, `"strconv"`, and `"github.com/go-chi/chi/v5"` to the import block, then append:
```go
// statusRecorder captures the response status for the metrics label without
// buffering the body.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// HTTPMiddleware records RED metrics (http_requests_total,
// http_request_duration_seconds), the http_requests_in_flight gauge, and
// http_upload_bytes — all labelled by the templated chi route. Its shape matches
// api.NewRouter's httpMetrics func so it is passed directly there. The route is
// pre-resolved from the chi routing tree on the request context (chi sets
// RouteContext().Routes before the middleware chain runs), keeping label
// cardinality bounded (unmatched → "unmatched").
func (m *Metrics) HTTPMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := routeLabel(r)

		inFlight := m.httpInFlight.WithLabelValues(route)
		inFlight.Inc()
		defer inFlight.Dec()

		if r.ContentLength > 0 {
			m.httpUploadBytes.Observe(float64(r.ContentLength))
		}

		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		m.httpRequests.WithLabelValues(r.Method, route, strconv.Itoa(rec.status)).Inc()
		m.httpDuration.WithLabelValues(r.Method, route).Observe(time.Since(start).Seconds())
	})
}

// routeLabel resolves the bounded, templated route label for r by pre-matching
// against the chi routing tree already attached to the request context.
func routeLabel(r *http.Request) string {
	rctx := chi.RouteContext(r.Context())
	if rctx == nil || rctx.Routes == nil {
		return "unmatched"
	}
	tctx := chi.NewRouteContext()
	if rctx.Routes.Match(tctx, r.Method, r.URL.Path) {
		if p := tctx.RoutePattern(); p != "" {
			return p
		}
	}
	return "unmatched"
}
```
- [ ] Run it, expect PASS: `go test -run HTTPMiddleware ./internal/observability/` → `ok`.
- [ ] Lint + commit:
```
golangci-lint run ./internal/observability/...
git add go.mod go.sum internal/observability/metrics.go internal/observability/metrics_test.go
git commit -m "feat(observability): HTTP RED middleware with templated-route labels"
```

---

### Task 8.3 — pgx pool collector (live db_pool_* metrics)

**Files**
- Modify (extend my own): `internal/observability/metrics.go` — append the collector; add the `pgxpool` import.
- Modify: `internal/observability/metrics_test.go` — append the collector test.

Design note: `db_pool_conns_in_use`/`db_pool_conns_idle` are gauges read from `pool.Stat()` per scrape; `db_pool_acquire_seconds` is a const histogram with only `_count`/`_sum` derived from cumulative pool stats (`AcquireCount()`, `AcquireDuration()`). The exported `NewPoolCollector(pool *pgxpool.Pool)` is the registry-mandated shape; an unexported `newPoolCollector(func() poolStats)` seam keeps it unit-testable without a live pool (`*pgxpool.Stat` satisfies `poolStats`).

- [ ] Append the FAILING test to `internal/observability/metrics_test.go` (add imports `"strings"` [already added in 8.2] and `"time"` [already present]):
```go
type fakePoolStats struct {
	inUse, idle int32
	acqCount    int64
	acqDur      time.Duration
}

func (f fakePoolStats) AcquiredConns() int32           { return f.inUse }
func (f fakePoolStats) IdleConns() int32               { return f.idle }
func (f fakePoolStats) AcquireCount() int64            { return f.acqCount }
func (f fakePoolStats) AcquireDuration() time.Duration { return f.acqDur }

func TestPoolCollector(t *testing.T) {
	stats := fakePoolStats{inUse: 3, idle: 7, acqCount: 5, acqDur: 250 * time.Millisecond}
	c := newPoolCollector(func() poolStats { return stats })

	reg := prometheus.NewRegistry()
	reg.MustRegister(c)

	expected := `
# HELP db_pool_conns_idle Idle connections in the pgx pool.
# TYPE db_pool_conns_idle gauge
db_pool_conns_idle 7
# HELP db_pool_conns_in_use Connections currently acquired from the pgx pool.
# TYPE db_pool_conns_in_use gauge
db_pool_conns_in_use 3
`
	if err := testutil.GatherAndCompare(reg, strings.NewReader(expected),
		"db_pool_conns_in_use", "db_pool_conns_idle"); err != nil {
		t.Fatal(err)
	}
	// Two gauges + one histogram = three descriptors.
	if n := testutil.CollectAndCount(c); n != 3 {
		t.Fatalf("collected series=%d, want 3", n)
	}
}
```
- [ ] Run it, expect FAIL: `go test -run PoolCollector ./internal/observability/` → `undefined: poolStats`, `undefined: newPoolCollector`.
- [ ] Extend `internal/observability/metrics.go`: add `"github.com/jackc/pgx/v5/pgxpool"` to the import block, then append:
```go
// poolStats is the slice of *pgxpool.Stat the collector needs; *pgxpool.Stat
// satisfies it, so production passes pool.Stat directly and tests fake it.
type poolStats interface {
	AcquiredConns() int32
	IdleConns() int32
	AcquireCount() int64
	AcquireDuration() time.Duration
}

type poolCollector struct {
	stat        func() poolStats
	inUseDesc   *prometheus.Desc
	idleDesc    *prometheus.Desc
	acquireDesc *prometheus.Desc
}

// NewPoolCollector builds a prometheus.Collector that reads db_pool_* metrics
// from pool.Stat() on every scrape. Register it on the same registry as
// NewMetrics.
func NewPoolCollector(pool *pgxpool.Pool) prometheus.Collector {
	return newPoolCollector(func() poolStats { return pool.Stat() })
}

func newPoolCollector(stat func() poolStats) *poolCollector {
	return &poolCollector{
		stat:        stat,
		inUseDesc:   prometheus.NewDesc("db_pool_conns_in_use", "Connections currently acquired from the pgx pool.", nil, nil),
		idleDesc:    prometheus.NewDesc("db_pool_conns_idle", "Idle connections in the pgx pool.", nil, nil),
		acquireDesc: prometheus.NewDesc("db_pool_acquire_seconds", "Cumulative time spent acquiring connections from the pgx pool.", nil, nil),
	}
}

func (c *poolCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.inUseDesc
	ch <- c.idleDesc
	ch <- c.acquireDesc
}

func (c *poolCollector) Collect(ch chan<- prometheus.Metric) {
	s := c.stat()
	ch <- prometheus.MustNewConstMetric(c.inUseDesc, prometheus.GaugeValue, float64(s.AcquiredConns()))
	ch <- prometheus.MustNewConstMetric(c.idleDesc, prometheus.GaugeValue, float64(s.IdleConns()))
	ch <- prometheus.MustNewConstHistogram(
		c.acquireDesc,
		uint64(s.AcquireCount()),
		s.AcquireDuration().Seconds(),
		map[float64]uint64{}, // no explicit buckets: only _count/_sum from cumulative stats
	)
}
```
- [ ] Run it, expect PASS: `go test -run PoolCollector ./internal/observability/` → `ok`.
- [ ] Lint + commit:
```
golangci-lint run ./internal/observability/...
git add internal/observability/metrics.go internal/observability/metrics_test.go
git commit -m "feat(observability): pgx pool stats collector"
```

---

### Task 8.4 — Health: /healthz (process) + deep /readyz (DB ping + cached blob head + drain)

**Files**
- Create: `internal/observability/health.go`
- Create: `internal/observability/health_test.go`

Design note: the mandated `NewHealth(db *store.DB, bs blob.Store)` takes concrete deps, so an unexported `newHealth(pinger, blobChecker)` seam keeps readyz unit-testable with fakes. `/healthz` is process-only (always 200). `/readyz` returns 503 while draining, else pings the DB with a 250 ms timeout and checks the blob store with a result cached for `blobCacheTTL`. A `now func() time.Time` seam makes the cache deterministic in tests. The `registry_ready` gauge is created here (registered later by AdminHandler) and driven by Poll (Task 8.5).

- [ ] Write the FAILING test `internal/observability/health_test.go`:
```go
package observability

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

type countingBlob struct {
	calls int32
	err   error
}

func (c *countingBlob) HealthCheck(context.Context) error {
	atomic.AddInt32(&c.calls, 1)
	return c.err
}

func doReq(t *testing.T, h http.HandlerFunc) int {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	return rec.Code
}

func TestHealthzAlwaysOK(t *testing.T) {
	h := newHealth(fakePinger{}, &countingBlob{})
	rec := httptest.NewRecorder()
	h.HandleHealthz(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz=%d, want 200", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" {
		t.Fatalf("status=%q", body["status"])
	}
}

func TestReadyzOK(t *testing.T) {
	h := newHealth(fakePinger{}, &countingBlob{})
	if code := doReq(t, h.HandleReadyz); code != http.StatusOK {
		t.Fatalf("readyz=%d, want 200", code)
	}
}

func TestReadyzDBDown(t *testing.T) {
	h := newHealth(fakePinger{err: errors.New("boom")}, &countingBlob{})
	if code := doReq(t, h.HandleReadyz); code != http.StatusServiceUnavailable {
		t.Fatalf("readyz=%d, want 503", code)
	}
}

func TestReadyzBlobDown(t *testing.T) {
	h := newHealth(fakePinger{}, &countingBlob{err: errors.New("nope")})
	if code := doReq(t, h.HandleReadyz); code != http.StatusServiceUnavailable {
		t.Fatalf("readyz=%d, want 503", code)
	}
}

func TestReadyzDrainingReturns503WithoutProbing(t *testing.T) {
	blob := &countingBlob{}
	h := newHealth(fakePinger{err: errors.New("must not be called")}, blob)
	h.SetDraining(true)
	if code := doReq(t, h.HandleReadyz); code != http.StatusServiceUnavailable {
		t.Fatalf("readyz=%d, want 503", code)
	}
	if atomic.LoadInt32(&blob.calls) != 0 {
		t.Fatalf("blob checked while draining")
	}
}

func TestReadyzCachesBlobResult(t *testing.T) {
	blob := &countingBlob{}
	now := time.Now()
	h := newHealth(fakePinger{}, blob)
	h.now = func() time.Time { return now }

	_ = doReq(t, h.HandleReadyz)
	now = now.Add(2 * time.Second) // within TTL
	_ = doReq(t, h.HandleReadyz)
	if got := atomic.LoadInt32(&blob.calls); got != 1 {
		t.Fatalf("blob checked %d times within TTL, want 1", got)
	}
	now = now.Add(10 * time.Second) // past TTL
	_ = doReq(t, h.HandleReadyz)
	if got := atomic.LoadInt32(&blob.calls); got != 2 {
		t.Fatalf("blob checked %d times, want 2 after TTL expiry", got)
	}
}
```
- [ ] Run it, expect FAIL: `go test -run 'Healthz|Readyz' ./internal/observability/` → `undefined: newHealth`.
- [ ] Write the MINIMAL impl `internal/observability/health.go`:
```go
package observability

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

const (
	dbPingTimeout = 250 * time.Millisecond
	blobCacheTTL  = 5 * time.Second
)

var errDraining = errors.New("shutting down")

// pinger is the DB liveness seam (*store.DB satisfies it via Ping).
type pinger interface {
	Ping(ctx context.Context) error
}

// blobChecker is the blob-store readiness seam (blob.Store satisfies it).
type blobChecker interface {
	HealthCheck(ctx context.Context) error
}

// Health serves /healthz (process only) and /readyz (deep: 250ms DB ping +
// cached blob head, 503 while draining), and drives the registry_ready gauge via
// Poll. The blob result is cached for blobCacheTTL so a burst of probes cannot
// hammer the blob store.
type Health struct {
	db   pinger
	blob blobChecker
	now  func() time.Time

	draining   atomic.Bool
	readyGauge prometheus.Gauge

	mu       sync.Mutex
	blobAt   time.Time
	blobErr  error
	blobDone bool
}

// NewHealth constructs the health handler set from the live DB pool and blob
// store.
func NewHealth(db *store.DB, bs blob.Store) *Health {
	return newHealth(db, bs)
}

func newHealth(db pinger, bs blobChecker) *Health {
	return &Health{
		db:   db,
		blob: bs,
		now:  time.Now,
		readyGauge: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "registry_ready",
			Help: "1 when the readiness probe (DB ping + blob head) passes and not draining, else 0.",
		}),
	}
}

// SetDraining flips readiness to draining (readyz → 503) at the start of graceful
// shutdown so the load balancer removes the pod before the server stops.
func (h *Health) SetDraining(v bool) { h.draining.Store(v) }

// HandleHealthz is process-only liveness: always 200 unless the process is wedged.
func (h *Health) HandleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleReadyz reports readiness: 503 while draining or if the DB ping / blob
// head fails; 200 otherwise.
func (h *Health) HandleReadyz(w http.ResponseWriter, r *http.Request) {
	if err := h.ready(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable,
			map[string]string{"status": "unavailable", "reason": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Health) ready(ctx context.Context) error {
	if h.draining.Load() {
		return errDraining
	}
	pctx, cancel := context.WithTimeout(ctx, dbPingTimeout)
	defer cancel()
	if err := h.db.Ping(pctx); err != nil {
		return fmt.Errorf("database: %w", err)
	}
	if err := h.checkBlob(ctx); err != nil {
		return fmt.Errorf("blob: %w", err)
	}
	return nil
}

func (h *Health) checkBlob(ctx context.Context) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.blobDone && h.now().Sub(h.blobAt) < blobCacheTTL {
		return h.blobErr
	}
	err := h.blob.HealthCheck(ctx)
	h.blobAt = h.now()
	h.blobErr = err
	h.blobDone = true
	return err
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
```
- [ ] Run it, expect PASS: `go test -run 'Healthz|Readyz' ./internal/observability/` → `ok`.
- [ ] Lint + commit:
```
golangci-lint run ./internal/observability/...
git add internal/observability/health.go internal/observability/health_test.go
git commit -m "feat(observability): liveness and deep readiness handlers"
```

---

### Task 8.5 — registry_ready gauge + readiness poller

**Files**
- Modify (extend my own): `internal/observability/health.go` — append `Poll` + `setReady`.
- Modify: `internal/observability/health_test.go` — append the poller tests.

Design note: `Poll(ctx, interval)` runs the same `ready` probe that backs `/readyz` and mirrors pass/fail into the `registry_ready` gauge so Prometheus observes readiness even when nothing hits `/readyz`. It sets the gauge to 0 and returns on ctx cancellation (used during graceful drain).

- [ ] Append the FAILING tests to `internal/observability/health_test.go` (imports `context`, `errors`, `time` already present; add `github.com/prometheus/client_golang/prometheus/testutil`):
```go
func TestPollSetsGaugeReadyWhenHealthy(t *testing.T) {
	h := newHealth(fakePinger{}, &countingBlob{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.Poll(ctx, 5*time.Millisecond)

	deadline := time.After(time.Second)
	for {
		if testutil.ToFloat64(h.readyGauge) == 1 {
			return
		}
		select {
		case <-deadline:
			t.Fatal("gauge never reached 1")
		case <-time.After(2 * time.Millisecond):
		}
	}
}

func TestPollSetsGaugeNotReadyWhenDBDown(t *testing.T) {
	h := newHealth(fakePinger{err: errors.New("db down")}, &countingBlob{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.Poll(ctx, 5*time.Millisecond)

	deadline := time.After(time.Second)
	for {
		if testutil.ToFloat64(h.readyGauge) == 0 {
			return
		}
		select {
		case <-deadline:
			t.Fatal("gauge never dropped to 0")
		case <-time.After(2 * time.Millisecond):
		}
	}
}
```
- [ ] Run it, expect FAIL: `go test -run Poll ./internal/observability/` → `undefined: (*Health).Poll`.
- [ ] Extend `internal/observability/health.go` — append:
```go
// Poll runs the readiness probe every interval until ctx is cancelled, mirroring
// the pass/fail result into the registry_ready gauge. On ctx cancellation it sets
// the gauge to 0 and returns.
func (h *Health) Poll(ctx context.Context, interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	h.setReady(h.ready(ctx) == nil)
	for {
		select {
		case <-ctx.Done():
			h.setReady(false)
			return
		case <-tick.C:
			h.setReady(h.ready(ctx) == nil)
		}
	}
}

func (h *Health) setReady(ok bool) {
	if ok {
		h.readyGauge.Set(1)
		return
	}
	h.readyGauge.Set(0)
}
```
- [ ] Run it, expect PASS: `go test -run Poll ./internal/observability/` → `ok`.
- [ ] Race check the whole package: `go test -race ./internal/observability/...` → `ok`.
- [ ] Lint + commit:
```
golangci-lint run ./internal/observability/...
git add internal/observability/health.go internal/observability/health_test.go
git commit -m "feat(observability): registry_ready gauge and readiness poller"
```

---

### Task 8.6 — Admin handler wiring (/metrics, /healthz, /readyz)

**Files**
- Create: `internal/observability/admin.go`
- Create: `internal/observability/admin_test.go`

Design note: `AdminHandler(reg, h)` is the one seam where the registry and Health meet, so it registers `h.readyGauge` on `reg` (making registry_ready scrapeable alongside the NewMetrics collectors) and serves `/metrics` from `reg` plus the two health handlers. No business routes live here.

- [ ] Write the FAILING test `internal/observability/admin_test.go`:
```go
package observability

import (
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestAdminHandlerRoutes(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMetrics(reg)
	m.SetBuildInfo("0.0.1", "deadbeef", runtime.Version())
	h := newHealth(fakePinger{}, &countingBlob{})

	srv := httptest.NewServer(AdminHandler(reg, h))
	defer srv.Close()

	cases := []struct {
		path       string
		wantStatus int
		wantBody   string // substring, "" to skip
	}{
		{"/healthz", http.StatusOK, `"status":"ok"`},
		{"/readyz", http.StatusOK, `"status":"ok"`},
		{"/metrics", http.StatusOK, "build_info"},
		{"/metrics", http.StatusOK, "registry_ready"},
	}
	for _, tc := range cases {
		resp, err := http.Get(srv.URL + tc.path)
		if err != nil {
			t.Fatalf("%s: %v", tc.path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != tc.wantStatus {
			t.Fatalf("%s status=%d, want %d", tc.path, resp.StatusCode, tc.wantStatus)
		}
		if tc.wantBody != "" && !strings.Contains(string(body), tc.wantBody) {
			t.Fatalf("%s body missing %q", tc.path, tc.wantBody)
		}
	}
}
```
- [ ] Run it, expect FAIL: `go test -run AdminHandler ./internal/observability/` → `undefined: AdminHandler`.
- [ ] Write the MINIMAL impl `internal/observability/admin.go`:
```go
package observability

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// AdminHandler builds the operational mux served on ADMIN_ADDR (:9090):
// Prometheus /metrics plus liveness /healthz and readiness /readyz. It registers
// the Health readiness gauge on reg so registry_ready is scraped alongside the
// NewMetrics collectors. No business routes live here, keeping metrics and health
// off the public listener.
func AdminHandler(reg *prometheus.Registry, h *Health) http.Handler {
	reg.MustRegister(h.readyGauge)
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.HandleFunc("/healthz", h.HandleHealthz)
	mux.HandleFunc("/readyz", h.HandleReadyz)
	return mux
}
```
- [ ] Run it, expect PASS: `go test -run AdminHandler ./internal/observability/` → `ok`.
- [ ] Lint + commit:
```
golangci-lint run ./internal/observability/...
git add internal/observability/admin.go internal/observability/admin_test.go
git commit -m "feat(observability): admin listener handler (metrics + health)"
```

---

### Task 8.7 — OTLP tracer provider bootstrap

**Files**
- Create: `internal/observability/trace.go`
- Create: `internal/observability/trace_test.go`
- Modify: `go.mod`, `go.sum` (add OTel deps, including `otelhttp`)

Design note: `NewTracerProvider(ctx, cfg)` builds an OTLP/gRPC-exporting `*sdktrace.TracerProvider`, installs it (plus the W3C trace-context + baggage propagator) globally, and returns it so the caller defers `tp.Shutdown(ctx)`. When `cfg.OTELExporterOTLPEndpoint` is empty, tracing is disabled: spans are created but never exported and `Shutdown` is a no-op, so the binary runs identically with no collector present. This makes the `auth.verify` span (Day 05) and future domain spans no-ops until Day 09 serve sets the provider. The `otelhttp` HTTP-server instrumentation (`go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp`, contracts §6) is trace instrumentation added in this same step because Day 08 is a go.mod modifier; it is not imported here but is consumed by the Day-09 serve-bootstrap when it wraps the business router.

- [ ] Add the deps (otelhttp is `go get`'d here so the Day-09 serve can consume it): `cd ../asr-day-08 && go get go.opentelemetry.io/otel@latest go.opentelemetry.io/otel/sdk@latest go.opentelemetry.io/otel/trace@latest go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc@latest go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp@latest`.
- [ ] Write the FAILING test `internal/observability/trace_test.go`:
```go
package observability

import (
	"context"
	"testing"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

func TestNewResourceHasServiceName(t *testing.T) {
	res := newResource()
	got := ""
	for _, kv := range res.Attributes() {
		if string(kv.Key) == "service.name" {
			got = kv.Value.AsString()
		}
	}
	if got != "agent-skill-registry" {
		t.Fatalf("service.name = %q, want agent-skill-registry", got)
	}
}

func TestNewTracerProviderEmptyEndpointIsSafe(t *testing.T) {
	tp, err := NewTracerProvider(context.Background(), config.Config{})
	if err != nil {
		t.Fatalf("NewTracerProvider: %v", err)
	}
	if tp == nil {
		t.Fatal("nil provider")
	}
	if err := tp.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}
```
- [ ] Run it, expect FAIL: `go test -run 'Tracer|Resource' ./internal/observability/` → `undefined: newResource, NewTracerProvider`.
- [ ] Write the MINIMAL impl `internal/observability/trace.go`:
```go
package observability

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	sdkresource "go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

const serviceName = "agent-skill-registry"

// newResource describes this service instance for every exported span.
func newResource() *sdkresource.Resource {
	return sdkresource.NewSchemaless(
		attribute.String("service.name", serviceName),
	)
}

// NewTracerProvider builds an OTLP/gRPC-exporting TracerProvider and installs it
// (plus the W3C trace-context + baggage propagator) globally. When
// cfg.OTELExporterOTLPEndpoint is empty tracing is disabled: spans are created
// but never exported and Shutdown is a no-op, so the binary runs identically with
// no collector present. The caller defers tp.Shutdown(ctx) at shutdown.
func NewTracerProvider(ctx context.Context, cfg config.Config) (*sdktrace.TracerProvider, error) {
	opts := []sdktrace.TracerProviderOption{sdktrace.WithResource(newResource())}
	if cfg.OTELExporterOTLPEndpoint != "" {
		exp, err := otlptracegrpc.New(ctx,
			otlptracegrpc.WithEndpoint(cfg.OTELExporterOTLPEndpoint),
			otlptracegrpc.WithInsecure(),
		)
		if err != nil {
			return nil, fmt.Errorf("otlp trace exporter: %w", err)
		}
		opts = append(opts, sdktrace.WithBatcher(exp))
	}
	tp := sdktrace.NewTracerProvider(opts...)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{},
	))
	return tp, nil
}
```
- [ ] Run it, expect PASS: `go test -run 'Tracer|Resource' ./internal/observability/` → `ok`.
- [ ] Lint + commit:
```
golangci-lint run ./internal/observability/...
git add go.mod go.sum internal/observability/trace.go internal/observability/trace_test.go
git commit -m "feat(observability): OTLP tracer provider bootstrap"
```

---

### Task 8.8 — slog trace/request-id correlation handler

**Files**
- Create: `internal/observability/logging.go`
- Create: `internal/observability/logging_test.go`

Design note: `NewCorrelationHandler(base)` decorates a `slog.Handler`, adding `trace_id`/`span_id` (from the active span) and `request_id` (from context) to every record — ids only, never secrets or the Authorization header. See the top-of-milestone surface note: `ContextWithRequestID`/`RequestIDFromContext` are the deliberate request-id seam that Day-09 `api.RequestID`/`api.requestIDFrom` wire to.

- [ ] Write the FAILING test `internal/observability/logging_test.go`:
```go
package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"go.opentelemetry.io/otel/trace"
)

func TestCorrelationHandlerStampsTraceAndRequestID(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(NewCorrelationHandler(
		slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})))

	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    trace.TraceID{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10},
		SpanID:     trace.SpanID{0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18},
		TraceFlags: trace.FlagsSampled,
	})
	ctx := trace.ContextWithSpanContext(context.Background(), sc)
	ctx = ContextWithRequestID(ctx, "req-abc")

	logger.InfoContext(ctx, "published")

	var m map[string]any
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		t.Fatalf("unmarshal: %v (raw %s)", err, buf.String())
	}
	if m["trace_id"] != "0102030405060708090a0b0c0d0e0f10" {
		t.Fatalf("trace_id = %v", m["trace_id"])
	}
	if m["span_id"] != "1112131415161718" {
		t.Fatalf("span_id = %v", m["span_id"])
	}
	if m["request_id"] != "req-abc" {
		t.Fatalf("request_id = %v", m["request_id"])
	}
}

func TestCorrelationHandlerNoContextIsClean(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(NewCorrelationHandler(slog.NewJSONHandler(&buf, nil)))
	logger.InfoContext(context.Background(), "boot")
	var m map[string]any
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if _, ok := m["trace_id"]; ok {
		t.Fatal("trace_id should be absent without a span")
	}
	if _, ok := m["request_id"]; ok {
		t.Fatal("request_id should be absent without one set")
	}
}
```
- [ ] Run it, expect FAIL: `go test -run Correlation ./internal/observability/` → `undefined: NewCorrelationHandler, ContextWithRequestID`.
- [ ] Write the MINIMAL impl `internal/observability/logging.go`:
```go
package observability

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

type contextKey int

const requestIDKey contextKey = iota

// ContextWithRequestID stores a request id on ctx for log correlation. api's
// RequestID middleware calls this so every log line under the request carries it;
// api's requestIDFrom reads it back via RequestIDFromContext.
func ContextWithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

// RequestIDFromContext returns the stored request id, or "" if none.
func RequestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// correlationHandler decorates a slog.Handler, adding trace_id/span_id (from the
// active span) and request_id (from context) to every record. It adds only ids —
// never secrets or the Authorization header.
type correlationHandler struct {
	inner slog.Handler
}

// NewCorrelationHandler wraps base so every record emitted through it carries
// trace_id, span_id, and request_id when present on the context.
func NewCorrelationHandler(base slog.Handler) slog.Handler {
	return &correlationHandler{inner: base}
}

func (h *correlationHandler) Enabled(ctx context.Context, l slog.Level) bool {
	return h.inner.Enabled(ctx, l)
}

func (h *correlationHandler) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r.AddAttrs(
			slog.String("trace_id", sc.TraceID().String()),
			slog.String("span_id", sc.SpanID().String()),
		)
	}
	if id := RequestIDFromContext(ctx); id != "" {
		r.AddAttrs(slog.String("request_id", id))
	}
	return h.inner.Handle(ctx, r)
}

func (h *correlationHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &correlationHandler{inner: h.inner.WithAttrs(attrs)}
}

func (h *correlationHandler) WithGroup(name string) slog.Handler {
	return &correlationHandler{inner: h.inner.WithGroup(name)}
}
```
- [ ] Run it, expect PASS: `go test -run Correlation ./internal/observability/` → `ok`.
- [ ] Lint + commit:
```
golangci-lint run ./internal/observability/...
git add internal/observability/logging.go internal/observability/logging_test.go
git commit -m "feat(observability): slog handler stamping trace_id and request_id"
```

---

### Milestone exit — proof of green build

- [ ] `go build ./...` → succeeds.
- [ ] `go vet ./...` → clean.
- [ ] `golangci-lint run` → clean.
- [ ] `go test ./internal/observability/...` → `ok` (all tasks).
- [ ] `go test -race ./internal/observability/...` → `ok` (no data races in Health/Poll/Metrics).
- [ ] Confirm the exported surface matches the type registry exactly: `metrics.go` → `Metrics`, `NewMetrics(*prometheus.Registry) *Metrics`, `ObservePublish/IncResolve/IncDownload/IncValidationFailure/IncDedupHit/ObserveS3`, `HTTPMiddleware(http.Handler) http.Handler`, `SetBuildInfo(version, commit, goVersion string)`, `NewPoolCollector(*pgxpool.Pool) prometheus.Collector`; `health.go` → `Health`, `NewHealth(*store.DB, blob.Store) *Health`, `HandleHealthz`, `HandleReadyz`, `Poll(ctx, time.Duration)`, `SetDraining(bool)`; `admin.go` → `AdminHandler(*prometheus.Registry, *Health) http.Handler`; `trace.go` → `NewTracerProvider(ctx, config.Config) (*sdktrace.TracerProvider, error)`; `logging.go` → `NewCorrelationHandler(slog.Handler) slog.Handler` (+ the flagged `ContextWithRequestID`/`RequestIDFromContext` request-id seam).
- [ ] Confirm the structural-satisfaction guard compiles: `var _ registryMetrics = (*Metrics)(nil)` in `metrics_test.go` (so Day 09 can inject `*observability.Metrics` as `registry.Metrics` without change).
- [ ] Confirm scope discipline: no edits to `cmd/registry`, `internal/api`, or `internal/registry`; `internal/observability` imports only `internal/config`, `internal/store`, `internal/blob` (allowed lower-layer/data-type direction) and never `internal/registry`.
- [ ] Confirm the go.mod dependency additions this milestone owns are present and tidy (`go mod tidy` is a no-op): `github.com/prometheus/client_golang` (Task 8.1), `github.com/go-chi/chi/v5` (Task 8.2 — first project consumer), and the OTel deps `go.opentelemetry.io/otel`, `.../otel/sdk`, `.../otel/trace`, `.../otel/exporters/otlp/otlptrace/otlptracegrpc`, `.../contrib/instrumentation/net/http/otelhttp` (Task 8.7 — `otelhttp` added here for the Day-09 serve).
- [ ] Confirm §5.1 metric-name coverage: every row of the metrics table is registered (`http_requests_total`, `http_request_duration_seconds`, `http_requests_in_flight`, `http_upload_bytes`, `registry_publish_total`, `registry_publish_duration_seconds`, `registry_resolve_total`, `registry_download_total`, `registry_validation_failures_total`, `registry_blob_dedup_hits_total`, `s3_request_duration_seconds`, `db_pool_conns_in_use`, `db_pool_conns_idle`, `db_pool_acquire_seconds`, `build_info`) plus the operational `registry_ready` gauge.
- [ ] Merge `feat/day-08-observability` to the integration branch on green; `git worktree remove ../asr-day-08`.

**Handoff to Day 09 (serve-bootstrap + api):** construct `reg := prometheus.NewRegistry()`; `m := observability.NewMetrics(reg)`; `m.SetBuildInfo(version, commit, runtime.Version())`; `reg.MustRegister(observability.NewPoolCollector(db.Pool))`; build the service with `registry.NewService(registry.Deps{… Metrics: m})` so the domain metric call-sites (Day 06/07) light up; `h := observability.NewHealth(db, s3store)`; mount `m.HTTPMiddleware` on the `:8080` business router via `api.NewRouter(handlers, cfg, m.HTTPMiddleware)`; wrap that router with `otelhttp` (dep added in Task 8.7); serve `observability.AdminHandler(reg, h)` on `:9090`; run `go h.Poll(ctx, 5*time.Second)`; install `slog.New(observability.NewCorrelationHandler(base))` as the root logger and `observability.NewTracerProvider(ctx, cfg)` (defer `tp.Shutdown`); wire `api.RequestID` to `observability.ContextWithRequestID` and `api.requestIDFrom` to `observability.RequestIDFromContext`; call `h.SetDraining(true)` at the top of graceful shutdown.

---

Analyzing the three fixes and their ripple effects across tasks:

- **Fix 1** (otelhttp dep): add the `go get` to Task 9.12 and flag Day 09 as a go.mod modifier.
- **Fix 2** (request_id seam): `RequestID` delegates to `observability.ContextWithRequestID`, `requestIDFrom` delegates to `observability.RequestIDFromContext`. This removes the private `requestIDKey` (and the whole `ctxKey` block moves to Task 9.3 with only `principalKey`, since it's otherwise an unused const at the 9.1/9.2 commit), updates the problem_test fixture, and adds the Day-08 precondition.
- **Fix 3** (unused-lint): `parseLimit` moves to `reads.go` (Task 9.4) and `principalFrom` moves to `middleware.go` (Task 9.3) — their first-use sites.

Corrected full milestone below.

---

## Milestone: Day 09 — HTTP API layer + serve bootstrap

> **Worktree/branch setup:** from an up-to-date trunk (Days 01–08 merged), run `git worktree add ../asr-day-09 -b feat/day-09-api-http` and do all work in `../asr-day-09`. Every commit must be `golangci-lint run ./...` clean; the milestone is done only when `go build ./...`, `go vet ./...`, `golangci-lint run ./...`, unit tests (`-race`), and the integration smoke test (`-tags=integration -race`) all pass green.

This milestone is the **sole owner of `internal/api`** and ends the api-layer triple-build (Issues 8/10). It declares each of `Handlers`, `NewHandlers`, `NewRouter`, `Problem`/`writeProblem`, and the request-id/auth/timeout/recoverer middleware exactly once. It then rewrites `cmd/registry/serve.go` from the Day-01 admin-only stub into the full dual-listener composition, wiring the `registry.Metrics` seam (Issue 3), calling `registry.Bootstrap` (Issue 6), mounting per-route context timeouts (Issue 5), and serving the FULL embedded `openapi.yaml` (Issues 4/15).

> **go.mod ownership note:** Day 09 is a go.mod modifier (add-deps-only). It resolves `github.com/go-chi/chi/v5` (Task 9.1) and `go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp` (Task 9.12). Both are `go get` + `go mod tidy` inside the tasks below; no other module is added.

### Preconditions (already merged — consumed verbatim, never re-declared)

From **Day 01** (`internal/config`, `cmd/registry`):
- `config.Config` with fields `APIAddr, AdminAddr, DatabaseURL, PresignTTL, RequestTimeout, UploadTimeout, ShutdownTimeout, MaxUploadBytes, MaxUncompressedBytes, MaxTarballFiles, AnonReadEnabled, AdminKeyBootstrap, LogLevel, S3Bucket …`; `config.Load() (config.Config, error)`.
- `cmd/registry/logging.go`: `parseLevel(string) slog.Level`, `newLogger(io.Writer, string) *slog.Logger`.
- `cmd/registry/serve.go`: `adminMux() *http.ServeMux` (kept; its Day-01 test stays green) and the `serve(cfg, logger)` function this milestone **replaces**.
- `cmd/registry/main.go`: `run(args []string, logOut io.Writer) error` with `switch args[0]`, `case "serve"`.

From **Day 02** (`internal/store`): `store.DB{ Pool *pgxpool.Pool }`, `store.Open`, `(*DB).Close`, `(*DB).Ping`, `store.ErrNotFound`; free constructors `store.NewOwnerRepo(q)`, `store.NewAPIKeyRepo(q)`, `store.NewPackRepo(q)`, `store.NewBlobRepo(q)`, `store.NewVersionRepo(q)`; row types `store.Owner/APIKey/Pack/Blob/Version`; `store.PageParams`; `store.MigrateUp`; `store.EncodeCursor`.

From **Day 03** (`internal/blob`): `blob.Store` (`Put/Head/PresignGet/HealthCheck`), `blob.PutResult`, `blob.NewS3Store(ctx, cfg) (*S3Store, error)`.

From **Day 04** (`internal/skillpack`): `skillpack.FieldError{ Field, Reason string }`, `skillpack.Manifest`.

From **Day 05** (`internal/auth`): `auth.Scope` + `ScopeReader/ScopePublisher/ScopeAdmin`; `auth.Principal{ KeyID, OwnerID, Scopes }` with `Has`/`OwnsOrAdmin`; `auth.KeyStore` iface; `auth.NewAuthenticator(keys auth.KeyStore) *auth.Authenticator`; `(*Authenticator).Authenticate(ctx, bearer) (auth.Principal, error)`; `auth.GenerateKey() (plaintext, id string, hash []byte, err error)`.

From **Day 06** (`internal/registry` core+reads): `registry.Config{ MaxUploadBytes, MaxUncompressedBytes int64; MaxTarballFiles int; PresignTTL time.Duration }`; consumer interfaces `registry.OwnerRepo/APIKeyRepo/PackRepo/BlobRepo/VersionRepo`, `registry.TxRepos`, `registry.TxRunner`; `registry.Metrics` (+ `nopMetrics`); `registry.Deps`, `registry.Service`, `registry.NewService(d Deps) *Service`; `registry.NewTxRunner(db *store.DB) TxRunner`; `registry.VersionView`; error model `registry.Code`, `registry.Error`, `(Code).HTTPStatus`, and constructors `NotFoundPack/NotFoundVersion/NoMatch/Conflict/Invalid/Unauthorized/Forbidden/Validation/Internal`; read/resolve methods `Resolve/GetVersion/GetDownload/GetPack/ListPacks/ListVersions` with `ResolveRequest/Result`, `DownloadResult`, `PackView`, `ListPacksRequest/Result`, `ListVersionsRequest/Result`.

From **Day 07** (`internal/registry` writes + `cmd/registry`): `registry.Publish` with `PublishRequest/PublishResult`; `registry.Yank` with `YankRequest`; `registry.CreateKey` with `CreateKeyRequest{ OwnerName, Name string; Scopes []auth.Scope }` / `CreateKeyResult{ Plaintext, KeyID string; Scopes []auth.Scope }`; `registry.Bootstrap(ctx, owners OwnerRepo, keys APIKeyRepo, tx TxRunner, adminKey string) error`; `cmd/registry/wire.go` with `openStore(ctx, cfg) (*store.DB, error)` and `newService(db *store.DB, bs blob.Store, m registry.Metrics, cfg config.Config) *registry.Service`.

From **Day 08** (`internal/observability`): `observability.NewMetrics(reg *prometheus.Registry) *Metrics` (its method set structurally satisfies `registry.Metrics`); `(*Metrics).HTTPMiddleware`, `(*Metrics).SetBuildInfo`, `observability.NewPoolCollector(pool) prometheus.Collector`; `observability.NewHealth(db *store.DB, bs blob.Store) *Health`, `(*Health).Poll(ctx, interval)`, `(*Health).SetDraining(bool)`; `observability.AdminHandler(reg *prometheus.Registry, h *Health) http.Handler`; `observability.NewTracerProvider(ctx, cfg) (*sdktrace.TracerProvider, error)`; `observability.NewCorrelationHandler(base slog.Handler) slog.Handler`; **the request-id correlation seam** `observability.ContextWithRequestID(ctx context.Context, id string) context.Context` and `observability.RequestIDFromContext(ctx context.Context) string` (the private context key `NewCorrelationHandler` reads to stamp `request_id` on every log line). Day-09 `api.RequestID`/`api.requestIDFrom` MUST route through this pair so correlated logs and the problem+json body carry the same id (Day-08 handoff mandate).

> **Testability decision (records once, applies to all handler tasks):** the type registry fixes `Handlers{ svc *registry.Service; … }` and `NewHandlers(svc *registry.Service, …)`, so handler unit tests build a **real** `*registry.Service` via `registry.NewService(registry.Deps{…})` over the in-memory fakes in `internal/api/fakes_test.go` (Task 9.4). No test seam or interface ever ships in a production `internal/api` file. Full write-path happy paths (publish 201, yank, create-key) are exercised by the Day-09 serve smoke integration test and Day-10 end-to-end; the write handlers are unit-tested only for their pure-HTTP guard paths (missing header / malformed body).

---

### Task 9.1 — Handlers struct, NewHandlers, request-id + recoverer middleware

**Files**
- Create: `internal/api/handlers.go`
- Create: `internal/api/middleware.go`
- Create: `internal/api/middleware_test.go`

- [ ] Add the router dep: `go get github.com/go-chi/chi/v5@latest && go mod tidy`.
- [ ] Write the FAILING test `internal/api/middleware_test.go`:
```go
package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestIDGeneratesWhenAbsent(t *testing.T) {
	var seen string
	h := RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = requestIDFrom(r.Context())
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if seen == "" {
		t.Fatal("request id must be generated")
	}
	if rec.Header().Get("X-Request-Id") != seen {
		t.Fatalf("response must echo the request id: header=%q ctx=%q", rec.Header().Get("X-Request-Id"), seen)
	}
}

func TestRequestIDHonorsInbound(t *testing.T) {
	var seen string
	h := RequestID(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = requestIDFrom(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Request-Id", "abc-123")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if seen != "abc-123" {
		t.Fatalf("inbound request id lost: %q", seen)
	}
}

func TestRecovererTurnsPanicInto500(t *testing.T) {
	h := Recoverer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
}
```
- [ ] Run `go test ./internal/api/` — expect FAIL: `undefined: RequestID`, `undefined: requestIDFrom`, `undefined: Recoverer` (`requestIDFrom` lands in Task 9.2's `problem.go`, so this task compiles against a temporary stub — write `RequestID`/`Recoverer` now; the `requestIDFrom`/`writeProblem` symbols are provided in Task 9.2 and the test only goes green after 9.2. Sequence 9.1 → 9.2, running the combined test at the end of 9.2).
- [ ] Implement `internal/api/handlers.go` (struct + constructor only; `parseLimit`/`principalFrom` are declared at their first-use sites — Tasks 9.4/9.3 — so this file stays lint-clean at the 9.1/9.2 commit):
```go
package api

import (
	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
)

// Handlers holds the HTTP handler dependencies for the business API.
type Handlers struct {
	svc     *registry.Service
	auth    *auth.Authenticator
	cfg     config.Config
	openapi []byte
}

// NewHandlers constructs the handler set. openapi is the embedded OpenAPI
// document served at GET /v1/openapi.yaml (see openapi.go OpenAPISpec).
func NewHandlers(svc *registry.Service, authr *auth.Authenticator, cfg config.Config, openapi []byte) *Handlers {
	return &Handlers{svc: svc, auth: authr, cfg: cfg, openapi: openapi}
}
```
- [ ] Implement `internal/api/middleware.go` (request-id + recoverer only; auth/timeout and the `principalKey` context key arrive in Task 9.3):
```go
package api

import (
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/observability"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
)

const requestIDHeader = "X-Request-Id"

// RequestID stamps a request id (inbound header or a fresh UUID) and stores it
// under observability's correlation context key, so slog lines (via
// NewCorrelationHandler) and the problem+json body share one id. It also echoes
// the id on the response. requestIDFrom (problem.go) reads it back through the
// same observability seam.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(requestIDHeader)
		if id == "" {
			id = uuid.NewString()
		}
		w.Header().Set(requestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(observability.ContextWithRequestID(r.Context(), id)))
	})
}

// Recoverer converts a panic in a downstream handler into a 500 problem+json
// response instead of a dropped connection. The panic value is logged, never
// serialized to the client.
func Recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				slog.ErrorContext(r.Context(), "panic recovered",
					"request_id", requestIDFrom(r.Context()), "panic", rec)
				writeProblem(w, r, registry.Internal(nil))
			}
		}()
		next.ServeHTTP(w, r)
	})
}
```
- [ ] Commit (after 9.2 goes green): `git commit -am "feat(api): handlers struct, request-id and recoverer middleware"`

---

### Task 9.2 — RFC 9457 problem+json mapper (`Problem`, `writeProblem`, `writeJSON`, `titleFor`, `mapError`, `requestIDFrom`)

**Files**
- Create: `internal/api/problem.go`
- Create: `internal/api/problem_test.go`

- [ ] Write the FAILING test `internal/api/problem_test.go` (the request-id fixture is built through the observability seam, matching how `RequestID` stamps it):
```go
package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Jpgomesf/agent-skill-registry/internal/observability"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
)

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) Problem {
	t.Helper()
	var p Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return p
}

func TestWriteProblemDomainError(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", nil).
		WithContext(observability.ContextWithRequestID(context.Background(), "req-1"))

	writeProblem(rec, req, registry.Conflict("web-scraper", "1.2.0"))

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %s", ct)
	}
	p := decodeProblem(t, rec)
	if p.Type != "https://github.com/Jpgomesf/agent-skill-registry/errors/version_conflict" {
		t.Fatalf("type = %s", p.Type)
	}
	if p.Status != 409 || p.RequestID != "req-1" {
		t.Fatalf("problem = %+v", p)
	}
}

func TestWriteProblemValidationErrorsArray(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	writeProblem(rec, req, registry.Validation([]skillpack.FieldError{{Field: "name", Reason: "mismatch"}}))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d", rec.Code)
	}
	p := decodeProblem(t, rec)
	if len(p.Errors) != 1 || p.Errors[0].Field != "name" {
		t.Fatalf("errors[] = %+v", p.Errors)
	}
}

func TestWriteProblemWrapsNonDomainAsInternal(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	writeProblem(rec, req, errors.New("boom"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}
	p := decodeProblem(t, rec)
	if p.Detail == "boom" {
		t.Fatal("internal errors must not leak the raw cause in detail")
	}
}
```
- [ ] Run `go test ./internal/api/` — expect FAIL: `undefined: Problem`, `undefined: writeProblem`.
- [ ] Implement `internal/api/problem.go` (`requestIDFrom` delegates to the observability seam so it reads the very key `NewCorrelationHandler` uses):
```go
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Jpgomesf/agent-skill-registry/internal/observability"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
)

const problemTypePrefix = "https://github.com/Jpgomesf/agent-skill-registry/errors/"

// Problem is the RFC 9457 application/problem+json wire shape (contracts §2.7).
type Problem struct {
	Type      string                 `json:"type"`
	Title     string                 `json:"title"`
	Status    int                    `json:"status"`
	Detail    string                 `json:"detail,omitempty"`
	RequestID string                 `json:"request_id,omitempty"`
	Errors    []skillpack.FieldError `json:"errors,omitempty"`
}

// writeJSON serializes v as application/json with the given status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// requestIDFrom returns the request id stamped by the RequestID middleware, or
// "" when none is present. It reads the same observability correlation key the
// slog handler uses, so log lines and the problem body carry one id.
func requestIDFrom(ctx context.Context) string {
	return observability.RequestIDFromContext(ctx)
}

// mapError normalizes any error to a *registry.Error. Non-domain errors collapse
// to CodeInternal so the raw cause never reaches the client.
func mapError(err error) *registry.Error {
	var de *registry.Error
	if errors.As(err, &de) {
		return de
	}
	return registry.Internal(err)
}

// writeProblem maps any error to problem+json. 5xx is logged with the request id
// (clients branch on Type, not Title or Detail).
func writeProblem(w http.ResponseWriter, r *http.Request, err error) {
	de := mapError(err)
	status := de.Code.HTTPStatus()
	reqID := requestIDFrom(r.Context())
	if status >= 500 {
		slog.ErrorContext(r.Context(), "request failed",
			"code", string(de.Code), "request_id", reqID, "error", de.Error())
	}
	p := Problem{
		Type:      problemTypePrefix + string(de.Code),
		Title:     titleFor(de.Code),
		Status:    status,
		Detail:    de.Detail,
		RequestID: reqID,
		Errors:    de.Fields,
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(p)
}

// titleFor is a short human title per code.
func titleFor(c registry.Code) string {
	switch c {
	case registry.CodePackNotFound:
		return "pack not found"
	case registry.CodeVersionNotFound:
		return "version not found"
	case registry.CodeNoMatchingVersion:
		return "no matching version"
	case registry.CodeVersionConflict:
		return "version already exists"
	case registry.CodeValidationFailed:
		return "validation failed"
	case registry.CodeInvalidConstraint:
		return "invalid constraint"
	case registry.CodePayloadTooLarge:
		return "payload too large"
	case registry.CodeUnauthorized:
		return "unauthorized"
	case registry.CodeForbidden:
		return "forbidden"
	default:
		return "internal error"
	}
}
```
- [ ] Run `go test ./internal/api/` — expect PASS (this also greens Task 9.1's `middleware_test.go`).
- [ ] Commit: `git commit -am "feat(api): RFC 9457 problem+json mapper"`

---

### Task 9.3 — Auth middleware (`Authenticate`, `RequireScope`) + per-route `WithTimeout`

**Files**
- Modify: `internal/api/middleware.go`
- Modify: `internal/api/middleware_test.go`

- [ ] Add FAILING tests to `internal/api/middleware_test.go` (extend the import block with `"bytes"`, `"context"`, `"log/slog"`, `"strings"`, `"time"`, `"github.com/google/uuid"`, `"github.com/Jpgomesf/agent-skill-registry/internal/auth"`, `"github.com/Jpgomesf/agent-skill-registry/internal/config"`, `"github.com/Jpgomesf/agent-skill-registry/internal/store"`):
```go
type stubKeyStore struct{ key store.APIKey }

func (s stubKeyStore) GetByID(_ context.Context, id string) (store.APIKey, error) {
	if id != s.key.ID {
		return store.APIKey{}, store.ErrNotFound
	}
	return s.key, nil
}
func (s stubKeyStore) TouchLastUsed(context.Context, string, time.Time) error { return nil }

// handlersWithKey mints a real key and returns Handlers whose Authenticator
// resolves it. The plaintext bearer is returned for the caller to present.
func handlersWithKey(t *testing.T, scopes []string, anon bool) (*Handlers, string) {
	t.Helper()
	plaintext, id, hash, err := auth.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	ks := stubKeyStore{key: store.APIKey{ID: id, OwnerID: uuid.New(), KeyHash: hash, Scopes: scopes}}
	h := NewHandlers(nil, auth.NewAuthenticator(ks), config.Config{AnonReadEnabled: anon}, nil)
	return h, plaintext
}

func TestAuthenticateValidKeyAttachesPrincipal(t *testing.T) {
	h, key := handlersWithKey(t, []string{"reader"}, false)
	var ok bool
	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		p, present := principalFrom(r.Context())
		ok = present && p.Has(auth.ScopeReader)
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	h.Authenticate(next).ServeHTTP(httptest.NewRecorder(), req)
	if !ok {
		t.Fatal("principal not attached")
	}
}

func TestAuthenticateInvalidKeyIs401(t *testing.T) {
	h, _ := handlersWithKey(t, []string{"reader"}, false)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer skr_live_key_dead_beef")
	rec := httptest.NewRecorder()
	h.Authenticate(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestRequireScopeForbidden(t *testing.T) {
	h, key := handlersWithKey(t, []string{"reader"}, false)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	rec := httptest.NewRecorder()
	chain := h.Authenticate(h.RequireScope(auth.ScopePublisher)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	chain.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestRequireScopeAnonReaderAllowedWhenEnabled(t *testing.T) {
	h, _ := handlersWithKey(t, nil, true)
	req := httptest.NewRequest(http.MethodGet, "/", nil) // no Authorization
	rec := httptest.NewRecorder()
	called := false
	chain := h.Authenticate(h.RequireScope(auth.ScopeReader)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true })))
	chain.ServeHTTP(rec, req)
	if !called {
		t.Fatalf("anon reader must pass when enabled; status=%d", rec.Code)
	}
}

func TestRequireScopeAnonDisabledIs401(t *testing.T) {
	h, _ := handlersWithKey(t, nil, false)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	chain := h.Authenticate(h.RequireScope(auth.ScopeReader)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	chain.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestAuthorizationNeverLogged(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	h, key := handlersWithKey(t, []string{"reader"}, false)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	rec := httptest.NewRecorder()
	chain := RequestID(h.Authenticate(h.RequireScope(auth.ScopePublisher)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))))
	chain.ServeHTTP(rec, req)

	if strings.Contains(buf.String(), key) {
		t.Fatal("the bearer secret must never appear in logs")
	}
}

func TestWithTimeoutPropagatesDeadline(t *testing.T) {
	var had bool
	h := WithTimeout(30*time.Second)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, had = r.Context().Deadline()
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if !had {
		t.Fatal("want a context deadline set by WithTimeout")
	}
}

func TestWithTimeoutZeroIsNoop(t *testing.T) {
	var had bool
	h := WithTimeout(0)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, had = r.Context().Deadline()
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if had {
		t.Fatal("want no deadline when duration is zero")
	}
}
```
- [ ] Run `go test ./internal/api/` — expect FAIL: `undefined: (*Handlers).Authenticate`, `RequireScope`, `WithTimeout`, `principalFrom`.
- [ ] Add to `internal/api/middleware.go` (extend the import block with `"context"`, `"strings"`, `"time"`, and `"github.com/Jpgomesf/agent-skill-registry/internal/auth"` — `context`/`auth` are new because Task 9.1's `RequestID` no longer imports them). This task introduces the `principalKey` context key and `principalFrom` at their first use (keeping the 9.1/9.2 commit free of an unused const):
```go
// ctxKey namespaces api's private context values. The request id lives under
// observability's own key (RequestID/requestIDFrom delegate there); only the
// authenticated principal is stored under this key.
type ctxKey int

const principalKey ctxKey = iota

// principalFrom returns the authenticated principal attached by Authenticate.
func principalFrom(ctx context.Context) (auth.Principal, bool) {
	p, ok := ctx.Value(principalKey).(auth.Principal)
	return p, ok
}

// Authenticate resolves a present bearer token to a Principal. A missing token
// passes through anonymously (RequireScope then decides); a present but invalid
// or revoked token is a hard 401. The Authorization header is never logged.
func (h *Handlers) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bearer := bearerToken(r)
		if bearer == "" {
			next.ServeHTTP(w, r)
			return
		}
		p, err := h.auth.Authenticate(r.Context(), bearer)
		if err != nil {
			writeProblem(w, r, registry.Unauthorized("invalid or revoked API key"))
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
	})
}

// RequireScope gates a handler on a scope. Anonymous callers pass only when the
// required scope is reader and ANON_READ_ENABLED is set.
func (h *Handlers) RequireScope(s auth.Scope) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := principalFrom(r.Context())
			if !ok {
				if s == auth.ScopeReader && h.cfg.AnonReadEnabled {
					next.ServeHTTP(w, r)
					return
				}
				writeProblem(w, r, registry.Unauthorized("authentication required"))
				return
			}
			if !p.Has(s) {
				writeProblem(w, r, registry.Forbidden("missing required scope: "+string(s)))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// WithTimeout bounds each request's context to d (config.RequestTimeout for reads,
// config.UploadTimeout for publish), replacing any server-wide WriteTimeout. A
// non-positive duration disables the bound.
func WithTimeout(d time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if d <= 0 {
				next.ServeHTTP(w, r)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), d)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// bearerToken extracts the token from an "Authorization: Bearer <token>" header.
func bearerToken(r *http.Request) string {
	const prefix = "Bearer "
	v := r.Header.Get("Authorization")
	if len(v) > len(prefix) && strings.EqualFold(v[:len(prefix)], prefix) {
		return v[len(prefix):]
	}
	return ""
}
```
- [ ] Run `go test -race ./internal/api/` — expect PASS.
- [ ] Commit: `git commit -am "feat(api): bearer auth, scope gate, and per-route context timeout; never log authorization"`

---

### Task 9.4 — In-memory fakes harness + read handlers (`HandleListPacks/GetPack/ListVersions/GetVersion`)

**Files**
- Create: `internal/api/fakes_test.go`
- Create: `internal/api/reads.go`
- Create: `internal/api/reads_test.go`

- [ ] Create the shared harness `internal/api/fakes_test.go` (in-memory repos + blob backing a real `*registry.Service`; reused by Tasks 9.5/9.10):
```go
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
func (f *fakeBlob) Head(context.Context, string) (bool, error)                      { return true, nil }
func (f *fakeBlob) PresignGet(context.Context, string, string, time.Duration) (string, error) {
	return f.url, nil
}
func (f *fakeBlob) HealthCheck(context.Context) error { return nil }

// Repos required by registry.Deps but not exercised by read/resolve tests.
type fakeOwners struct{}

func (fakeOwners) Create(context.Context, string) (store.Owner, error)        { return store.Owner{}, nil }
func (fakeOwners) GetByID(context.Context, uuid.UUID) (store.Owner, error)    { return store.Owner{}, nil }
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
```
- [ ] Write the FAILING test `internal/api/reads_test.go` (defines the shared `routeGet` helper reused by Task 9.5):
```go
package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// routeGet mounts one handler on a chi router (to populate URL params) and serves
// a single GET, bypassing auth middleware.
func routeGet(h http.HandlerFunc, pattern, target string) *httptest.ResponseRecorder {
	r := chi.NewRouter()
	r.Get(pattern, h)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil).WithContext(context.Background()))
	return rec
}

func testHandlers(svc *registry.Service) *Handlers {
	return NewHandlers(svc, nil, config.Config{}, nil)
}

func TestHandleGetPack(t *testing.T) {
	id := uuid.New()
	svc := newTestService(
		&fakePacks{byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper", Description: "d"}}},
		&fakeVersions{forResolve: map[uuid.UUID][]store.Version{id: nil}},
		nil,
	)
	rec := routeGet(testHandlers(svc).HandleGetPack, "/v1/packs/{name}", "/v1/packs/web-scraper")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var pv registry.PackView
	if err := json.Unmarshal(rec.Body.Bytes(), &pv); err != nil {
		t.Fatalf("bad body: %v", err)
	}
	if pv.Name != "web-scraper" {
		t.Fatalf("name = %s", pv.Name)
	}
}

func TestHandleGetPackNotFound(t *testing.T) {
	svc := newTestService(&fakePacks{byName: map[string]store.Pack{}}, nil, nil)
	rec := routeGet(testHandlers(svc).HandleGetPack, "/v1/packs/{name}", "/v1/packs/ghost")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
}

func TestHandleGetVersion(t *testing.T) {
	id := uuid.New()
	v := store.Version{
		PackID: id, Version: "1.2.0", BlobDigest: "sha256:abc", SizeBytes: 7,
		Manifest: []byte(`{"name":"web-scraper","description":"d"}`), Files: []byte(`["SKILL.md"]`),
	}
	svc := newTestService(
		&fakePacks{byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper"}}},
		&fakeVersions{byVersion: map[string]store.Version{vkey(id, "1.2.0"): v}},
		nil,
	)
	rec := routeGet(testHandlers(svc).HandleGetVersion, "/v1/packs/{name}/versions/{version}", "/v1/packs/web-scraper/versions/1.2.0")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var view registry.VersionView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("bad body: %v", err)
	}
	if view.Version != "1.2.0" || view.Digest != "sha256:abc" {
		t.Fatalf("view = %+v", view)
	}
}

func TestHandleListVersions(t *testing.T) {
	id := uuid.New()
	rows := []store.Version{{
		PackID: id, Version: "1.0.0", ID: uuid.New(),
		Manifest: []byte(`{"name":"web-scraper","description":"d"}`), Files: []byte(`["SKILL.md"]`),
	}}
	svc := newTestService(
		&fakePacks{byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper"}}},
		&fakeVersions{list: rows},
		nil,
	)
	rec := routeGet(testHandlers(svc).HandleListVersions, "/v1/packs/{name}/versions", "/v1/packs/web-scraper/versions")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
}
```
- [ ] Run `go test ./internal/api/ -run 'TestHandleGetPack|TestHandleGetVersion|TestHandleListVersions'` — expect FAIL: `undefined: (*Handlers).HandleGetPack` etc.
- [ ] Implement `internal/api/reads.go` (declares `parseLimit` here, at its first use — `HandleListPacks`/`HandleListVersions` — so it is never an unused symbol at an earlier commit):
```go
package api

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
)

// parseLimit reads ?limit= (blank/invalid => 0, letting the service default it).
func parseLimit(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	return n
}

// HandleListPacks: GET /v1/packs?limit=&cursor=&q=
func (h *Handlers) HandleListPacks(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ListPacks(r.Context(), registry.ListPacksRequest{
		Limit:  parseLimit(r),
		Cursor: r.URL.Query().Get("cursor"),
		Query:  r.URL.Query().Get("q"),
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// HandleGetPack: GET /v1/packs/{name}
func (h *Handlers) HandleGetPack(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetPack(r.Context(), chi.URLParam(r, "name"))
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// HandleListVersions: GET /v1/packs/{name}/versions?limit=&cursor=&include_yanked=
func (h *Handlers) HandleListVersions(w http.ResponseWriter, r *http.Request) {
	includeYanked, _ := strconv.ParseBool(r.URL.Query().Get("include_yanked"))
	res, err := h.svc.ListVersions(r.Context(), registry.ListVersionsRequest{
		Name:          chi.URLParam(r, "name"),
		Limit:         parseLimit(r),
		Cursor:        r.URL.Query().Get("cursor"),
		IncludeYanked: includeYanked,
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// HandleGetVersion: GET /v1/packs/{name}/versions/{version}
func (h *Handlers) HandleGetVersion(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetVersion(r.Context(), chi.URLParam(r, "name"), chi.URLParam(r, "version"))
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
```
- [ ] Run `go test ./internal/api/ -run 'TestHandleGetPack|TestHandleGetVersion|TestHandleListVersions'` — expect PASS.
- [ ] Commit: `git commit -am "feat(api): read handlers for packs and versions"`

---

### Task 9.5 — Resolve + download handlers (302, no-store, yank Warning)

**Files**
- Create: `internal/api/resolve_download.go`
- Create: `internal/api/resolve_download_test.go`

- [ ] Write the FAILING test `internal/api/resolve_download_test.go` (reuses `routeGet`/`newTestService`):
```go
package api

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func TestHandleResolve(t *testing.T) {
	id := uuid.New()
	vs := []store.Version{
		{PackID: id, Version: "1.0.0", Major: 1, Minor: 0, Patch: 0, BlobDigest: "sha256:a"},
		{PackID: id, Version: "1.2.0", Major: 1, Minor: 2, Patch: 0, BlobDigest: "sha256:b"},
	}
	svc := newTestService(
		&fakePacks{byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper"}}},
		&fakeVersions{forResolve: map[uuid.UUID][]store.Version{id: vs}},
		nil,
	)
	rec := routeGet(testHandlers(svc).HandleResolve, "/v1/packs/{name}/resolve", "/v1/packs/web-scraper/resolve?constraint=^1.0.0")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleResolveInvalidConstraint(t *testing.T) {
	id := uuid.New()
	svc := newTestService(
		&fakePacks{byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper"}}},
		&fakeVersions{forResolve: map[uuid.UUID][]store.Version{id: nil}},
		nil,
	)
	rec := routeGet(testHandlers(svc).HandleResolve, "/v1/packs/{name}/resolve", "/v1/packs/web-scraper/resolve?constraint=@@@")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHandleDownloadYankedWarning(t *testing.T) {
	id := uuid.New()
	reason := "cve"
	v := store.Version{PackID: id, Version: "1.2.0", BlobDigest: "sha256:b", Yanked: true, YankedReason: &reason}
	svc := newTestService(
		&fakePacks{byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper"}}},
		&fakeVersions{byVersion: map[string]store.Version{vkey(id, "1.2.0"): v}},
		&fakeBlob{url: "https://minio.local/presigned"},
	)
	rec := routeGet(testHandlers(svc).HandleDownload, "/v1/packs/{name}/versions/{version}/download", "/v1/packs/web-scraper/versions/1.2.0/download")
	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "https://minio.local/presigned" {
		t.Fatalf("location = %q", loc)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("cache-control = %q", cc)
	}
	if warn := rec.Header().Get("Warning"); warn != `299 - "version yanked: cve"` {
		t.Fatalf("warning = %q", warn)
	}
}
```
- [ ] Run `go test ./internal/api/ -run 'TestHandleResolve|TestHandleDownload'` — expect FAIL: `undefined: (*Handlers).HandleResolve`.
- [ ] Implement `internal/api/resolve_download.go`:
```go
package api

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
)

// HandleResolve: GET /v1/packs/{name}/resolve?constraint= (blank => "latest").
func (h *Handlers) HandleResolve(w http.ResponseWriter, r *http.Request) {
	constraint := r.URL.Query().Get("constraint")
	if constraint == "" {
		constraint = "latest"
	}
	res, err := h.svc.Resolve(r.Context(), registry.ResolveRequest{
		Name:       chi.URLParam(r, "name"),
		Constraint: constraint,
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// HandleDownload: GET /v1/packs/{name}/versions/{version}/download.
// Responds 302 to a presigned S3 GET with Cache-Control: no-store. A yanked
// version still redirects but carries a Warning: 299 header.
func (h *Handlers) HandleDownload(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetDownload(r.Context(), chi.URLParam(r, "name"), chi.URLParam(r, "version"))
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	if res.Yanked {
		w.Header().Set("Warning", fmt.Sprintf(`299 - "version yanked: %s"`, res.YankReason))
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", res.URL)
	w.WriteHeader(http.StatusFound)
}
```
- [ ] Run `go test ./internal/api/ -run 'TestHandleResolve|TestHandleDownload'` — expect PASS.
- [ ] Commit: `git commit -am "feat(api): resolve and download handlers"`

---

### Task 9.6 — Publish handler (`HandlePublish`: MaxBytesReader, X-Pack-Version, 201/200 + Location + ETag)

**Files**
- Create: `internal/api/publish.go`
- Create: `internal/api/publish_test.go`

> The full publish pipeline (spool → validate → dedup PUT → tx insert) is exercised over real Postgres+MinIO in the Day-09 serve smoke test and Day-10 e2e. Here we unit-test the handler's pure-HTTP guard: a missing `X-Pack-Version` header short-circuits to 422 before the service is touched.

- [ ] Write the FAILING test `internal/api/publish_test.go`:
```go
package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

func TestHandlePublishMissingVersionHeaderIs422(t *testing.T) {
	h := NewHandlers(newTestService(nil, nil, nil), nil, config.Config{MaxUploadBytes: 1 << 20}, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/packs/web-scraper/versions", strings.NewReader("ignored"))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("name", "web-scraper")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rec := httptest.NewRecorder()
	h.HandlePublish(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
}
```
- [ ] Run `go test ./internal/api/ -run TestHandlePublish` — expect FAIL: `undefined: (*Handlers).HandlePublish`.
- [ ] Implement `internal/api/publish.go`:
```go
package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
)

// HandlePublish: POST /v1/packs/{name}/versions (publisher scope).
// Body is bounded by MaxBytesReader(cfg.MaxUploadBytes); the server computes the
// digest (X-Content-SHA256 is only cross-checked in the service). 201 on create,
// 200 on idempotent replay, with Location + ETag: "sha256:...".
func (h *Handlers) HandlePublish(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	version := r.Header.Get("X-Pack-Version")
	if version == "" {
		writeProblem(w, r, registry.Validation([]skillpack.FieldError{{
			Field: "X-Pack-Version", Reason: "required header is missing",
		}}))
		return
	}
	principal, _ := principalFrom(r.Context())
	body := http.MaxBytesReader(w, r.Body, h.cfg.MaxUploadBytes)
	res, err := h.svc.Publish(r.Context(), registry.PublishRequest{
		Name:      name,
		Version:   version,
		Principal: principal,
		ClientSHA: r.Header.Get("X-Content-SHA256"),
		Body:      body,
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	w.Header().Set("ETag", `"`+res.Version.Digest+`"`)
	w.Header().Set("Location", "/v1/packs/"+name+"/versions/"+res.Version.Version)
	status := http.StatusCreated
	if !res.Created {
		status = http.StatusOK
	}
	writeJSON(w, status, res.Version)
}
```
- [ ] Run `go test ./internal/api/ -run TestHandlePublish` — expect PASS.
- [ ] Commit: `git commit -am "feat(api): publish handler with MaxBytesReader, ETag and Location"`

---

### Task 9.7 — Yank handler (`HandleYank`: Warning header on yank)

**Files**
- Create: `internal/api/yank.go`
- Create: `internal/api/yank_test.go`

- [ ] Write the FAILING test `internal/api/yank_test.go`:
```go
package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

func TestHandleYankRejectsMalformedBody(t *testing.T) {
	h := NewHandlers(newTestService(nil, nil, nil), nil, config.Config{}, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/packs/web-scraper/versions/1.2.0/yank", strings.NewReader("{"))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("name", "web-scraper")
	rctx.URLParams.Add("version", "1.2.0")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rec := httptest.NewRecorder()
	h.HandleYank(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
}
```
- [ ] Run `go test ./internal/api/ -run TestHandleYank` — expect FAIL: `undefined: (*Handlers).HandleYank`.
- [ ] Implement `internal/api/yank.go`:
```go
package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
)

type yankBody struct {
	Yanked bool   `json:"yanked"`
	Reason string `json:"reason"`
}

// HandleYank: POST /v1/packs/{name}/versions/{version}/yank (publisher + owner,
// enforced in the service). A successful yank mirrors the download-time Warning.
func (h *Handlers) HandleYank(w http.ResponseWriter, r *http.Request) {
	var body yankBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, r, registry.Validation([]skillpack.FieldError{{Field: "body", Reason: "invalid JSON"}}))
		return
	}
	principal, _ := principalFrom(r.Context())
	view, err := h.svc.Yank(r.Context(), registry.YankRequest{
		Name:      chi.URLParam(r, "name"),
		Version:   chi.URLParam(r, "version"),
		Yanked:    body.Yanked,
		Reason:    body.Reason,
		Principal: principal,
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	if view.Yanked {
		w.Header().Set("Warning", fmt.Sprintf(`299 - "version yanked: %s"`, view.YankedReason))
	}
	writeJSON(w, http.StatusOK, view)
}
```
- [ ] Run `go test ./internal/api/ -run TestHandleYank` — expect PASS.
- [ ] Commit: `git commit -am "feat(api): yank handler with warning header"`

---

### Task 9.8 — Create-key handler (`HandleCreateKey`: POST /v1/keys, admin)

**Files**
- Create: `internal/api/keys.go`
- Create: `internal/api/keys_test.go`

- [ ] Write the FAILING test `internal/api/keys_test.go`:
```go
package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

func TestHandleCreateKeyRejectsMalformedBody(t *testing.T) {
	h := NewHandlers(newTestService(nil, nil, nil), nil, config.Config{}, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/keys", strings.NewReader("not json"))
	rec := httptest.NewRecorder()
	h.HandleCreateKey(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
}

func TestHandleCreateKeyRequiresOwner(t *testing.T) {
	h := NewHandlers(newTestService(nil, nil, nil), nil, config.Config{}, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/keys", strings.NewReader(`{"name":"ci"}`))
	rec := httptest.NewRecorder()
	h.HandleCreateKey(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
}
```
- [ ] Run `go test ./internal/api/ -run TestHandleCreateKey` — expect FAIL: `undefined: (*Handlers).HandleCreateKey`.
- [ ] Implement `internal/api/keys.go`:
```go
package api

import (
	"encoding/json"
	"net/http"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/skillpack"
)

type createKeyBody struct {
	Owner  string   `json:"owner"`
	Name   string   `json:"name"`
	Scopes []string `json:"scopes"`
}

// HandleCreateKey: POST /v1/keys (admin scope enforced by the route). The
// plaintext is returned once and never persisted or logged.
func (h *Handlers) HandleCreateKey(w http.ResponseWriter, r *http.Request) {
	var body createKeyBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, r, registry.Validation([]skillpack.FieldError{{Field: "body", Reason: "invalid JSON"}}))
		return
	}
	if body.Owner == "" {
		writeProblem(w, r, registry.Validation([]skillpack.FieldError{{Field: "owner", Reason: "required"}}))
		return
	}
	scopes := make([]auth.Scope, 0, len(body.Scopes))
	for _, s := range body.Scopes {
		scopes = append(scopes, auth.Scope(s))
	}
	res, err := h.svc.CreateKey(r.Context(), registry.CreateKeyRequest{
		OwnerName: body.Owner,
		Name:      body.Name,
		Scopes:    scopes,
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":     res.KeyID,
		"key":    res.Plaintext,
		"scopes": res.Scopes,
	})
}
```
- [ ] Run `go test ./internal/api/ -run TestHandleCreateKey` — expect PASS.
- [ ] Commit: `git commit -am "feat(api): create-key handler (POST /v1/keys)"`

---

### Task 9.9 — FULL OpenAPI document + `HandleOpenAPI` (the served-contract gap)

**Files**
- Create: `internal/api/openapi.yaml`
- Create: `internal/api/openapi.go`

- [ ] Author the FULL contract `internal/api/openapi.yaml` — all 10 operations (contracts §4) plus the RFC 9457 Problem schema and the response views. Vacuum lint + kin-openapi contract tests are added by Day 10:
```yaml
openapi: 3.1.0
info:
  title: agent-skill-registry
  version: "1.0.0"
  description: Versioned agent skill pack registry — publish, semver-resolve, presigned download.
servers:
  - url: /
paths:
  /v1/openapi.yaml:
    get:
      operationId: getOpenAPI
      summary: This OpenAPI document (public).
      responses:
        "200": { description: The OpenAPI document. }
  /v1/packs:
    get:
      operationId: listPacks
      summary: List packs (keyset paginated).
      parameters:
        - { name: limit, in: query, required: false, schema: { type: integer } }
        - { name: cursor, in: query, required: false, schema: { type: string } }
        - { name: q, in: query, required: false, schema: { type: string } }
      responses:
        "200":
          description: A page of packs.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/PackPage" }
        "401": { $ref: "#/components/responses/Problem" }
  /v1/packs/{name}:
    get:
      operationId: getPack
      summary: Get pack metadata with computed latest version.
      parameters:
        - { name: name, in: path, required: true, schema: { type: string } }
      responses:
        "200":
          description: Pack metadata.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/PackView" }
        "404": { $ref: "#/components/responses/Problem" }
  /v1/packs/{name}/versions:
    get:
      operationId: listVersions
      summary: List versions for a pack.
      parameters:
        - { name: name, in: path, required: true, schema: { type: string } }
        - { name: limit, in: query, required: false, schema: { type: integer } }
        - { name: cursor, in: query, required: false, schema: { type: string } }
        - { name: include_yanked, in: query, required: false, schema: { type: boolean } }
      responses:
        "200":
          description: A page of versions.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/VersionPage" }
        "404": { $ref: "#/components/responses/Problem" }
    post:
      operationId: publish
      summary: Publish a new immutable version (publisher scope).
      parameters:
        - { name: name, in: path, required: true, schema: { type: string } }
        - { name: X-Pack-Version, in: header, required: true, schema: { type: string } }
        - { name: X-Content-SHA256, in: header, required: false, schema: { type: string } }
      requestBody:
        required: true
        content:
          application/gzip:
            schema: { type: string, format: binary }
      responses:
        "201":
          description: Created.
          headers:
            Location: { schema: { type: string } }
            ETag: { schema: { type: string } }
          content:
            application/json:
              schema: { $ref: "#/components/schemas/VersionView" }
        "200":
          description: Idempotent replay (identical digest).
          content:
            application/json:
              schema: { $ref: "#/components/schemas/VersionView" }
        "409": { $ref: "#/components/responses/Problem" }
        "413": { $ref: "#/components/responses/Problem" }
        "422": { $ref: "#/components/responses/Problem" }
  /v1/packs/{name}/versions/{version}:
    get:
      operationId: getVersion
      summary: Get a single version's metadata.
      parameters:
        - { name: name, in: path, required: true, schema: { type: string } }
        - { name: version, in: path, required: true, schema: { type: string } }
      responses:
        "200":
          description: Version metadata.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/VersionView" }
        "404": { $ref: "#/components/responses/Problem" }
  /v1/packs/{name}/versions/{version}/download:
    get:
      operationId: download
      summary: Redirect (302) to a presigned download URL.
      parameters:
        - { name: name, in: path, required: true, schema: { type: string } }
        - { name: version, in: path, required: true, schema: { type: string } }
      responses:
        "302":
          description: Redirect to a presigned GET URL.
          headers:
            Location: { schema: { type: string } }
            Cache-Control: { schema: { type: string } }
            Warning: { schema: { type: string } }
        "404": { $ref: "#/components/responses/Problem" }
  /v1/packs/{name}/versions/{version}/yank:
    post:
      operationId: yank
      summary: Toggle the yanked flag (publisher + owner).
      parameters:
        - { name: name, in: path, required: true, schema: { type: string } }
        - { name: version, in: path, required: true, schema: { type: string } }
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/YankRequest" }
      responses:
        "200":
          description: Updated version view.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/VersionView" }
        "403": { $ref: "#/components/responses/Problem" }
        "404": { $ref: "#/components/responses/Problem" }
  /v1/packs/{name}/resolve:
    get:
      operationId: resolve
      summary: Resolve a semver constraint to a concrete version.
      parameters:
        - { name: name, in: path, required: true, schema: { type: string } }
        - { name: constraint, in: query, required: false, schema: { type: string } }
      responses:
        "200":
          description: Resolved version.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/ResolveResult" }
        "400": { $ref: "#/components/responses/Problem" }
        "404": { $ref: "#/components/responses/Problem" }
  /v1/keys:
    post:
      operationId: createKey
      summary: Mint an API key (admin scope). The plaintext is shown once.
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/CreateKeyRequest" }
      responses:
        "201":
          description: Created key (plaintext shown once).
          content:
            application/json:
              schema: { $ref: "#/components/schemas/CreateKeyResponse" }
        "403": { $ref: "#/components/responses/Problem" }
        "422": { $ref: "#/components/responses/Problem" }
components:
  responses:
    Problem:
      description: RFC 9457 problem+json error.
      content:
        application/problem+json:
          schema: { $ref: "#/components/schemas/Problem" }
  schemas:
    Problem:
      type: object
      required: [type, title, status]
      properties:
        type: { type: string }
        title: { type: string }
        status: { type: integer }
        detail: { type: string }
        request_id: { type: string }
        errors:
          type: array
          items:
            type: object
            properties:
              field: { type: string }
              reason: { type: string }
    Manifest:
      type: object
      required: [name, description]
      properties:
        name: { type: string }
        description: { type: string }
        version: { type: string }
        license: { type: string }
        keywords: { type: array, items: { type: string } }
    VersionView:
      type: object
      required: [name, version, digest, size_bytes, manifest, files, yanked, published_at, published_by, download_url]
      properties:
        name: { type: string }
        version: { type: string }
        digest: { type: string }
        size_bytes: { type: integer }
        manifest: { $ref: "#/components/schemas/Manifest" }
        files: { type: array, items: { type: string } }
        yanked: { type: boolean }
        yanked_reason: { type: string }
        published_at: { type: string, format: date-time }
        published_by: { type: string }
        download_url: { type: string }
    PackView:
      type: object
      required: [name, description, created_at]
      properties:
        name: { type: string }
        description: { type: string }
        latest_version: { type: [string, "null"] }
        created_at: { type: string, format: date-time }
    PackPage:
      type: object
      required: [items]
      properties:
        items: { type: array, items: { $ref: "#/components/schemas/PackView" } }
        next_cursor: { type: [string, "null"] }
    VersionPage:
      type: object
      required: [items]
      properties:
        items: { type: array, items: { $ref: "#/components/schemas/VersionView" } }
        next_cursor: { type: [string, "null"] }
    ResolveResult:
      type: object
      required: [constraint, resolved, digest, download_url]
      properties:
        constraint: { type: string }
        resolved: { type: string }
        digest: { type: string }
        download_url: { type: string }
    YankRequest:
      type: object
      required: [yanked]
      properties:
        yanked: { type: boolean }
        reason: { type: string }
    CreateKeyRequest:
      type: object
      required: [owner]
      properties:
        owner: { type: string }
        name: { type: string }
        scopes: { type: array, items: { type: string, enum: [reader, publisher, admin] } }
    CreateKeyResponse:
      type: object
      required: [id, key, scopes]
      properties:
        id: { type: string }
        key: { type: string }
        scopes: { type: array, items: { type: string } }
```
- [ ] Implement `internal/api/openapi.go`:
```go
package api

import (
	_ "embed"
	"net/http"
)

// OpenAPISpec is the embedded OpenAPI 3.1 document. Callers pass it to
// NewHandlers so HandleOpenAPI can serve it; the composition root wires it in
// cmd/registry/serve.go.
//
//go:embed openapi.yaml
var OpenAPISpec []byte

// HandleOpenAPI serves the embedded OpenAPI document (public per contracts §4).
func (h *Handlers) HandleOpenAPI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write(h.openapi)
}
```
- [ ] Run `go build ./internal/api/` — expect success (embed resolves).
- [ ] Commit: `git commit -am "feat(api): full OpenAPI document embedded and served at /v1/openapi.yaml"`

---

### Task 9.10 — Router (`NewRouter`): mount all routes, middleware, metrics, per-route timeouts

**Files**
- Create: `internal/api/router.go`
- Create: `internal/api/router_test.go`

- [ ] Write the FAILING test `internal/api/router_test.go`:
```go
package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func passthroughMetrics(next http.Handler) http.Handler { return next }

func routerHandlers(t *testing.T, anon bool) *Handlers {
	t.Helper()
	id := uuid.New()
	svc := newTestService(
		&fakePacks{
			byName: map[string]store.Pack{"web-scraper": {ID: id, Name: "web-scraper"}},
			list:   []store.Pack{{ID: id, Name: "web-scraper"}},
		},
		&fakeVersions{
			forResolve: map[uuid.UUID][]store.Version{id: nil},
			byVersion: map[string]store.Version{
				vkey(id, "1.0.0"): {PackID: id, Version: "1.0.0", BlobDigest: "sha256:a"},
			},
		},
		&fakeBlob{url: "https://minio.local/presigned"},
	)
	// Authenticator with no valid keys — fine, these tests use anon or expect 401.
	authr := auth.NewAuthenticator(fakeKeys{})
	return NewHandlers(svc, authr, config.Config{AnonReadEnabled: anon}, OpenAPISpec)
}

func TestRouterOpenAPIPublic(t *testing.T) {
	router := NewRouter(routerHandlers(t, false), config.Config{}, passthroughMetrics)
	srv := httptest.NewServer(router)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/v1/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

func TestRouterListPacksUnauthorizedWhenAnonDisabled(t *testing.T) {
	router := NewRouter(routerHandlers(t, false), config.Config{}, passthroughMetrics)
	srv := httptest.NewServer(router)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/v1/packs")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestRouterDownloadRedirectsWithAnon(t *testing.T) {
	router := NewRouter(routerHandlers(t, true), config.Config{}, passthroughMetrics)
	srv := httptest.NewServer(router)
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(srv.URL + "/v1/packs/web-scraper/versions/1.0.0/download")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want 302", resp.StatusCode)
	}
}
```
- [ ] Run `go test ./internal/api/ -run TestRouter` — expect FAIL: `undefined: NewRouter`.
- [ ] Implement `internal/api/router.go`:
```go
package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
)

// NewRouter builds the business :8080 router (contracts §4). httpMetrics is the
// observability HTTP RED middleware (templated route); it is passed in to keep
// internal/api decoupled from internal/observability. Reads use RequestTimeout;
// publish uses UploadTimeout.
func NewRouter(h *Handlers, cfg config.Config, httpMetrics func(http.Handler) http.Handler) http.Handler {
	r := chi.NewRouter()
	r.Use(RequestID)
	r.Use(Recoverer)
	if httpMetrics != nil {
		r.Use(httpMetrics)
	}

	reqTimeout := WithTimeout(cfg.RequestTimeout)
	upTimeout := WithTimeout(cfg.UploadTimeout)

	r.Route("/v1", func(r chi.Router) {
		// Public: the OpenAPI contract (no auth).
		r.Get("/openapi.yaml", h.HandleOpenAPI)

		r.Group(func(r chi.Router) {
			r.Use(h.Authenticate)
			reader := h.RequireScope(auth.ScopeReader)
			publisher := h.RequireScope(auth.ScopePublisher)
			admin := h.RequireScope(auth.ScopeAdmin)

			r.With(reqTimeout, reader).Get("/packs", h.HandleListPacks)
			r.With(reqTimeout, reader).Get("/packs/{name}", h.HandleGetPack)
			r.With(reqTimeout, reader).Get("/packs/{name}/versions", h.HandleListVersions)
			r.With(reqTimeout, reader).Get("/packs/{name}/versions/{version}", h.HandleGetVersion)
			r.With(reqTimeout, reader).Get("/packs/{name}/versions/{version}/download", h.HandleDownload)
			r.With(reqTimeout, reader).Get("/packs/{name}/resolve", h.HandleResolve)

			r.With(upTimeout, publisher).Post("/packs/{name}/versions", h.HandlePublish)
			r.With(reqTimeout, publisher).Post("/packs/{name}/versions/{version}/yank", h.HandleYank)
			r.With(reqTimeout, admin).Post("/keys", h.HandleCreateKey)
		})
	})
	return r
}
```
- [ ] Run `go test -race ./internal/api/` — expect PASS (all api unit tests).
- [ ] Run `golangci-lint run ./internal/api/...` — expect clean.
- [ ] Commit: `git commit -am "feat(api): router mounting all routes with auth, timeouts and metrics"`

---

### Task 9.11 — wire.go: build the Authenticator (extend the Day-07 composition glue)

**Files**
- Modify: `cmd/registry/wire.go`

> `openStore` and `newService(db, bs, m, cfg)` already exist (Day 07). This task adds only the Authenticator builder used by the serve composition; `newService` is already shaped to accept the real blob store + `registry.Metrics`, so no change to it is needed.

- [ ] **Modify** `cmd/registry/wire.go` — after the closing brace of the `newService` function, add:
```go
// newAuthenticator builds the bearer-token Authenticator over the api-keys repo.
// *store.APIKeyRepo satisfies auth.KeyStore structurally (GetByID + TouchLastUsed).
func newAuthenticator(db *store.DB) *auth.Authenticator {
	return auth.NewAuthenticator(store.NewAPIKeyRepo(db.Pool))
}
```
- [ ] Ensure the `wire.go` import block contains `"github.com/Jpgomesf/agent-skill-registry/internal/auth"` and `"github.com/Jpgomesf/agent-skill-registry/internal/store"` (add `auth` if the Day-07 file lacks it).
- [ ] Run `go build ./cmd/registry/` — expect success.
- [ ] Commit: `git commit -am "feat(cmd): build the auth Authenticator in the composition glue"`

---

### Task 9.12 — serve bootstrap: full dual-listener composition + Bootstrap + graceful drain

**Files**
- Modify: `cmd/registry/serve.go` (replace the Day-01 admin-only `serve` with the full composition)
- Modify: `cmd/registry/main.go` (point the `serve` case at `runServe`)
- Create: `cmd/registry/serve_http_integration_test.go`

- [ ] Add the OTel HTTP instrumentation dep — this is what makes `otelhttp.NewHandler` (imported by `serve.go` below) resolve; without it Day 09 fails to build. Day 09 is a go.mod modifier (add-deps-only), so: `go get go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp@latest && go mod tidy`.
- [ ] **Modify** `cmd/registry/serve.go` — keep `adminMux()` (its Day-01 test stays green) and **replace the entire `func serve(cfg config.Config, logger *slog.Logger) error { … }`** with `runServe` + the composition `serveHTTP`. Set the import block to:
```go
import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/Jpgomesf/agent-skill-registry/internal/api"
	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/observability"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)
```
and add:
```go
// runServe is the `registry serve` entrypoint: load config, build the logger,
// then run the full composition until SIGINT/SIGTERM.
func runServe(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	logger := newLogger(os.Stdout, cfg.LogLevel)
	return serveHTTP(ctx, cfg, logger)
}

// serveHTTP composes and runs the registry: correlated slog, tracer provider,
// store, blob, Prometheus metrics, the registry.Service (metrics injected), the
// Authenticator, the admin-key Bootstrap, the business router (otelhttp root
// span + metrics middleware), and dual :8080/:9090 listeners with a readiness
// poller and graceful drain. Split from runServe so the smoke test can inject a
// testcontainer-backed config.
func serveHTTP(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Correlated structured logging (injects trace_id/request_id).
	slog.SetDefault(slog.New(observability.NewCorrelationHandler(logger.Handler())))

	// Tracing: OTLP exporter when configured, no-op otherwise.
	tp, err := observability.NewTracerProvider(ctx, cfg)
	if err != nil {
		return fmt.Errorf("tracing: %w", err)
	}
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		_ = tp.Shutdown(sctx)
	}()

	db, err := openStore(ctx, cfg)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer db.Close()

	bs, err := blob.NewS3Store(ctx, cfg)
	if err != nil {
		return fmt.Errorf("blob: %w", err)
	}

	reg := prometheus.NewRegistry()
	metrics := observability.NewMetrics(reg)
	metrics.SetBuildInfo("dev", "none", runtime.Version())
	reg.MustRegister(observability.NewPoolCollector(db.Pool))

	svc := newService(db, bs, metrics, cfg) // registry.Metrics seam injected
	authr := newAuthenticator(db)

	if err := registry.Bootstrap(ctx,
		store.NewOwnerRepo(db.Pool), store.NewAPIKeyRepo(db.Pool),
		registry.NewTxRunner(db), cfg.AdminKeyBootstrap); err != nil {
		return fmt.Errorf("bootstrap admin key: %w", err)
	}

	handlers := api.NewHandlers(svc, authr, cfg, api.OpenAPISpec)
	router := api.NewRouter(handlers, cfg, metrics.HTTPMiddleware)
	businessHandler := otelhttp.NewHandler(router, "http.server",
		otelhttp.WithMessageEvents(otelhttp.ReadEvents, otelhttp.WriteEvents))

	health := observability.NewHealth(db, bs)
	go health.Poll(ctx, 5*time.Second)

	apiSrv := &http.Server{Addr: cfg.APIAddr, Handler: businessHandler, ReadHeaderTimeout: 5 * time.Second}
	adminSrv := &http.Server{Addr: cfg.AdminAddr, Handler: observability.AdminHandler(reg, health), ReadHeaderTimeout: 5 * time.Second}

	errCh := make(chan error, 2)
	go func() {
		if e := apiSrv.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
			errCh <- fmt.Errorf("api listener: %w", e)
		}
	}()
	go func() {
		if e := adminSrv.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
			errCh <- fmt.Errorf("admin listener: %w", e)
		}
	}()
	logger.Info("registry listening", "api", cfg.APIAddr, "admin", cfg.AdminAddr)

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received; draining")
	case e := <-errCh:
		return e
	}

	// Drain: flip readiness to false so /readyz sheds new traffic, then shut down.
	health.SetDraining(true)
	sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	_ = apiSrv.Shutdown(sctx)
	_ = adminSrv.Shutdown(sctx)
	return nil
}
```
- [ ] **Modify** `cmd/registry/main.go` — in the `switch args[0]` block, replace the `case "serve":` body (Day-01 loaded cfg+logger and called `serve(cfg, logger)`) with:
```go
	case "serve":
		return runServe(context.Background())
```
Add `"context"` to `main.go`'s import block if it is not already present. (`newLogger`/`parseLevel` remain used by `runServe` and their Day-01 tests.)
- [ ] Run `go build ./... && go vet ./...` — expect success. Run `go test ./cmd/registry/ -run 'TestAdminMux|TestRun|TestParseLevel|TestNewLogger'` — the Day-01/07 cmd tests still PASS.
- [ ] Write the FAILING smoke test `cmd/registry/serve_http_integration_test.go` (real Postgres + MinIO; the testcontainers modules are already required by Days 02/03):
```go
//go:build integration

package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go/modules/minio"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

func TestServeHTTPSmoke(t *testing.T) {
	ctx := context.Background()

	pg, err := postgres.Run(ctx, "postgres:16-alpine",
		postgres.WithDatabase("registry"), postgres.WithUsername("registry"), postgres.WithPassword("registry"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("5432/tcp").WithStartupTimeout(60*time.Second)))
	if err != nil {
		t.Fatalf("postgres: %v", err)
	}
	defer func() { _ = pg.Terminate(ctx) }()
	dbURL, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}

	mio, err := minio.Run(ctx, "minio/minio:latest")
	if err != nil {
		t.Fatalf("minio: %v", err)
	}
	defer func() { _ = mio.Terminate(ctx) }()
	s3Endpoint, err := mio.ConnectionString(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s3Endpoint = "http://" + s3Endpoint

	if err := store.MigrateUp(ctx, dbURL); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	cfg := config.Config{
		APIAddr: "127.0.0.1:18080", AdminAddr: "127.0.0.1:19090",
		DatabaseURL:      dbURL,
		S3Endpoint:       s3Endpoint,
		S3Bucket:         "skills",
		S3Region:         "us-east-1",
		S3AccessKeyID:    mio.Username,
		S3SecretAccessKey: mio.Password,
		PresignTTL:       5 * time.Minute,
		RequestTimeout:   30 * time.Second,
		UploadTimeout:    60 * time.Second,
		ShutdownTimeout:  10 * time.Second,
		LogLevel:         "error",
	}
	ensureBucket(t, ctx, cfg)

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- serveHTTP(runCtx, cfg, newLogger(io.Discard, "error")) }()
	waitReady(t, "http://127.0.0.1:19090/readyz")

	// OpenAPI is public.
	if code := getCode(t, "http://127.0.0.1:18080/v1/openapi.yaml"); code != http.StatusOK {
		t.Fatalf("openapi status = %d, want 200", code)
	}
	// Reads require auth (anon disabled by default).
	if code := getCode(t, "http://127.0.0.1:18080/v1/packs"); code != http.StatusUnauthorized {
		t.Fatalf("packs status = %d, want 401", code)
	}
	// Liveness on the admin listener.
	if code := getCode(t, "http://127.0.0.1:19090/healthz"); code != http.StatusOK {
		t.Fatalf("healthz status = %d, want 200", code)
	}

	cancel() // triggers graceful drain
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serveHTTP returned: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serveHTTP did not drain in time")
	}
}

func ensureBucket(t *testing.T, ctx context.Context, cfg config.Config) {
	t.Helper()
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(cfg.S3Region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cfg.S3AccessKeyID, cfg.S3SecretAccessKey, "")))
	if err != nil {
		t.Fatal(err)
	}
	cli := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(cfg.S3Endpoint)
		o.UsePathStyle = true
	})
	_, err = cli.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(cfg.S3Bucket)})
	if err != nil {
		t.Fatalf("create bucket: %v", err)
	}
}

func waitReady(t *testing.T, url string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatal(fmt.Sprintf("service not ready: %s", url))
}

func getCode(t *testing.T, url string) int {
	t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}
```
- [ ] Run `go test -race -tags=integration ./cmd/registry/ -run TestServeHTTPSmoke` — expect PASS (openapi 200, packs 401, healthz 200, clean drain). If `minio.Username`/`minio.Password` field names differ in the pinned testcontainers module version, read them from the module's documented accessors and adjust — the invariant is: create the bucket with the same creds `serveHTTP` uses.
- [ ] Run `go build ./... && go vet ./... && golangci-lint run` — expect clean (the `go get` above resolved otelhttp, so the import compiles and `go mod tidy` left go.mod/go.sum consistent).
- [ ] Commit: `git commit -am "feat(cmd): full serve composition with dual listeners, bootstrap, and graceful drain"`

---

### Milestone exit — prove the green build

- [ ] `cd ../asr-day-09`
- [ ] `go build ./...` — compiles; `internal/api` has exactly one declaration each of `Handlers`, `NewHandlers`, `NewRouter`, `Problem`, `writeProblem`, `RequestID`, `Authenticate`, `RequireScope`, `WithTimeout`, `Recoverer` (triple-build ended). go.mod carries the two Day-09 deps (`go-chi/chi/v5`, `otelhttp`) and nothing else new.
- [ ] `go vet ./...` — clean.
- [ ] `golangci-lint run` — zero findings (in particular, `unused`: `parseLimit` lives in `reads.go` and `principalFrom`/`principalKey` in `middleware.go` Task 9.3, each declared at its first use — no unused symbol at any intermediate commit).
- [ ] `go test -race ./internal/api/... ./cmd/registry/...` — all unit tests PASS (problem mapper, request-id/recoverer, auth+scope+timeout, read/resolve/download handlers, publish/yank/create-key guard paths, router incl. public OpenAPI + 401 gate + 302 download).
- [ ] `go test -race -tags=integration ./cmd/registry/ -run TestServeHTTPSmoke` — real Postgres+MinIO: `runServe` composition serves `/v1/openapi.yaml` (200), gates `/v1/packs` (401), answers admin `/healthz` (200), and drains cleanly on cancel.
- [ ] Contract-fidelity checks:
  - Every non-2xx is `application/problem+json` with the machine `Code` as the last `type` segment and a `request_id` (`problem.go`).
  - **Request-id correlation seam wired:** `api.RequestID` stamps the id via `observability.ContextWithRequestID` and `api.requestIDFrom` reads it via `observability.RequestIDFromContext`, so the id `NewCorrelationHandler` writes onto every slog line is the same id echoed in the `X-Request-Id` header and the problem body (Fix 2 / Day-08 handoff mandate) — `api` imports `observability`, cycle-free.
  - `Authorization` never logged (`TestAuthorizationNeverLogged`); download 302 sets `Cache-Control: no-store` and a `Warning: 299` on yanked pins.
  - Domain metrics are live in production: `serveHTTP` injects `observability.NewMetrics(reg)` into `newService` (the `registry.Metrics` seam) and mounts `metrics.HTTPMiddleware` on the business router (Issue 3).
  - `registry.Bootstrap(ADMIN_KEY_BOOTSTRAP)` is called in `serveHTTP` before listeners accept traffic — no `// TODO(serve)` survives (Issue 6).
  - Per-route context timeouts: reads use `RequestTimeout`, publish uses `UploadTimeout`; no global `WriteTimeout` (Issue 5).
  - `GET /v1/openapi.yaml` serves the FULL embedded document — all 10 operations + Problem schema (Issues 4/15).
- [ ] Open a PR from `feat/day-09-api-http`; hand to the validation agent. On approval and green build, merge and `git worktree remove ../asr-day-09`.

---

## Milestone: Day 10 — Deploy, CI hardening, docs & demo

> **Worktree/branch setup:** from the integrated mainline run `git worktree add ../asr-day-10 -b feat/day-10-deploy-docs origin/main` (Days 01–09 merged). All commands run from inside `../asr-day-10`. Module path `github.com/Jpgomesf/agent-skill-registry`, binary `registry` at `cmd/registry`. Do **not** add `Co-Authored-By` trailers. Conventional Commits. `golangci-lint run` before every Go commit. A validation agent reviews before merge; the milestone is done only when the exit checklist is green.
>
> This is the ship milestone: mostly infra/docs/CI, so most "tests" are exact before/after command gates (`red:` a missing file/target → `green:` a passing gate), not new Go units. The two genuine Go TDD units are **Task 10.10** (kin-openapi contract test) and **Task 10.11** (the end-to-end integration test that publishes the real example pack through the whole stack). Files listed under **Modify** are owned by earlier milestones — change them only with the anchored insertion shown; never recreate them.

### Preconditions (already merged — reference verbatim, do NOT redeclare)

- **Day 01** — `internal/config.Config` (env-tagged fields per contracts §2.1: `APIAddr, AdminAddr, DatabaseURL, S3Endpoint, S3Bucket, S3Region, S3AccessKeyID, S3SecretAccessKey, OTELExporterOTLPEndpoint, LogLevel, MaxUploadBytes, MaxUncompressedBytes, MaxTarballFiles, PresignTTL, RequestTimeout, UploadTimeout, ShutdownTimeout, AnonReadEnabled, AdminKeyBootstrap`); `config.Load()`; `cmd/registry` binary with `serve | migrate | keys` subcommands; the **stub** `README.md`, `Makefile`, `.golangci.yml`, `.github/workflows/ci.yaml`, `docker-compose.yaml` (registry + postgres + minio only).
- **Day 02** — `store.Open(ctx, databaseURL) (*store.DB, error)`, `(*store.DB).Pool`, `(*store.DB).Close()`; `store.MigrateUp(ctx, databaseURL) error`; free repo constructors `store.NewOwnerRepo/NewAPIKeyRepo/NewPackRepo/NewBlobRepo/NewVersionRepo(q store.Queryer)` (a `*pgxpool.Pool` satisfies `store.Queryer`); `store.APIKey`.
- **Day 03** — `blob.Store` interface, `blob.NewS3Store(ctx, cfg config.Config) (*blob.S3Store, error)`.
- **Day 04** — `skillpack.Validate(r io.Reader, packName, expectedVersion string, limits skillpack.Limits) (skillpack.ValidateResult, error)`, `skillpack.Limits{MaxUncompressedBytes int64; MaxTarballFiles int}`.
- **Day 05** — `auth.NewAuthenticator(keys auth.KeyStore) *auth.Authenticator`; `auth.KeyStore` (satisfied by `*store.APIKeyRepo`); `auth.Scope` + `auth.ScopeReader/ScopePublisher/ScopeAdmin`.
- **Day 06** — `registry.Config{MaxUploadBytes, MaxUncompressedBytes int64; MaxTarballFiles int; PresignTTL time.Duration}`; `registry.Deps`; `registry.NewService(d registry.Deps) *registry.Service`; `registry.NewTxRunner(db *store.DB) registry.TxRunner`; `registry.Metrics` seam (nil → nopMetrics); repo interfaces (`registry.PackRepo/VersionRepo/BlobRepo/OwnerRepo/APIKeyRepo`); error `Code` values with stable machine strings `pack_not_found, version_not_found, no_matching_version, version_conflict, validation_failed, invalid_constraint, payload_too_large, unauthorized, forbidden, internal`.
- **Day 07** — `(*registry.Service).CreateKey(ctx, registry.CreateKeyRequest{OwnerName, Name string; Scopes []auth.Scope}) (registry.CreateKeyResult{Plaintext, KeyID string; Scopes []auth.Scope}, error)`; `registry.Bootstrap(ctx, owners registry.OwnerRepo, keys registry.APIKeyRepo, tx registry.TxRunner, adminKey string) error`.
- **Day 08** — `observability.NewMetrics(reg *prometheus.Registry) *observability.Metrics` (structurally satisfies `registry.Metrics`); `(*observability.Metrics).HTTPMiddleware(next http.Handler) http.Handler`; canonical metric names (contracts §5.1): `http_requests_total{method,route,status}`, `http_request_duration_seconds_bucket{route,le}`, `registry_validation_failures_total{reason}`, `registry_blob_dedup_hits_total`, `registry_ready` gauge, `build_info{version,commit,go_version}`.
- **Day 09** — `internal/api`: `api.NewHandlers(svc *registry.Service, authr *auth.Authenticator, cfg config.Config, openapi []byte) *api.Handlers`, `api.NewRouter(h *api.Handlers, cfg config.Config, httpMetrics func(http.Handler) http.Handler) http.Handler`; the **served** `internal/api/openapi.yaml` embedded and mounted at `GET /v1/openapi.yaml` via `HandleOpenAPI`; full `runServe` composition. Day 09 owns `internal/api/**` — Day 10 must not create or edit any `internal/api` file.

---

### Task 10.1 — Multi-stage distroless Dockerfile + `.dockerignore` + docker make targets

**Files:**
- Create: `Dockerfile`
- Create: `.dockerignore`
- Modify: `Makefile`

- [ ] **Step 1 (red): prove the image build fails.**
  Run: `docker build -t agent-skill-registry:dev .`
  Expected: FAIL — `failed to read dockerfile: open Dockerfile: no such file or directory`.

- [ ] **Step 2: confirm where the build-info vars live.**
  Run: `grep -rn "flag.Parse\|version\b\|Commit\|SetBuildInfo" cmd/registry/*.go internal/observability/*.go`
  The `-X` ldflags must target the exact package-level string vars that `cmd/registry` passes to `observability.Metrics.SetBuildInfo`. Default to `main.version` / `main.commit`; if Day 01/08 declared them elsewhere (e.g. `internal/observability.Version`), adjust the two `-X` paths in Step 3 to match. This is a lookup, not a code change.

- [ ] **Step 3: write `Dockerfile`.**
```dockerfile
# syntax=docker/dockerfile:1

# ---- build stage ----
FROM golang:1.26 AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
ARG COMMIT=none

# Static, trimmed binary. CGO off => runs on distroless/static.
# NOTE: -X paths verified in Step 2; default is main.version / main.commit.
RUN CGO_ENABLED=0 GOOS=linux go build \
      -trimpath \
      -ldflags="-s -w \
        -X 'main.version=${VERSION}' \
        -X 'main.commit=${COMMIT}'" \
      -o /out/registry ./cmd/registry

# ---- runtime stage ----
FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/registry /usr/local/bin/registry
USER nonroot:nonroot
EXPOSE 8080 9090
ENTRYPOINT ["/usr/local/bin/registry"]
CMD ["serve"]
```

- [ ] **Step 4: write `.dockerignore`.** `internal/api/openapi.yaml` is `//go:embed`-compiled into the binary, so it survives `COPY . .` — do **not** exclude `internal/`.
```gitignore
.git
.github
.golangci.yml
docs
deploy
test
scripts
examples
*.md
Dockerfile
.dockerignore
```

- [ ] **Step 5 (green): build and smoke-run.**
  Run: `docker build -t agent-skill-registry:dev --build-arg VERSION=dev --build-arg COMMIT=$(git rev-parse --short HEAD) . && docker run --rm agent-skill-registry:dev migrate --help 2>&1 | head -5`
  Expected: image builds; the static binary runs on distroless and prints subcommand/flag usage (a non-zero exit on `--help` is fine — it proves the binary starts).

- [ ] **Step 6: add docker make targets.**
  **Modify** `Makefile` — append at end of file:
```makefile
.PHONY: docker-build docker-scan

IMAGE   ?= agent-skill-registry:dev
VERSION ?= $(shell git describe --tags --always --dirty)
COMMIT  ?= $(shell git rev-parse --short HEAD)

## docker-build: build the distroless image with version ldflags
docker-build:
	docker build -t $(IMAGE) --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) .

## docker-scan: build then fail on HIGH/CRITICAL image vulns
docker-scan: docker-build
	trivy image --exit-code 1 --ignore-unfixed --severity HIGH,CRITICAL $(IMAGE)
```

- [ ] **Step 7 (green): run the scan.**
  Run: `make docker-scan`
  Expected: image builds, `trivy` exits 0 (distroless/static + fresh Go stdlib is clean). If a HIGH stdlib CVE fires, bump the `golang:1.26` base tag to the latest patch, note it in the commit body, and re-run.

- [ ] **Step 8: commit.**
```bash
git add Dockerfile .dockerignore Makefile
git commit -m "build: add distroless Dockerfile, .dockerignore and docker-build/docker-scan targets"
```

---

### Task 10.2 — Real `web-scraper` example pack

The example pack is a reviewer's first artifact. It is exercised end-to-end (through the real `skillpack.Validate` gate and a full publish) by the e2e integration test in **Task 10.11**, so it can never drift into an invalid pack.

**Files:**
- Create: `examples/web-scraper/SKILL.md`
- Create: `examples/web-scraper/scripts/scrape.py`
- Create: `examples/web-scraper/references/selectors.md`

- [ ] **Step 1 (red): prove it is missing.**
  Run: `test -d examples/web-scraper && echo EXISTS || echo MISSING`
  Expected: `MISSING`.

- [ ] **Step 2: create `examples/web-scraper/SKILL.md`** (frontmatter `name` MUST equal the pack name `web-scraper`; description 1–500 chars):
```markdown
---
name: web-scraper
description: Scrape structured data from web pages into clean, typed JSON records with polite rate limiting.
license: MIT
keywords: [scraping, html, extraction, http]
---

# web-scraper

A skill pack for extracting structured data from HTML pages. It pairs a small,
dependency-light Python helper with a selector cheat-sheet so an agent can turn
a URL plus a set of CSS selectors into clean JSON.

## When to use

- The user wants data pulled off a public web page (tables, listings, article
  metadata) as structured JSON.
- The page is server-rendered HTML (no headless browser required).

## Files

- `scripts/scrape.py` — fetch a URL and extract fields by CSS selector.
- `references/selectors.md` — a quick CSS-selector reference for common patterns.

## Usage

```bash
python scripts/scrape.py https://example.com/products \
  --field 'title=h1.product-title' \
  --field 'price=span.price'
```

Output is a single JSON object printed to stdout. Be a good citizen: honor
`robots.txt` and keep request rates low.
```

- [ ] **Step 3: create `examples/web-scraper/scripts/scrape.py`** (real, runnable, stdlib-only):
```python
#!/usr/bin/env python3
"""Fetch a URL and extract fields by CSS selector into a JSON object.

Stdlib-only on purpose: no third-party install so the example stays portable.
Handles a few common selector shapes (tag, tag.class, #id) via html.parser.
This is a demo helper, not a framework.
"""
from __future__ import annotations

import argparse
import json
import sys
import urllib.request
from html.parser import HTMLParser


class _Collector(HTMLParser):
    def __init__(self, tag: str, attr: str | None, value: str | None) -> None:
        super().__init__()
        self._tag = tag
        self._attr = attr
        self._value = value
        self._depth = 0
        self._capturing = False
        self.text: list[str] = []

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        if tag != self._tag:
            if self._capturing:
                self._depth += 1
            return
        if self._attr is None:
            self._capturing = True
            self._depth = 1
            return
        for name, val in attrs:
            if name == self._attr and val is not None and self._value in val.split():
                self._capturing = True
                self._depth = 1
                return

    def handle_endtag(self, tag: str) -> None:
        if self._capturing and tag == self._tag:
            self._depth -= 1
            if self._depth <= 0:
                self._capturing = False

    def handle_data(self, data: str) -> None:
        if self._capturing:
            self.text.append(data.strip())


def _parse_selector(sel: str) -> tuple[str, str | None, str | None]:
    if "." in sel:
        tag, cls = sel.split(".", 1)
        return (tag or "div", "class", cls)
    if sel.startswith("#"):
        return ("*", "id", sel[1:])
    return (sel, None, None)


def _extract(html: str, selector: str) -> str:
    tag, attr, value = _parse_selector(selector)
    parser = _Collector(tag, attr, value)
    parser.feed(html)
    return " ".join(t for t in parser.text if t).strip()


def main(argv: list[str]) -> int:
    ap = argparse.ArgumentParser(description="Scrape fields from a URL by CSS selector.")
    ap.add_argument("url")
    ap.add_argument(
        "--field",
        action="append",
        default=[],
        metavar="NAME=SELECTOR",
        help="field name and CSS selector, e.g. title=h1.product-title",
    )
    args = ap.parse_args(argv)

    with urllib.request.urlopen(args.url, timeout=30) as resp:  # noqa: S310 (demo)
        html = resp.read().decode("utf-8", errors="replace")

    record: dict[str, str] = {}
    for spec in args.field:
        if "=" not in spec:
            print(f"bad --field {spec!r}, want NAME=SELECTOR", file=sys.stderr)
            return 2
        name, selector = spec.split("=", 1)
        record[name] = _extract(html, selector)

    json.dump(record, sys.stdout, indent=2, ensure_ascii=False)
    sys.stdout.write("\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv[1:]))
```

- [ ] **Step 4: create `examples/web-scraper/references/selectors.md`:**
```markdown
# CSS selector quick reference

`scripts/scrape.py` understands three shapes:

| Selector | Matches |
|---|---|
| `h1` | the first `<h1>` element's text |
| `span.price` | `<span class="price">` (class-scoped) |
| `#total` | the element with `id="total"` |

## Common patterns

- Product title: `h1.product-title`
- Price: `span.price` or `.price`
- Table cell by class: `td.value`

Keep selectors specific enough to survive minor markup changes, but avoid
brittle positional chains. Prefer stable class names and ids.
```

- [ ] **Step 5 (green): smoke-check the pack shape** (the authoritative `skillpack.Validate` gate runs in Task 10.11's e2e test):
  Run: `python3 -m py_compile examples/web-scraper/scripts/scrape.py && head -6 examples/web-scraper/SKILL.md | grep -q 'name: web-scraper' && echo OK`
  Expected: `OK` (script compiles; frontmatter name matches).

- [ ] **Step 6: commit.**
```bash
git add examples/web-scraper
git commit -m "feat(examples): add real web-scraper skill pack"
```

---

### Task 10.3 — `scripts/demo.sh` + `docs/demo.md` (shellcheck + bash -n gated)

**Files:**
- Create: `scripts/demo.sh`
- Create: `docs/demo.md`
- Modify: `Makefile`

- [ ] **Step 1 (red): establish the failing gate.**
  Run: `shellcheck scripts/demo.sh`
  Expected: `shellcheck: scripts/demo.sh: openBinaryFile: does not exist`.

- [ ] **Step 2: create `scripts/demo.sh`** (`set -euo pipefail`, tool checks, readiness wait, mint key, build two versions, publish, resolve, download, sha256-verify). **The key-minting request MUST match the served Day-09 `HandleCreateKey` contract: send JSON field `owner` (not `owner_name`) and read `.key` from the response (not `.plaintext`) — the handler decodes `createKeyBody.Owner json:"owner"` and returns `{"id","key","scopes"}`.**
```bash
#!/usr/bin/env bash
# End-to-end demo for agent-skill-registry. Non-interactive, <5 minutes.
# Assumes the stack is already up (docker compose up -d) and reachable.
#
#   API_BASE   business listener (default http://localhost:8080)
#   ADMIN_BASE admin listener    (default http://localhost:9090)
#   ADMIN_KEY  bootstrap admin key (default matches docker-compose)
set -euo pipefail

API_BASE="${API_BASE:-http://localhost:8080}"
ADMIN_BASE="${ADMIN_BASE:-http://localhost:9090}"
ADMIN_KEY="${ADMIN_KEY:-${ADMIN_KEY_BOOTSTRAP:-skr_live_admin_bootstrap}}"
PACK="web-scraper"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
EXAMPLE_DIR="$ROOT/examples/$PACK"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

need() { command -v "$1" >/dev/null 2>&1 || { echo "demo: missing required tool: $1" >&2; exit 1; }; }
need curl
need jq
need tar
need sha256sum

log() { printf '\n\033[1;36m==>\033[0m %s\n' "$*"; }

log "Waiting for readiness at $ADMIN_BASE/readyz"
for _ in $(seq 1 60); do
  if curl -fsS "$ADMIN_BASE/readyz" >/dev/null 2>&1; then break; fi
  sleep 1
done
curl -fsS "$ADMIN_BASE/readyz" >/dev/null || { echo "demo: service never became ready" >&2; exit 1; }

log "Minting a publisher key with the bootstrap admin key"
KEY="$(curl -fsS -X POST "$API_BASE/v1/keys" \
  -H "Authorization: Bearer $ADMIN_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"owner":"demo","name":"demo","scopes":["publisher","reader"]}' | jq -r .key)"
[ -n "$KEY" ] && [ "$KEY" != "null" ] || { echo "demo: failed to mint key" >&2; exit 1; }

build_tarball() {
  local ver="$1" out="$WORK/$PACK-$1.tar.gz"
  tar -czf "$out" -C "$EXAMPLE_DIR" .
  echo "$out"
}

publish() {
  local ver="$1" tb="$2"
  log "Publishing $PACK@$ver"
  curl -fsS -X POST "$API_BASE/v1/packs/$PACK/versions" \
    -H "Authorization: Bearer $KEY" \
    -H 'Content-Type: application/gzip' \
    -H "X-Pack-Version: $ver" \
    --data-binary "@$tb" | jq -e '.version' >/dev/null
}

TB10="$(build_tarball 1.0.0)"
TB11="$(build_tarball 1.1.0)"
publish 1.0.0 "$TB10"
publish 1.1.0 "$TB11"

log "Resolving ^1.0.0 (expect 1.1.0)"
RESOLVED="$(curl -fsS "$API_BASE/v1/packs/$PACK/resolve?constraint=^1.0.0" \
  -H "Authorization: Bearer $KEY" | jq -r .resolved)"
[ "$RESOLVED" = "1.1.0" ] || { echo "demo: resolve returned $RESOLVED, want 1.1.0" >&2; exit 1; }
echo "resolved ^1.0.0 -> $RESOLVED"

log "Downloading $PACK@$RESOLVED (302 -> presigned S3 GET)"
DL="$WORK/downloaded.tar.gz"
curl -fsSL "$API_BASE/v1/packs/$PACK/versions/$RESOLVED/download" \
  -H "Authorization: Bearer $KEY" -o "$DL"

log "Verifying sha256 of downloaded bytes matches the published digest"
PUBLISHED_DIGEST="$(curl -fsS "$API_BASE/v1/packs/$PACK/versions/$RESOLVED" \
  -H "Authorization: Bearer $KEY" | jq -r .digest)"
LOCAL="sha256:$(sha256sum "$DL" | awk '{print $1}')"
[ "$LOCAL" = "$PUBLISHED_DIGEST" ] || {
  echo "demo: digest mismatch: downloaded $LOCAL, published $PUBLISHED_DIGEST" >&2; exit 1; }

log "SUCCESS - published, resolved ^1.0.0 -> $RESOLVED, downloaded and sha256-verified ($LOCAL)"
```

- [ ] **Step 3: make it executable.** `chmod +x scripts/demo.sh`

- [ ] **Step 4: create `docs/demo.md`:**
```markdown
# Demo walkthrough

`scripts/demo.sh` is the non-interactive, <5-minute reviewer path: it publishes two
versions of the `web-scraper` example pack, resolves `^1.0.0`, downloads the winner,
and verifies the downloaded bytes' sha256 against the published digest.

## Prerequisites

- Stack up and reachable: `docker compose up -d` (api + postgres + minio + observability).
- Tools on PATH: `curl`, `jq`, `tar`, `sha256sum`.

## Run it

```bash
docker compose up -d
curl -fsS localhost:9090/readyz   # wait for 200
./scripts/demo.sh
```

Environment overrides (all optional):

| Var | Default | Purpose |
|---|---|---|
| `API_BASE` | `http://localhost:8080` | business listener |
| `ADMIN_BASE` | `http://localhost:9090` | admin listener (readiness poll) |
| `ADMIN_KEY` | bootstrap admin key | mints the publisher key |

## What it proves, step by step

1. **Readiness** — polls `/readyz` until 200 (DB ping + blob head).
2. **Key minting** — POST `/v1/keys` with the bootstrap admin key -> a `publisher,reader` key.
3. **Publish** — POST two gzip tarballs (`1.0.0`, `1.1.0`) with the `X-Pack-Version` header.
4. **Resolve** — GET `resolve?constraint=^1.0.0` -> expects `1.1.0` (highest non-prerelease match).
5. **Download** — GET `.../download` follows the `302` to the presigned S3 GET.
6. **Verify** — `sha256` of the downloaded bytes equals the published `digest`.

## CI vs. full run

CI runs only the **static** gates (`bash -n` + `shellcheck`, via `make demo-check`) so it stays
fast and deterministic. The **full** end-to-end run executes against `docker compose` locally
(`make demo`), which needs the live stack.
```

- [ ] **Step 5: add demo make targets.**
  **Modify** `Makefile` — append at end of file:
```makefile
.PHONY: demo demo-check

## demo-check: static gates for the demo script (CI-safe, no stack needed)
demo-check:
	bash -n scripts/demo.sh
	shellcheck scripts/demo.sh

## demo: run the end-to-end demo against a running stack (docker compose up first)
demo:
	bash scripts/demo.sh
```

- [ ] **Step 6 (green): run the static gates.**
  Run: `make demo-check`
  Expected: no output from `bash -n`/`shellcheck` (both clean).

- [ ] **Step 7: commit.**
```bash
git add scripts/demo.sh docs/demo.md Makefile
git commit -m "feat(demo): add shellcheck-gated demo.sh and docs/demo.md walkthrough"
```

---

### Task 10.4 — `docs/architecture.md`, six ADRs, and the repo-root `CLAUDE.md`

**Files:**
- Create: `docs/architecture.md`
- Create: `docs/adr/0001-record-architecture-decisions.md`
- Create: `docs/adr/0002-http-only-no-cli-ui.md`
- Create: `docs/adr/0003-postgres-s3-split-content-addressing.md`
- Create: `docs/adr/0004-api-key-auth-sha256.md`
- Create: `docs/adr/0005-semver-resolution-prerelease.md`
- Create: `docs/adr/0006-idempotency-identity-digest.md`
- Create: `CLAUDE.md`

- [ ] **Step 1 (red): prove the structure gate fails.** This shell gate is the "test" — it asserts the architecture diagrams, the ADR sections, and the CLAUDE.md rules the README points to. Save it and run before writing the docs:
```bash
docs_gate() {
  grep -q '```mermaid' docs/architecture.md &&
  grep -q 'sequenceDiagram' docs/architecture.md &&
  grep -q '## Layering' docs/architecture.md &&
  grep -q '## Failure modes' docs/architecture.md || { echo "architecture.md missing sections/diagrams"; return 1; }
  n=$(ls docs/adr/*.md 2>/dev/null | wc -l); [ "$n" -ge 5 ] || { echo "need >=5 ADRs, have $n"; return 1; }
  for f in docs/adr/*.md; do
    for s in '## Status' '## Context' '## Decision' '## Consequences'; do
      grep -q "$s" "$f" || { echo "$f missing $s"; return 1; }
    done
  done
  grep -q 'api → registry → {store, blob}' CLAUDE.md &&
  grep -q 'golangci-lint run' CLAUDE.md &&
  grep -q 'go test -race' CLAUDE.md || { echo "CLAUDE.md missing rules"; return 1; }
  echo "docs gate OK"
}
docs_gate
```
  Expected: FAIL — `architecture.md missing sections/diagrams` (files do not exist yet).

- [ ] **Step 2: create `docs/architecture.md`:**
```markdown
# Architecture

One page. Each claim is backed by code in `internal/`.

## Layering

`api → registry → {store, blob}`. Interfaces are **consumer-defined**: `internal/registry` declares the `store`/`blob` interfaces it needs; `internal/store` and `internal/blob` implement them. `internal/skillpack` is pure (zero I/O). No `pkg/`, no entity/repository/usecase ceremony, one implementation per interface.

- `internal/api` — chi router, handlers, middleware, RFC 9457 problem+json mapping. No SQL, no AWS types.
- `internal/registry` — domain: publish, resolve, yank, ownership. No HTTP, no SQL, no AWS types.
- `internal/skillpack` — pure tarball safety + `SKILL.md` frontmatter parse/validate.
- `internal/store` — pgx repos + embedded migrations.
- `internal/blob` — `blob.Store` interface + S3/MinIO impl (content-addressed keys).
- `internal/auth`, `internal/observability`, `internal/config` — cross-cutting.

## Publish flow

Upload goes **through** the service; the server computes the digest and validates **before** any S3 write.

```mermaid
sequenceDiagram
    participant C as client
    participant A as api
    participant R as registry
    participant SP as skillpack
    participant B as blob (S3)
    participant DB as store (Postgres)

    C->>A: POST /v1/packs/{name}/versions (gzip, X-Pack-Version)
    A->>R: Publish(req)
    R->>R: authZ (publisher + owner/admin)
    R->>SP: stream -> sha256 + spool + Validate
    SP-->>R: Manifest, Files (or 422 validation_failed)
    R->>DB: existing (pack,version)? same digest->200, diff->409
    R->>B: Head(digest) -> Put(digest) if absent (dedup)
    R->>DB: RunTx: upsert blob + insert version (UNIQUE arbiter)
    R-->>A: 201 Created (Location, ETag: "sha256:...")
    A-->>C: 201 + VersionView JSON
```

## Download flow

Download **redirects** — bytes never transit the API pods.

```mermaid
sequenceDiagram
    participant C as client
    participant A as api
    participant R as registry
    participant B as blob (S3)

    C->>A: GET /v1/packs/{name}/versions/{version}/download
    A->>R: GetDownload(name, version)
    R->>B: PresignGet(digest, filename, ttl)
    B-->>R: short-lived GET URL
    R-->>A: DownloadResult{URL, Yanked, YankReason}
    A-->>C: 302 Location: <presigned>, Cache-Control: no-store
    Note over A,C: yanked -> adds Warning: 299 - "version yanked: <reason>"
```

## Data + blob model

- Postgres: `owners`, `api_keys`, `packs`, `blobs`, `versions`. `UNIQUE(pack_id, version)` is the immutability / idempotency / concurrency arbiter. Ownership resolves through `packs.owner_id`, never through a key.
- Blobs: content-addressed sharded keys `skills/sha256/<aa>/<full-64-hex>.tar.gz`. Write-once; identical tarballs dedup to one object. Yank never deletes a blob.

## Failure modes

- **DB/S3 blip** -> `/readyz` 503 (pod pulled from Service), `/healthz` stays 200 (no restart storm).
- **Concurrent same-version publish** -> one 201, the loser re-checks and returns 200 (same digest) or 409 (different) — never 500.
- **Zip bomb / traversal / symlink** -> rejected at validation (422) before any S3 write.
- **Graceful shutdown** -> flip `/readyz` to draining, `server.Shutdown` bounded by `SHUTDOWN_TIMEOUT`, then close pool / flush OTel / close S3.
```

- [ ] **Step 3: create the meta-ADR `docs/adr/0001-record-architecture-decisions.md`:**
```markdown
# 1. Record architecture decisions

## Status
Accepted

## Context
We need to record the architectural decisions made on this project, both to
onboard contributors and to make the *reasons* (not just the outcomes) legible.

## Decision
We will use Architecture Decision Records, as described by Michael Nygard, one
Markdown file per decision under `docs/adr/`, each with Status / Context /
Decision / Consequences.

## Consequences
Decisions are versioned alongside the code and reviewed in the same PRs. New
significant choices add a numbered ADR rather than living only in commit history.
```

- [ ] **Step 4: create the five topical ADRs.**
  `docs/adr/0002-http-only-no-cli-ui.md`:
```markdown
# 2. HTTP-only, no CLI or UI in v1

## Status
Accepted

## Context
A registry could ship a CLI and a web UI. Both are large surfaces that dilute the
v1 signal (a clean, well-tested HTTP service) and add maintenance without proving
anything new.

## Decision
v1 is HTTP-only. The contract is a hand-written OpenAPI 3.1 document served raw at
`GET /v1/openapi.yaml`. `curl` + `scripts/demo.sh` are the interaction path.

## Consequences
- Smaller, sharper codebase; the API contract is the product.
- Reviewers use curl/the demo script, not a bespoke client.
- A CLI and a Redoc docs page are explicit roadmap items.
```
  `docs/adr/0003-postgres-s3-split-content-addressing.md`:
```markdown
# 3. Postgres for metadata, S3 for content-addressed blobs

## Status
Accepted

## Context
Skill packs are `tar.gz` blobs with rich queryable metadata. Storing blobs in
Postgres bloats the DB and couples bandwidth to the API; storing metadata in S3
makes queries impossible.

## Decision
Split by shape: Postgres holds metadata; S3/MinIO holds blobs under
content-addressed sharded keys `skills/sha256/<aa>/<hex>.tar.gz`. Uploads go
through the service (digest computed server-side, validated before write);
downloads redirect to presigned GETs.

## Consequences
- Immutability and dedup fall out of content addressing for free.
- Download bandwidth is offloaded to S3; API pods stay light.
- A `blobs` table without refcounts means GC is deferred (roadmap).
```
  `docs/adr/0004-api-key-auth-sha256.md`:
```markdown
# 4. Bearer API keys hashed with sha256 (not OIDC, not bcrypt)

## Status
Accepted

## Context
Auth options range from full OIDC/SSO to simple API keys. "Use bcrypt/argon2"
targets low-entropy human passwords.

## Decision
Bearer API keys `skr_live_<publicid>_<secret>`, hashed at rest. Because the secret
is 256-bit high-entropy random, **sha256 is the correct and fast choice** (bcrypt's
work factor defends a small keyspace, which does not apply). Verify in constant
time. Ownership resolves through the stable owner principal, never the key.

## Consequences
- O(1) auth lookup via `UNIQUE(key_hash)`; no per-request KDF cost.
- Key rotation/revocation never orphans a pack.
- OIDC/SSO and a key-rotation UI are roadmap.
```
  `docs/adr/0005-semver-resolution-prerelease.md`:
```markdown
# 5. Semver resolution in Go, node-semver prerelease rules

## Status
Accepted

## Context
`resolve?constraint=^1.2.0` must pick the best version. SQL cannot correctly
evaluate caret/tilde ranges or numeric prerelease ordering.

## Decision
SQL returns a coarse candidate set (non-yanked); final matching/ordering runs in
Go via `Masterminds/semver/v3`. A prerelease is eligible only when the constraint
explicitly carries a prerelease at the same `[major,minor,patch]` tuple. `latest` =
highest non-prerelease, non-yanked (computed, not stored).

## Consequences
- Correct, well-understood matching semantics; no bespoke matcher to defend.
- The DB index is honest about being a prefilter, not a sort key.
- `latest` is recomputed on yank; `null` when none remain.
```
  `docs/adr/0006-idempotency-identity-digest.md`:
```markdown
# 6. Idempotency via resource identity + digest (no Idempotency-Key)

## Status
Accepted

## Context
Publish must be safely retryable. The common `Idempotency-Key` + ledger table
pattern is extra surface and state.

## Decision
Publish is idempotent by `(name, version)` identity + content digest, enforced by
`UNIQUE(pack_id, version)`. Re-POST with the same digest -> 200; different digest ->
409 `version_conflict`. No header, no ledger.

## Consequences
- Immutability and idempotency share one mechanism.
- Concurrent same-version publishers: one INSERT wins, the loser re-checks — never 500.
- No idempotency-ledger table to maintain or GC.
```

- [ ] **Step 5: create the repo-root `CLAUDE.md`** (the AI-first guardrail the README points to):
```markdown
# CLAUDE.md — agent-skill-registry

Architecture rules and the definition of done for anyone (human or agent) working in this repo.

## Layer boundaries (enforced)

`api → registry → {store, blob}`; `skillpack` is pure (zero I/O).

- `internal/api` — HTTP only (chi router, handlers, middleware, RFC 9457 problem+json). No SQL, no AWS types.
- `internal/registry` — domain (publish, resolve, yank, ownership). No HTTP, no SQL, no AWS types. Declares the `store`/`blob` interfaces it needs (consumer-defined).
- `internal/store` — pgx repos + embedded migrations. Implements the registry repo interfaces.
- `internal/blob` — `blob.Store` + S3/MinIO impl. The aws-sdk never leaks past this package.
- `internal/skillpack` — pure tarball safety + `SKILL.md` frontmatter parse/validate. No deps on other internal packages.
- `internal/auth`, `internal/observability`, `internal/config` — cross-cutting.

No `pkg/`, no entity/repository/usecase/controller ceremony. One implementation per interface.

## Invariants

- `(pack, version)` bytes are immutable; no `--force`. Same digest -> 200, different digest -> 409.
- Uploads go through the service (server computes the digest); downloads are 302 to a presigned GET.
- Ownership resolves through the owner principal, never the key.
- Secrets are never logged or serialized (`Authorization`, `key_hash`).

## Definition of done (the gate)

A change is **not done** until all of these pass:

```bash
go build ./... && go vet ./... && golangci-lint run ./... && go test -race ./...
```

Plus, for milestones that touch them: integration tests under `-tags=integration`,
`make k8s-validate`, `make cover-gate`, and `make demo-check`.

## Workflow

TDD (test first -> watch it fail -> minimal impl -> watch it pass), Conventional
Commits, golangci-lint clean before every commit. Each milestone ships on its own
branch behind a validation review.
```

- [ ] **Step 6 (green): run the structure gate.**
  Run: `docs_gate` (the function from Step 1)
  Expected: `docs gate OK`.

- [ ] **Step 7: commit.**
```bash
git add docs/architecture.md docs/adr CLAUDE.md
git commit -m "docs: add architecture page, ADRs (0001-0006), and repo CLAUDE.md"
```

---

### Task 10.5 — `docs/SLO.md`

**Files:**
- Create: `docs/SLO.md`

- [ ] **Step 1 (red): prove it is missing.**
  Run: `test -f docs/SLO.md && echo EXISTS || echo MISSING`
  Expected: `MISSING`.

- [ ] **Step 2: create `docs/SLO.md`** (SLIs/SLOs, error-budget math, burn-rate rationale, DB-kill demo — recording-rule names match `deploy/prometheus/rules.yaml` from Task 10.6):
```markdown
# Service Level Objectives

30-day rolling window. Availability excludes 4xx (client-caused). All SLIs are
computed by Prometheus recording rules in `deploy/prometheus/rules.yaml`.

| SLI | Definition | SLO | Recording rule (reporting) |
|---|---|---|---|
| Availability | non-5xx / total on `/v1/*` | 99.9% | `sli:http_availability:ratio_rate30d` |
| Resolve latency | fraction of resolve requests < 200ms | 99% | `sli:resolve_latency_under_200ms:ratio_rate30d` |
| Download-redirect availability | fraction of download requests not 5xx | 99.9% | `sli:download_redirect:ratio_rate30d` |

## Error budgets and burn-rate alerts

99.9% SLO => 0.1% error budget. Multi-window multi-burn (Google SRE workbook):

| Alert | Burn | Windows | Threshold | Severity |
|---|---|---|---|---|
| `AvailabilityFastBurn` | 14.4x | 1h AND 5m | error ratio > 0.0144 | page |
| `AvailabilitySlowBurn` | 6x | 6h AND 30m | error ratio > 0.006 | ticket |
| `DownloadRedirectFastBurn` | 14.4x | 1h AND 5m | error ratio > 0.0144 | page |
| `ResolveLatencyHigh` | — | 5m p99 | p99 > 200ms for 10m | ticket |
| `ReadinessFailing` | — | 2m | `registry_ready == 0` | page |
| `ValidationFailureSpike` | — | 5m | rate > 1/s for 10m | ticket |

The dual-window `and` on burn alerts suppresses flapping: the long window catches
the trend, the short window confirms it is still happening. Both must exceed the
threshold to fire.

## Tracing

Spans: root `METHOD /v1/...` (otelhttp) -> per-flow children
(`registry.publish` with `tarball.validate`/`blob.head`/`blob.put`/`db.insert_version`,
`registry.resolve` with `db.list_versions`/`semver.resolve`,
`registry.download` with `db.lookup`/`blob.presign`). Pack name, version and digest
live on span **attributes**, never Prometheus labels. Every log line carries
`trace_id`/`span_id`/`request_id`. OTLP/gRPC -> otel-collector -> Jaeger (UI at http://localhost:16686).

## Demo: kill the DB, watch readiness drain and the budget burn

1. `docker compose up -d` and wait for `/readyz` on `:9090` to return 200.
2. `docker compose stop postgres`.
3. `/readyz` returns 503; `registry_ready` flips to 0 -> `ReadinessFailing` fires after 2m.
4. Publishes/resolves now 500 -> availability error ratio spikes ->
   `AvailabilityFastBurn` fires once the 1h window crosses 0.0144 (verified
   deterministically by `promtool test rules deploy/prometheus/rules_test.yaml`).
5. `docker compose start postgres` -> `registry_ready` returns to 1, alerts resolve.
```

- [ ] **Step 3 (green): verify.**
  Run: `test -f docs/SLO.md && grep -q AvailabilityFastBurn docs/SLO.md && echo OK`
  Expected: `OK`.

- [ ] **Step 4: commit.**
```bash
git add docs/SLO.md
git commit -m "docs: SLO definitions, burn-rate rationale, and DB-kill demo"
```

---

### Task 10.6 — Prometheus recording + SLO alert rules (+ promtool tests) + Grafana dashboard

**Files:**
- Create: `deploy/prometheus/rules.yaml`
- Create: `deploy/prometheus/rules_test.yaml`
- Create: `deploy/grafana/dashboard.json`

- [ ] **Step 1 (red): write the failing promtool test `deploy/prometheus/rules_test.yaml`:**
```yaml
rule_files:
  - rules.yaml

evaluation_interval: 1m

tests:
  - name: sustained 5xx spike burns availability budget fast
    interval: 1m
    input_series:
      - series: 'http_requests_total{route="/v1/packs/{name}/resolve", method="GET", status="500"}'
        values: '0+30x120'
      - series: 'http_requests_total{route="/v1/packs/{name}/resolve", method="GET", status="200"}'
        values: '0+30x120'
    promql_expr_test:
      - eval_time: 90m
        expr: sli:http_availability_error_ratio:rate5m
        exp_samples:
          - labels: '{}'
            value: 0.5
    alert_rule_test:
      - eval_time: 90m
        alertname: AvailabilityFastBurn
        exp_alerts:
          - exp_labels:
              severity: page
              slo: availability

  - name: no traffic never pages
    interval: 1m
    input_series:
      - series: 'http_requests_total{route="/v1/packs/{name}/resolve", method="GET", status="200"}'
        values: '0+30x120'
    alert_rule_test:
      - eval_time: 90m
        alertname: AvailabilityFastBurn
        exp_alerts: []

  - name: readiness stuck at zero pages after 2m
    interval: 1m
    input_series:
      - series: 'registry_ready'
        values: '0x5'
    alert_rule_test:
      - eval_time: 3m
        alertname: ReadinessFailing
        exp_alerts:
          - exp_labels:
              severity: page
```

- [ ] **Step 2: run it and watch it fail.**
  Run: `cd deploy/prometheus && promtool test rules rules_test.yaml; cd -`
  Expected: FAIL — `rules.yaml` does not exist / rules undefined.

- [ ] **Step 3: create `deploy/prometheus/rules.yaml`:**
```yaml
# SLO budget: 99.9% => error budget 0.001. Burn thresholds: 14.4x => 0.0144, 6x => 0.006.
groups:
  - name: registry_sli_availability
    interval: 30s
    rules:
      - record: sli:http_availability_error_ratio:rate5m
        expr: |
          sum(rate(http_requests_total{route=~"/v1/.*",status=~"5.."}[5m]))
          /
          sum(rate(http_requests_total{route=~"/v1/.*"}[5m]))
      - record: sli:http_availability_error_ratio:rate30m
        expr: |
          sum(rate(http_requests_total{route=~"/v1/.*",status=~"5.."}[30m]))
          /
          sum(rate(http_requests_total{route=~"/v1/.*"}[30m]))
      - record: sli:http_availability_error_ratio:rate1h
        expr: |
          sum(rate(http_requests_total{route=~"/v1/.*",status=~"5.."}[1h]))
          /
          sum(rate(http_requests_total{route=~"/v1/.*"}[1h]))
      - record: sli:http_availability_error_ratio:rate6h
        expr: |
          sum(rate(http_requests_total{route=~"/v1/.*",status=~"5.."}[6h]))
          /
          sum(rate(http_requests_total{route=~"/v1/.*"}[6h]))
      - record: sli:http_availability:ratio_rate30d
        expr: |
          1 - (
            sum(rate(http_requests_total{route=~"/v1/.*",status=~"5.."}[30d]))
            /
            sum(rate(http_requests_total{route=~"/v1/.*"}[30d]))
          )

  - name: registry_sli_resolve_latency
    interval: 30s
    rules:
      - record: sli:resolve_latency:p99_5m
        expr: |
          histogram_quantile(0.99,
            sum by (le) (rate(http_request_duration_seconds_bucket{route="/v1/packs/{name}/resolve"}[5m])))
      - record: sli:resolve_latency_under_200ms:ratio_rate30d
        expr: |
          sum(rate(http_request_duration_seconds_bucket{route="/v1/packs/{name}/resolve",le="0.2"}[30d]))
          /
          sum(rate(http_request_duration_seconds_count{route="/v1/packs/{name}/resolve"}[30d]))

  - name: registry_sli_download
    interval: 30s
    rules:
      - record: sli:download_redirect_error_ratio:rate5m
        expr: |
          sum(rate(http_requests_total{route="/v1/packs/{name}/versions/{version}/download",status=~"5.."}[5m]))
          /
          sum(rate(http_requests_total{route="/v1/packs/{name}/versions/{version}/download"}[5m]))
      - record: sli:download_redirect_error_ratio:rate1h
        expr: |
          sum(rate(http_requests_total{route="/v1/packs/{name}/versions/{version}/download",status=~"5.."}[1h]))
          /
          sum(rate(http_requests_total{route="/v1/packs/{name}/versions/{version}/download"}[1h]))
      - record: sli:download_redirect:ratio_rate30d
        expr: |
          1 - (
            sum(rate(http_requests_total{route="/v1/packs/{name}/versions/{version}/download",status=~"5.."}[30d]))
            /
            sum(rate(http_requests_total{route="/v1/packs/{name}/versions/{version}/download"}[30d]))
          )

  - name: registry_slo_alerts
    rules:
      - alert: AvailabilityFastBurn
        expr: |
          sli:http_availability_error_ratio:rate1h > 0.0144
          and
          sli:http_availability_error_ratio:rate5m > 0.0144
        for: 2m
        labels:
          severity: page
          slo: availability
        annotations:
          summary: "Availability budget burning fast (14.4x)"
          description: "5xx ratio on /v1/* exceeds 14.4x the 99.9% budget over both 1h and 5m."
      - alert: AvailabilitySlowBurn
        expr: |
          sli:http_availability_error_ratio:rate6h > 0.006
          and
          sli:http_availability_error_ratio:rate30m > 0.006
        for: 15m
        labels:
          severity: ticket
          slo: availability
        annotations:
          summary: "Availability budget burning slowly (6x)"
          description: "5xx ratio on /v1/* exceeds 6x the 99.9% budget over both 6h and 30m."
      - alert: DownloadRedirectFastBurn
        expr: |
          sli:download_redirect_error_ratio:rate1h > 0.0144
          and
          sli:download_redirect_error_ratio:rate5m > 0.0144
        for: 2m
        labels:
          severity: page
          slo: download_redirect
        annotations:
          summary: "Download-redirect budget burning fast (14.4x)"
          description: "5xx ratio on the download route exceeds 14.4x the 99.9% budget over 1h and 5m."
      - alert: ResolveLatencyHigh
        expr: sli:resolve_latency:p99_5m > 0.2
        for: 10m
        labels:
          severity: ticket
          slo: resolve_latency
        annotations:
          summary: "Resolve p99 over 200ms"
          description: "p99 of resolve latency has exceeded 200ms for 10m (SLO: 99% < 200ms)."
      - alert: ReadinessFailing
        expr: max_over_time(registry_ready[2m]) == 0
        for: 0m
        labels:
          severity: page
        annotations:
          summary: "Readiness probe failing"
          description: "registry_ready has been 0 for 2m — pod is draining or a dependency (DB/S3) is down."
      - alert: ValidationFailureSpike
        expr: sum(rate(registry_validation_failures_total[5m])) > 1
        for: 10m
        labels:
          severity: ticket
        annotations:
          summary: "Elevated publish validation failures"
          description: "Validation-failure rate > 1/s for 10m — possible abuse or a broken publisher."
```

- [ ] **Step 4 (green): validate + run the promtool tests.**
  Run: `promtool check rules deploy/prometheus/rules.yaml && (cd deploy/prometheus && promtool test rules rules_test.yaml)`
  Expected: `SUCCESS` on check; all three test groups PASS.

- [ ] **Step 5: create `deploy/grafana/dashboard.json`** (RED + SLO + dedup; valid Grafana schema, Prometheus datasource by uid `${DS_PROMETHEUS}`):
```json
{
  "title": "agent-skill-registry",
  "uid": "agent-skill-registry",
  "schemaVersion": 39,
  "version": 1,
  "time": { "from": "now-1h", "to": "now" },
  "templating": {
    "list": [
      {
        "name": "DS_PROMETHEUS",
        "type": "datasource",
        "query": "prometheus",
        "current": {}
      }
    ]
  },
  "panels": [
    {
      "id": 1,
      "title": "Request rate by route (RED: Rate)",
      "type": "timeseries",
      "datasource": { "type": "prometheus", "uid": "${DS_PROMETHEUS}" },
      "gridPos": { "h": 8, "w": 12, "x": 0, "y": 0 },
      "targets": [
        { "expr": "sum by (route) (rate(http_requests_total{route=~\"/v1/.*\"}[5m]))", "legendFormat": "{{route}}" }
      ]
    },
    {
      "id": 2,
      "title": "5xx error ratio on /v1 (RED: Errors)",
      "type": "timeseries",
      "datasource": { "type": "prometheus", "uid": "${DS_PROMETHEUS}" },
      "gridPos": { "h": 8, "w": 12, "x": 12, "y": 0 },
      "targets": [
        { "expr": "sli:http_availability_error_ratio:rate5m", "legendFormat": "error ratio" }
      ]
    },
    {
      "id": 3,
      "title": "Resolve latency p99 (RED: Duration)",
      "type": "timeseries",
      "datasource": { "type": "prometheus", "uid": "${DS_PROMETHEUS}" },
      "gridPos": { "h": 8, "w": 12, "x": 0, "y": 8 },
      "targets": [
        { "expr": "sli:resolve_latency:p99_5m", "legendFormat": "p99 resolve (s)" }
      ]
    },
    {
      "id": 4,
      "title": "Blob dedup hits",
      "type": "timeseries",
      "datasource": { "type": "prometheus", "uid": "${DS_PROMETHEUS}" },
      "gridPos": { "h": 8, "w": 12, "x": 12, "y": 8 },
      "targets": [
        { "expr": "rate(registry_blob_dedup_hits_total[5m])", "legendFormat": "dedup/s" }
      ]
    },
    {
      "id": 5,
      "title": "Validation failures by reason",
      "type": "timeseries",
      "datasource": { "type": "prometheus", "uid": "${DS_PROMETHEUS}" },
      "gridPos": { "h": 8, "w": 12, "x": 0, "y": 16 },
      "targets": [
        { "expr": "sum by (reason) (rate(registry_validation_failures_total[5m]))", "legendFormat": "{{reason}}" }
      ]
    },
    {
      "id": 6,
      "title": "Readiness",
      "type": "stat",
      "datasource": { "type": "prometheus", "uid": "${DS_PROMETHEUS}" },
      "gridPos": { "h": 8, "w": 12, "x": 12, "y": 16 },
      "targets": [
        { "expr": "max(registry_ready)", "legendFormat": "ready" }
      ]
    }
  ]
}
```

- [ ] **Step 6 (green): validate the dashboard JSON.**
  Run: `python3 -c "import json; d=json.load(open('deploy/grafana/dashboard.json')); assert len(d['panels'])==6; print('dashboard OK')"`
  Expected: `dashboard OK`.

- [ ] **Step 7: commit.**
```bash
git add deploy/prometheus deploy/grafana
git commit -m "feat(observability): SLO recording+alert rules (promtool-tested) and Grafana dashboard"
```

---

### Task 10.7 — kustomize base + local overlay (kubeconform-gated) + `k8s-validate` target

**Files:**
- Create: `deploy/k8s/base/{namespace,configmap,secret,service,deployment,pdb,migrate-job,servicemonitor,prometheusrule,kustomization}.yaml`
- Create: `deploy/k8s/overlays/local/{kustomization,replicas-patch}.yaml`
- Create: `deploy/k8s/README.md`
- Modify: `Makefile`

- [ ] **Step 1 (red): establish the failing gate.**
  Run: `kustomize build deploy/k8s/base`
  Expected: error — `no such file or directory` (missing `kustomization.yaml`).

- [ ] **Step 2: create the core base manifests.**
  `deploy/k8s/base/namespace.yaml`:
```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: agent-skill-registry
```
  `deploy/k8s/base/configmap.yaml` (mirrors `config.Config` defaults; contracts §5.2):
```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: registry-config
data:
  API_ADDR: ":8080"
  ADMIN_ADDR: ":9090"
  S3_ENDPOINT: "http://minio:9000"
  S3_BUCKET: "skill-packs"
  S3_REGION: "us-east-1"
  OTEL_EXPORTER_OTLP_ENDPOINT: ""
  LOG_LEVEL: "info"
  MAX_UPLOAD_BYTES: "10485760"
  MAX_UNCOMPRESSED_BYTES: "52428800"
  MAX_TARBALL_FILES: "2000"
  PRESIGN_TTL: "5m"
  REQUEST_TIMEOUT: "30s"
  UPLOAD_TIMEOUT: "60s"
  SHUTDOWN_TIMEOUT: "15s"
  ANON_READ_ENABLED: "false"
```
  `deploy/k8s/base/secret.yaml` (**placeholders only**):
```yaml
# PLACEHOLDER secret. Do NOT ship real values here.
# Production: replace with external-secrets/SOPS-managed material.
apiVersion: v1
kind: Secret
metadata:
  name: registry-secrets
type: Opaque
stringData:
  DATABASE_URL: "postgres://registry:CHANGEME@postgres:5432/registry?sslmode=disable"
  S3_ACCESS_KEY_ID: "CHANGEME"
  S3_SECRET_ACCESS_KEY: "CHANGEME"
  ADMIN_KEY_BOOTSTRAP: "CHANGEME"
```
  `deploy/k8s/base/service.yaml`:
```yaml
apiVersion: v1
kind: Service
metadata:
  name: registry
  labels:
    app.kubernetes.io/name: agent-skill-registry
spec:
  selector:
    app.kubernetes.io/name: agent-skill-registry
  ports:
    - name: http
      port: 8080
      targetPort: http
    - name: metrics
      port: 9090
      targetPort: metrics
```
  `deploy/k8s/base/deployment.yaml`:
```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: registry
  labels:
    app.kubernetes.io/name: agent-skill-registry
spec:
  replicas: 2
  selector:
    matchLabels:
      app.kubernetes.io/name: agent-skill-registry
  template:
    metadata:
      labels:
        app.kubernetes.io/name: agent-skill-registry
    spec:
      terminationGracePeriodSeconds: 30
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        runAsGroup: 65532
        fsGroup: 65532
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: registry
          image: ghcr.io/jpgomesf/agent-skill-registry:latest
          args: ["serve"]
          ports:
            - name: http
              containerPort: 8080
            - name: metrics
              containerPort: 9090
          envFrom:
            - configMapRef:
                name: registry-config
            - secretRef:
                name: registry-secrets
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: ["ALL"]
          resources:
            requests:
              cpu: 100m
              memory: 256Mi
            limits:
              cpu: 500m
              memory: 512Mi
          livenessProbe:
            httpGet:
              path: /healthz
              port: metrics
            initialDelaySeconds: 5
            periodSeconds: 10
          readinessProbe:
            httpGet:
              path: /readyz
              port: metrics
            initialDelaySeconds: 3
            periodSeconds: 5
          lifecycle:
            preStop:
              exec:
                command: ["/bin/sleep", "5"]
          volumeMounts:
            - name: tmp
              mountPath: /tmp
      volumes:
        - name: tmp
          emptyDir: {}
```
  `deploy/k8s/base/pdb.yaml`:
```yaml
apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: registry
spec:
  minAvailable: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: agent-skill-registry
```

- [ ] **Step 3: create the Job + observability CRDs.**
  `deploy/k8s/base/migrate-job.yaml`:
```yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: registry-migrate
spec:
  backoffLimit: 3
  ttlSecondsAfterFinished: 600
  template:
    metadata:
      labels:
        app.kubernetes.io/name: agent-skill-registry
        app.kubernetes.io/component: migrate
    spec:
      restartPolicy: Never
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: migrate
          image: ghcr.io/jpgomesf/agent-skill-registry:latest
          args: ["migrate", "up"]
          envFrom:
            - configMapRef:
                name: registry-config
            - secretRef:
                name: registry-secrets
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: ["ALL"]
          resources:
            requests:
              cpu: 50m
              memory: 64Mi
            limits:
              cpu: 250m
              memory: 128Mi
```
  `deploy/k8s/base/servicemonitor.yaml`:
```yaml
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: registry
  labels:
    app.kubernetes.io/name: agent-skill-registry
    release: kube-prometheus-stack
spec:
  selector:
    matchLabels:
      app.kubernetes.io/name: agent-skill-registry
  endpoints:
    - port: metrics
      path: /metrics
      interval: 15s
```
  `deploy/k8s/base/prometheusrule.yaml` — wrap the four `deploy/prometheus/rules.yaml` groups under `spec.groups`. Copy every group/rule/alert from Task 10.6 verbatim; header only shown here:
```yaml
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata:
  name: registry-slo
  labels:
    app.kubernetes.io/name: agent-skill-registry
    release: kube-prometheus-stack
spec:
  groups:
    # NOTE: keep byte-identical to deploy/prometheus/rules.yaml groups.
    - name: registry_sli_availability
      interval: 30s
      rules:
        - record: sli:http_availability_error_ratio:rate5m
          expr: |
            sum(rate(http_requests_total{route=~"/v1/.*",status=~"5.."}[5m]))
            /
            sum(rate(http_requests_total{route=~"/v1/.*"}[5m]))
        # ...paste remaining availability, resolve_latency, download and
        # registry_slo_alerts groups verbatim from deploy/prometheus/rules.yaml...
```

- [ ] **Step 4: create `deploy/k8s/base/kustomization.yaml`:**
```yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
namespace: agent-skill-registry
commonLabels:
  app.kubernetes.io/name: agent-skill-registry
  app.kubernetes.io/part-of: agent-skill-registry
resources:
  - namespace.yaml
  - configmap.yaml
  - secret.yaml
  - service.yaml
  - deployment.yaml
  - pdb.yaml
  - migrate-job.yaml
  - servicemonitor.yaml
  - prometheusrule.yaml
images:
  - name: ghcr.io/jpgomesf/agent-skill-registry
    newTag: latest
```

- [ ] **Step 5 (green): validate the base.**
  Run: `kustomize build deploy/k8s/base | kubeconform -strict -summary -schema-location default -schema-location 'https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.Kind}}_{{.Version}}.json'`
  Expected: `Valid: 9, Invalid: 0, Errors: 0`.

- [ ] **Step 6: create the local overlay + runbook.**
  `deploy/k8s/overlays/local/replicas-patch.yaml`:
```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: registry
spec:
  replicas: 1
  template:
    spec:
      containers:
        - name: registry
          imagePullPolicy: IfNotPresent
```
  `deploy/k8s/overlays/local/kustomization.yaml`:
```yaml
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../../base
patches:
  - path: replicas-patch.yaml
    target:
      kind: Deployment
      name: registry
images:
  - name: ghcr.io/jpgomesf/agent-skill-registry
    newName: agent-skill-registry
    newTag: local
```
  `deploy/k8s/README.md`:
```markdown
# Kubernetes deployment

Kustomize `base` + `overlays/local`. CI gates structure with
`kustomize build | kubeconform -strict`; a full cluster apply is validated
**once by hand** on a local kind cluster (kind-in-CI is flaky and would break the
green-CI-every-day promise).

## CI gate (always run)

```bash
make k8s-validate
```

## One-time local validation on kind

```bash
kind create cluster --name asr
docker build -t agent-skill-registry:local .
kind load docker-image agent-skill-registry:local --name asr
kubectl apply --server-side -f \
  https://github.com/prometheus-operator/prometheus-operator/releases/latest/download/bundle.yaml
kubectl apply -k deploy/k8s/overlays/local
kubectl -n agent-skill-registry wait --for=condition=complete job/registry-migrate --timeout=120s
kubectl -n agent-skill-registry rollout status deploy/registry --timeout=120s
kubectl -n agent-skill-registry port-forward svc/registry 9090:9090 &
curl -fsS localhost:9090/readyz
kind delete cluster --name asr
```

## Security posture

Pods run non-root (uid 65532), read-only root filesystem (writable `/tmp` emptyDir
only), all Linux capabilities dropped, `seccompProfile: RuntimeDefault`,
`allowPrivilegeEscalation: false`. Requests `100m/256Mi`, limits `500m/512Mi`.
`PodDisruptionBudget` keeps `minAvailable: 1`. `base/secret.yaml` ships
**placeholders only** — production replaces it with external-secrets/SOPS.
```

- [ ] **Step 7 (green): validate the overlay + spot-check overrides.**
  Run: `kustomize build deploy/k8s/overlays/local | kubeconform -strict -summary -schema-location default -schema-location 'https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.Kind}}_{{.Version}}.json' && kustomize build deploy/k8s/overlays/local | grep -E 'replicas:|image:'`
  Expected: `Valid: 9, Invalid: 0, Errors: 0`; `replicas: 1` and `image: agent-skill-registry:local`.

- [ ] **Step 8: add the k8s-validate target.**
  **Modify** `Makefile` — append at end of file:
```makefile
KUBECONFORM_SCHEMAS := -schema-location default \
	-schema-location 'https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.Kind}}_{{.Version}}.json'

.PHONY: k8s-validate

## k8s-validate: render kustomize overlays and validate against schemas + CRD catalog
k8s-validate:
	kustomize build deploy/k8s/base           | kubeconform -strict -summary $(KUBECONFORM_SCHEMAS)
	kustomize build deploy/k8s/overlays/local | kubeconform -strict -summary $(KUBECONFORM_SCHEMAS)
```

- [ ] **Step 9 (green): run the target.**
  Run: `make k8s-validate`
  Expected: two `Valid: 9, Invalid: 0, Errors: 0` summaries.

- [ ] **Step 10: commit.**
```bash
git add deploy/k8s Makefile
git commit -m "feat(k8s): kustomize base + local overlay (kubeconform-gated) with migrate Job, ServiceMonitor, SLO PrometheusRule"
```

---

### Task 10.8 — docker-compose observability stack (modify) + collector/prometheus config

**Files:**
- Create: `deploy/compose/otel-collector-config.yaml`
- Create: `deploy/prometheus/prometheus.yml`
- Modify: `docker-compose.yaml`

- [ ] **Step 1: inspect the current compose (baseline).**
  Run: `docker compose config >/dev/null && grep -n 'services:\|registry:\|postgres:\|minio:' docker-compose.yaml`
  Expected: the Day-01 stack (registry + postgres + minio) resolves cleanly. Note the exact indentation of the `services:` map and the `registry` service's `environment:` block.

- [ ] **Step 2: create `deploy/compose/otel-collector-config.yaml`:**
```yaml
receivers:
  otlp:
    protocols:
      grpc:
        endpoint: 0.0.0.0:4317
processors:
  batch: {}
exporters:
  otlp/jaeger:
    endpoint: jaeger:4317
    tls:
      insecure: true
  debug:
    verbosity: normal
service:
  pipelines:
    traces:
      receivers: [otlp]
      processors: [batch]
      exporters: [otlp/jaeger, debug]
```

- [ ] **Step 3: create `deploy/prometheus/prometheus.yml`:**
```yaml
global:
  scrape_interval: 15s
  evaluation_interval: 15s
rule_files:
  - /etc/prometheus/rules/rules.yaml
scrape_configs:
  - job_name: registry
    static_configs:
      - targets: ['registry:9090']
```

- [ ] **Step 4: wire `ADMIN_KEY_BOOTSTRAP` + OTLP endpoint into the registry service.**
  **Modify** `docker-compose.yaml` — inside the existing `registry:` service's `environment:` map, after the last existing key, add:
```yaml
      OTEL_EXPORTER_OTLP_ENDPOINT: "otel-collector:4317"
      ADMIN_KEY_BOOTSTRAP: "skr_live_admin_bootstrap"
```

- [ ] **Step 5: append the observability services.**
  **Modify** `docker-compose.yaml` — under the top-level `services:` map, after the last existing service block, add (two-space indent to match sibling services):
```yaml
  jaeger:
    image: jaegertracing/all-in-one:1.60
    environment:
      COLLECTOR_OTLP_ENABLED: "true"
    ports:
      - "16686:16686"   # Jaeger UI

  otel-collector:
    image: otel/opentelemetry-collector-contrib:0.109.0
    command: ["--config=/etc/otelcol/config.yaml"]
    volumes:
      - ./deploy/compose/otel-collector-config.yaml:/etc/otelcol/config.yaml:ro
    ports:
      - "4317:4317"     # OTLP gRPC
    depends_on:
      - jaeger

  prometheus:
    image: prom/prometheus:v2.54.1
    volumes:
      - ./deploy/prometheus/prometheus.yml:/etc/prometheus/prometheus.yml:ro
      - ./deploy/prometheus:/etc/prometheus/rules:ro
    ports:
      - "9091:9090"     # host 9091 to avoid clashing with admin :9090
    depends_on:
      - registry

  grafana:
    image: grafana/grafana:11.2.0
    environment:
      GF_AUTH_ANONYMOUS_ENABLED: "true"
      GF_AUTH_ANONYMOUS_ORG_ROLE: "Admin"
    volumes:
      - ./deploy/grafana:/var/lib/grafana/dashboards:ro
    ports:
      - "3000:3000"
    depends_on:
      - prometheus
```

- [ ] **Step 6 (green): validate the fully-resolved compose.**
  Run: `docker compose config >/dev/null && echo "compose OK"`
  Expected: `compose OK` (valid; jaeger + otel-collector + prometheus + grafana + registry env all resolve).

- [ ] **Step 7: commit.**
```bash
git add deploy/compose deploy/prometheus/prometheus.yml docker-compose.yaml
git commit -m "feat(compose): add otel-collector->Jaeger, Prometheus, Grafana and ADMIN_KEY_BOOTSTRAP wiring"
```

---

### Task 10.9 — README expansion (modify) with env-var + error-code completeness gate

Day 01 shipped a WIP stub; Day 10 owns the expansion to the reviewer-facing document. This is a `Modify` — the `# agent-skill-registry` H1 title is the anchor; everything below it is replaced.

**Files:**
- Modify: `README.md`

- [ ] **Step 1 (red): define and run the completeness gate.** Save this function; it is the "test":
```bash
readme_gate() {
  for v in API_ADDR ADMIN_ADDR DATABASE_URL S3_ENDPOINT S3_BUCKET S3_REGION \
           S3_ACCESS_KEY_ID S3_SECRET_ACCESS_KEY OTEL_EXPORTER_OTLP_ENDPOINT LOG_LEVEL \
           MAX_UPLOAD_BYTES MAX_UNCOMPRESSED_BYTES MAX_TARBALL_FILES PRESIGN_TTL \
           REQUEST_TIMEOUT UPLOAD_TIMEOUT SHUTDOWN_TIMEOUT ANON_READ_ENABLED ADMIN_KEY_BOOTSTRAP; do
    grep -q "$v" README.md || { echo "README missing env var $v"; return 1; }
  done
  for c in pack_not_found version_not_found no_matching_version version_conflict \
           validation_failed invalid_constraint payload_too_large unauthorized forbidden internal; do
    grep -q "$c" README.md || { echo "README missing error code $c"; return 1; }
  done
  echo "README completeness OK"
}
readme_gate
```
  Expected: FAIL — the stub documents neither the full env table nor the error catalog (`README missing env var ...`).

- [ ] **Step 2: expand the README.** **Modify** `README.md` — keep the `# agent-skill-registry` H1 title line as the anchor and replace the entire Day-01 stub body beneath it with:
```markdown
[![CI](https://github.com/Jpgomesf/agent-skill-registry/actions/workflows/ci.yaml/badge.svg)](https://github.com/Jpgomesf/agent-skill-registry/actions/workflows/ci.yaml)
[![Go 1.26](https://img.shields.io/badge/go-1.26-00ADD8?logo=go)](https://go.dev)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](./LICENSE)

A production-grade HTTP registry for versioned **agent skill packs** — publish, resolve, download. Postgres holds metadata; content-addressed `tar.gz` blobs live in S3/MinIO and are served via short-lived presigned GET URLs.

**Two invariants everything leans on:** (1) a `(pack, version)` coordinate is **immutable** — no `--force`; (2) uploads go **through** the service (the server computes the digest, never trusting a client hash), while downloads **redirect** to the blob store.

## Quickstart

```bash
docker compose up -d           # api + postgres + minio + prometheus + grafana + jaeger + otel-collector
curl -fsS localhost:9090/readyz   # wait for 200
./scripts/demo.sh              # end-to-end publish -> resolve -> download -> sha256 verify (<5 min)
```

Walkthrough and overrides: [docs/demo.md](./docs/demo.md). Architecture and decisions: [docs/architecture.md](./docs/architecture.md), the [ADRs](./docs/adr/), and [docs/SLO.md](./docs/SLO.md).

## Endpoints

Business listener `:8080` (all under `/v1`). Full contract: served at `GET /v1/openapi.yaml` (source `internal/api/openapi.yaml`).

| Method | Path | Scope |
|---|---|---|
| GET | `/v1/packs` | reader |
| GET | `/v1/packs/{name}` | reader |
| GET | `/v1/packs/{name}/versions` | reader |
| POST | `/v1/packs/{name}/versions` | publisher |
| GET | `/v1/packs/{name}/versions/{version}` | reader |
| GET | `/v1/packs/{name}/versions/{version}/download` | reader |
| POST | `/v1/packs/{name}/versions/{version}/yank` | publisher, owner |
| GET | `/v1/packs/{name}/resolve?constraint=` | reader |
| POST | `/v1/keys` | admin |

Operational listener `:9090`: `GET /healthz`, `GET /readyz`, `GET /metrics`.

## Error catalog (RFC 9457 problem+json)

Every non-2xx is `application/problem+json`; branch on the **last path segment of `type`**.

| code | status | when |
|---|---|---|
| `pack_not_found` | 404 | unknown pack |
| `version_not_found` | 404 | unknown exact version |
| `no_matching_version` | 404 | constraint satisfied by nothing |
| `version_conflict` | 409 | different bytes to an existing version |
| `validation_failed` | 422 | archive/manifest failures (carries `errors[]`) |
| `invalid_constraint` | 400 | unparseable semver expression |
| `payload_too_large` | 413 | archive over limits |
| `unauthorized` | 401 | missing / bad key |
| `forbidden` | 403 | wrong owner or scope |
| `internal` | 500 | unexpected |

## Configuration

12-factor env, parsed into a typed `Config`, validated at boot (fail-fast).

| Var | Default | Notes |
|---|---|---|
| `API_ADDR` | `:8080` | public business listener |
| `ADMIN_ADDR` | `:9090` | metrics/health listener |
| `DATABASE_URL` | (required) | pgx connection string |
| `S3_ENDPOINT` | (empty) | MinIO local; empty = real AWS |
| `S3_BUCKET` | (required) | blob bucket |
| `S3_REGION` | `us-east-1` | |
| `S3_ACCESS_KEY_ID` | (empty) | |
| `S3_SECRET_ACCESS_KEY` | (empty) | |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | (empty) | collector endpoint |
| `LOG_LEVEL` | `info` | slog level |
| `MAX_UPLOAD_BYTES` | `10485760` | compressed cap (10 MiB) |
| `MAX_UNCOMPRESSED_BYTES` | `52428800` | zip-bomb guard (50 MiB) |
| `MAX_TARBALL_FILES` | `2000` | |
| `PRESIGN_TTL` | `5m` | presigned GET TTL |
| `REQUEST_TIMEOUT` | `30s` | per-route ctx timeout |
| `UPLOAD_TIMEOUT` | `60s` | publish route ctx timeout |
| `SHUTDOWN_TIMEOUT` | `15s` | graceful shutdown bound |
| `ANON_READ_ENABLED` | `false` | opens GETs when true |
| `ADMIN_KEY_BOOTSTRAP` | (empty) | seeds admin key on first boot |

## Observability & SLOs

RED metrics + domain counters, OTel traces on the three core flows, a provisioned Grafana dashboard, and multi-burn-rate SLO alerts. Details: [docs/SLO.md](./docs/SLO.md).

## Deployment

- **`docker compose up`** — the one-command reviewer path.
- **Kubernetes** — `deploy/k8s` (kustomize `base` + `overlays/local`): hardened 2-replica Deployment, Service, ConfigMap, Secret, advisory-lock migrate Job, ServiceMonitor + PrometheusRule, PodDisruptionBudget. `make k8s-validate` gates CI; a one-time kind apply is in [deploy/k8s/README.md](./deploy/k8s/README.md).

## Built AI-first

Developed with an agentic workflow under explicit guardrails: a repo [`CLAUDE.md`](./CLAUDE.md) encodes the layer boundaries and a "not done until lint + vet + test pass" gate; every milestone shipped on its own branch behind a validation review.
```

- [ ] **Step 3 (green): run the completeness gate.**
  Run: `readme_gate` (from Step 1)
  Expected: `README completeness OK`.

- [ ] **Step 4: commit.**
```bash
git add README.md
git commit -m "docs(readme): expand to reviewer-facing README with full env + error-code catalog"
```

---

### Task 10.10 — OpenAPI contract test (kin-openapi) + vacuum lint gate

Day 09 owns and serves `internal/api/openapi.yaml`. This task is the **verify-only** safety net: it does **not** author or edit any `internal/api` file. It adds a kin-openapi contract test that fails loudly if the served document is missing, invalid, or drifts from the canonical route table (contracts §4), plus the CI lint gate that was absent from prior milestones.

**Files:**
- Create: `test/openapi/openapi_contract_test.go`
- Modify: `Makefile`

- [ ] **Step 1: confirm the Day-09 deliverable is present.**
  Run: `test -f internal/api/openapi.yaml && grep -rn 'HandleOpenAPI\|/v1/openapi.yaml' internal/api/ || echo "DAY09 GAP"`
  Expected: the served file and route exist. If `DAY09 GAP` prints, stop and escalate — authoring `internal/api/openapi.yaml` is Day 09's responsibility, not Day 10's; the failing test in Step 3 documents the gap but Day 10 must not create files under `internal/api/`.

- [ ] **Step 2 (red): write the failing contract test.**
  Create `test/openapi/openapi_contract_test.go` (plain `go test`, no build tag; `kin-openapi` is the test-only dep from contracts §6; path is `internal/api/openapi.yaml`):
```go
package openapi

import (
	"path/filepath"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

// TestOpenAPISpecIsValidAndComplete loads internal/api/openapi.yaml, validates it,
// and asserts every canonical route (contracts §4) is documented — the machine
// contract must not drift from the router.
func TestOpenAPISpecIsValidAndComplete(t *testing.T) {
	loader := openapi3.NewLoader()
	specPath := filepath.Join("..", "..", "internal", "api", "openapi.yaml")
	doc, err := loader.LoadFromFile(specPath)
	if err != nil {
		t.Fatalf("load %s: %v", specPath, err)
	}
	if err := doc.Validate(loader.Context); err != nil {
		t.Fatalf("%s is not a valid OpenAPI document: %v", specPath, err)
	}

	want := []struct{ method, path string }{
		{"GET", "/v1/openapi.yaml"},
		{"GET", "/v1/packs"},
		{"GET", "/v1/packs/{name}"},
		{"GET", "/v1/packs/{name}/versions"},
		{"POST", "/v1/packs/{name}/versions"},
		{"GET", "/v1/packs/{name}/versions/{version}"},
		{"GET", "/v1/packs/{name}/versions/{version}/download"},
		{"POST", "/v1/packs/{name}/versions/{version}/yank"},
		{"GET", "/v1/packs/{name}/resolve"},
		{"POST", "/v1/keys"},
	}
	for _, w := range want {
		item := doc.Paths.Find(w.path)
		if item == nil {
			t.Errorf("path not documented: %s", w.path)
			continue
		}
		if item.GetOperation(w.method) == nil {
			t.Errorf("operation not documented: %s %s", w.method, w.path)
		}
	}
}
```

- [ ] **Step 3: run the test to see it fail first (red).**
  Run: `go test ./test/openapi/... -v`
  Expected: FAIL only if the Day-09 document is missing/invalid or a route is undocumented (the safety net firing). If Day 09 is correct, this passes immediately — that is the intended green; the red condition is the drift/gap scenario the gate guards against. Add the `kin-openapi` module if the import is unresolved: `go get github.com/getkin/kin-openapi@latest && go mod tidy`.

- [ ] **Step 4 (green): confirm it passes.**
  Run: `go test ./test/openapi/... -v`
  Expected: PASS — `TestOpenAPISpecIsValidAndComplete` OK.

- [ ] **Step 5: add the openapi make targets.**
  **Modify** `Makefile` — append at end of file:
```makefile
.PHONY: openapi-lint openapi-test

## openapi-lint: lint the served OpenAPI document (fails on errors)
openapi-lint:
	vacuum lint -d -e internal/api/openapi.yaml

## openapi-test: enforce the served contract against the canonical route table
openapi-test:
	go test ./test/openapi/...
```

- [ ] **Step 6 (green): run both targets.**
  Run: `make openapi-lint && make openapi-test`
  Expected: vacuum lint clean; contract test PASS.

- [ ] **Step 7: commit.**
```bash
git add test/openapi/openapi_contract_test.go Makefile go.mod go.sum
git commit -m "test(openapi): kin-openapi contract test and vacuum lint gate for served openapi.yaml"
```

---

### Task 10.11 — End-to-end integration test (testcontainers: publish -> resolve -> download -> sha256)

The authoritative proof the whole stack works, and the gate that keeps the `web-scraper` example pack valid (it is published through the real `skillpack.Validate`). Wires the real service in-process against real Postgres + MinIO and drives it over HTTP.

**Files:**
- Create: `test/integration/e2e_integration_test.go`
- Modify: `go.mod`, `go.sum` (testcontainers modules — test-only deps)

- [ ] **Step 1 (red): write the failing e2e test.**
  Create `test/integration/e2e_integration_test.go` (build-tagged; self-contained container setup with an inline readiness retry so a container that reports "started" a beat before it accepts connections does not flake):
```go
//go:build integration

package integration

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/testcontainers/testcontainers-go"
	tcminio "github.com/testcontainers/testcontainers-go/modules/minio"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/Jpgomesf/agent-skill-registry/internal/api"
	"github.com/Jpgomesf/agent-skill-registry/internal/auth"
	"github.com/Jpgomesf/agent-skill-registry/internal/blob"
	"github.com/Jpgomesf/agent-skill-registry/internal/config"
	"github.com/Jpgomesf/agent-skill-registry/internal/observability"
	"github.com/Jpgomesf/agent-skill-registry/internal/registry"
	"github.com/Jpgomesf/agent-skill-registry/internal/store"
)

// retryUntil calls fn up to attempts times, sleeping backoff between tries, and
// returns nil on the first success. Wraps container readiness probes.
func retryUntil(ctx context.Context, attempts int, backoff time.Duration, fn func(context.Context) error) error {
	var err error
	for i := 0; i < attempts; i++ {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = fn(ctx); err == nil {
			return nil
		}
		if i == attempts-1 {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
	}
	return err
}

// tarGzDir builds a gzip tar whose entry names are relative to root.
func tarGzDir(t *testing.T, root string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		hdr := &tar.Header{Name: filepath.ToSlash(rel), Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err = tw.Write(data)
		return err
	})
	if err != nil {
		t.Fatalf("tar walk: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func createBucket(ctx context.Context, endpoint, region, id, secret, bucket string) error {
	cfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(id, secret, "")),
	)
	if err != nil {
		return err
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String("http://" + endpoint)
		o.UsePathStyle = true
	})
	_, err = client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)})
	return err
}

func TestEndToEndPublishResolveDownload(t *testing.T) {
	ctx := context.Background()

	pg, err := tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("registry"),
		tcpostgres.WithUsername("registry"),
		tcpostgres.WithPassword("registry"),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("5432/tcp").WithStartupTimeout(90*time.Second)),
	)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	dbURL, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("pg conn string: %v", err)
	}

	mc, err := tcminio.Run(ctx, "minio/minio:RELEASE.2024-09-13T20-26-02Z")
	if err != nil {
		t.Fatalf("start minio: %v", err)
	}
	t.Cleanup(func() { _ = mc.Terminate(ctx) })
	s3Endpoint, err := mc.ConnectionString(ctx)
	if err != nil {
		t.Fatalf("minio conn string: %v", err)
	}
	const bucket = "skill-packs"
	if err := createBucket(ctx, s3Endpoint, "us-east-1", mc.Username, mc.Password, bucket); err != nil {
		t.Fatalf("create bucket: %v", err)
	}

	cfg := config.Config{
		APIAddr:              ":8080",
		AdminAddr:            ":9090",
		DatabaseURL:          dbURL,
		S3Endpoint:           "http://" + s3Endpoint,
		S3Bucket:             bucket,
		S3Region:             "us-east-1",
		S3AccessKeyID:        mc.Username,
		S3SecretAccessKey:    mc.Password,
		LogLevel:             "info",
		MaxUploadBytes:       10485760,
		MaxUncompressedBytes: 52428800,
		MaxTarballFiles:      2000,
		PresignTTL:           5 * time.Minute,
		RequestTimeout:       30 * time.Second,
		UploadTimeout:        60 * time.Second,
		ShutdownTimeout:      15 * time.Second,
		AnonReadEnabled:      false,
	}

	if err := store.MigrateUp(ctx, cfg.DatabaseURL); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatalf("store open: %v", err)
	}
	t.Cleanup(db.Close)
	readyCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := retryUntil(readyCtx, 30, time.Second, db.Ping); err != nil {
		t.Fatalf("postgres never became ready: %v", err)
	}

	bs, err := blob.NewS3Store(ctx, cfg)
	if err != nil {
		t.Fatalf("blob store: %v", err)
	}

	reg := prometheus.NewRegistry()
	metrics := observability.NewMetrics(reg)

	svc := registry.NewService(registry.Deps{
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
		Metrics:  metrics,
	})

	authr := auth.NewAuthenticator(store.NewAPIKeyRepo(db.Pool))
	handlers := api.NewHandlers(svc, authr, cfg, nil)
	router := api.NewRouter(handlers, cfg, metrics.HTTPMiddleware)
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	// Mint a publisher key directly through the service (setup shortcut).
	created, err := svc.CreateKey(ctx, registry.CreateKeyRequest{
		OwnerName: "e2e",
		Name:      "e2e-publisher",
		Scopes:    []auth.Scope{auth.ScopePublisher, auth.ScopeReader},
	})
	if err != nil {
		t.Fatalf("create key: %v", err)
	}
	key := created.Plaintext

	client := srv.Client()
	packDir := filepath.Join("..", "..", "examples", "web-scraper")
	archive := tarGzDir(t, packDir)

	// Publish two versions (exercises the real skillpack.Validate gate).
	for _, ver := range []string{"1.0.0", "1.1.0"} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
			srv.URL+"/v1/packs/web-scraper/versions", bytes.NewReader(archive))
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/gzip")
		req.Header.Set("X-Pack-Version", ver)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("publish %s: %v", ver, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
			t.Fatalf("publish %s: status %d, body %s", ver, resp.StatusCode, body)
		}
	}

	// Resolve ^1.0.0 -> expect 1.1.0.
	resp, err := client.Get(srv.URL + "/v1/packs/web-scraper/resolve?constraint=^1.0.0")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	var resolved struct {
		Resolved string `json:"resolved"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&resolved); err != nil {
		t.Fatalf("decode resolve: %v", err)
	}
	resp.Body.Close()
	if resolved.Resolved != "1.1.0" {
		t.Fatalf("resolve ^1.0.0 = %q, want 1.1.0", resolved.Resolved)
	}

	// Fetch the published digest for the resolved version.
	resp, err = client.Get(srv.URL + "/v1/packs/web-scraper/versions/1.1.0")
	if err != nil {
		t.Fatalf("get version: %v", err)
	}
	var vv struct {
		Digest string `json:"digest"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&vv); err != nil {
		t.Fatalf("decode version: %v", err)
	}
	resp.Body.Close()

	// Download (follows the 302 to the presigned MinIO GET) and verify sha256.
	dlResp, err := client.Get(srv.URL + "/v1/packs/web-scraper/versions/1.1.0/download")
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	downloaded, err := io.ReadAll(dlResp.Body)
	dlResp.Body.Close()
	if err != nil {
		t.Fatalf("read download: %v", err)
	}
	sum := sha256.Sum256(downloaded)
	got := "sha256:" + hex.EncodeToString(sum[:])
	if got != vv.Digest {
		t.Fatalf("downloaded digest %s != published %s", got, vv.Digest)
	}
}
```

- [ ] **Step 2: add the testcontainers module deps.**
  Run: `go get github.com/testcontainers/testcontainers-go@latest github.com/testcontainers/testcontainers-go/modules/postgres@latest github.com/testcontainers/testcontainers-go/modules/minio@latest && go mod tidy`
  Expected: modules resolve (test-only; contracts §6).

- [ ] **Step 3 (red then green): run the e2e test.**
  Run: `go test -race -tags=integration ./test/integration/ -run TestEndToEndPublishResolveDownload -count=1 -v`
  Expected: PASS — publishes both versions through the real validator, resolves `^1.0.0 -> 1.1.0`, downloads via the 302 presigned GET, and the sha256 matches the published digest. If Docker is unavailable in the sandbox, defer this run to CI and note it; the test must still compile (`go vet -tags=integration ./test/integration/`).

- [ ] **Step 4: commit.**
```bash
git add test/integration/e2e_integration_test.go go.mod go.sum
git commit -m "test(integration): end-to-end publish->resolve->download->sha256 against real Postgres+MinIO"
```

---

### Task 10.12 — CI hardening + coverage gate + CHANGELOG + v1.0.0 release

Wires every Day-10 gate into CI, adds the ~70% coverage gate on the three core packages (spec §7), writes the changelog, runs the full local green gate, and tags the release.

**Files:**
- Modify: `Makefile` (`cover-gate` target)
- Modify: `.github/workflows/ci.yaml` (coverage, trivy, openapi, deploy-validate, govulncheck jobs)
- Create: `CHANGELOG.md`

- [ ] **Step 1 (red): prove the coverage gate is missing, then add it.**
  Run: `make cover-gate`
  Expected: FAIL — `No rule to make target 'cover-gate'`.
  **Modify** `Makefile` — append at end of file (per-package so a thin package cannot hide behind a fat one):
```makefile
.PHONY: cover-gate

COVER_MIN ?= 70

## cover-gate: fail if unit coverage on the core packages drops below COVER_MIN%
cover-gate:
	@set -e; for pkg in internal/registry internal/skillpack internal/api; do \
	  out=$$(echo $$pkg | tr / _); \
	  go test -race -covermode=atomic -coverprofile=cover_$$out.out ./$$pkg/...; \
	  pct=$$(go tool cover -func=cover_$$out.out | awk '/^total:/ {gsub(/%/,"",$$3); print $$3}'); \
	  echo "$$pkg: $$pct% (min $(COVER_MIN)%)"; \
	  awk "BEGIN{ if ($$pct+0 < $(COVER_MIN)+0) { print \"  FAIL: $$pkg below $(COVER_MIN)%\"; exit 1 } }"; \
	done
```

- [ ] **Step 2 (green): run the coverage gate.**
  Run: `make cover-gate`
  Expected: a `pkg: NN% (min 70%)` line for each of `internal/registry`, `internal/skillpack`, `internal/api`, all >= 70, exit 0. If any package is below 70%, add table-driven cases to that package (do **not** lower `COVER_MIN`) — note: those source-owned packages belong to Days 06/07/04/09, so a genuine shortfall is escalated, not patched here.

- [ ] **Step 3: add the CI jobs.** **Modify** `.github/workflows/ci.yaml` — under the top-level `jobs:` map, after the last existing job, append these sibling jobs (two-space indent). If a `govulncheck` step already exists from Day 01, skip the `govulncheck` job below to avoid duplication.
```yaml
  coverage:
    name: coverage gate (>=70% on core packages)
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: "1.26"
      - name: Coverage gate
        run: make cover-gate

  openapi:
    name: openapi lint + contract test
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: "1.26"
      - name: Install vacuum
        run: go install github.com/daveshanley/vacuum@latest
      - name: Lint OpenAPI (fail on errors)
        run: $(go env GOPATH)/bin/vacuum lint -d -e internal/api/openapi.yaml
      - name: OpenAPI contract test
        run: go test ./test/openapi/...

  deploy-validate:
    name: kustomize (kubeconform) + shellcheck
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: "1.26"
      - name: Install kustomize + kubeconform
        run: |
          go install sigs.k8s.io/kustomize/kustomize/v5@latest
          go install github.com/yannh/kubeconform/cmd/kubeconform@latest
          echo "$(go env GOPATH)/bin" >> "$GITHUB_PATH"
      - name: Validate kustomize manifests
        run: make k8s-validate
      - name: Lint demo script
        run: |
          sudo apt-get update && sudo apt-get install -y shellcheck
          bash -n scripts/demo.sh
          shellcheck scripts/demo.sh

  govulncheck:
    name: govulncheck
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: "1.26"
      - name: Run govulncheck
        run: |
          go install golang.org/x/vuln/cmd/govulncheck@latest
          $(go env GOPATH)/bin/govulncheck ./...

  docker-scan:
    name: docker build + trivy (fail on HIGH,CRITICAL)
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Build image
        run: |
          docker build -t asr:${{ github.sha }} \
            --build-arg VERSION=${{ github.ref_name }} \
            --build-arg COMMIT=${{ github.sha }} .
      - name: Trivy image scan
        uses: aquasecurity/trivy-action@0.28.0
        with:
          image-ref: asr:${{ github.sha }}
          format: table
          exit-code: "1"
          ignore-unfixed: true
          severity: HIGH,CRITICAL
          vuln-type: os,library
```

- [ ] **Step 4: validate the workflow YAML.**
  Run: `python3 -c "import yaml; yaml.safe_load(open('.github/workflows/ci.yaml')); print('workflow YAML OK')"`
  Expected: `workflow YAML OK`.

- [ ] **Step 5: create `CHANGELOG.md`.**
```markdown
# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.0.0] - 2026-07-21

First public release of **agent-skill-registry** — a self-service HTTP registry
for versioned agent skill packs (publish, resolve, download). Postgres metadata,
content-addressed tarballs in S3/MinIO, presigned downloads.

### Added
- **Publish pipeline** — streamed `POST /v1/packs/{name}/versions`: sha256 while
  streaming, archive-safety + `SKILL.md` frontmatter validation before any S3
  write, content-addressed blob dedup, transactional persist, idempotent replay.
- **Immutability** — `(pack, version)` bytes are write-once; identical digest
  replays `200`, different digest returns `409 version_conflict`.
- **Semver resolution** — `GET /v1/packs/{name}/resolve?constraint=` (exact / caret
  / tilde / comparator / x-range / wildcard / `latest`) via `Masterminds/semver/v3`.
- **Yank / unyank** — reversible; excluded from resolve and default listings, still
  downloadable by exact version with a `Warning: 299` header.
- **Downloads** — `302` redirect to a short-lived presigned S3/MinIO GET.
- **Cursor pagination** — keyset cursors for pack and version listings.
- **Auth** — bearer API keys (`skr_live_…`) hashed at rest, `reader` / `publisher`
  / `admin` scopes, owner-principal ownership, `ADMIN_KEY_BOOTSTRAP` seeding.
- **OpenAPI contract** — served at `GET /v1/openapi.yaml`, vacuum-linted and
  enforced by a kin-openapi contract test in CI.
- **Observability** — Prometheus metrics, OTel traces (OTLP -> collector -> Jaeger),
  structured `slog` JSON logs, `/healthz` + `/readyz`, provisioned Grafana dashboard
  and SLO / alert rules.
- **Operations** — 12-factor config, `registry serve | migrate | keys` subcommands,
  graceful shutdown, embedded `golang-migrate` migrations, dual listeners.
- **Delivery** — `docker compose up` reviewer path, kustomize k8s manifests,
  multi-stage distroless image, GitHub Actions CI (lint, vet, unit + integration
  under `-race`, ~70% coverage gate, `govulncheck`, OpenAPI lint + contract test,
  kubeconform, shellcheck, Trivy).

[1.0.0]: https://github.com/Jpgomesf/agent-skill-registry/releases/tag/v1.0.0
```

- [ ] **Step 6 (green): run the full local gate.**
  Run:
```bash
go mod tidy && git diff --exit-code go.mod go.sum \
  && go build ./... \
  && go vet ./... \
  && golangci-lint run \
  && make cover-gate \
  && go test -race ./... \
  && make openapi-lint && make openapi-test \
  && make k8s-validate \
  && make demo-check \
  && (cd deploy/prometheus && promtool check rules rules.yaml && promtool test rules rules_test.yaml) \
  && govulncheck ./...
```
  Expected: all green. Fix any `golangci-lint` finding minimally (no `//nolint` without a justifying comment). If `govulncheck` flags a dependency, bump only that module (`go get <module>@<fixed> && go mod tidy`) and re-run the whole gate.

- [ ] **Step 7: run the integration suite once more.**
  Run: `go test -race -tags=integration -count=1 -timeout=15m ./...`
  Expected: PASS (defer to CI only if Docker is unavailable locally — note it in the PR).

- [ ] **Step 8: commit.**
```bash
git add Makefile .github/workflows/ci.yaml CHANGELOG.md
git commit -m "ci: coverage/openapi/kubeconform/shellcheck/trivy/govulncheck gates; add v1.0.0 CHANGELOG"
```

- [ ] **Step 9: tag and release (after review + merge to `main`).**
```bash
git switch main && git pull --ff-only
git tag --list v1.0.0    # expect empty
git tag -a v1.0.0 -m "agent-skill-registry v1.0.0"
git push origin v1.0.0
gh release create v1.0.0 --title "v1.0.0" \
  --notes "$(sed -n '/## \[1.0.0\]/,/^\[1.0.0\]:/p' CHANGELOG.md)"
```
  Expected: `gh` prints the release URL; `git tag --list v1.0.0` shows `v1.0.0`.

---

### Milestone exit — proof of green build

Run from inside `../asr-day-10` (before the Task 10.12 Step 9 merge/tag); every command must succeed:

```bash
go mod tidy && git diff --exit-code go.mod go.sum      # tidy, no drift
go build ./...                                          # compiles
go vet ./...                                            # vet clean
golangci-lint run                                       # lint clean
make cover-gate                                         # >=70% on registry/skillpack/api
go test -race ./...                                     # unit + openapi contract, race-clean
make openapi-lint && make openapi-test                  # served openapi valid, linted, routes documented
make k8s-validate                                       # base + overlay: Valid, Invalid: 0
make demo-check                                         # demo.sh: bash -n + shellcheck clean
(cd deploy/prometheus && promtool check rules rules.yaml && promtool test rules rules_test.yaml)  # SLO rules valid + tested
python3 -c "import json; json.load(open('deploy/grafana/dashboard.json'))"  # dashboard valid JSON
docker compose config >/dev/null                        # compose (registry + postgres + minio + jaeger + otel + prometheus + grafana) valid
go test -race -tags=integration -count=1 ./...          # e2e green (defer to CI if no Docker)
govulncheck ./...                                       # no known vulns
make docker-build                                       # distroless image builds
trivy image --exit-code 1 --ignore-unfixed --severity HIGH,CRITICAL agent-skill-registry:dev  # no HIGH/CRITICAL
python3 -c "import yaml; yaml.safe_load(open('.github/workflows/ci.yaml')); print('workflow YAML OK')"
test -f Dockerfile && test -f .dockerignore && test -f CHANGELOG.md && test -f CLAUDE.md
test -f README.md && test -f docs/architecture.md && test -f docs/SLO.md && test -f docs/demo.md
test "$(ls docs/adr/*.md | wc -l)" -ge 5
test -x scripts/demo.sh && test -f examples/web-scraper/SKILL.md
test -f deploy/k8s/overlays/local/kustomization.yaml && test -f deploy/prometheus/rules.yaml && test -f deploy/grafana/dashboard.json
```

Then, after the validation agent signs off and `feat/day-10-deploy-docs` is merged to `main`: `git tag --list v1.0.0 | grep -q v1.0.0` confirms the release. The milestone is done only when all of the above pass and CI (the new `coverage`, `openapi`, `deploy-validate`, `govulncheck`, and `docker-scan` jobs) is green on the merge commit.
