#!/usr/bin/env python3
"""Validate app-builder.json against the M5 Store metadata policy and this source tree."""

from __future__ import annotations

import json
import re
import struct
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
CATEGORIES = {
    "System Tools", "Development", "Hardware & IoT", "Security",
    "Radio & Comms", "AI", "Creative & Office", "Media", "Games",
    "Emulators", "Education", "Lifestyle", "Other",
}
PERMISSION_KEYS = {
    "camera", "microphone", "imu", "network",
    "additional_hardware", "background_service", "external_display",
}
PLACEHOLDER_TITLES = {"template", "your app", "my app", "templateapp"}
PLACEHOLDER_NAMES = {"m5stack", "your name", "your name here", "todo"}
PLACEHOLDER_CODES = {"TEMP", "TODO", "YOUR", "XXXX", "MYAP"}
PLACEHOLDER_REPOS = ("cardputerzero/template", "cardputerzero/factorytest")
PACKAGE_RE = re.compile(r"^[a-z0-9][a-z0-9+.-]+$")
SHARE_CODE_RE = re.compile(r"^[A-Za-z0-9]{4}$")
PNG_SIG = b"\x89PNG\r\n\x1a\n"


def is_todo(value: object) -> bool:
    return isinstance(value, str) and value.strip().lower().startswith("todo")


def png_dims(path: Path) -> tuple[int, int] | None:
    try:
        head = path.open("rb").read(24)
    except OSError:
        return None
    if len(head) < 24 or head[:8] != PNG_SIG:
        return None
    return struct.unpack(">II", head[16:24])


def check(condition: bool, message: str, errors: list[str]) -> bool:
    if not condition:
        errors.append(message)
    return condition


def main() -> int:
    errors: list[str] = []
    manifest = ROOT / "app-builder.json"
    try:
        raw = json.loads(manifest.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        print(f"error: cannot read {manifest.name}: {exc}", file=sys.stderr)
        return 1
    if not isinstance(raw, dict):
        print("error: app-builder.json must be a JSON object", file=sys.stderr)
        return 1

    app_name = raw.get("app_name")
    package = raw.get("package_name")
    bin_name = raw.get("bin_name")
    version = raw.get("version")
    store = raw.get("store")

    check(isinstance(app_name, str) and bool(app_name.strip()), "app_name is required", errors)
    if isinstance(app_name, str):
        check(app_name.strip().lower() not in PLACEHOLDER_TITLES and not is_todo(app_name),
              f"app_name is still placeholder text: {app_name!r}", errors)
    check(isinstance(package, str) and bool(PACKAGE_RE.match(package or "")),
          f"package_name must be a valid Debian package name: {package!r}", errors)
    check(isinstance(bin_name, str) and bool(bin_name.strip()), "bin_name is required", errors)
    check(isinstance(version, str) and bool(version.strip()), "version is required", errors)
    if isinstance(package, str):
        control = ROOT / "DEBIAN" / "control"
        if control.is_file():
            control_text = control.read_text(encoding="utf-8")
            check(bool(re.search(rf"^Package:\s*{re.escape(package)}\s*$", control_text, re.M)),
                  f"DEBIAN/control Package does not match {package!r}", errors)
        desktop = ROOT / "packaging" / f"{package}.desktop"
        check(desktop.is_file(), f"missing desktop entry: {desktop.relative_to(ROOT)}", errors)
        if desktop.is_file() and isinstance(bin_name, str):
            desktop_text = desktop.read_text(encoding="utf-8")
            check(f"Exec=/usr/bin/{bin_name}" in desktop_text,
                  f"{desktop.relative_to(ROOT)} does not launch /usr/bin/{bin_name}", errors)

    version_file = ROOT / "VERSION"
    if version_file.is_file() and isinstance(version, str):
        expected = version_file.read_text(encoding="utf-8").strip().lstrip("v")
        check(version == expected,
              f"app-builder.json version {version!r} does not match VERSION {expected!r}", errors)

    if not check(isinstance(store, dict), "store object is required", errors):
        for error in errors:
            print(f"error: {error}", file=sys.stderr)
        return 1

    summary = store.get("summary")
    check(isinstance(summary, str) and bool(summary.strip()), "store.summary is required", errors)
    if isinstance(summary, str) and summary.strip():
        check(len(summary.strip()) <= 80,
              f"store.summary must be at most 80 characters (got {len(summary.strip())})", errors)
        check(not is_todo(summary) and "template application for cardputerzero" not in summary.lower(),
              "store.summary is still placeholder text", errors)

    description = store.get("description")
    check(isinstance(description, str) and bool(description.strip()),
          "store.description is required", errors)
    check(not is_todo(store.get("license")), "store.license is still placeholder text", errors)
    check(isinstance(store.get("license"), str) and bool(store.get("license", "").strip()),
          "store.license is required", errors)

    categories = store.get("categories")
    if check(isinstance(categories, list) and 1 <= len(categories) <= 2,
             "store.categories must contain 1-2 categories", errors):
        for category in categories:
            check(category in CATEGORIES,
                  f"store.categories has unknown category {category!r}", errors)

    author = store.get("author")
    if check(isinstance(author, dict), "store.author is required", errors):
        display = author.get("display_name")
        if check(isinstance(display, str) and bool(display.strip()),
                 "store.author.display_name is required", errors):
            check(display.strip().lower() not in PLACEHOLDER_NAMES and not is_todo(display),
                  f"store.author.display_name is placeholder text: {display!r}", errors)
        email = str(author.get("email") or "").strip().lower()
        if email:
            check(not email.endswith("@m5stack.com") and "@example." not in email,
                  f"store.author.email is placeholder text: {email!r}", errors)

    code = store.get("share_code")
    if check(isinstance(code, str) and bool(SHARE_CODE_RE.match(code or "")),
             "store.share_code must be 4 letters/digits", errors):
        check(code.upper() not in PLACEHOLDER_CODES,
              f"store.share_code is placeholder text: {code!r}", errors)

    permissions = store.get("permissions")
    if check(isinstance(permissions, dict), "store.permissions is required", errors):
        missing = sorted(k for k in PERMISSION_KEYS if not isinstance(permissions.get(k), bool))
        extra = sorted(k for k in permissions if k not in PERMISSION_KEYS)
        check(not missing, f"store.permissions is missing booleans: {', '.join(missing)}", errors)
        check(not extra, f"store.permissions has undefined keys: {', '.join(extra)}", errors)

    icon = store.get("icon")
    if check(isinstance(icon, str) and bool(icon.strip()), "store.icon is required", errors):
        dims = png_dims(ROOT / icon)
        if check(dims is not None, f"store.icon is missing or not PNG: {icon}", errors):
            check(dims[0] == dims[1] and 128 <= dims[0] <= 512,
                  f"store.icon must be a square PNG 128-512 px, got {dims[0]}x{dims[1]}", errors)

    shots = store.get("screenshots")
    if check(isinstance(shots, list) and 1 <= len(shots) <= 6,
             "store.screenshots must contain 1-6 PNG paths", errors):
        for rel in shots:
            if not isinstance(rel, str):
                errors.append(f"invalid screenshot path: {rel!r}")
                continue
            dims = png_dims(ROOT / rel)
            if dims is None:
                errors.append(f"screenshot is missing or not PNG: {rel}")
            else:
                check(dims == (320, 170),
                      f"screenshot {rel} must be 320x170, got {dims[0]}x{dims[1]}", errors)

    source_repo = store.get("source_repo")
    if isinstance(source_repo, str) and source_repo.strip():
        check(source_repo.startswith(("http://", "https://")),
              f"store.source_repo must be an http(s) URL: {source_repo!r}", errors)
        check(not any(p in source_repo.lower() for p in PLACEHOLDER_REPOS),
              f"store.source_repo points at the template repository: {source_repo!r}", errors)
    else:
        check(False, "store.source_repo is required", errors)

    locales = store.get("locales")
    if isinstance(locales, dict):
        for locale, values in locales.items():
            if not isinstance(values, dict):
                errors.append(f"store.locales.{locale} must be an object")
                continue
            if "title" in values:
                check(isinstance(values["title"], str) and bool(values["title"].strip()),
                      f"store.locales.{locale}.title must be non-empty", errors)
            if "summary" in values:
                text = values["summary"]
                check(isinstance(text, str) and 0 < len(text.strip()) <= 80,
                      f"store.locales.{locale}.summary must be 1-80 characters", errors)

    if errors:
        for error in errors:
            print(f"error: {error}", file=sys.stderr)
        return 1
    print(f"store metadata valid: {package} {version} ({len(shots)} screenshots)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
