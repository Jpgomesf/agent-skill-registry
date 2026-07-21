# agent-skill-registry — v1 Design

> A production-grade, self-service HTTP registry for versioned **agent skill packs** — publish, resolve, download. First public Go project for João Pedro Gomes Ferreira (GitHub: **Jpgomesf**); code-quality signal is the product.
>
> **Stack:** Go 1.26 · Postgres · S3/MinIO · docker-compose (guaranteed reviewer path) + kustomize/kind · Prometheus + Grafana + OTel. **Date:** 2026-07-21.

A skill pack is a `tar.gz` of a Claude Code-style skill directory: a `SKILL.md` with YAML frontmatter (`name`, `description`) plus supporting files. Metadata lives in Postgres; tarballs live content-addressed in an S3-compatible blob store, served via short-lived presigned GET URLs.

**Two architectural invariants everything leans on:**
1. **Versions are immutable.** A `(pack, version)` coordinate, once created, never changes bytes. There is no `--force`.
2. **Uploads go *through* the service; downloads *redirect* to the blob store.** Uploads are the integrity/validation gate (the server computes the digest and validates the archive — it never trusts a client hash). Downloads are bandwidth offloaded to S3 via presigned URLs. This asymmetry is the headline talking point.

**Deep track:** this project goes deepest on **observability / reliability** (the JD's "own reliability" ask). Kubernetes is deliberately "good enough" (kustomize + kubeconform in CI + a one-time local kind validation) — `docker compose up` is the guaranteed one-command reviewer path.

---

## 1. API contract

REST-ish, resource-oriented, JSON in / JSON out (except the tarball body). Everything versioned under `/v1`. OpenAPI 3.1 hand-written at `api/openapi.yaml` and served raw at `GET /v1/openapi.yaml`.

### 1.1 Resources

| Resource | Identity | Mutability |
|---|---|---|
| **Owner** | `owner_id` | Stable principal; keys resolve to it |
| **Pack** | `{name}` (flat, no namespace in v1) | Metadata (description) mutable by owner; identity immutable |
| **Version** | `{name}@{semver}` | **Immutable bytes**; only the `yanked` flag flips |
| **Blob** | `sha256:{hex}` | Write-once, content-addressed, shared across versions |
| **API key** | `key_id` | Revocable; belongs to an owner |

`name` matches `^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$` (DNS-label-ish, lowercase). `latest` is a **computed** pointer = highest non-prerelease, non-yanked version; there are no user-managed dist-tags in v1.

### 1.2 Endpoints

```
# Operational (admin listener :9090)
GET  /healthz                                   liveness  (process only, no deps)
GET  /readyz                                    readiness (DB ping + blob head)
GET  /metrics                                   Prometheus

# Business (public listener :8080, all under /v1)
GET  /v1/openapi.yaml                           served contract
GET  /v1/packs?limit=&cursor=&q=                list packs (cursor paginated)
GET  /v1/packs/{name}                           pack metadata + latest version
GET  /v1/packs/{name}/versions?limit=&cursor=&include_yanked=
                                                list versions (semver-desc)
POST /v1/packs/{name}/versions                  PUBLISH a version         [publisher]
GET  /v1/packs/{name}/versions/{version}        version metadata
GET  /v1/packs/{name}/versions/{version}/download   302 → presigned S3 GET
POST /v1/packs/{name}/versions/{version}/yank   yank / unyank             [publisher, owner]
GET  /v1/packs/{name}/resolve?constraint=^1.2.0 resolve constraint → best version
POST /v1/keys                                   mint a key                [admin]
```

Nine business endpoints + three operational. No hard-delete in v1 (immutability > tidiness).

### 1.3 Publish flow (`POST /v1/packs/{name}/versions`)

Single streamed request — no multipart (KISS).

```
POST /v1/packs/web-scraper/versions
Authorization: Bearer skr_live_…
Content-Type: application/gzip
X-Pack-Version: 1.2.0
X-Content-SHA256: sha256:9f2b…      (optional client assertion, cross-checked only)

<gzip stream of the skill directory>
```

Server pipeline — each step a distinct, testable function:
1. **AuthN/AuthZ** — valid key with `publisher`; resolve key → owner. If pack exists, owner must match (or `admin`). New pack → first-publish claims ownership (see §1.6 for the race).
2. **Stream + guard + hash** — copy the gzip stream through a sha256 hasher into a size-limited spool (`http.MaxBytesReader` on compressed body). Produces `digest`.
3. **Validate on the spooled copy** (see §1.7) — archive safety + `SKILL.md` frontmatter. Any failure → `422`. **This happens before any S3 PUT** — invalid/hostile archives are never persisted.
4. **Immutability check** — if `(pack, version)` exists: identical `digest` → **200** idempotent replay (return stored record); different `digest` → **409** `version_conflict`.
5. **Blob PUT (dedup)** — `HeadObject` the content-addressed key; if present skip (dedup hit), else `PutObject` with `ChecksumSHA256` set so S3 rejects a corrupted upload.
6. **Persist** — insert the `versions` row in a transaction; on `UNIQUE(pack_id, version)` violation from a concurrent publisher, re-run step 4 (identical digest → 200, else 409).

**Response `201 Created`** (`Location` + `ETag: "sha256:…"` headers set):
```json
{
  "name": "web-scraper",
  "version": "1.2.0",
  "digest": "sha256:9f2b…",
  "size_bytes": 40213,
  "manifest": { "name": "web-scraper", "description": "Scrape structured data from web pages." },
  "files": ["SKILL.md", "scripts/scrape.py"],
  "yanked": false,
  "published_at": "2026-07-21T14:02:11Z",
  "published_by": "key_a1b2",
  "download_url": "/v1/packs/web-scraper/versions/1.2.0/download"
}
```

### 1.4 Idempotency

Publish is idempotent **by resource identity + digest** — no `Idempotency-Key` header, no ledger table:
- Re-POST identical `(name, version)` with the **same digest** → **200** (returns the existing record).
- Same `(name, version)` with a **different digest** → **409** `version_conflict`.

`GET`s are naturally idempotent. Yank is last-writer-wins on a boolean.

### 1.5 Semver resolution (`resolve?constraint=<expr>`)

Uses `github.com/Masterminds/semver/v3` (writing a semver matcher is not the flex). Accepted grammar: exact `1.2.3`, caret `^1.2.3`, tilde `~1.2.3`, comparators `>=1.2.0 <2.0.0`, x-range `1.x`/`1.2.x`, wildcard `*`, and `latest`.

Algorithm — **runs in Go over a small candidate set** (a pack has tens of versions; SQL cannot correctly evaluate `^1.2.0` or numeric prerelease ordering):
1. Load all **non-yanked** versions of the pack (SQL returns them coarsely ordered via the `is_prerelease`-first index; final ordering is done in Go).
2. `latest` → highest non-prerelease. Else parse `constraint`; unparseable → **400** `invalid_constraint`.
3. **Prerelease rule** (node-semver/Cargo): a prerelease (`1.3.0-rc.1`) is eligible only when the constraint *explicitly* carries a prerelease at the same `[major,minor,patch]` tuple. `^1.2.0` does **not** match `1.3.0-rc.1`; `>=1.3.0-0 <1.4.0` does.
4. Return the **highest** satisfying version + `download_url`. None → **404** `no_matching_version`.

```json
{ "constraint": "^1.0.0", "resolved": "1.2.0",
  "digest": "sha256:9f2b…", "download_url": "/v1/packs/web-scraper/versions/1.2.0/download" }
```

### 1.6 Immutability, yank, concurrency

- **Immutability:** enforced by `UNIQUE(pack_id, version)` + the digest check. Re-publishing different bytes → hard **409**.
- **Yank** (`POST …/{version}/yank` with `{"yanked": true, "reason": "…"}`): reversible (crates.io semantics). A yanked version is **excluded** from `resolve` and default `versions` listings, **remains downloadable by exact version** (existing lockfiles keep working) with a `Warning: 299 - "version yanked: <reason>"` header, and keeps its blob/metadata. If the yanked version was `latest`, `latest` is recomputed as the next-highest non-yanked stable; if none remain, `GET /v1/packs/{name}` returns `latest: null`.
- **Concurrent same-version publish:** both pass the pre-check; `UNIQUE(pack_id, version)` lets one `INSERT` win; the loser re-runs step 4. No app-level locking.
- **Concurrent first-publish of the same new name:** both see the pack absent and `INSERT packs`; `UNIQUE(name)` lets one win. The loser **catches the unique violation, re-reads the pack, and re-runs the ownership check** (→ 403 if not owner; proceed if same owner). Explicitly handled, never a 500.

### 1.7 SKILL.md + archive validation (publish-time gate)

All failures → **422** `validation_failed` with a per-field `errors[]`. Enforced **during extraction**, before any S3 write:

**Archive safety** — valid gzip → valid tar; compressed ≤ `MAX_UPLOAD_BYTES` (default 10 MiB); **decompressed ≤ `MAX_UNCOMPRESSED_BYTES`** (default 50 MiB, counted through a `LimitReader` on the gzip stream — zip-bomb guard); ≤ `MAX_TARBALL_FILES` (default 2000); **regular files and dirs only** — reject absolute paths, `..` traversal, symlinks, hardlinks, device files; `SKILL.md` must exist at the skill root.

**Frontmatter** — `SKILL.md` opens with a `---` YAML block; required `name` (== pack name) and `description` (1–500 chars, non-empty); optional `version` (valid semver; if present must equal `X-Pack-Version`), `license`, `keywords` (≤ 20). Unknown keys → `warnings[]`, not a rejection (forward-compat).

### 1.8 Error model — RFC 9457 problem+json

Every non-2xx is `application/problem+json` with a stable machine code as the last path segment of `type` (documented in the README so clients branch on `type`, not prose):

| code | status | when |
|---|---|---|
| `pack_not_found` | 404 | unknown pack |
| `version_not_found` | 404 | unknown exact version |
| `no_matching_version` | 404 | constraint satisfied by nothing |
| `version_conflict` | 409 | different bytes to an existing version |
| `validation_failed` | 422 | archive/manifest failures (has `errors[]`) |
| `invalid_constraint` | 400 | unparseable semver expression |
| `payload_too_large` | 413 | archive over limits |
| `unauthorized` / `forbidden` | 401 / 403 | missing key / wrong owner or scope |
| `internal` | 500 | unexpected |

```json
{ "type": "https://github.com/Jpgomesf/agent-skill-registry/errors/version_conflict",
  "title": "version already exists", "status": 409,
  "detail": "web-scraper@1.2.0 is already published and versions are immutable",
  "request_id": "01J…" }
```

### 1.9 Pagination

Keyset (cursor), never offset — stable under concurrent publishes. `?limit=` (default 50, max 100) `&cursor=<opaque>`; cursor is base64 of `(sort_key, id)`. Response: `{ "items": [...], "next_cursor": "eyJ…" | null }`.

### 1.10 OpenAPI discipline

**Code-first, spec-verified.** `api/openapi.yaml` is hand-written (it doubles as the downloadable contract). CI lints it (`vacuum`/`redocly`) and validates a sample of live integration responses against the schema (`kin-openapi`). No server-interface codegen (oapi-codegen) and no property-fuzzing (schemathesis) — both surface low-value friction on a solo v1.

---

## 2. Data model (Postgres)

`pgx/v5` pool, thin hand-written repositories, no ORM. Migrations via `golang-migrate` with SQL embedded via `embed.FS`, applied by a dedicated `registry migrate` subcommand (never inside request handlers), guarded by `pg_advisory_lock` so concurrent runners serialize.

```sql
CREATE TABLE owners (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name       text NOT NULL UNIQUE,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE api_keys (
  id           text PRIMARY KEY,               -- public id, e.g. 'key_a1b2'
  owner_id     uuid NOT NULL REFERENCES owners(id),
  key_hash     bytea NOT NULL UNIQUE,          -- sha256(secret)
  name         text NOT NULL,
  scopes       text[] NOT NULL,                -- {'reader','publisher','admin'}
  created_at   timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz,
  revoked_at   timestamptz
);

CREATE TABLE packs (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name        text NOT NULL UNIQUE
              CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$'),
  description text NOT NULL DEFAULT '',
  owner_id    uuid NOT NULL REFERENCES owners(id),   -- stable principal, NOT a key
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE blobs (
  digest      text PRIMARY KEY,               -- 'sha256:<hex>'
  size_bytes  bigint NOT NULL,
  s3_key      text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE versions (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  pack_id        uuid NOT NULL REFERENCES packs(id) ON DELETE CASCADE,
  version        text NOT NULL,               -- canonical semver string
  major          int  NOT NULL,
  minor          int  NOT NULL,
  patch          int  NOT NULL,
  prerelease     text NOT NULL DEFAULT '',    -- '' == stable
  is_prerelease  boolean NOT NULL DEFAULT false,
  blob_digest    text NOT NULL REFERENCES blobs(digest),
  size_bytes     bigint NOT NULL,
  manifest       jsonb NOT NULL,              -- parsed frontmatter
  files          jsonb NOT NULL,              -- []string
  yanked         boolean NOT NULL DEFAULT false,
  yanked_reason  text,
  published_by   text NOT NULL REFERENCES api_keys(id),
  published_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (pack_id, version)                   -- immutability + idempotency + concurrency arbiter
);

-- Coarse candidate ordering: stable (is_prerelease=false) ranks ABOVE prereleases.
-- Final ordering/matching is done in Go via Masterminds/semver — the DB order is only a prefilter.
CREATE INDEX idx_versions_resolve
  ON versions (pack_id, is_prerelease, major DESC, minor DESC, patch DESC);
CREATE INDEX idx_versions_page ON versions (pack_id, published_at, id);
CREATE INDEX idx_packs_page    ON packs (created_at, id);
```

Constraints that carry weight: `UNIQUE(pack_id, version)` is the immutability/idempotency/concurrency backbone; `packs.owner_id → owners(id)` keeps ownership stable across key rotation; `api_keys.key_hash UNIQUE` gives O(1) auth lookup. The `is_prerelease`-first index deliberately does **not** attempt full semver order (numeric prerelease comparison and correct `''` > `'rc'` ranking only work in Go) — it is an honest coarse prefilter.

---

## 3. Blob storage layout

`aws-sdk-go-v2/s3` with a custom endpoint resolver (MinIO local / S3 prod), behind a narrow `blob.Store` interface (`Put`, `Head`, `PresignGet`) so the SDK never leaks past `internal/blob`.

- **Content-addressed, sharded keys** — immutability by construction:
  `skills/sha256/<aa>/<full-64-hex>.tar.gz` (2-char fan-out avoids hot prefixes, mirrors git/OCI).
- **Integrity:** the server computes sha256 while streaming the upload; `X-Content-SHA256`, if supplied, is cross-checked only (client hash is never trusted). `PutObject` sets `ChecksumSHA256` so S3 rejects corruption at write time. Identical tarballs collapse to one object (dedup) for free.
- **Immutability:** objects are write-once; a `Head`-then-`Put` skips existing keys. No S3 versioning needed. Yank never deletes the blob (reproducibility/audit); unreferenced-blob GC is roadmap.
- **Downloads:** `302` to a presigned GET (TTL `PRESIGN_TTL`, default 5 min) signed with `response-content-type=application/gzip` and `response-content-disposition=attachment; filename=<name>-<version>.tar.gz`. The `302` carries `Cache-Control: no-store` so clients don't cache a URL that expires. Bytes never transit the API pods.

---

## 4. Auth (simplest defensible v1)

**Bearer API keys, hashed at rest.** Format `skr_live_<publicid>_<secret>`. The server splits on `_`, looks up `api_keys.id`, and compares `sha256(secret)` against the stored hash in constant time. Because the secret is 256-bit high-entropy random, sha256 (not bcrypt) is the correct, fast choice — noted in an ADR.

- **Scopes:** `reader` (all GETs), `publisher` (publish/yank), `admin` (mint keys).
- **Ownership** resolves through the **owner principal**, not the key: the first publisher of a name binds the pack to their `owner_id`; subsequent publishes/yanks require an owner-matching key (or `admin`). Revoking or rotating a key never orphans a pack.
- **Anonymous reads** off by default; `ANON_READ_ENABLED=true` opens GETs for a public-registry demo.
- **Bootstrap:** an admin key is seeded from `ADMIN_KEY_BOOTSTRAP` (hashed on first boot) so the system is usable with no chicken-and-egg. `Authorization` is never logged; hashes/secrets are never serialized.

---

## 5. Observability (the deep track)

### 5.1 Metrics (Prometheus, `promhttp`) — cardinality discipline

Labels are drawn only from bounded sets. **Never** put pack name, version, digest, key id, or cursor in a label. `route` is the *templated* path (`/v1/packs/{name}/resolve`), never the raw path.

```
# HTTP (middleware)
http_requests_total{method,route,status}              counter
http_request_duration_seconds{method,route}           histogram (classic buckets)
http_requests_in_flight{route}                        gauge
http_upload_bytes                                     histogram

# Domain
registry_publish_total{result}                        result=success|conflict|invalid|error
registry_publish_duration_seconds                     histogram (full server-side publish)
registry_resolve_total{result}                        result=hit|no_match|pack_not_found
registry_download_total{result}                       result=redirect|not_found|yanked
registry_validation_failures_total{reason}            reason=path_traversal|too_large|too_many_files|missing_skill_md|bad_frontmatter|not_gzip|symlink
registry_blob_dedup_hits_total                        counter

# Dependencies
s3_request_duration_seconds{op}                       op=put|head|presign
db_pool_conns_in_use / _idle / _acquire_seconds       pgx pool collector
build_info{version,commit,go_version}                 gauge=1
```
Classic histogram buckets (not native histograms/exemplars) — deterministic for reviewers, no Prometheus-version fragility.

### 5.2 Traces (OTel SDK + `otelhttp`)

One root span per request → child spans on the three core flows: **publish** (`auth.verify`, `tarball.validate` with attrs `file_count`/`uncompressed_bytes`, `blob.head`, `blob.put`, `db.insert_version`), **resolve** (`db.list_versions` attr `candidate_count`, `semver.resolve` attrs `constraint`/`resolved`), **download** (`db.lookup`, `blob.presign`). Name/version/digest live on span *attributes* (fine — not Prometheus labels). W3C context propagation; OTLP export to a **collector** → Jaeger in compose. `request_id`/`trace_id` stamped into every structured log line (`slog` JSON) for logs↔traces correlation.

### 5.3 Health vs readiness

- **`/healthz`** (liveness): process only, always 200 unless wedged. A DB/S3 blip must **not** restart pods.
- **`/readyz`** (readiness): DB `Ping` (250 ms) + blob `HeadBucket` (result cached ~5 s), 503 if either fails → pod pulled from Service, not restarted. Also returns 503 during graceful shutdown so the LB drains first.
- **`/metrics`, `/healthz`, `/readyz`** live on the admin listener `:9090`; business traffic on `:8080` — keeps metrics off the public surface with no NetworkPolicy.

### 5.4 SLIs → SLOs (3, all observable, 30-day window)

| SLI | Definition | SLO |
|---|---|---|
| **Availability** | non-5xx / total on `/v1/*` (4xx excluded — client-caused) | **99.9%** |
| **Resolve latency** | fraction of `resolve` requests < 200 ms (hot path before every download) | **99%** |
| **Download-redirect availability** | fraction of `download` requests returning a 302 (not 5xx) | **99.9%** |

(The unfalsifiable "integrity = 100%" SLI is dropped — nothing runs a scrub, so it could never fail.) Recording rules compute the SLIs; alerts are deliberately lean:

```yaml
- alert: AvailabilityFastBurn      # page: 14.4x burn over 1h AND 5m
- alert: AvailabilitySlowBurn      # ticket: 6x burn over 6h AND 30m
- alert: ResolveLatencyHigh        # ticket: p99 resolve > 200ms for 10m
- alert: ReadinessFailing          # page: readyz==0 for 2m
- alert: ValidationFailureSpike    # ticket: high validation-failure rate (possible abuse)
```
One provisioned Grafana dashboard (`deploy/observability/dashboards/registry.json`): RED panels + SLO burn + dedup ratio.

---

## 6. Operations

- **Config:** 12-factor env → one typed `Config` struct (`caarlos0/env`), validated at boot, fail-fast on missing/invalid. Vars: `API_ADDR`, `ADMIN_ADDR`, `DATABASE_URL`, `S3_ENDPOINT/BUCKET/REGION/ACCESS_KEY_ID/SECRET_ACCESS_KEY`, `OTEL_EXPORTER_OTLP_ENDPOINT`, `LOG_LEVEL`, `MAX_UPLOAD_BYTES` (10 MiB), `MAX_UNCOMPRESSED_BYTES` (50 MiB), `MAX_TARBALL_FILES` (2000), `PRESIGN_TTL` (5m), `REQUEST_TIMEOUT` (30s), `UPLOAD_TIMEOUT` (60s), `SHUTDOWN_TIMEOUT` (15s), `ANON_READ_ENABLED`, `ADMIN_KEY_BOOTSTRAP`. Every var tabled in the README.
- **Single binary, subcommands** (a `switch os.Args[1]`, not cobra): `registry serve`, `registry migrate up|down`, `registry keys create`.
- **HTTP hardening:** `ReadHeaderTimeout 5s`, `IdleTimeout 60s`, `MaxHeaderBytes` set. **No global `WriteTimeout`** (it truncates legitimate uploads/downloads) — instead per-route context-timeout middleware (`REQUEST_TIMEOUT`, `UPLOAD_TIMEOUT` on publish). Body bounded by `http.MaxBytesReader`. DB/S3 calls inherit the request context.
- **Graceful shutdown:** `signal.NotifyContext` on SIGTERM → flip `/readyz` to draining → `server.Shutdown(ctx)` bounded by `SHUTDOWN_TIMEOUT` → close pgx pool, flush OTel, close S3 client. k8s `terminationGracePeriodSeconds: 30`, `preStop: sleep 5`.
- **Migrations at deploy:** k8s runs `registry migrate up` as a pre-deploy **Job** (advisory-lock guarded), app pods roll only after it succeeds. Compose runs it as a one-shot `depends_on` service. Never in the request path.
- **Kubernetes manifest set** (`deploy/k8s/`, kustomize `base` + `overlays/local`): `Deployment` (2 replicas), `Service`, `ConfigMap`, `Secret` (placeholders; prod note: external-secrets/SOPS), migrate `Job`, `ServiceMonitor` + `PrometheusRule` (fit the observability track), `PodDisruptionBudget` (minAvailable 1). Probes → `/healthz` + `/readyz`. `securityContext`: non-root, `readOnlyRootFilesystem`, drop all caps, `seccompProfile: RuntimeDefault`. Resources: requests `100m/256Mi`, limits `500m/512Mi`. **Validation:** `kustomize build | kubeconform -strict` gates CI; a full `kubectl apply` + rollout-wait on a local **kind** cluster is done **once by hand** and documented (not CI-gated — kind-in-CI is flaky and would break the green-CI-every-day promise). *(HPA, NetworkPolicy, topologySpread → roadmap.)*

---

## 7. Testing strategy

- **Unit (no I/O, table-driven):** semver resolution matrix (caret/tilde/range/x-range/wildcard/prerelease/no-match/yank-exclusion), archive-safety guards (traversal, symlink, zip-bomb decompressed cap, too-many-files, not-gzip), SKILL.md frontmatter, config parse/validate, auth scope/ownership, problem+json mapping, cursor encode/decode. These are where a reviewer judges Go taste — make them exemplary.
- **Integration (real deps via `testcontainers-go`: Postgres + MinIO, gated behind `-tags=integration`):** publish → resolve `^1.0.0` → download → sha256-verify; immutability 409; idempotent republish 200; yank hides from resolve but exact download works with `Warning`; dedup (two versions, identical bytes, one blob); **concurrent same-version publish** (one 201, one 409); **concurrent first-publish race**; pagination stability; unauthorized/forbidden.
- **Contract:** OpenAPI lint (`vacuum`) + `kin-openapi` response-schema assertions on a sample of integration responses.
- **Race:** all tests under `-race`.
- **CI (GitHub Actions, single Go 1.26):** `golangci-lint` → `go vet` → unit → integration (Postgres+MinIO service containers) → `govulncheck` → OpenAPI lint + contract assertions → `kustomize build | kubeconform -strict` → multi-stage distroless `docker build` + `trivy` (fail on HIGH). Coverage reported, modest gate (~70%) on `internal/registry`, `internal/skillpack`, `internal/api` — enough to prevent rot without test theater.

---

## 8. Repo layout (shallow, senior Go — three layers, not seven)

```
agent-skill-registry/
├── README.md  CLAUDE.md  LICENSE  CHANGELOG.md  Makefile  .golangci.yml
├── docker-compose.yaml            # the one-command reviewer path
├── .github/workflows/ci.yaml      # the reliability showcase
├── api/openapi.yaml               # hand-written contract, also served
├── cmd/registry/main.go           # tiny: parse config, dispatch subcommand — no logic
├── internal/
│   ├── api/                       # HTTP: router, handlers, middleware, problem+json mapping
│   ├── registry/                  # domain: publish, resolve, yank, ownership (no HTTP, no SQL, no AWS types)
│   ├── skillpack/                 # pure: tarball safety + SKILL.md frontmatter parse/validate (zero I/O)
│   ├── store/                     # Postgres via pgx repos + embedded migrations
│   ├── blob/                      # blob.Store interface + S3/MinIO impl (content-addressed keys)
│   ├── auth/                      # api-key hashing, scopes, owner-principal checks
│   ├── observability/            # slog, OTel, metrics registration, health
│   └── config/                    # env parse + validation
├── deploy/
│   ├── compose/                   # prometheus / grafana / otel-collector / jaeger / minio config
│   ├── k8s/                       # kustomize base + overlays/local
│   └── observability/             # prometheus rules, slo.yaml, grafana dashboard
├── docs/  architecture.md · adr/ (~5) · demo.md
├── examples/web-scraper/          # a REAL skill pack: SKILL.md + a helper file
├── scripts/demo.sh                # non-interactive <5-min reviewer path (CI-smoke-tested)
└── test/integration/              # testcontainers end-to-end
```

Layer rule (the seniority tell): **`api → registry → {store, blob}`**, interfaces defined by the *consumer* (`registry` declares what it needs from `store`/`blob`), `skillpack` kept pure. No `pkg/`, no `entity/repository/usecase/controller` ceremony, one implementation per interface.

---

## 9. Docs plan

- **README** (front-loads the 90-second win): one-liner + CI/Go/license badges → what & why (3 sentences) → **one Mermaid architecture diagram** (client → API → {Postgres, S3/MinIO}, presigned-download arrow, observability sidecar) → `docker compose up` quickstart + 4-line curl demo → endpoint table + link to `openapi.yaml` → error-`type` catalog → observability/SLO table → roadmap (the explicit YAGNI kills) → a short "built AI-first" note.
- **docs/architecture.md:** publish/download sequence diagrams, the layer rules, data + blob model, failure modes / reliability posture. One page, each claim linked to code.
- **docs/adr/ (~5, MADR-lite):** 0001 HTTP-only no CLI/UI · 0002 Postgres+S3 split & content-addressing · 0003 API-key auth over OIDC (+ sha256-not-bcrypt) · 0004 semver resolution & prerelease rules · 0005 idempotency via identity+digest (no Idempotency-Key). ADRs are where a solo project proves it made decisions, not defaults — highest reviewer ROI.
- **docs/demo.md + scripts/demo.sh (<5 min, CI-smoke-tested so it never rots):** `docker compose up` → wait `/readyz` → publish `web-scraper@1.0.0` and `@1.1.0` (one a demo of resolve) → `resolve ^1.0.0` returns `1.1.0` → download follows 302 to presigned MinIO URL → `sha256sum` matches the published digest → open Grafana (live RED + latency) and a publish trace in Jaeger.
- **CLAUDE.md in repo root:** architecture rules, layer boundaries, the "not done until lint+test+vet pass" gate, commit conventions — literal evidence of an agentic-tool workflow with guardrails, which is exactly the artifact class the JD names.

---

## 10. Roadmap (post-v1)

Explicitly deferred, each a one-line roadmap entry (say them out loud so the restraint is legible):
- **Namespaces** (`{namespace}/{name}`) and per-namespace teams.
- **User-managed dist-tags / channels** (`:beta`) with yank-repointing cascade.
- **Hard-delete + unreferenced-blob GC** (the `blobs` table is ready; no refcount until GC ships).
- **CLI** and a **Redoc** static docs page (HTTP-only mandate holds for v1).
- **OIDC/SSO**, key rotation UI, **rate limiting** (in-memory token bucket first).
- **Distributed-tracing fan-out** to Tempo, native histograms + exemplars.
- **k8s prod hardening:** HPA (custom in-flight metric), NetworkPolicy, topologySpreadConstraints, external-secrets; kind-in-CI validation once stable.
- **Blob scrub job** — would make a real durability/integrity SLI falsifiable.
- **Server-side search** and inter-pack dependency graphs.

---

## Dependencies (few, well-chosen)

`chi` (routing) · `pgx/v5` (Postgres) · `aws-sdk-go-v2/s3` (+ MinIO endpoint) · `Masterminds/semver/v3` · `golang-migrate` · `prometheus/client_golang` · `go.opentelemetry.io/otel` (+ `otelhttp`, OTLP) · `caarlos0/env` (config) · `goccy/go-yaml` (frontmatter) · `testcontainers-go`, `kin-openapi` (test-only). Everything else stdlib.

