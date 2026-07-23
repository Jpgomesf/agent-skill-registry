# Service Level Objectives

30-day rolling window. Availability excludes 4xx (client-caused). All SLIs are
computed by Prometheus recording rules in `deploy/prometheus/rules.yaml`.

| SLI | Definition | SLO | Recording rule (reporting) |
|---|---|---|---|
| Availability | non-5xx / total on `/v1/*` | 99.9% | `sli:http_availability:ratio_rate30d` |
| Resolve latency | fraction of resolve requests < 200ms | 99% | `sli:resolve_latency_under_200ms:ratio_rate30d` |
| Download-redirect availability | fraction of download requests not 5xx | 99.9% | `sli:download_redirect:ratio_rate30d` |

## Error budgets and burn-rate alerts

99.9% SLO => 0.1% error budget. Multi-window multi-burn (Google SRE workbook):

| Alert | Burn | Windows | Threshold | Severity |
|---|---|---|---|---|
| `AvailabilityFastBurn` | 14.4x | 1h AND 5m | error ratio > 0.0144 | page |
| `AvailabilitySlowBurn` | 6x | 6h AND 30m | error ratio > 0.006 | ticket |
| `DownloadRedirectFastBurn` | 14.4x | 1h AND 5m | error ratio > 0.0144 | page |
| `ResolveLatencyHigh` | — | 5m p99 | p99 > 200ms for 10m | ticket |
| `ReadinessFailing` | — | 2m | `registry_ready == 0` | page |
| `ValidationFailureSpike` | — | 5m | rate > 1/s for 10m | ticket |

The dual-window `and` on burn alerts suppresses flapping: the long window catches
the trend, the short window confirms it is still happening. Both must exceed the
threshold to fire.

## Tracing

Spans: root `METHOD /v1/...` (otelhttp) -> per-flow children
(`registry.publish` with `tarball.validate`/`blob.head`/`blob.put`/`db.insert_version`,
`registry.resolve` with `db.list_versions`/`semver.resolve`,
`registry.download` with `db.lookup`/`blob.presign`). Pack name, version and digest
live on span **attributes**, never Prometheus labels. Every log line carries
`trace_id`/`span_id`/`request_id`. OTLP/gRPC -> otel-collector -> Jaeger (UI at http://localhost:16686).

## Demo: kill the DB, watch readiness drain and the budget burn

1. `docker compose up -d` and wait for `/readyz` on `:9090` to return 200.
2. `docker compose stop postgres`.
3. `/readyz` returns 503; `registry_ready` flips to 0 -> `ReadinessFailing` fires after 2m.
4. Publishes/resolves now 500 -> availability error ratio spikes ->
   `AvailabilityFastBurn` fires once the 1h window crosses 0.0144 (verified
   deterministically by `promtool test rules deploy/prometheus/rules_test.yaml`).
5. `docker compose start postgres` -> `registry_ready` returns to 1, alerts resolve.
