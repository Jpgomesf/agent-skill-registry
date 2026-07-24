# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

Nothing yet.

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

[Unreleased]: https://github.com/Jpgomesf/agent-skill-registry/compare/v1.0.0...HEAD
[1.0.0]: https://github.com/Jpgomesf/agent-skill-registry/releases/tag/v1.0.0
