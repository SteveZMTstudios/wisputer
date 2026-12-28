#!/usr/bin/env bash
# Build static linux binary (arm64, amd64, or all) and .deb package (Linux or WSL).
# Usage: scripts/build.sh [version] [arm64|amd64|all]
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

VERSION="${1:-${VERSION:-0.8.4}}"
VERSION="${VERSION#v}"
ARCH="${2:-${ARCH:-arm64}}"

build_one() {
    local a="$1"
    mkdir -p bin
    GOOS=linux GOARCH="$a" CGO_ENABLED=0 go build -mod=vendor -trimpath \
        -ldflags="-s -w -X main.version=${VERSION}" \
        -o "bin/wisputer-linux-${a}" .
    echo "built bin/wisputer-linux-${a} ($(du -h "bin/wisputer-linux-${a}" | cut -f1))"
    bash packaging/build-deb.sh "$VERSION" "$a"
}

case "$ARCH" in
    arm64|amd64) build_one "$ARCH" ;;
    all) build_one arm64; build_one amd64 ;;
    *) echo "error: unsupported arch '$ARCH' (expected arm64, amd64, or all)" >&2; exit 1 ;;
esac

