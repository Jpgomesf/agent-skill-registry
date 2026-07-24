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
