# agent-skill-registry

[![CI](https://github.com/Jpgomesf/agent-skill-registry/actions/workflows/ci.yaml/badge.svg)](https://github.com/Jpgomesf/agent-skill-registry/actions/workflows/ci.yaml)
[![Go 1.26](https://img.shields.io/badge/go-1.26-00ADD8?logo=go)](https://go.dev)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](./LICENSE)

A production-grade HTTP registry for versioned **agent skill packs** — publish, resolve, download. Postgres holds metadata; content-addressed `tar.gz` blobs live in S3/MinIO and are served via short-lived presigned GET URLs.

**Two invariants everything leans on:** (1) a `(pack, version)` coordinate is **immutable** — no `--force`; (2) uploads go **through** the service (the server computes the digest, never trusting a client hash), while downloads **redirect** to the blob store.

## Architecture

```mermaid
flowchart LR
    C["client (curl / demo.sh)"]
    subgraph svc["registry service"]
      API["API :8080 + admin :9090"]
    end
    PG[("Postgres<br/>metadata")]
    S3[("S3 / MinIO<br/>content-addressed blobs")]
    OBS[["observability sidecar<br/>Prometheus · OTel→Jaeger · Grafana"]]

    C -->|"publish / resolve (streamed through)"| API
    API -->|"metadata"| PG
    API -->|"blob head / put"| S3
    API -. "302 presigned GET" .-> C
    C -. "download bytes (direct)" .-> S3
    API -->|"/metrics · OTLP traces"| OBS
```

## Quickstart

```bash
docker compose up -d           # api + postgres + minio + prometheus + grafana + jaeger + otel-collector
curl -fsS localhost:9090/readyz   # wait for 200
./scripts/demo.sh              # end-to-end publish -> resolve -> download -> sha256 verify (<5 min)
```

Walkthrough and overrides: [docs/demo.md](./docs/demo.md). Architecture and decisions: [docs/architecture.md](./docs/architecture.md), the [ADRs](./docs/adr/), and [docs/SLO.md](./docs/SLO.md).

## Endpoints

Business listener `:8080` (all under `/v1`). Full contract: served at `GET /v1/openapi.yaml` (source [`internal/api/openapi.yaml`](./internal/api/openapi.yaml)).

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

RED metrics + domain counters, OTel traces on the three core flows, a provisioned Grafana dashboard, and multi-burn-rate SLO alerts. Rules in [`deploy/prometheus/rules.yaml`](./deploy/prometheus/rules.yaml); full rationale in [docs/SLO.md](./docs/SLO.md).

| SLI | Definition | SLO |
|---|---|---|
| Availability | non-5xx / total on `/v1/*` | 99.9% |
| Resolve latency | resolve requests < 200ms | 99% |
| Download-redirect availability | download requests not 5xx | 99.9% |

## Deployment

- **`docker compose up`** — the one-command reviewer path (api + deps + observability).
- **Kubernetes** — [`deploy/k8s`](./deploy/k8s) (kustomize `base` + `overlays/local`): hardened 2-replica Deployment (non-root, read-only rootfs, all caps dropped, `seccompProfile: RuntimeDefault`), Service, ConfigMap, Secret (placeholders), advisory-lock migrate Job, ServiceMonitor + PrometheusRule, PodDisruptionBudget. `make k8s-validate` gates CI; a one-time kind apply is in [deploy/k8s/README.md](./deploy/k8s/README.md).

## Roadmap (deliberate v1 cuts)

Scoped out of v1 on purpose (YAGNI) — each is a conscious deferral, not an oversight:

- **CLI + Redoc docs page** — v1 is HTTP-only; `curl`/`demo.sh` is the client ([ADR 0002](./docs/adr/0002-http-only-no-cli-ui.md)).
- **Blob garbage collection / refcounts** — `blobs` are write-once with no GC yet ([ADR 0003](./docs/adr/0003-postgres-s3-split-content-addressing.md)).
- **OIDC/SSO + key-rotation UI** — bearer API keys only for now ([ADR 0004](./docs/adr/0004-api-key-auth-sha256.md)).
- **Search / full-text discovery** — listing is cursor-paginated prefix only.

## Built AI-first

Developed with an agentic workflow under explicit guardrails: a repo [`CLAUDE.md`](./CLAUDE.md) encodes the layer boundaries and a "not done until lint + vet + test pass" gate; every milestone shipped on its own branch behind a validation review.

## Development

```bash
make lint    # golangci-lint
make vet     # go vet
make build   # go build ./...
make test    # go test -race ./...
make ci      # everything CI runs
```
