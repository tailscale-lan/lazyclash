import importlib.util
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location("next_version", Path(__file__).with_name("next-version.py"))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)
next_version = module.next_version


class NextVersionTest(unittest.TestCase):
    def test_requested_version(self):
        self.assertEqual(next_version(" 1.2.3 ", [], ""), "v1.2.3")
        self.assertEqual(next_version("v1.2.3-rc.1", ["v1.2.2"], ""), "v1.2.3-rc.1")
        for bad in ("1.2", "v1.2.3-foo", "v01.2.3", "v1.2.3; id", "latest"):
            with self.assertRaises(SystemExit):
                next_version(bad, [], "")
        with self.assertRaises(SystemExit):
            next_version("v1.2.3", ["v1.2.3"], "")

    def test_blank_uses_the_unreleased_changelog_then_bumps_the_patch(self):
        changelog = "# Changelog\n\n## v0.3.0 - 2026-12-26\n\n- x\n\n## v0.2.0\n"
        self.assertEqual(next_version("", [], changelog), "v0.3.0")
        self.assertEqual(next_version("", ["v0.2.0", "v0.3.0"], changelog), "v0.3.1")
        self.assertEqual(next_version("", ["v0.3.0", "v0.3.9", "v0.3.10", "v0.4.0-rc.1"], changelog), "v0.3.11")
        with self.assertRaises(SystemExit):
            next_version("", [], "# Changelog\n")


if __name__ == "__main__":
    unittest.main()
