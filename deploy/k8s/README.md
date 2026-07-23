# Kubernetes deployment

Kustomize `base` + `overlays/local`. CI gates structure with
`kustomize build | kubeconform -strict`; a full cluster apply is validated
**once by hand** on a local kind cluster (kind-in-CI is flaky and would break the
green-CI-every-day promise).

## CI gate (always run)

```bash
make k8s-validate
```

## One-time local validation on kind

`base` targets **external** `postgres:5432` and `minio:9000` and ships a
**placeholder** Secret (the placeholder `ADMIN_KEY_BOOTSTRAP` is deliberately not a
valid key). A real cluster apply therefore needs (1) the ServiceMonitor/PrometheusRule
CRDs registered, (2) ephemeral Postgres + MinIO with the `skill-packs` bucket, and
(3) a Secret whose creds match those deps and whose `ADMIN_KEY_BOOTSTRAP` is empty
(no-op) or a valid `skr_live_key_<id>_<secret>`.

```bash
kind create cluster --name asr
docker build -t agent-skill-registry:local . && kind load docker-image agent-skill-registry:local --name asr

# 1. register the two monitoring CRDs so ServiceMonitor/PrometheusRule apply
kubectl apply --server-side \
  -f https://raw.githubusercontent.com/prometheus-operator/prometheus-operator/main/example/prometheus-operator-crd/monitoring.coreos.com_servicemonitors.yaml \
  -f https://raw.githubusercontent.com/prometheus-operator/prometheus-operator/main/example/prometheus-operator-crd/monitoring.coreos.com_prometheusrules.yaml

# 2. ephemeral deps (LOCAL ONLY — Postgres/S3 are external in real deploys):
#    Postgres (registry/registry/registry) + MinIO (minioadmin/minioadmin) +
#    a Job that creates the skill-packs bucket. Wait until all are ready.
kubectl create namespace agent-skill-registry
kubectl -n agent-skill-registry apply -f deploy/k8s/local-deps.yaml
kubectl -n agent-skill-registry rollout status deploy/postgres --timeout=120s
kubectl -n agent-skill-registry rollout status deploy/minio --timeout=120s
kubectl -n agent-skill-registry wait --for=condition=complete job/createbucket --timeout=90s

# 3. render, point the Secret at those deps (empty ADMIN_KEY_BOOTSTRAP), apply
kustomize build deploy/k8s/overlays/local \
  | sed -e 's|ADMIN_KEY_BOOTSTRAP: CHANGEME|ADMIN_KEY_BOOTSTRAP: ""|' \
        -e 's|registry:CHANGEME@postgres|registry:registry@postgres|' \
        -e 's|S3_ACCESS_KEY_ID: CHANGEME|S3_ACCESS_KEY_ID: minioadmin|' \
        -e 's|S3_SECRET_ACCESS_KEY: CHANGEME|S3_SECRET_ACCESS_KEY: minioadmin|' \
  | kubectl apply -f -

kubectl -n agent-skill-registry wait --for=condition=complete job/registry-migrate --timeout=120s
kubectl -n agent-skill-registry rollout status deploy/registry --timeout=120s
kubectl -n agent-skill-registry port-forward svc/registry 9090:9090 &
curl -fsS localhost:9090/readyz   # -> {"status":"ok"}
kind delete cluster --name asr
```

Last run (2026-07-23): migrate Job `Completed`, `deployment "registry" successfully
rolled out`, `/readyz` and `/healthz` both `{"status":"ok"}`, `build_info` populated
from the image ldflags. `deploy/k8s/local-deps.yaml` is the ephemeral Postgres+MinIO
manifest above; it is intentionally **not** part of the kustomize build (which stays
`base` + `overlays/local` for the `kubeconform` gate).

> The `base/deployment.yaml` `preStop` hook calls `/bin/sleep`, which is absent
> from the distroless runtime image; the hook is a no-op there (non-fatal —
> in-app draining flips `/readyz` before shutdown). Swap it for a shell-bearing
> base or drop the hook if you want it to actually run.

## Security posture

Pods run non-root (uid 65532), read-only root filesystem (writable `/tmp` emptyDir
only), all Linux capabilities dropped, `seccompProfile: RuntimeDefault`,
`allowPrivilegeEscalation: false`. Requests `100m/256Mi`, limits `500m/512Mi`.
`PodDisruptionBudget` keeps `minAvailable: 1`. `base/secret.yaml` ships
**placeholders only** — production replaces it with external-secrets/SOPS.
