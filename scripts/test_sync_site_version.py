#!/usr/bin/env python3
"""Unit tests for scripts/sync-site-version.py."""

from __future__ import annotations

import base64
import importlib.util
import json
import tempfile
import unittest
from pathlib import Path
from unittest import mock

SCRIPT_PATH = Path(__file__).resolve().parent / "sync-site-version.py"
SPEC = importlib.util.spec_from_file_location("sync_site_version", SCRIPT_PATH)
assert SPEC and SPEC.loader
MOD = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MOD)


def _create_fixture_site(root: Path, version: str = "1.2.20", build: int = 36) -> Path:
    site = root / "site"
    (site / "zh").mkdir(parents=True)
    (site / "modules").mkdir(parents=True)

    (site / "index.html").write_text(
        f'{{\n  "softwareVersion": "{version}",\n  "name": "Pebble Desktop"\n}}\n',
        encoding="utf-8",
    )
    (site / "zh" / "index.html").write_text(
        f'{{\n  "softwareVersion": "{version}",\n  "name": "Pebble Desktop"\n}}\n',
        encoding="utf-8",
    )
    (site / "llms.txt").write_text(
        f"# Pebble Desktop\n\n- **Current Version**: v{version} (Build {build})\n",
        encoding="utf-8",
    )
    (site / "modules" / "releases.js").write_text(
        f"export function createReleaseManager() {{\n  const FALLBACK_VERSION = '{version}';\n}}\n",
        encoding="utf-8",
    )
    return site


class SyncSiteVersionTests(unittest.TestCase):
    def test_sync_with_version_and_build_is_idempotent(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            site = _create_fixture_site(Path(tmp), version="1.2.20", build=36)

            changed = MOD.sync_site_files(site, "1.2.46", build=80)
            self.assertEqual(
                changed,
                [
                    "index.html",
                    "zh/index.html",
                    "llms.txt",
                    "modules/releases.js",
                ],
            )
            self.assertIn('"softwareVersion": "1.2.46"', (site / "index.html").read_text())
            self.assertIn('"softwareVersion": "1.2.46"', (site / "zh/index.html").read_text())
            self.assertIn("- **Current Version**: v1.2.46 (Build 80)", (site / "llms.txt").read_text())
            self.assertIn("const FALLBACK_VERSION = '1.2.46';", (site / "modules/releases.js").read_text())

            self.assertEqual(MOD.sync_site_files(site, "1.2.46", build=80, check_only=True), [])

    def test_sync_without_build_removes_stale_build_and_restores_when_provided(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            site = _create_fixture_site(Path(tmp), version="1.2.20", build=36)

            MOD.sync_site_files(site, "1.2.50", build=None)
            self.assertEqual(
                (site / "llms.txt").read_text(),
                "# Pebble Desktop\n\n- **Current Version**: v1.2.50\n",
            )

            MOD.sync_site_files(site, "1.2.51", build=85)
            self.assertEqual(
                (site / "llms.txt").read_text(),
                "# Pebble Desktop\n\n- **Current Version**: v1.2.51 (Build 85)\n",
            )

    def test_check_detects_single_file_drift(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            site = _create_fixture_site(Path(tmp), version="1.2.46", build=80)
            (site / "modules" / "releases.js").write_text(
                "export function createReleaseManager() {\n  const FALLBACK_VERSION = '1.2.3';\n}\n",
                encoding="utf-8",
            )
            rc = MOD.main(["--version", "1.2.46", "--build", "80", "--site-dir", str(site), "--check"])
            self.assertEqual(rc, 1)

    def test_missing_pattern_raises(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            site = _create_fixture_site(Path(tmp))
            (site / "llms.txt").write_text("# Pebble Desktop\n", encoding="utf-8")
            with self.assertRaises(RuntimeError):
                MOD.sync_site_files(site, "1.2.46", build=80)

    def test_from_github_release_fetches_latest_and_build(self) -> None:
        version_json_b64 = base64.b64encode(
            json.dumps({"version": "1.2.46", "build": 80}).encode("utf-8")
        ).decode("ascii")

        def fake_api(url: str, token: str = "", retries: int = 3):
            if url.endswith("/releases/latest"):
                return {"tag_name": "v1.2.46", "draft": False, "prerelease": False}
            if "/contents/version.json?ref=v1.2.46" in url:
                return {"content": version_json_b64}
            raise AssertionError(f"Unexpected URL: {url}")

        with tempfile.TemporaryDirectory() as tmp:
            site = _create_fixture_site(Path(tmp), version="1.2.20", build=36)
            with (
                mock.patch.object(MOD, "_github_api_json", side_effect=fake_api),
                mock.patch.object(MOD, "_resolve_build_from_local_git", return_value=None),
                mock.patch.object(MOD, "_detect_github_token", return_value=""),
            ):
                rc = MOD.main(
                    ["--from-github-release", "--repo", "jarvisluk/pebble-remote-desktop", "--site-dir", str(site)]
                )
            self.assertEqual(rc, 0)
            self.assertIn("- **Current Version**: v1.2.46 (Build 80)", (site / "llms.txt").read_text())

    def test_from_github_release_404_skips_unless_strict(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            site = _create_fixture_site(Path(tmp), version="1.2.20", build=36)
            with (
                mock.patch.object(MOD, "_github_api_json", return_value=None),
                mock.patch.object(MOD, "_detect_github_token", return_value=""),
            ):
                self.assertEqual(
                    MOD.main(["--from-github-release", "--site-dir", str(site)]),
                    0,
                )
                self.assertEqual(
                    MOD.main(["--from-github-release", "--site-dir", str(site), "--strict-release"]),
                    1,
                )


if __name__ == "__main__":
    unittest.main()
