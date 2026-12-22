#!/bin/sh
# Uninstall wisputer from the device. Removes only wisputer and its own
# /etc/wisputer and /var/lib/wisputer state; user settings, /etc/gh0st/*,
# apt sources/preferences and all other packages (including ZeroDesk) are
# left untouched. Run on the device (or via: ssh cardputer.lan 'sh -s' < scripts/uninstall.sh).
set -e

if [ "$(id -u)" -ne 0 ]; then
    echo "uninstall.sh: run as root (UID 0) from the device terminal" >&2
    exit 1
fi

if ! dpkg -s wisputer >/dev/null 2>&1; then
    echo "wisputer is not installed"
    exit 0
fi

systemctl stop wisputer.service 2>/dev/null || true
systemctl disable wisputer.service 2>/dev/null || true
DEBIAN_FRONTEND=noninteractive apt-get purge -y wisputer
echo "wisputer removed."
echo "Kept (by design): ~/.config/gh0st, ~/.config/cardputerzero, ~/.local/state/gh0st, /etc/gh0st/*"
