#!/usr/bin/env bash
# Build wisputer_<version>_arm64.deb from a binary already cross-compiled into
# bin/wisputer-linux-arm64. Run on Linux (or WSL); needs dpkg-deb.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

VERSION="${1:-${VERSION:-0.1.0}}"
VERSION="${VERSION#v}"
BIN="bin/wisputer-linux-arm64"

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
    "$PKG/lib/systemd/system" \
    "$PKG/usr/share/APPLaunch/share/images" \
    "$PKG/usr/share/doc/wisputer/licenses"

install -m 0755 "$BIN" "$PKG/usr/bin/wisputer"
install -m 0644 packaging/wisputer.service "$PKG/lib/systemd/system/wisputer.service"
install -m 0644 packaging/wisputer-cert-refresh.service "$PKG/lib/systemd/system/wisputer-cert-refresh.service"
install -m 0644 packaging/wisputer-cert-refresh.timer "$PKG/lib/systemd/system/wisputer-cert-refresh.timer"
# postinst copies the launcher entry into the Gh0st or APPLaunch directory,
# depending on which system is installed.
install -m 0644 packaging/wisputer.desktop "$PKG/usr/lib/wisputer/wisputer.desktop"
install -m 0644 packaging/icons/wisputer.png "$PKG/usr/share/APPLaunch/share/images/wisputer.png"
# Runtime templates live outside /usr/share/doc: Gh0st OS images strip most of
# /usr/share/doc (dpkg path-exclude), keeping only copyright files.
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
# Frontend license files are shipped as documentation as well.
install -m 0644 web/static/vendor/tabler/LICENSE "$PKG/usr/share/doc/wisputer/licenses/LICENSE.tabler"
install -m 0644 web/static/vendor/htmx/LICENSE "$PKG/usr/share/doc/wisputer/licenses/LICENSE.htmx"
install -m 0644 web/static/vendor/xterm/LICENSE "$PKG/usr/share/doc/wisputer/licenses/LICENSE.xterm"
install -m 0644 web/static/icons/LICENSE "$PKG/usr/share/doc/wisputer/licenses/LICENSE.tabler-icons"

SIZE="$(du -sk "$PKG/usr" | cut -f1)"
sed -e "s/@VERSION@/${VERSION}/g" -e "s/@SIZE@/${SIZE}/g" \
    packaging/debian/control.in > "$PKG/DEBIAN/control"
install -m 0755 packaging/debian/postinst "$PKG/DEBIAN/postinst"
install -m 0755 packaging/debian/prerm "$PKG/DEBIAN/prerm"
install -m 0755 packaging/debian/postrm "$PKG/DEBIAN/postrm"

mkdir -p dist
OUT="dist/wisputer_${VERSION}_arm64.deb"
dpkg-deb --build --root-owner-group "$PKG" "$OUT" >/dev/null
( cd dist && sha256sum "wisputer_${VERSION}_arm64.deb" > "wisputer_${VERSION}_arm64.deb.sha256" )
echo "built $OUT ($(du -h "$OUT" | cut -f1), installed $(du -h "$BIN" | cut -f1))"
