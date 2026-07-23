.PHONY: build test lint vet tidy vulncheck ci

build:
	go build ./...

test:
	go test -race ./...

vet:
	go vet ./...

lint:
	golangci-lint run ./...

tidy:
	go mod tidy

vulncheck:
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

ci: lint vet build test vulncheck

.PHONY: docker-build docker-scan

IMAGE   ?= agent-skill-registry:dev
VERSION ?= $(shell git describe --tags --always --dirty)
COMMIT  ?= $(shell git rev-parse --short HEAD)

## docker-build: build the distroless image with version ldflags
docker-build:
	docker build -t $(IMAGE) --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) .

## docker-scan: build then fail on HIGH/CRITICAL image vulns
docker-scan: docker-build
	trivy image --exit-code 1 --ignore-unfixed --severity HIGH,CRITICAL $(IMAGE)

.PHONY: demo demo-check

## demo-check: static gates for the demo script (CI-safe, no stack needed)
demo-check:
	bash -n scripts/demo.sh
	shellcheck scripts/demo.sh

## demo: run the end-to-end demo against a running stack (docker compose up first)
demo:
	bash scripts/demo.sh

# kubeconform template uses .ResourceKind/.ResourceAPIVersion (the field names
# exposed by kubeconform's schema-location templating) to reach the CRD catalog.
KUBECONFORM_SCHEMAS := -schema-location default \
	-schema-location 'https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json'

.PHONY: k8s-validate

## k8s-validate: render kustomize overlays and validate against schemas + CRD catalog
k8s-validate:
	kustomize build deploy/k8s/base           | kubeconform -strict -summary $(KUBECONFORM_SCHEMAS)
	kustomize build deploy/k8s/overlays/local | kubeconform -strict -summary $(KUBECONFORM_SCHEMAS)

.PHONY: openapi-lint openapi-test

## openapi-lint: lint the served OpenAPI document (fails on errors)
openapi-lint:
	vacuum lint -d -e internal/api/openapi.yaml

## openapi-test: enforce the served contract against the canonical route table
openapi-test:
	go test ./test/openapi/...
