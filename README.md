# agent-skill-registry

[![CI](https://github.com/Jpgomesf/agent-skill-registry/actions/workflows/ci.yaml/badge.svg)](https://github.com/Jpgomesf/agent-skill-registry/actions/workflows/ci.yaml)
[![Go 1.26](https://img.shields.io/badge/go-1.26-00ADD8?logo=go)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

A production-grade HTTP registry for versioned **agent skill packs** — publish, resolve, download. Postgres metadata + content-addressed S3/MinIO tarballs served via short-lived presigned GET URLs.

> Work in progress. Milestone 01 (skeleton & CI spine) is live: `registry serve` answers `GET /healthz` on the admin listener `:9090`.

## Quickstart (local deps)

```bash
docker compose up -d          # Postgres + MinIO (bucket "skills" auto-created)
go run ./cmd/registry serve   # requires DATABASE_URL and S3_BUCKET set
curl -s localhost:9090/healthz  # -> ok
```

## Development

```bash
make lint    # golangci-lint
make vet     # go vet
make build   # go build ./...
make test    # go test -race ./...
make ci      # everything CI runs
```
