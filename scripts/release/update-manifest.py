#!/usr/bin/env python3
from __future__ import annotations

import argparse
import base64
import datetime as dt
import functools
import json
import os
import subprocess
import sys
import xml.etree.ElementTree as ET
from dataclasses import dataclass
from pathlib import Path
from typing import Any

DEFAULT_REPO = "jarvisluk/pebble-remote-desktop"
MAX_NOTES_CHARS = 8000


@dataclass(frozen=True)
class SemVer:
    major: int
    minor: int
    patch: int
    prerelease: tuple[str, ...]
    normalized: str


def _parse_non_neg_int(raw: str) -> int | None:
    if not raw or (len(raw) > 1 and raw[0] == "0") or not raw.isdigit():
        return None
    return int(raw)


def _is_valid_prerelease_id(ident: str) -> bool:
    if not ident:
        return False
    all_digits = True
    for ch in ident:
        if "0" <= ch <= "9":
            continue
        all_digits = False
        if ("a" <= ch <= "z") or ("A" <= ch <= "Z") or ch == "-":
            continue
        return False
    if all_digits and len(ident) > 1 and ident[0] == "0":
        return False
    return True


def parse_semver(raw: str) -> SemVer | None:
    text = (raw or "").strip()
    if text.startswith(("v", "V")):
        text = text[1:]
    if not text:
        return None
    if "+" in text:
        text = text.split("+", 1)[0]
    pre_str = ""
    core = text
    if "-" in text:
        core, pre_str = text.split("-", 1)
        if not pre_str:
            return None
    parts = core.split(".")
    if len(parts) != 3:
        return None
    maj = _parse_non_neg_int(parts[0])
    minor = _parse_non_neg_int(parts[1])
    patch = _parse_non_neg_int(parts[2])
    if maj is None or minor is None or patch is None:
        return None
    pre: tuple[str, ...] = ()
    if pre_str:
        ids = pre_str.split(".")
        if not all(_is_valid_prerelease_id(i) for i in ids):
            return None
        pre = tuple(ids)
    norm = f"{maj}.{minor}.{patch}"
    if pre_str:
        norm += f"-{pre_str}"
    return SemVer(maj, minor, patch, pre, norm)


def compare_semver(a: SemVer, b: SemVer) -> int:
    for xa, xb in ((a.major, b.major), (a.minor, b.minor), (a.patch, b.patch)):
        if xa != xb:
            return -1 if xa < xb else 1
    a_pre, b_pre = bool(a.prerelease), bool(b.prerelease)
    if not a_pre and not b_pre:
        return 0
    if not a_pre and b_pre:
        return 1
    if a_pre and not b_pre:
        return -1
    for ai, bi in zip(a.prerelease, b.prerelease):
        if ai == bi:
            continue
        a_num = ai.isdigit()
        b_num = bi.isdigit()
        if a_num and b_num:
            return -1 if int(ai) < int(bi) else 1
        if a_num and not b_num:
            return -1
        if not a_num and b_num:
            return 1
        return -1 if ai < bi else 1
    if len(a.prerelease) != len(b.prerelease):
        return -1 if len(a.prerelease) < len(b.prerelease) else 1
    return 0


def clamp_notes(raw: str | None) -> str:
    notes = (raw or "").strip()
    if len(notes) > MAX_NOTES_CHARS:
        return notes[: MAX_NOTES_CHARS - 1] + "…"
    return notes


def _detect_asset_key(name: str) -> str | None:
    lower = name.lower()
    if "darwin" in lower or "macos" in lower:
        if "arm64" in lower:
            return "darwin-arm64"
        if "amd64" in lower or "x86_64" in lower or "x64" in lower:
            return "darwin-amd64"
    if "linux" in lower:
        if "arm64" in lower:
            return "linux-arm64"
        if "amd64" in lower or "x86_64" in lower or "x64" in lower:
            return "linux-amd64"
    if "windows" in lower or "win" in lower:
        if "arm64" in lower:
            return "windows-arm64"
        if "amd64" in lower or "x86_64" in lower or "x64" in lower:
            return "windows-amd64"
    return None


def _extract_assets(rel: dict[str, Any], mirror_base: str = "") -> dict[str, dict[str, Any]]:
    raw_assets = rel.get("assets")
    if not isinstance(raw_assets, list):
        return {}
    out: dict[str, dict[str, Any]] = {}
    for item in raw_assets:
        if not isinstance(item, dict):
            continue
        name = str(item.get("name") or "").strip()
        url = str(item.get("browser_download_url") or item.get("url") or "").strip()
        if not name or not url:
            continue
        key = _detect_asset_key(name)
        if not key:
            continue
        asset_entry: dict[str, Any] = {"url": url}
        size = item.get("size")
        if isinstance(size, int) and size > 0:
            asset_entry["size"] = size
        sha = str(item.get("sha256") or "").strip()
        if not sha:
            digest = str(item.get("digest") or "").strip()
            if digest.startswith("sha256:"):
                sha = digest[len("sha256:") :]
        if sha:
            asset_entry["sha256"] = sha.lower()
        fallbacks: list[str] = []
        if isinstance(item.get("fallbackUrls"), list):
            fallbacks.extend(str(u).strip() for u in item["fallbackUrls"] if str(u).strip())
        if mirror_base:
            fallbacks.append(mirror_base.rstrip("/") + "/" + url)
        if fallbacks:
            asset_entry["fallbackUrls"] = fallbacks
        out[key] = asset_entry
    return out


def release_to_entry(
    rel: dict[str, Any],
    repo: str,
    default_build: int | None = None,
    default_compat: dict[str, str] | None = None,
    rollout_percent: int | None = None,
    yanked_tags: set[str] | None = None,
    mirror_base: str = "",
) -> tuple[SemVer, dict[str, Any]] | None:
    if rel.get("draft"):
        return None
    tag = str(rel.get("tag_name") or "").strip()
    ver = parse_semver(tag)
    if ver is None:
        return None
    url = str(rel.get("html_url") or "").strip() or f"https://github.com/{repo}/releases/tag/{tag}"
    name = str(rel.get("name") or "").strip() or tag
    notes = clamp_notes(str(rel.get("body") or ""))
    published_at = str(rel.get("published_at") or "").strip()
    is_prerelease = bool(rel.get("prerelease")) or bool(ver.prerelease)
    entry: dict[str, Any] = {
        "version": ver.normalized,
        "tag": tag,
        "name": name,
        "url": url,
        "htmlUrl": url,
    }
    build = rel.get("build")
    if isinstance(build, int) and build > 0:
        entry["build"] = build
    elif default_build is not None and default_build > 0:
        entry["build"] = default_build
    if notes:
        entry["notes"] = notes
    if published_at:
        entry["publishedAt"] = published_at
    if is_prerelease:
        entry["prerelease"] = True
    compat = rel.get("compat") if isinstance(rel.get("compat"), dict) else default_compat
    if compat:
        entry["compat"] = compat
    if rollout_percent is not None:
        entry["rolloutPercent"] = max(0, min(100, rollout_percent))
    elif isinstance(rel.get("rolloutPercent"), int):
        entry["rolloutPercent"] = max(0, min(100, rel["rolloutPercent"]))
    if bool(rel.get("yanked")) or (yanked_tags and tag in yanked_tags):
        entry["yanked"] = True
    assets = _extract_assets(rel, mirror_base=mirror_base)
    if assets:
        entry["assets"] = assets
    return ver, entry


def build_manifest(
    releases: list[dict[str, Any]],
    repo: str,
    generated_at: str | None = None,
    default_build: int | None = None,
    default_compat: dict[str, str] | None = None,
    rollout_percent: int | None = None,
    yanked_tags: set[str] | None = None,
    mirror_base: str = "",
) -> dict[str, Any]:
    parsed: list[tuple[SemVer, dict[str, Any]]] = []
    for rel in releases:
        if not isinstance(rel, dict):
            continue
        item = release_to_entry(
            rel,
            repo,
            default_build=default_build,
            default_compat=default_compat,
            rollout_percent=rollout_percent,
            yanked_tags=yanked_tags,
            mirror_base=mirror_base,
        )
        if item is not None:
            parsed.append(item)

    def _cmp_item(x: tuple[SemVer, dict[str, Any]], y: tuple[SemVer, dict[str, Any]]) -> int:
        return compare_semver(x[0], y[0])

    parsed.sort(key=functools.cmp_to_key(_cmp_item), reverse=True)
    best_prerelease: dict[str, Any] | None = parsed[0][1] if parsed else None
    best_stable: dict[str, Any] | None = next((entry for _, entry in parsed if not entry.get("prerelease")), None)
    ts = generated_at or dt.datetime.now(dt.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    return {
        "schemaVersion": 1,
        "repo": repo,
        "generatedAt": ts,
        "channels": {"stable": best_stable, "prerelease": best_prerelease},
    }


def build_sparkle_appcast(manifest: dict[str, Any], channel: str = "stable") -> str:
    ET.register_namespace("sparkle", "http://www.andymatuschak.org/xml-namespaces/sparkle")
    rss = ET.Element(
        "rss",
        {
            "version": "2.0",
            "xmlns:sparkle": "http://www.andymatuschak.org/xml-namespaces/sparkle",
        },
    )
    ch_el = ET.SubElement(rss, "channel")
    title_el = ET.SubElement(ch_el, "title")
    title_el.text = f"Pebble Remote Desktop ({channel})"
    entry = (manifest.get("channels") or {}).get(channel)
    if isinstance(entry, dict) and not entry.get("yanked"):
        item = ET.SubElement(ch_el, "item")
        t = ET.SubElement(item, "title")
        t.text = str(entry.get("name") or entry.get("tag") or entry.get("version"))
        if entry.get("publishedAt"):
            pub = ET.SubElement(item, "pubDate")
            pub.text = str(entry["publishedAt"])
        sv = ET.SubElement(item, "sparkle:shortVersionString")
        sv.text = str(entry["version"])
        ver_el = ET.SubElement(item, "sparkle:version")
        ver_el.text = str(entry.get("build") or entry["version"])
        desc = ET.SubElement(item, "description")
        desc.text = str(entry.get("notes") or "")
        assets = entry.get("assets") or {}
        mac_asset = assets.get("darwin-arm64") or assets.get("darwin-amd64")
        if isinstance(mac_asset, dict) and mac_asset.get("url"):
            enc_attrs = {
                "url": str(mac_asset["url"]),
                "type": "application/octet-stream",
            }
            if mac_asset.get("size"):
                enc_attrs["length"] = str(mac_asset["size"])
            ET.SubElement(item, "enclosure", enc_attrs)
    return '<?xml version="1.0" encoding="utf-8"?>\n' + ET.tostring(rss, encoding="unicode") + "\n"


def sign_manifest_ed25519(data: bytes, key_b64_or_hex: str) -> str:
    try:
        from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
    except ImportError as exc:
        raise RuntimeError("cryptography package required for --sign-key") from exc
    raw_key = key_b64_or_hex.strip()
    try:
        seed = bytes.fromhex(raw_key)
    except ValueError:
        seed = base64.b64decode(raw_key)
    if len(seed) == 64:
        seed = seed[:32]
    if len(seed) != 32:
        raise ValueError("Ed25519 private key seed must be 32 bytes (or 64-byte raw key)")
    priv = Ed25519PrivateKey.from_private_bytes(seed)
    return base64.b64encode(priv.sign(data)).decode("ascii") + "\n"


def fetch_releases_via_gh(repo: str, per_page: int = 100, max_pages: int = 20) -> list[dict[str, Any]]:
    all_releases: list[dict[str, Any]] = []
    for page in range(1, max_pages + 1):
        proc = subprocess.run(
            ["gh", "api", f"repos/{repo}/releases?per_page={per_page}&page={page}"],
            check=True,
            capture_output=True,
            text=True,
        )
        data = json.loads(proc.stdout)
        if not isinstance(data, list):
            raise ValueError("expected JSON array from GitHub releases API")
        all_releases.extend(data)
        if len(data) < per_page:
            break
    return all_releases


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Build static Pebble Remote Desktop update.json manifest")
    parser.add_argument(
        "--repo",
        default=os.environ.get("GITHUB_REPOSITORY", "").strip() or DEFAULT_REPO,
        help=f"GitHub owner/repo (default: GITHUB_REPOSITORY or {DEFAULT_REPO})",
    )
    parser.add_argument(
        "--releases-json",
        help="Path to a JSON file containing GitHub Releases API array (skips gh api call)",
    )
    parser.add_argument("--version-json", help="Optional path to version.json for default build & compat")
    parser.add_argument("--rollout-percent", type=int, help="Optional rollout percent (0-100)")
    parser.add_argument("--yanked-tag", action="append", default=[], help="Mark release tag as yanked (repeatable)")
    parser.add_argument("--mirror-base", default="", help="Optional mirror prefix for asset fallbackUrls")
    parser.add_argument("--generated-at", help="Override generatedAt RFC3339 UTC timestamp")
    parser.add_argument("--output", default="-", help="Output file path (default: stdout)")
    parser.add_argument("--sig-output", help="Optional output path for Ed25519 signature (update.json.sig)")
    parser.add_argument(
        "--sign-key-env",
        default="PEBBLE_UPDATE_SIGNING_KEY",
        help="Environment variable containing Ed25519 private key seed (hex or base64)",
    )
    parser.add_argument("--appcast-output", help="Optional output path for Sparkle 2 appcast.xml")
    args = parser.parse_args(argv)
    repo = args.repo.strip("/")
    if args.releases_json:
        releases = json.loads(Path(args.releases_json).read_text(encoding="utf-8"))
        if not isinstance(releases, list):
            raise SystemExit("ERROR: --releases-json must contain a JSON array")
    else:
        releases = fetch_releases_via_gh(repo)

    default_build: int | None = None
    default_compat: dict[str, str] | None = None
    if args.version_json:
        vdoc = json.loads(Path(args.version_json).read_text(encoding="utf-8"))
        if isinstance(vdoc.get("build"), int):
            default_build = vdoc["build"]
        if isinstance(vdoc.get("compat"), dict):
            default_compat = vdoc["compat"]

    manifest = build_manifest(
        releases,
        repo=repo,
        generated_at=args.generated_at,
        default_build=default_build,
        default_compat=default_compat,
        rollout_percent=args.rollout_percent,
        yanked_tags=set(args.yanked_tag),
        mirror_base=args.mirror_base,
    )
    rendered = json.dumps(manifest, indent=2, ensure_ascii=False) + "\n"
    if args.output == "-":
        sys.stdout.write(rendered)
    else:
        out_path = Path(args.output)
        out_path.parent.mkdir(parents=True, exist_ok=True)
        out_path.write_text(rendered, encoding="utf-8")

    if args.sig_output:
        key_val = os.environ.get(args.sign_key_env, "").strip()
        if key_val:
            sig_text = sign_manifest_ed25519(rendered.encode("utf-8"), key_val)
            sig_path = Path(args.sig_output)
            sig_path.parent.mkdir(parents=True, exist_ok=True)
            sig_path.write_text(sig_text, encoding="utf-8")

    if args.appcast_output:
        xml_text = build_sparkle_appcast(manifest, channel="stable")
        xml_path = Path(args.appcast_output)
        xml_path.parent.mkdir(parents=True, exist_ok=True)
        xml_path.write_text(xml_text, encoding="utf-8")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
