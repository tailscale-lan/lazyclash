import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


WRAPPER = Path(__file__).with_name("project-go").resolve()


class ProjectGoTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name)
        # Keep the fake compiler and its cache independent of a developer's disk.
        scripts = root / "scripts"
        scripts.mkdir()
        self.wrapper = shutil.copy2(WRAPPER, scripts)
        shutil.copy2(WRAPPER.with_name("build_storage.py"), scripts)
        self.cache = root / "lazyclash/go-build"
        self.record = root / "calls"
        self.env = {
            **os.environ,
            "XDG_CACHE_HOME": str(root),
            "GOCACHE": str(root / "unrelated"),
            "GOFLAGS": "",
            "PATH": str(root) + os.pathsep + os.environ["PATH"],
            "RECORD": str(self.record),
            "BLOCKS": "1953125",  # exactly 2 decimal GB in 1 KiB blocks
        }
        for name, body in {
            "du": 'printf "%s\\n" "$BLOCKS"',
            "go": '''
printf '%s %s\\n' "$GOCACHE" "$*" >> "$RECORD"
case "$1" in
    wait) echo ready; read -r _ ;;
    fail) exit 17 ;;
esac
''',
        }.items():
            path = root / name
            path.write_text("#!/bin/sh\n" + body)
            path.chmod(0o755)

    def go(self, *args):
        return subprocess.run([self.wrapper, *args], env=self.env, capture_output=True, timeout=10)

    def test_tui_debug_info_is_omitted_only_for_default_test_builds(self):
        self.assertEqual(self.go("test", "./...").returncode, 0)
        self.assertEqual(self.go("test", "-c", "./internal/tui").returncode, 0)
        self.assertEqual(self.go("build", ".").returncode, 0)
        self.assertEqual(self.go("test", "-gcflags=all=-N", "./internal/tui").returncode, 0)
        self.env["GOFLAGS"] = "-gcflags=all=-l"
        self.assertEqual(self.go("test", "./internal/tui").returncode, 0)
        flags = "-gcflags=github.com/nelvko/lazyclash/internal/tui=-dwarf=false"
        self.assertEqual(self.record.read_text().splitlines(), [
            f"{self.cache} test {flags} ./...",
            f"{self.cache} test {flags} -c ./internal/tui",
            f"{self.cache} build .",
            f"{self.cache} test -gcflags=all=-N ./internal/tui",
            f"{self.cache} test ./internal/tui",
        ])

    def test_cache_is_private_and_pruned_only_over_limit(self):
        self.assertEqual(self.go("build").returncode, 0)
        self.env["BLOCKS"] = "1953126"
        self.assertEqual(self.go("fail").returncode, 17)
        self.assertEqual(self.record.read_text().splitlines(), [
            f"{self.cache} build", f"{self.cache} fail", f"{self.cache} clean -cache",
        ])

    def test_only_last_concurrent_build_trims(self):
        self.env["BLOCKS"] = "9765626"
        with subprocess.Popen([self.wrapper, "wait"], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                              stderr=subprocess.PIPE, env=self.env) as active:
            try:
                self.assertEqual(active.stdout.readline(), b"ready\n")
                self.assertEqual(self.go("build").returncode, 0)
                self.assertNotIn("clean", self.record.read_text())
            finally:
                active.communicate(input=b"done\n", timeout=10)
        self.assertEqual(active.returncode, 0)
        self.assertEqual(self.record.read_text().splitlines()[-1], f"{self.cache} clean -cache")

    def test_symlink_to_unrelated_cache_is_refused(self):
        unrelated = Path(self.env["GOCACHE"])
        unrelated.mkdir()
        self.cache.parent.symlink_to(unrelated, target_is_directory=True)
        self.assertNotEqual(self.go("build").returncode, 0)
        self.assertFalse(self.record.exists())
        self.cache.parent.unlink()
        self.cache.parent.mkdir()
        self.cache.symlink_to(unrelated, target_is_directory=True)
        self.assertNotEqual(self.go("build").returncode, 0)
        self.assertFalse(self.record.exists())

    def test_invalid_external_volume_never_falls_back_to_local_cache(self):
        (self.record.parent / ".build-volume").write_text("invalid")
        result = self.go("build")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(b"build volume", result.stderr)
        self.assertFalse(self.cache.exists())
        self.assertFalse(self.record.exists())

    def test_symlinked_lock_is_refused(self):
        self.cache.mkdir(parents=True)
        (self.cache.parent / "go-build.lock").symlink_to(self.record)
        self.assertNotEqual(self.go("build").returncode, 0)
        self.assertFalse(self.record.exists())
