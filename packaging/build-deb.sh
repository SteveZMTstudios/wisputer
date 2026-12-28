#!/usr/bin/env bash
# Build wisputer_<version>_<arch>.deb from the static binary already built
# into bin/wisputer-linux-<arch>. Run on Linux (or WSL); needs dpkg-deb.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

VERSION="${1:-${VERSION:-0.10.0}}"
VERSION="${VERSION#v}"
ARCH="${2:-${ARCH:-arm64}}"
case "$ARCH" in
    arm64|amd64|riscv64) ;;
    *) echo "error: unsupported arch '$ARCH' (expected arm64, amd64, or riscv64)" >&2; exit 1 ;;
esac
BIN="bin/wisputer-linux-${ARCH}"

if [ ! -f "$BIN" ]; then
    echo "error: $BIN not found; run scripts/build.sh (or scripts/build.ps1) first" >&2
    exit 1
fi
if ! command -v dpkg-deb >/dev/null 2>&1; then
    echo "error: dpkg-deb not found; run this inside Linux or WSL" >&2
    exit 1
fi

STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT
PKG="$STAGE/pkg"

install -d -m 0755 \
    "$PKG/DEBIAN" \
    "$PKG/usr/bin" \
    "$PKG/usr/lib/wisputer" \
    "$PKG/usr/lib/systemd/system" \
    "$PKG/usr/share/APPLaunch/applications" \
    "$PKG/usr/share/APPLaunch/share/images" \
    "$PKG/usr/share/doc/wisputer/licenses"

install -m 0755 "$BIN" "$PKG/usr/bin/wisputer"
install -m 0644 packaging/wisputer.service "$PKG/usr/lib/systemd/system/wisputer.service"
install -m 0644 packaging/wisputer.desktop "$PKG/usr/share/APPLaunch/applications/wisputer.desktop"
install -m 0644 packaging/icons/wisputer.png "$PKG/usr/share/APPLaunch/share/images/wisputer.png"
# Example configuration templates; actual config lives in
# ~/.config/wisputer/config.json and is optional (built-in defaults apply).
install -m 0644 packaging/config.json "$PKG/usr/lib/wisputer/config.https-tailscale.json"
install -m 0644 packaging/config.http.json "$PKG/usr/lib/wisputer/config.http.json"
install -m 0644 packaging/config.json "$PKG/usr/share/doc/wisputer/config.example.json"
install -m 0644 packaging/config.http.json "$PKG/usr/share/doc/wisputer/config.http.example.json"
install -m 0644 packaging/debian/copyright "$PKG/usr/share/doc/wisputer/copyright"

for f in README.md INSTALL.md SECURITY.md THIRD_PARTY_NOTICES.md; do
    if [ -f "$f" ]; then
        install -m 0644 "$f" "$PKG/usr/share/doc/wisputer/$f"
    fi
done
install -m 0644 web/static/vendor/tabler/LICENSE "$PKG/usr/share/doc/wisputer/licenses/LICENSE.tabler"
install -m 0644 web/static/vendor/htmx/LICENSE "$PKG/usr/share/doc/wisputer/licenses/LICENSE.htmx"
install -m 0644 web/static/vendor/xterm/LICENSE "$PKG/usr/share/doc/wisputer/licenses/LICENSE.xterm"
install -m 0644 web/static/icons/LICENSE "$PKG/usr/share/doc/wisputer/licenses/LICENSE.tabler-icons"
install -m 0644 web/static/vendor/novnc/LICENSE.txt "$PKG/usr/share/doc/wisputer/licenses/LICENSE.novnc"

SIZE="$(du -sk "$PKG/usr" | cut -f1)"
sed -e "s/@VERSION@/${VERSION}/g" -e "s/@SIZE@/${SIZE}/g" -e "s/@ARCH@/${ARCH}/g" \
    DEBIAN/control > "$PKG/DEBIAN/control"
install -m 0755 packaging/debian/postinst "$PKG/DEBIAN/postinst"
install -m 0755 packaging/debian/prerm "$PKG/DEBIAN/prerm"
install -m 0755 packaging/debian/postrm "$PKG/DEBIAN/postrm"

mkdir -p dist
OUT="dist/wisputer_${VERSION}_${ARCH}.deb"
dpkg-deb --build --root-owner-group "$PKG" "$OUT" >/dev/null
( cd dist && sha256sum "wisputer_${VERSION}_${ARCH}.deb" > "wisputer_${VERSION}_${ARCH}.deb.sha256" )
echo "built $OUT ($(du -h "$OUT" | cut -f1), installed $(du -h "$BIN" | cut -f1))"
