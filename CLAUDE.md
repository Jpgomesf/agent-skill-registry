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
The domain shares plain row structs from `internal/store` and consumes the co-located `blob.Store`
interface; the resulting transitive `pgx`/`aws` closure is a documented, deliberate choice
(see [ADR 0007](./docs/adr/0007-transitive-dependency-closure.md)), not a leak — no infra
type ever appears in a `registry` or `api` signature.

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
Commits (no `Co-Authored-By` trailers), golangci-lint clean before every commit.
Each milestone ships on its own branch behind a validation review.
