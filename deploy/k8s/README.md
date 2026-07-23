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

```bash
kind create cluster --name asr
docker build -t agent-skill-registry:local .
kind load docker-image agent-skill-registry:local --name asr
kubectl apply --server-side -f \
  https://github.com/prometheus-operator/prometheus-operator/releases/latest/download/bundle.yaml
kubectl apply -k deploy/k8s/overlays/local
kubectl -n agent-skill-registry wait --for=condition=complete job/registry-migrate --timeout=120s
kubectl -n agent-skill-registry rollout status deploy/registry --timeout=120s
kubectl -n agent-skill-registry port-forward svc/registry 9090:9090 &
curl -fsS localhost:9090/readyz
kind delete cluster --name asr
```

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
