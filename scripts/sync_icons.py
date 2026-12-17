#!/usr/bin/env python3
"""Synchronize and verify all Pebble Remote Desktop icon assets.

Usage:
  python3 scripts/sync_icons.py           # Generate all icons + Windows .ico/.syso + scripts/icons.manifest.json
  python3 scripts/sync_icons.py --check   # Pure-Python CI/local verification (dimensions, alpha, ICO/COFF headers, SHA-256)

The --check mode uses only the Python standard library so it runs identically on
Linux CI runners (without Swift or Pillow) and macOS developer machines.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import struct
import subprocess
import sys
import xml.etree.ElementTree as ET
from pathlib import Path

ROOT_DEFAULT = Path(__file__).resolve().parent.parent
MANIFEST_REL = "scripts/icons.manifest.json"
PNG_SIG = b"\x89PNG\r\n\x1a\n"
EXPECTED_ICO_SIZES = [16, 24, 32, 48, 64, 128, 256]

# Canonical asset specs: (rel_path, kind, metadata)
ASSET_SPECS: list[tuple[str, str, dict[str, object]]] = [
    ("apps/apple/PebbleRemoteDesktop/Assets.xcassets/AppIcon.appiconset/icon.png", "png", {"width": 1024, "height": 1024, "alpha": False}),
    ("apps/apple/PebbleRemoteDesktop/Assets.xcassets/AppIcon.appiconset/icon-dark.png", "png", {"width": 1024, "height": 1024, "alpha": False}),
    ("apps/apple/PebbleRemoteDesktop/Assets.xcassets/AppIcon.appiconset/icon-tinted.png", "png", {"width": 1024, "height": 1024, "alpha": False}),
    ("apps/apple/PebbleRemoteDesktop/Assets.xcassets/MenuBarIcon.imageset/menubar@1x.png", "png", {"width": 18, "height": 18, "alpha": True}),
    ("apps/apple/PebbleRemoteDesktop/Assets.xcassets/MenuBarIcon.imageset/menubar@2x.png", "png", {"width": 36, "height": 36, "alpha": True}),
    ("apps/apple/PebbleRemoteDesktop/Assets.xcassets/MenuBarIcon.imageset/menubar@3x.png", "png", {"width": 54, "height": 54, "alpha": True}),
    ("apps/android/app/src/main/res/drawable-nodpi/ic_launcher_background_img.png", "png", {"width": 1024, "height": 1024, "alpha": True}),
    ("apps/android/app/src/main/res/drawable-nodpi/ic_launcher_foreground_img.png", "png", {"width": 1024, "height": 1024, "alpha": True}),
    ("apps/android/app/src/main/res/drawable-nodpi/ic_launcher_monochrome_img.png", "png", {"width": 1024, "height": 1024, "alpha": True}),
    ("apps/android/app/src/main/res/drawable/ic_stat_pebble.xml", "xml", {"root_tag": "vector"}),
    ("web/public/favicon.png", "png", {"width": 64, "height": 64, "alpha": True}),
    ("web/public/apple-touch-icon.png", "png", {"width": 180, "height": 180, "alpha": False}),
    ("web/public/favicon.svg", "svg", {"root_tag": "svg"}),
    ("web/public/favicon.ico", "ico", {"sizes": EXPECTED_ICO_SIZES}),
    ("cmd/pebble-remote-desktop-wails/assets/app_icon.png", "png", {"width": 256, "height": 256, "alpha": True}),
    ("cmd/pebble-remote-desktop-wails/assets/tray_color.png", "png", {"width": 64, "height": 64, "alpha": True}),
    ("cmd/pebble-remote-desktop-wails/assets/tray_mac_template.png", "png", {"width": 44, "height": 44, "alpha": True}),
    ("cmd/pebble-remote-desktop-wails/assets/app_icon.ico", "ico", {"sizes": EXPECTED_ICO_SIZES}),
    ("cmd/pebble-remote-desktop-wails/rsrc_windows_amd64.syso", "syso", {"machine": 0x8664}),
    ("cmd/pebble-remote-desktop-wails/rsrc_windows_arm64.syso", "syso", {"machine": 0xAA64}),
]


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def inspect_png(path: Path) -> dict[str, object]:
    raw = path.read_bytes()
    if len(raw) < 33 or raw[:8] != PNG_SIG:
        raise ValueError("not a valid PNG file")
    length, chunk_type = struct.unpack(">I4s", raw[8:16])
    if chunk_type != b"IHDR" or length != 13:
        raise ValueError(f"unexpected PNG header chunk {chunk_type!r} (len={length})")
    width, height, bit_depth, color_type, _comp, _filt, _interlace = struct.unpack(">IIBBBBB", raw[16:29])
    # PNG color types: 0=Gray, 2=RGB, 3=Indexed, 4=Gray+Alpha, 6=RGBA
    has_alpha = color_type in (4, 6)
    return {
        "width": width,
        "height": height,
        "bit_depth": bit_depth,
        "color_type": color_type,
        "alpha": has_alpha,
    }


def inspect_ico(path: Path) -> dict[str, object]:
    raw = path.read_bytes()
    if len(raw) < 6:
        raise ValueError("ICO file too small")
    reserved, img_type, count = struct.unpack("<HHH", raw[:6])
    if reserved != 0 or img_type != 1:
        raise ValueError(f"invalid ICO header: reserved={reserved}, type={img_type}")
    if len(raw) < 6 + count * 16:
        raise ValueError("truncated ICO directory entries")
    sizes: list[int] = []
    for i in range(count):
        off = 6 + i * 16
        w, h, _cc, _res, _planes, _bpp, size_bytes, img_off = struct.unpack("<BBBBHHII", raw[off : off + 16])
        dim_w = 256 if w == 0 else w
        dim_h = 256 if h == 0 else h
        if dim_w != dim_h:
            raise ValueError(f"non-square ICO frame {dim_w}x{dim_h}")
        if img_off + size_bytes > len(raw):
            raise ValueError(f"ICO frame {i} exceeds file length")
        sizes.append(dim_w)
    return {"frames": count, "sizes": sizes}


def inspect_syso(path: Path) -> dict[str, object]:
    raw = path.read_bytes()
    if len(raw) < 60:
        raise ValueError("COFF .syso file too small")
    machine, num_sections = struct.unpack("<HH", raw[:4])
    sec_name = raw[20:28].rstrip(b"\x00").decode("ascii", errors="replace")
    if num_sections < 1 or sec_name != ".rsrc":
        raise ValueError(f"unexpected COFF section layout: sections={num_sections}, first={sec_name!r}")
    return {"machine": machine, "sections": num_sections, "section": sec_name}


def inspect_xml_or_svg(path: Path) -> dict[str, object]:
    text = path.read_text(encoding="utf-8")
    root = ET.fromstring(text)
    tag = root.tag.split("}", 1)[-1]
    return {"root_tag": tag}


def validate_asset(root: Path, rel_path: str, kind: str, spec: dict[str, object]) -> tuple[list[str], dict[str, object]]:
    abs_path = root / rel_path
    errors: list[str] = []
    if not abs_path.is_file():
        return [f"{rel_path}: missing file"], {}

    size_bytes = abs_path.stat().st_size
    if size_bytes == 0:
        return [f"{rel_path}: empty file"], {}

    digest = sha256_file(abs_path)
    meta: dict[str, object] = {"kind": kind, "bytes": size_bytes, "sha256": digest}

    try:
        if kind == "png":
            info = inspect_png(abs_path)
            meta.update(info)
            if info["width"] != spec["width"] or info["height"] != spec["height"]:
                errors.append(
                    f"{rel_path}: expected {spec['width']}x{spec['height']}, got {info['width']}x{info['height']}"
                )
            if bool(info["alpha"]) != bool(spec["alpha"]):
                want = "with alpha (RGBA)" if spec["alpha"] else "opaque (no alpha)"
                got = "with alpha" if info["alpha"] else "opaque"
                errors.append(f"{rel_path}: alpha mismatch — expected {want}, got {got}")
        elif kind == "ico":
            info = inspect_ico(abs_path)
            meta.update(info)
            if info["sizes"] != spec["sizes"]:
                errors.append(f"{rel_path}: expected ICO sizes {spec['sizes']}, got {info['sizes']}")
        elif kind == "syso":
            info = inspect_syso(abs_path)
            meta.update(info)
            if info["machine"] != spec["machine"]:
                errors.append(
                    f"{rel_path}: expected COFF machine 0x{int(spec['machine']):04X}, got 0x{int(info['machine']):04X}"
                )
        elif kind in ("svg", "xml"):
            info = inspect_xml_or_svg(abs_path)
            meta.update(info)
            if info["root_tag"] != spec["root_tag"]:
                errors.append(f"{rel_path}: expected root tag <{spec['root_tag']}>, got <{info['root_tag']}>")
        else:
            errors.append(f"{rel_path}: unsupported asset kind {kind!r}")
    except Exception as exc:
        errors.append(f"{rel_path}: {exc}")

    return errors, meta


def generate_all(root: Path) -> int:
    swift_script = root / "scripts/generate-icons.swift"
    syso_script = root / "scripts/generate-win-syso.py"

    print("Running swift scripts/generate-icons.swift ...")
    subprocess.run(["swift", str(swift_script)], cwd=root, check=True)

    print("Running python3 scripts/generate-win-syso.py ...")
    subprocess.run([sys.executable, str(syso_script)], cwd=root, check=True)

    manifest_assets: dict[str, dict[str, object]] = {}
    all_errors: list[str] = []
    for rel_path, kind, spec in ASSET_SPECS:
        errs, meta = validate_asset(root, rel_path, kind, spec)
        all_errors.extend(errs)
        manifest_assets[rel_path] = meta

    if all_errors:
        for e in all_errors:
            print(f"ERROR: {e}", file=sys.stderr)
        return 1

    manifest = {
        "schema_version": 1,
        "generator": "scripts/sync_icons.py",
        "assets": manifest_assets,
    }
    manifest_path = root / MANIFEST_REL
    manifest_path.write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n", encoding="utf-8")
    print(f"Wrote {MANIFEST_REL} ({len(manifest_assets)} assets verified).")
    return 0


def check_all(root: Path) -> int:
    manifest_path = root / MANIFEST_REL
    if not manifest_path.is_file():
        print(f"ERROR: missing {MANIFEST_REL}. Run 'python3 scripts/sync_icons.py' on macOS.", file=sys.stderr)
        return 1

    try:
        manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    except Exception as exc:
        print(f"ERROR: invalid JSON in {MANIFEST_REL}: {exc}", file=sys.stderr)
        return 1

    recorded = manifest.get("assets")
    if not isinstance(recorded, dict):
        print(f"ERROR: {MANIFEST_REL} missing 'assets' object", file=sys.stderr)
        return 1

    expected_paths = {rel for rel, _, _ in ASSET_SPECS}
    recorded_paths = set(recorded.keys())
    errors: list[str] = []

    missing_in_manifest = sorted(expected_paths - recorded_paths)
    extra_in_manifest = sorted(recorded_paths - expected_paths)
    if missing_in_manifest:
        errors.append(f"{MANIFEST_REL}: missing asset entries: {missing_in_manifest}")
    if extra_in_manifest:
        errors.append(f"{MANIFEST_REL}: unexpected asset entries: {extra_in_manifest}")

    for rel_path, kind, spec in ASSET_SPECS:
        errs, meta = validate_asset(root, rel_path, kind, spec)
        errors.extend(errs)
        rec = recorded.get(rel_path)
        if isinstance(rec, dict) and meta:
            want_sha = rec.get("sha256")
            got_sha = meta.get("sha256")
            if want_sha != got_sha:
                errors.append(f"{rel_path}: sha256 mismatch (manifest={want_sha}, actual={got_sha})")

    # Cross-check: web/public/favicon.ico and cmd/pebble-remote-desktop-wails/assets/app_icon.ico must match identically.
    web_ico = recorded.get("web/public/favicon.ico", {})
    wails_ico = recorded.get("cmd/pebble-remote-desktop-wails/assets/app_icon.ico", {})
    if isinstance(web_ico, dict) and isinstance(wails_ico, dict):
        if web_ico.get("sha256") != wails_ico.get("sha256"):
            errors.append("web/public/favicon.ico and cmd/pebble-remote-desktop-wails/assets/app_icon.ico sha256 diverged")

    if errors:
        for e in errors:
            print(f"ERROR: {e}", file=sys.stderr)
        print("Run 'python3 scripts/sync_icons.py' on macOS to regenerate icon assets and manifest.", file=sys.stderr)
        return 1

    print(f"OK: all {len(ASSET_SPECS)} icon assets match {MANIFEST_REL} (dimensions, alpha, ICO/COFF headers, SHA-256).")
    return 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Generate or verify Pebble Remote Desktop icons.")
    parser.add_argument("--root", type=Path, default=ROOT_DEFAULT)
    parser.add_argument("--check", action="store_true", help="Verify existing icon assets and manifest without regenerating.")
    args = parser.parse_args(argv)
    root = args.root.resolve()
    if args.check:
        return check_all(root)
    return generate_all(root)


if __name__ == "__main__":
    raise SystemExit(main())
