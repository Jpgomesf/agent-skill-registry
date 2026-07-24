# 7. Deliberate transitive-dependency closure (pgx/aws reachable from registry)

## Status
Accepted

## Context
`internal/registry` is the pure domain layer: its **exported surface** carries no
`pgx` and no `aws-sdk` types. Yet its *build-time* dependency closure does pull in
both. Two design choices cause this, and both are intentional:

1. **Shared row structs.** `registry` imports `internal/store` for plain data
   types (`store.Owner`, `store.Pack`, `store.Version`, `store.APIKey`, …). Those
   structs are pure data, but they live in the same package as the pgx-backed
   repositories, so importing them makes `pgx` reachable in the graph. The Type
   Registry explicitly sanctions this: `registry`, `auth`, and `observability`
   MAY import `store` for these data types (allowed layer direction; no pgx types
   leak through a signature).
2. **Co-located blob interface.** `blob.Store` (the consumer-facing interface)
   sits in `internal/blob` next to `blob.S3Store` (the aws-sdk implementation).
   Depending on the interface therefore makes `aws-sdk-go-v2` reachable, even
   though no AWS type crosses the interface boundary.

The alternative — a `types`/`dto` package with duplicated structs, plus splitting
every adapter package into `blob/api` + `blob/s3` and `store/model` + `store/pg`
sub-packages — would purge the transitive closure at the cost of real ceremony
(duplicate structs kept in sync, extra packages, more mapping code) for a purely
cosmetic `go mod graph`.

## Decision
Accept the transitive closure. Keep one package per concept, share plain data
structs across the allowed layer direction, and co-locate each consumer interface
with its single implementation. Enforce the boundary where it actually matters —
**no `pgx`/`aws` type appears in any `registry` or `api` signature** — via review
and the layer rules in `CLAUDE.md`, not via package-splitting gymnastics.

## Consequences
- `go mod graph` shows `pgx`/`aws` reachable from `registry`; this is expected
  and documented here, not a leak.
- Zero duplicate DTOs; row structs have exactly one definition.
- The guarantee that survives is the one that matters for testability and
  swap-ability: the domain's public API is free of infrastructure types, so
  `registry` is unit-tested against in-memory fakes with no DB or S3.
- If a future consumer genuinely needs the data types without the driver (e.g. a
  separate client module), that is the trigger to extract a `model` package —
  YAGNI until then.
