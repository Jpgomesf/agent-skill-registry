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
