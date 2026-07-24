# Demo walkthrough

`scripts/demo.sh` is the non-interactive, <5-minute reviewer path: it publishes two
versions of the `web-scraper` example pack, resolves `^1.0.0`, downloads the winner,
and verifies the downloaded bytes' sha256 against the published digest.

## Prerequisites

- Stack up and reachable: `docker compose up -d` (api + postgres + minio + observability).
- Tools on PATH: `curl`, `jq`, `tar`, `sha256sum`.

## Run it

```bash
docker compose up -d
curl -fsS localhost:9090/readyz   # wait for 200
./scripts/demo.sh
```

Environment overrides (all optional):

| Var | Default | Purpose |
|---|---|---|
| `API_BASE` | `http://localhost:8080` | business listener |
| `ADMIN_BASE` | `http://localhost:9090` | admin listener (readiness poll) |
| `ADMIN_KEY` | bootstrap admin key | mints the publisher key |

## What it proves, step by step

1. **Readiness** — polls `/readyz` until 200 (DB ping + blob head).
2. **Key minting** — POST `/v1/keys` with the bootstrap admin key -> a `publisher,reader` key.
3. **Publish** — POST two gzip tarballs (`1.0.0`, `1.1.0`) with the `X-Pack-Version` header.
4. **Resolve** — GET `resolve?constraint=^1.0.0` -> expects `1.1.0` (highest non-prerelease match).
5. **Download** — GET `.../download` follows the `302` to the presigned S3 GET.
6. **Verify** — `sha256` of the downloaded bytes equals the published `digest`.
7. **Metrics** — prints a slice of `/metrics` so the RED and domain counters are visible.

## CI vs. full run

CI runs only the **static** gates (`bash -n` + `shellcheck`, via `make demo-check`) so it stays
fast and deterministic. The **full** end-to-end run executes against `docker compose` locally
(`make demo`), which needs the live stack.
