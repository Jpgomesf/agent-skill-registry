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
