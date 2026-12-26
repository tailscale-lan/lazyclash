import os
from pathlib import Path
import plistlib
import subprocess
import tempfile
import unittest
from unittest.mock import patch
import uuid

import build_storage


class BuildStorageTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.config = self.root / ".build-volume"
        self.volume_id = str(uuid.uuid4()).upper()
        self.volume = self.root / "external"
        self.project = self.volume / "lazyclash"

    def prepare(self):
        self.config.write_text(self.volume_id + "\n")
        for name in ("bin", "test-artifacts", "go-tmp", "go-build", "go-mod"):
            (self.project / name).mkdir(parents=True)
        (self.root / "bin").symlink_to(self.project / "bin")
        (self.root / ".test-artifacts").symlink_to(self.project / "test-artifacts")

    def test_unconfigured_checkout_preserves_the_environment(self):
        before = os.environ.copy()
        with patch.object(build_storage, "volume_path") as lookup:
            self.assertIsNone(build_storage.configure(self.root))
        lookup.assert_not_called()
        self.assertEqual(os.environ.copy(), before)

    def test_external_volume_controls_go_and_python_temporaries(self):
        self.prepare()
        with patch.object(build_storage, "volume_path", return_value=self.volume) as lookup, \
                patch.dict(os.environ), patch.object(tempfile, "tempdir", "/tmp"):
            self.assertEqual(build_storage.configure(self.root), self.project)
            lookup.assert_called_once_with(self.volume_id)
            self.assertEqual(os.environ["GOCACHE"], str(self.project / "go-build"))
            self.assertEqual(os.environ["GOMODCACHE"], str(self.project / "go-mod"))
            self.assertEqual(os.environ["PYTHONDONTWRITEBYTECODE"], "1")
            self.assertEqual(os.environ["GOTMPDIR"], str(self.project / "go-tmp"))
            self.assertEqual(os.environ["TMPDIR"], tempfile.gettempdir())
            self.assertEqual(tempfile.gettempdir(), str(self.project / "go-tmp"))

    def test_unavailable_or_substituted_volume_is_rejected(self):
        self.config.write_text(self.volume_id)
        wrong_volume = plistlib.dumps({"MountPoint": "/Volumes/DevCache",
                                      "VolumeUUID": str(uuid.uuid4()), "Internal": False})
        for failure in (FileNotFoundError(), subprocess.CalledProcessError(1, "diskutil"),
                        subprocess.TimeoutExpired("diskutil", 10), wrong_volume):
            with self.subTest(failure=type(failure).__name__), \
                    patch.object(subprocess, "check_output", side_effect=[failure]), \
                    self.assertRaisesRegex(SystemExit, "unavailable"):
                build_storage.configure(self.root)
        self.assertFalse(self.volume.exists())

    def test_refuses_redirected_cache_or_output(self):
        self.prepare()
        with patch.object(build_storage, "volume_path", return_value=self.volume):
            (self.root / "bin").unlink()
            (self.root / "bin").symlink_to(self.root)
            with self.assertRaisesRegex(SystemExit, "Expected"):
                build_storage.configure(self.root)
            (self.root / "bin").unlink()
            (self.root / "bin").symlink_to(self.project / "bin")
            cache = self.project / "go-build"
            cache.rmdir()
            cache.symlink_to(self.root)
            with self.assertRaisesRegex(SystemExit, "unsafe"):
                build_storage.configure(self.root)


if __name__ == "__main__":
    unittest.main()
