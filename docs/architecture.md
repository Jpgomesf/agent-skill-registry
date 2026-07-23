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
