"""Exercise the pre-ready probe without signaling a real process."""
import importlib.util
import os
from pathlib import Path
import signal
from types import SimpleNamespace
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("builtin_e2e", Path(__file__).with_name("builtin-e2e.py"))
builtin = importlib.util.module_from_spec(spec)
spec.loader.exec_module(builtin)


class ActivatingCoreTests(unittest.TestCase):
    def probe(self):
        return builtin.kill_activating_core(SimpleNamespace(name="fixture"), 123, Path("/test/mihomo"))

    def test_missing_executable_and_different_program_are_retried_without_signaling(self):
        for observed in [FileNotFoundError(), ProcessLookupError(), Path("/test/other")]:
            with self.subTest(observed=observed):
                fd = os.open(os.devnull, os.O_RDONLY)
                with patch.object(os, "pidfd_open", create=True, return_value=fd), \
                        patch.object(Path, "readlink", side_effect=[observed]), \
                        patch.object(signal, "pidfd_send_signal", create=True) as send:
                    self.assertFalse(self.probe())
                    send.assert_not_called()
                with self.assertRaises(OSError):
                    os.fstat(fd)

    def test_missing_process_can_be_retried(self):
        with patch.object(os, "pidfd_open", create=True, side_effect=ProcessLookupError):
            self.assertFalse(self.probe())

    def test_missing_claim_is_still_an_error_and_resumes_the_process(self):
        fd = os.open(os.devnull, os.O_RDONLY)
        with patch.object(os, "pidfd_open", create=True, return_value=fd), \
                patch.object(Path, "readlink", return_value=Path("/test/mihomo")), \
                patch.object(Path, "glob", return_value=[]), \
                patch.object(signal, "pidfd_send_signal", create=True) as send:
            with self.assertRaises(AssertionError):
                self.probe()
            self.assertEqual([c.args[1] for c in send.call_args_list], [signal.SIGSTOP, signal.SIGCONT])


class BuiltinGenerationTests(unittest.TestCase):
    def test_builtin_supports_shared_generation_check(self):
        instance = builtin.Instance(Path("/bin"), "fixture", Path("/tmp/fixture"))
        result = SimpleNamespace(stdout=b'{"Count":2,"SourceCopies":2,"Incomplete":0,'
                                        b'"Current":1,"History":1,"Recovery":0,"Unverified":0}')
        with patch.object(builtin, "run", return_value=result) as run:
            builtin.scopes.assert_subscription_generations(instance)
        run.assert_called_once_with(instance.command("generation-stats", fixture=True), success=True)
