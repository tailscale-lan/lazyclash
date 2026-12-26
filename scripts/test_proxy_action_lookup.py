"""Regression checks for locating proxy page controls in a terminal."""
from pathlib import Path
import runpy
from types import SimpleNamespace
import unittest

from pty_driver import Screen


class ProxyActionLookupTests(unittest.TestCase):
    def test_wide_group_progress_excludes_member_sort_labels(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        screen = Screen(115, 4)
        terminal = SimpleNamespace(screen=screen, settle=lambda: None)
        screen.feed("  PROXY   台北 A-Z  23 ms    Selector   Cancel 2/7   ⌖   ≡   7  ⌄".encode())
        self.assertTrue(helpers["group_progress"](terminal, helpers["labels"]("en"), "PROXY", 7))
        for label in ("ms", "A-Z"):
            self.assertFalse(helpers["group_has_action"](terminal, "PROXY", label))

    def test_wide_group_name_skips_another_groups_selected_member(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        screen = Screen(115, 4)
        terminal = SimpleNamespace(screen=screen)
        screen.feed("  PROXY   AUTO    Selector   ⚡︎   ⌖   ≡   7  ⌄\r\n  AUTO    HK 02   URLTest    ⚡︎   ⌖   ≡   4  ⌄".encode())
        self.assertEqual(helpers["group_header"](terminal, "AUTO")[:2], (2, 1))

    def test_group_disclosure_stops_before_the_scrollbar(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        for rail in ("│", "┃", "↑", "↓", "↕"):
            with self.subTest(rail=rail):
                screen = Screen(40, 4)
                screen.feed(f"  工作│组  台北  7  ⌄    {rail} \r\n  NODE  1  ⌄  text".encode())
                terminal = SimpleNamespace(screen=screen)
                self.assertEqual(helpers["group_disclosure"](terminal, "工作│组"), "⌄")
                self.assertIsNone(helpers["group_disclosure"](terminal, "NODE"))

    def test_rule_mode_marker_precedes_title_padding(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        words = helpers["labels"]("en")
        for marker in ("*", "+"):
            with self.subTest(marker=marker):
                screen = Screen(40, 4)
                screen.feed(f"{marker} Rule   Global  Direct ".encode())
                terminal = SimpleNamespace(screen=screen, wait_until=lambda ready, *args, **kwargs: self.assertTrue(ready()))
                self.assertEqual(helpers["proxy_mode_faces"](terminal, words), [(0, 0, 8), (8, 0, 8), (16, 0, 8)])
                helpers["wait_mode"](terminal, words, "rule")

    def test_member_heading_distinguishes_current_path_from_group(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        screen = Screen(40, 4)
        terminal = SimpleNamespace(screen=screen, settle=lambda: None)
        screen.feed("› ← PROXY  AUTO → HK 02      8    \r\n    Selector   ⚡︎   ⌖   ≡".encode())
        self.assertEqual(helpers["group_disclosure"](terminal, "PROXY"), "←")
        self.assertIsNone(helpers["group_disclosure"](terminal, "AUTO"))
        self.assertIsNone(helpers["group_disclosure"](terminal, "HK 02"))
        self.assertEqual(helpers["group_action_position"](terminal, "PROXY", "⌖"),
                         (screen.cells[1].index("⌖"), 1))

    def test_action_position_ignores_group_and_node_text(self):
        helpers = runpy.run_path(str(Path(__file__).with_name("proxies-pty.py")))
        for width in (40, 80, 115, 160):
            with self.subTest(width=width):
                screen = Screen(width, 4)
                terminal = SimpleNamespace(screen=screen, settle=lambda: None)
                # Both names include text that also appears on sort buttons.
                if width < 115:
                    screen.feed("  A-Z  台北 Amsterdam ms  7  ⌄\r\n  Selector   ⚡︎   ⌖   ≡".encode())
                    action_y = 1
                else:
                    screen.feed("  A-Z   台北 Amsterdam ms    Selector   ⚡︎   ⌖   ≡   7  ⌄".encode())
                    action_y = 0
                for label in ("ms", "A-Z"):
                    self.assertFalse(helpers["group_has_action"](terminal, "A-Z", label))
                for label in ("⌖", "≡"):
                    self.assertEqual(helpers["group_action_position"](terminal, "A-Z", label),
                                     (screen.cells[action_y].index(label), action_y))
