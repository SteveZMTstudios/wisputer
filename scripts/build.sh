#!/usr/bin/env bash
# Build the linux/arm64 static binary and the .deb package (Linux or WSL).
# Usage: scripts/build.sh [version]
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

VERSION="${1:-${VERSION:-0.8.4}}"
VERSION="${VERSION#v}"

mkdir -p bin
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -mod=vendor -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o bin/wisputer-linux-arm64 .
echo "built bin/wisputer-linux-arm64 ($(du -h bin/wisputer-linux-arm64 | cut -f1))"

bash packaging/build-deb.sh "$VERSION"

