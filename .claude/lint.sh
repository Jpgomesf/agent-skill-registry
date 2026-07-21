#!/usr/bin/env bash
# Lint gate for agent-skill-registry. No-ops until Go code lands.
set -euo pipefail
cd "$(dirname "$0")/.."

if ! ls ./*.go ./cmd ./internal >/dev/null 2>&1; then
  echo "lint: no Go code yet, skipping"
  exit 0
fi

golangci-lint run ./...
