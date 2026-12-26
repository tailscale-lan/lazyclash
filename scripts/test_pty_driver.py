"""Regression checks for PTY polling semantics and Go fixture startup."""
import json
import os
from pathlib import Path
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

import pty_driver as smoke


class PollingTerminal(smoke.Terminal):
    def __init__(self, frames=()):
        self.screen = SimpleNamespace(synchronized=False, state="text", text=lambda: "current screen")
        self.raw = bytearray()
        self.closed = False
        self.frames = iter(frames)
        self.intervals = []

    def read(self, timeout=0.1):
        self.intervals.append(timeout)
        frame = next(self.frames)
        self.screen.state = frame.get("state", "text")
        self.screen.synchronized = frame.get("synchronized", False)
        self.raw.extend(frame.get("data", b""))
        self.closed = frame.get("closed", False)


class PollingTests(unittest.TestCase):
    def test_complete_wait_skips_partial_and_synchronized_frames(self):
        terminal = PollingTerminal([{"state": "csi"}, {"synchronized": True}, {}])
        checked = []
        terminal.wait_until(lambda: checked.append(True) or True, "ready", interval=0.04)
        self.assertEqual(checked, [True])
        self.assertEqual(terminal.intervals, [0.04] * 3)

    def test_legacy_page_wait_can_accept_partial_parser_state(self):
        terminal = PollingTerminal([{"state": "csi"}])
        terminal.wait_until(lambda: True, "ready", require_complete=False)
        self.assertEqual(terminal.intervals, [0.05])

    def test_text_wait_checks_before_read_and_keeps_after_guard(self):
        terminal = PollingTerminal([{"data": b"new"}, {}])
        terminal.screen.text = lambda: "needle"
        terminal.wait("needle", after=1)
        # wait checks the predicate before the first read, and again only after
        # that read and the closed check, matching its original ordering.
        self.assertEqual(terminal.intervals, [0.1])
        terminal.wait("needle")
        self.assertEqual(terminal.intervals, [0.1])

    def test_wait_reports_closed_child_with_current_screen(self):
        terminal = PollingTerminal([{"closed": True}])
        with self.assertRaisesRegex(AssertionError, "missing\\ncurrent screen"):
            terminal.wait_until(lambda: False, "missing")
        self.assertEqual(terminal.intervals, [0.05])

    def test_absence_wait_rechecks_after_eof(self):
        terminal = PollingTerminal([{"closed": True}])
        terminal.screen.text = lambda: "needle" if not terminal.closed else ""
        terminal.wait_absent("needle")
        self.assertEqual(terminal.intervals, [0.1])

    def test_settle_needs_two_quiet_complete_reads(self):
        terminal = PollingTerminal([{}, {"state": "csi"}, {}, {"data": b"x"}, {}, {}])
        terminal.settle(interval=0.1)
        self.assertEqual(terminal.intervals, [0.1] * 6)

    def test_settle_keeps_timeout_and_diagnostic(self):
        terminal = PollingTerminal([{"synchronized": True}])
        with patch.object(smoke.time, "monotonic", side_effect=[0, 0, 3]):
            with self.assertRaisesRegex(AssertionError, "custom timeout\\ncurrent screen"):
                terminal.settle(timeout=3, description="custom timeout")
        self.assertEqual(terminal.intervals, [0.03])


class ScreenLookupTests(unittest.TestCase):
    def test_literal_matches_keep_visual_order_and_cell_coordinates(self):
        screen = smoke.Screen(20, 3)
        screen.feed("中文 é X\r\nX 中文\r\nX".encode())
        self.assertEqual(list(screen.text_positions("中文")), [(0, 0), (2, 1)])
        self.assertEqual(screen.find_text("X"), (7, 0))
        self.assertEqual(list(screen.text_positions("X", first_row=1, last_row=2)), [(0, 1)])
        self.assertEqual(list(screen.text_positions("中文", last_column=2)), [])
        self.assertEqual(screen.find_text("文", last_column=4), (2, 0))

    def test_required_text_reports_missing_label_and_screen(self):
        screen = smoke.Screen(20, 1)
        screen.feed(b"Update all")
        self.assertIsNone(screen.find_text("Update all", last_column=6))
        with self.assertRaisesRegex(AssertionError, "Missing action\\nUpdate all"):
            screen.require_text("Absent", description="Missing action")

    def test_character_offsets_skip_wide_continuations_and_count_combining_marks(self):
        row = ["中", "", "é", "⚡︎", "", "X"]
        self.assertEqual([smoke.Screen.cell_offset(row, i) for i in (0, 1, 3, 5, 6)],
                         [0, 2, 3, 5, 6])


class InputTests(unittest.TestCase):
    def test_settings_gear_click_uses_the_requested_row(self):
        terminal = PollingTerminal([{}])
        terminal.screen = smoke.Screen(40, 3)
        terminal.screen.feed("Allow LAN ⚙︎  ⓘ    ██░░\r\nHTTP(S) Listener ⚙︎    ░░██".encode())
        terminal.click = Mock()
        terminal.click_settings_gear("HTTP(S) Listener")
        terminal.click.assert_called_once_with(17, 1)

    def test_mouse_and_paste_keep_one_write_and_read_without_settling(self):
        terminal = object.__new__(smoke.Terminal)
        terminal.send, terminal.read, terminal.settle = Mock(), Mock(), Mock()
        cases = [
            (lambda: terminal.click(3, 5), b"\x1b[<0;4;6M\x1b[<0;4;6m"),
            (lambda: terminal.click(3, 5, button=2), b"\x1b[<2;4;6M\x1b[<2;4;6m"),
            (lambda: terminal.hover(0, 0), b"\x1b[<35;1;1M"),
            (lambda: terminal.mouse_event(32, 3, 5, "m"), b"\x1b[<32;4;6m"),
            (lambda: terminal.mouse_event(65, 3, 5, count=3), b"\x1b[<65;4;6M" * 3),
            (lambda: terminal.paste("中文\nX"), "\x1b[200~中文\nX\x1b[201~".encode()),
        ]
        for action, expected in cases:
            with self.subTest(expected=expected):
                terminal.send.reset_mock()
                terminal.read.reset_mock()
                action()
                terminal.send.assert_called_once_with(expected)
                terminal.read.assert_called_once_with(0.08)
                terminal.settle.assert_not_called()


class FixtureTests(unittest.TestCase):
    def test_fixture_sets_real_pty_size_environment_and_arguments(self):
        with tempfile.TemporaryDirectory(prefix="lazyclash-driver-") as directory:
            binary = Path(directory) / "fixture"
            binary.write_text("#!" + sys.executable + "\n" + '''import fcntl, json, os, struct, sys, termios
keys = ('TERM', 'NO_COLOR', 'COLORTERM', 'CLICOLOR', 'CLICOLOR_FORCE',
        'TERM_PROGRAM', 'TMUX', 'TMUX_PANE', 'LC_ALL', 'REPORT', 'SCENARIO')
print(json.dumps({'size': list(struct.unpack('HHHH', fcntl.ioctl(0, termios.TIOCGWINSZ, b'\\0' * 8)))[:2],
                  'env': {key: os.environ.get(key) for key in keys}, 'args': sys.argv[1:]}))
''')
            binary.chmod(0o700)
            inherited = dict.fromkeys(('NO_COLOR', 'COLORTERM', 'CLICOLOR', 'CLICOLOR_FORCE',
                                       'TERM_PROGRAM', 'TMUX', 'TMUX_PANE'), 'inherited')
            for profile, colorterm, no_color in (("truecolor", "truecolor", None),
                                                ("256", "256color", None), ("no-color", None, "1")):
                with self.subTest(profile=profile), patch.dict(os.environ, inherited):
                    terminal = smoke.Terminal.fixture(
                        binary, "TestExampleFixture", environment={"REPORT": "path with ' quotes", "SCENARIO": "retry"},
                        language="zh-Hans", profile=profile, columns=80, rows=24)
                    try:
                        terminal.wait_exit()
                        observed = json.loads(terminal.raw.decode())
                        self.assertEqual(observed['size'], [24, 80])
                        self.assertEqual((terminal.screen.columns, terminal.screen.rows), (80, 24))
                        self.assertEqual(observed['args'], ['-test.run=^TestExampleFixture$', '-test.count=1'])
                        self.assertEqual(observed['env'], dict(TERM="xterm-256color", NO_COLOR=no_color,
                            COLORTERM=colorterm, CLICOLOR=None, CLICOLOR_FORCE=None, TERM_PROGRAM=None,
                            TMUX=None, TMUX_PANE=None, LC_ALL="zh_CN.UTF-8",
                            REPORT="path with ' quotes", SCENARIO="retry"))
                    finally:
                        terminal.cleanup()


if __name__ == "__main__":
    unittest.main()
