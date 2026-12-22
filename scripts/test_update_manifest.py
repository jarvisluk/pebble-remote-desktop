#!/usr/bin/env python3
from __future__ import annotations

import importlib.util
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SCRIPT_PATH = ROOT / "scripts" / "release" / "update-manifest.py"
SPEC = importlib.util.spec_from_file_location("update_manifest", SCRIPT_PATH)
assert SPEC is not None and SPEC.loader is not None
MOD = importlib.util.module_from_spec(SPEC)
sys.modules["update_manifest"] = MOD
SPEC.loader.exec_module(MOD)


class UpdateManifestTests(unittest.TestCase):
    def test_selects_highest_stable_and_prerelease(self) -> None:
        releases = [
            {
                "tag_name": "v2.0.0",
                "name": "Draft release",
                "draft": True,
                "prerelease": False,
                "html_url": "https://github.com/jarvisluk/pebble-remote-desktop/releases/tag/v2.0.0",
            },
            {"tag_name": "not-a-semver", "draft": False, "prerelease": False},
            {
                "tag_name": "v1.2.0-beta.2",
                "name": "Beta 2",
                "body": "beta 2 notes",
                "draft": False,
                "prerelease": True,
                "html_url": "https://github.com/jarvisluk/pebble-remote-desktop/releases/tag/v1.2.0-beta.2",
                "published_at": "2026-12-10T00:00:00Z",
            },
            {
                "tag_name": "v1.2.0-beta.10",
                "name": "Beta 10",
                "body": "beta 10 notes",
                "draft": False,
                "prerelease": True,
                "html_url": "https://github.com/jarvisluk/pebble-remote-desktop/releases/tag/v1.2.0-beta.10",
                "published_at": "2026-12-11T00:00:00Z",
            },
            {
                "tag_name": "v1.0.0",
                "name": "v1.0.0",
                "body": "initial",
                "draft": False,
                "prerelease": False,
                "html_url": "https://github.com/jarvisluk/pebble-remote-desktop/releases/tag/v1.0.0",
                "published_at": "2026-12-01T00:00:00Z",
            },
        ]
        manifest = MOD.build_manifest(
            releases,
            repo="jarvisluk/pebble-remote-desktop",
            generated_at="2026-12-17T00:00:00Z",
        )
        self.assertEqual(manifest["schemaVersion"], 1)
        self.assertEqual(manifest["repo"], "jarvisluk/pebble-remote-desktop")
        self.assertEqual(manifest["generatedAt"], "2026-12-17T00:00:00Z")
        self.assertEqual(manifest["channels"]["stable"]["version"], "1.0.0")
        self.assertNotIn("prerelease", manifest["channels"]["stable"])
        self.assertEqual(manifest["channels"]["prerelease"]["version"], "1.2.0-beta.10")
        self.assertTrue(manifest["channels"]["prerelease"]["prerelease"])

    def test_build_compat_rollout_yanked_and_assets_fallbacks(self) -> None:
        releases = [
            {
                "tag_name": "v1.3.0",
                "name": "v1.3.0",
                "body": "notes",
                "draft": False,
                "prerelease": False,
                "published_at": "2026-12-22T00:00:00Z",
                "assets": [
                    {
                        "name": "pebble-remote-desktop-darwin-arm64.tar.gz",
                        "browser_download_url": "https://github.com/jarvisluk/pebble-remote-desktop/releases/download/v1.3.0/pebble-remote-desktop-darwin-arm64.tar.gz",
                        "size": 123456,
                        "digest": "sha256:abcdef0123456789",
                    }
                ],
            }
        ]
        manifest = MOD.build_manifest(
            releases,
            repo="jarvisluk/pebble-remote-desktop",
            generated_at="2026-12-22T00:00:00Z",
            default_build=42,
            default_compat={"minClientVersion": "1.0.0", "minPeerVersion": "1.0.0"},
            rollout_percent=25,
            yanked_tags={"v1.3.0"},
            mirror_base="https://mirror.example.com",
        )
        st = manifest["channels"]["stable"]
        self.assertEqual(st["build"], 42)
        self.assertEqual(st["compat"]["minClientVersion"], "1.0.0")
        self.assertEqual(st["rolloutPercent"], 25)
        self.assertTrue(st["yanked"])
        self.assertEqual(st["assets"]["darwin-arm64"]["sha256"], "abcdef0123456789")
        self.assertEqual(
            st["assets"]["darwin-arm64"]["fallbackUrls"],
            ["https://mirror.example.com/https://github.com/jarvisluk/pebble-remote-desktop/releases/download/v1.3.0/pebble-remote-desktop-darwin-arm64.tar.gz"],
        )

    def test_sparkle_appcast_output(self) -> None:
        manifest = MOD.build_manifest(
            [
                {
                    "tag_name": "v1.3.0",
                    "name": "1.3.0",
                    "body": "Sparkle notes",
                    "draft": False,
                    "prerelease": False,
                    "published_at": "2026-12-22T00:00:00Z",
                    "assets": [
                        {
                            "name": "PebbleRemoteDesktop-macos-arm64.zip",
                            "browser_download_url": "https://example.com/PebbleRemoteDesktop-macos-arm64.zip",
                            "size": 99999,
                        }
                    ],
                }
            ],
            repo="jarvisluk/pebble-remote-desktop",
            generated_at="2026-12-22T00:00:00Z",
            default_build=42,
        )
        xml = MOD.build_sparkle_appcast(manifest)
        self.assertIn("<sparkle:shortVersionString>1.3.0</sparkle:shortVersionString>", xml)
        self.assertIn("<sparkle:version>42</sparkle:version>", xml)
        self.assertIn("https://example.com/PebbleRemoteDesktop-macos-arm64.zip", xml)

    def test_cli_outputs_json_and_clamps_long_notes(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            in_path = Path(tmp) / "releases.json"
            out_path = Path(tmp) / "update.json"
            in_path.write_text(
                json.dumps(
                    [
                        {
                            "tag_name": "v1.0.0",
                            "name": "Pebble Remote Desktop 1.0.0",
                            "body": "x" * 9000,
                            "draft": False,
                            "prerelease": False,
                        }
                    ]
                ),
                encoding="utf-8",
            )
            proc = subprocess.run(
                [
                    sys.executable,
                    str(SCRIPT_PATH),
                    "--repo",
                    "jarvisluk/pebble-remote-desktop",
                    "--releases-json",
                    str(in_path),
                    "--generated-at",
                    "2026-12-17T00:00:00Z",
                    "--output",
                    str(out_path),
                ],
                check=True,
                capture_output=True,
                text=True,
            )
            self.assertEqual(proc.returncode, 0)
            doc = json.loads(out_path.read_text(encoding="utf-8"))
            stable = doc["channels"]["stable"]
            self.assertEqual(stable["version"], "1.0.0")
            self.assertEqual(len(stable["notes"]), MOD.MAX_NOTES_CHARS)
            self.assertTrue(stable["notes"].endswith("…"))


if __name__ == "__main__":
    unittest.main()
