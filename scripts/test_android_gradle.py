from __future__ import annotations

import os
import shutil
import subprocess
import tempfile
import time
import unittest
from pathlib import Path

SCRIPTS_DIR = Path(__file__).resolve().parent
REPO_ROOT = SCRIPTS_DIR.parent


class AndroidGradleHardeningTests(unittest.TestCase):
    def test_gradle_properties_and_entrypoints_hardened(self) -> None:
        gradle_props = (REPO_ROOT / "apps/android/gradle.properties").read_text(encoding="utf-8")
        self.assertNotIn("UseParallelGC", gradle_props, "Gradle/Kotlin must not regress to ParallelGC")
        for prop in (
            "-XX:+UseZGC",
            "-XX:+ZGenerational",
            "-XX:+ZUncommit",
            "org.gradle.daemon=false",
            "kotlin.compiler.execution.strategy=in-process",
            "org.gradle.daemon.idletimeout=",
            "org.gradle.workers.max=2",
            "kotlin.parallel.tasks.in.project=false",
            "org.gradle.configuration-cache=true",
            "org.gradle.caching=true",
            "kotlin.daemon.options.autoshutdownIdleSeconds=",
        ):
            self.assertIn(prop, gradle_props, f"missing Gradle/Kotlin safety invariant: {prop}")

        wrapper = SCRIPTS_DIR / "android-gradle.sh"
        self.assertTrue(wrapper.is_file() and os.access(wrapper, os.X_OK), "scripts/android-gradle.sh must be executable")
        for rel in (
            "scripts/build-android-apk.sh",
            "scripts/release/package-android.sh",
            "scripts/pre-push-check.sh",
            "Makefile",
            "docs/rules/local-dev-and-release.md",
        ):
            self.assertIn(
                "scripts/android-gradle.sh",
                (REPO_ROOT / rel).read_text(encoding="utf-8"),
                f"{rel} must route Android Gradle calls through scripts/android-gradle.sh",
            )

    def test_android_gradle_lock_wrapper_serializes_and_overrides(self) -> None:
        wrapper_src = (SCRIPTS_DIR / "android-gradle.sh").read_text(encoding="utf-8")
        with tempfile.TemporaryDirectory(prefix="prd-gradle-lock-") as td:
            fake_root = Path(td) / "repo"
            (fake_root / "scripts").mkdir(parents=True)
            (fake_root / "apps" / "android").mkdir(parents=True)
            wrapper = fake_root / "scripts" / "android-gradle.sh"
            wrapper.write_text(wrapper_src, encoding="utf-8")
            os.chmod(wrapper, 0o755)
            fake_gradlew = fake_root / "apps" / "android" / "gradlew"
            fake_gradlew.write_text("#!/usr/bin/env bash\nprintf '%s\\n' \"$*\"\n", encoding="utf-8")
            os.chmod(fake_gradlew, 0o755)

            (fake_root / "apps" / "android" / "local.properties").write_text(
                "pebble.gradle.daemon=true\npebble.kotlin.execution.strategy=daemon\npebble.gradle.workers.max=4\n",
                encoding="utf-8",
            )
            lock_file = Path(td) / "test.lock"
            env_base = os.environ.copy()
            env_base.update({"PEBBLE_ANDROID_LOCK_FILE": str(lock_file), "PEBBLE_GRADLE_NICE": "0"})

            r_local = subprocess.run([str(wrapper), ":app:testDebugUnitTest"], env=env_base, capture_output=True, text=True, check=True)
            self.assertIn("--daemon", r_local.stdout)
            self.assertIn("-Pkotlin.compiler.execution.strategy=daemon", r_local.stdout)
            self.assertIn("--max-workers=4", r_local.stdout)

            r_env = subprocess.run(
                [str(wrapper), ":app:testDebugUnitTest"],
                env={**env_base, "PEBBLE_GRADLE_DAEMON": "0", "PEBBLE_GRADLE_WORKERS": "2"},
                capture_output=True,
                text=True,
                check=True,
            )
            self.assertIn("--no-daemon", r_env.stdout)
            self.assertIn("--max-workers=2", r_env.stdout)

            r_reentrant = subprocess.run(
                [str(wrapper), "--run-locked", "--", str(wrapper), ":app:help"],
                env={**env_base, "PEBBLE_ANDROID_LOCK_TIMEOUT": "5"},
                capture_output=True,
                text=True,
                check=True,
            )
            self.assertIn(":app:help", r_reentrant.stdout)

            backends = ["mkdir"]
            if shutil.which("flock") or Path("/opt/homebrew/opt/util-linux/bin/flock").is_file():
                backends.append("flock")
            for backend in backends:
                log_file = Path(td) / f"events-{backend}.log"
                b_lock = Path(td) / f"lock-{backend}"
                b_env = {
                    **env_base,
                    "PEBBLE_ANDROID_LOCK_FILE": str(b_lock),
                    "PEBBLE_ANDROID_LOCK_BACKEND": backend,
                    "PEBBLE_ANDROID_LOCK_TIMEOUT": "15",
                }
                cmd_tpl = 'printf "%s:start\\n" "$1" >> "$2"; sleep 0.06; printf "%s:end\\n" "$1" >> "$2"'
                p1 = subprocess.Popen(
                    [str(wrapper), "--run-locked", "--", "bash", "-c", cmd_tpl, "_", "A", str(log_file)],
                    env=b_env,
                    stdout=subprocess.PIPE,
                    stderr=subprocess.PIPE,
                    text=True,
                )
                time.sleep(0.02)
                p2 = subprocess.Popen(
                    [str(wrapper), "--run-locked", "--", "bash", "-c", cmd_tpl, "_", "B", str(log_file)],
                    env=b_env,
                    stdout=subprocess.PIPE,
                    stderr=subprocess.PIPE,
                    text=True,
                )
                _, err1 = p1.communicate(timeout=15)
                _, err2 = p2.communicate(timeout=15)
                self.assertEqual(p1.returncode, 0, msg=err1)
                self.assertEqual(p2.returncode, 0, msg=err2)
                events = log_file.read_text(encoding="utf-8").splitlines()
                self.assertEqual(len(events), 4, msg=f"unexpected events for {backend}: {events}")
                self.assertEqual(events[0].split(":")[0], events[1].split(":")[0], msg=f"overlap under {backend}: {events}")
                self.assertEqual(events[2].split(":")[0], events[3].split(":")[0], msg=f"overlap under {backend}: {events}")


if __name__ == "__main__":
    unittest.main()
