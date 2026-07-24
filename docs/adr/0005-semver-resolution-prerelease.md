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
