"""Regression checks for shared PTY captures, color profiles and locale loading."""
from contextlib import redirect_stderr
from io import StringIO
import json
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

import pty_capture
import pty_checks
import pty_driver


class TerminalInputTests(unittest.TestCase):
    def test_send_retries_short_writes_without_repeating_the_prefix(self):
        terminal = SimpleNamespace(fd=42)
        with patch("pty_driver.os.write", side_effect=[3, BlockingIOError(), 2]) as write, \
                patch("pty_driver.select.select", return_value=([], [42], [])):
            pty_driver.Terminal.send(terminal, b"abcde")
        self.assertEqual([call.args[1] for call in write.call_args_list], [b"abcde", b"de", b"de"])


class CaptureTests(unittest.TestCase):
    def test_cjk_bold_uses_the_same_family_as_the_regular_face(self):
        def faces(*names):
            fonts = [Mock(getname=Mock(return_value=name)) for name in names]
            regular, bold = pty_capture._cjk_faces(Mock(side_effect=[*fonts, OSError()]))
            return regular.getname(), bold.getname()

        sc = ("PingFang SC", "Regular")
        heavy = ("PingFang SC", "Semibold")
        self.assertEqual(faces(("PingFang HK", "Regular"), heavy, sc), (sc, heavy))
        self.assertEqual(faces(heavy, sc), (sc, heavy))
        self.assertEqual(faces(sc, ("PingFang HK", "Bold")), (sc, sc))
        regular, bold = ("Hiragino Sans GB", "W3"), ("Hiragino Sans GB", "W6")
        self.assertEqual(faces(regular, bold), (regular, bold))

    def terminal(self):
        return SimpleNamespace(raw=bytearray(b"\x1b[31mraw\xe4\xb8"),
                               screen=SimpleNamespace(text=lambda: "current screen"), settle=Mock())

    def test_checkpoint_waits_and_keeps_transcript_only_at_session_end(self):
        terminal = self.terminal()
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory)
            args = SimpleNamespace(png=False)
            pty_capture.capture(terminal, output, "initial", args)
            self.assertEqual((output / "initial.txt").read_text(), "current screen\n")
            self.assertFalse((output / "initial.ansi").exists())
            pty_capture.capture(terminal, output, "final", args)
            self.assertEqual((output / "final.ansi").read_bytes(), terminal.raw)
            self.assertEqual(terminal.settle.call_count, 2)
            terminal.settle.assert_called_with(description="PTY did not settle")

    def test_text_only_snapshot_keeps_no_newline_without_reading(self):
        terminal = self.terminal()
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory)
            pty_capture.save_snapshot(terminal, output, "i18n", newline=False)
            self.assertEqual((output / "i18n.txt").read_text(), "current screen")
            terminal.settle.assert_not_called()

    def test_png_failure_retains_original_error_and_raw_evidence_without_settling(self):
        terminal = self.terminal()
        args = SimpleNamespace(png=True, font=None, cjk_font=None, font_size=18)
        with tempfile.TemporaryDirectory() as directory, patch.object(pty_capture, "png", side_effect=OSError("font failed")):
            output = Path(directory)
            errors = StringIO()
            with redirect_stderr(errors), self.assertRaisesRegex(RuntimeError, "original failure"):
                try:
                    raise RuntimeError("original failure")
                except RuntimeError:
                    pty_capture.capture_failure(terminal, output, args, name="case-failed")
                    raise
            self.assertEqual((output / "case-failed.ansi").read_bytes(), terminal.raw)
            self.assertEqual((output / "case-failed.txt").read_text(), "current screen\n")
            self.assertIn("font failed", errors.getvalue())
            terminal.settle.assert_not_called()

    def test_failed_transcript_write_does_not_skip_text_or_png(self):
        terminal = self.terminal()
        args = SimpleNamespace(png=True, font=None, cjk_font=None, font_size=18)
        def render(screen, path, *fonts):
            path.write_bytes(b"image")
        with tempfile.TemporaryDirectory() as directory, patch.object(pty_capture, "png", side_effect=render):
            output = Path(directory)
            (output / "failed.ansi").mkdir()
            errors = StringIO()
            with redirect_stderr(errors):
                pty_capture.capture_failure(terminal, output, args)
            self.assertEqual((output / "failed.txt").read_text(), "current screen\n")
            self.assertEqual((output / "failed.png").read_bytes(), b"image")
            self.assertIn("failed.ansi", errors.getvalue())
            terminal.settle.assert_not_called()

    def test_screen_failure_still_saves_transcript(self):
        terminal = self.terminal()
        terminal.screen.text = Mock(side_effect=RuntimeError("broken screen"))
        with tempfile.TemporaryDirectory() as directory, redirect_stderr(StringIO()):
            output = Path(directory)
            pty_capture.capture_failure(terminal, output)
            self.assertEqual((output / "failed.ansi").read_bytes(), terminal.raw)


class ControlChecks(unittest.TestCase):
    def test_button_text_preserves_label_offsets(self):
        text = "›\ue0b6规则集合\ue0b4 [Update]  最新 ↓"
        normalized = pty_checks.button_text(text)
        self.assertEqual(normalized, "›[规则集合] [Update]  最新 ↓")
        self.assertEqual(normalized.index("最新"), text.index("最新"))

    def test_segment_faces_include_optional_padding_and_wrapped_rows(self):
        titles = {"rule": (3, 0, 4), "global": (12, 0, 6), "direct": (2, 1, 6)}
        screen = SimpleNamespace(cells=[list("\ue0b6  Rule   \ue0b6 Global \ue0b4"), list("\ue0b6 Direct \ue0b4")])
        self.assertEqual(pty_checks.segmented_faces(titles, screen=screen),
                         {"rule": (0, 0, 10), "global": (10, 0, 10), "direct": (0, 1, 10)})

        wrapped = {"rule": (3, 0, 4), "global": (2, 1, 6), "direct": (2, 2, 6)}
        screen = SimpleNamespace(cells=[list("   Rule   "), list("* Global  "), list("  Direct  ")])
        self.assertEqual(pty_checks.segmented_faces(wrapped, screen=screen),
                         {"rule": (0, 0, 10), "global": (0, 1, 10), "direct": (0, 2, 10)})

    def test_segment_faces_center_visible_counts_with_fixed_slots(self):
        counts = {"active": "9".ljust(6), "closed": "1200".ljust(6)}
        titles = {"active": (3, 0, 6), "closed": (17, 0, 6)}
        self.assertEqual(pty_checks.segmented_faces(titles, counts),
                         {"active": (0, 0, 15), "closed": (15, 0, 15)})
        titles = {"active": (4, 0, 6), "closed": (20, 0, 6)}
        screen = SimpleNamespace(cells=[list("\ue0b6   Active 9    \ue0b4   Closed 1200  \ue0b4")])
        self.assertEqual(pty_checks.segmented_faces(titles, counts, screen=screen),
                         {"active": (0, 0, 17), "closed": (17, 0, 17)})

    def test_segment_fill_checks_caps_and_body_in_their_own_color_channels(self):
        titles = {"a": (1, 0, 1), "b": (4, 0, 1)}
        cells = list("\ue0b6A\ue0b4 B\ue0b4")
        styles = [("blue", "panel", False, 0), ("ink", "blue", True, 0),
                  ("blue", "rail", False, 0), ("ink", "rail", False, 0),
                  ("ink", "rail", False, 0), ("rail", "panel", False, 0)]
        terminal = SimpleNamespace(screen=SimpleNamespace(cells=[cells], styles=[styles]))

        def check():
            pty_checks.check_segmented_selection(terminal, titles, "a", "truecolor")

        check()
        styles[1] = ("ink", "blue", True, 1)
        pty_checks.check_segmented_selection(terminal, titles, "a", "truecolor", focused="a")
        cells[0], styles[0] = "›", ("focus", "panel", False, 0)
        with self.assertRaisesRegex(AssertionError, "lost an end cap"):
            check()
        cells[0], styles[0] = "\ue0b6", ("blue", "panel", False, 0)
        styles[2] = ("blue", "rail", False, 1)
        with self.assertRaisesRegex(AssertionError, "underline only the title"):
            check()
        styles[2] = ("blue", "rail", False, 0)
        for col in (2, 3, 5):
            with self.subTest(column=col):
                old = styles[col]
                styles[col] = ("wrong", "wrong", False, 0)
                with self.assertRaisesRegex(AssertionError, "incomplete segment fill"):
                    check()
                styles[col] = old


class ColorTests(unittest.TestCase):
    def test_queries_resets_and_supported_color_forms(self):
        for raw, profile, options in [
            (b"\x1b]11;?\x07\x1b[m\x1b[0m", "no-color", {}),
            (b"\x1b[38;5;110m", "256", {"require_indexed": True}),
            (b"\x1b[48:5:110m", "ansi256", {"require_indexed": True}),
            (b"\x1b[38;2;1;2;3m", "truecolor", {"require_rgb": True}),
            (b"\x1b[48:2::1:2:3m", "termius", {"require_rgb": True}),
            (b"\x1b[0;0m", "no-color", {"allow_combined_resets": True}),
            (b"\x1b]10;#ffffff\x07", "truecolor", {"check_palette": False}),
        ]:
            with self.subTest(raw=raw, profile=profile):
                pty_checks.check_color_profile(raw, profile, **options)

    def test_missing_required_colors_and_unsupported_styling_fail(self):
        for raw, profile, options in [
            (b"\x1b]11;#000000\x07", "truecolor", {}),
            (b"\x1b[1m", "no-color", {}),
            (b"\x1b[0;0m", "no-color", {}),
            (b"\x1b[38:2::1:2:3m", "256", {}),
            (b"plain text", "truecolor", {"require_rgb": True}),
            (b"plain text", "256", {"require_indexed": True}),
        ]:
            with self.subTest(raw=raw, profile=profile), self.assertRaises(AssertionError):
                pty_checks.check_color_profile(raw, profile, **options)


class LabelTests(unittest.TestCase):
    def test_language_load_merges_catalogs_and_excludes_other_languages(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for name, values in [("en.first.json", {"first": "First"}),
                                 ("en.second.json", {"second": "Second"}),
                                 ("zh-Hans.first.json", {"first": "第一"})]:
                (root / name).write_text(json.dumps(values))
            with patch.object(pty_checks, "LOCALES", root):
                self.assertEqual(pty_checks.load_labels("en"), {"first": "First", "second": "Second"})
                self.assertEqual(pty_checks.load_labels("zh-Hans"), {"first": "第一"})
                self.assertEqual(pty_checks.load_labels("absent"), {})


if __name__ == "__main__":
    unittest.main()
