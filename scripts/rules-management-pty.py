#!/usr/bin/env python3
"""Exercise rule providers in a real controlling PTY.

The opt-in fixture has isolated memory state and never contacts a core,
managed storage, network or service. Optional PNGs redraw captured VT cells.
"""
import argparse
import importlib.util
import json
from pathlib import Path
import re
import sys
import time
import uuid

from pty_checks import button_text, check_color_profile


sys.dont_write_bytecode = True
SIZES = ((120, 32), (80, 24), (60, 20), (40, 16), (160, 45))


def load_module(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


RULES = load_module("rule_management_helpers", Path(__file__).with_name("rules-pty.py"))


def fixture_terminal(preview, binary, report, language, profile):
    environment = {
        "LAZYCLASH_RULE_MANAGEMENT_PTY_REPORT": str(report),
        "LAZYCLASH_RULE_MANAGEMENT_PTY_LANGUAGE": language,
    }
    return preview.Terminal.fixture(
        binary, "TestRuleManagementPTYFixture", environment=environment, language=language,
        profile=profile, screen_type=preview.StyledScreen)


def label_position(terminal, label, header=False):
    # Match a complete button face, never Update inside Update all. Modal
    # controls may sit in the middle of the screen. The last row is key help
    # and can repeat the action farther right than the button on small screens.
    rows = terminal.screen.cells[:5] if header else terminal.screen.cells[:-1]
    pattern = re.compile(r"(?<![^\s\[])" + re.escape(label) + r"(?=\s|\]|$)")
    positions = []
    for y, row in enumerate(rows):
        for match in pattern.finditer(button_text("".join(row))):
            x = terminal.screen.cell_offset(row, match.start())
            positions.append((x, y))
    if positions:
        return max(positions)
    raise AssertionError("Button missing: " + label + "\n" + terminal.screen.text())


def click_label(terminal, label, header=False):
    RULES.click_cell(terminal, *label_position(terminal, label, header))


def no_matches_clear_position(terminal, message):
    terminal.wait(message)
    cells = terminal.screen.cells
    message_x, message_y = RULES.position(terminal, message)
    dividers = [y for y, row in enumerate(cells) if row[message_x] == "─"]
    top = max(y for y in dividers if y < message_y)
    bottom = min(y for y in dividers if y > message_y)
    left = message_x
    while left > 0 and cells[top][left - 1] == "─":
        left -= 1
    right = message_x + 1
    while right < len(cells[top]) and cells[top][right] == "─":
        right += 1
    body = ["".join(row[left:right]).strip() for row in cells[top + 1:bottom]]
    assert [line for line in body if line] == [message], "provider body has content beyond its no-matches message"
    assert message_y == top + (bottom - top) // 2, "provider no-matches message is not vertically centered"
    search_y = top - 2
    search_row = cells[search_y]
    clear_x = next(x for x in range(left, right - 2) if search_row[x:x + 3] == ["x", " ", "│"])
    return clear_x, search_y


def wheel(terminal, x, y, down=True, count=1):
    code = 65 if down else 64
    terminal.mouse_event(code, x, y, count=count)
    terminal.settle()


def rule_positions(terminal):
    result = {}
    pattern = re.compile(r"source(?:-\d+)?\.example\.invalid")
    for y, row in enumerate(terminal.screen.cells):
        for match in pattern.finditer("".join(row)):
            result[match.group()] = y
    return result


SCROLL_SOURCES = ["scroll-%02d" % i for i in range(15)]


def refresh_position(terminal, name=None):
    # The batch icon is on the modal title row. Row actions share the
    # same glyph, so bind retry to the failed provider's own row.
    if name is None:
        y = next(y for y, row in enumerate(terminal.screen.cells) if "▦" in row and "↻" in row)
    else:
        _, y = RULES.position(terminal, name)
    return terminal.screen.cells[y].index("↻"), y


def click_refresh(terminal, label, name=None):
    point = refresh_position(terminal, name)
    terminal.hover(*point)
    terminal.wait(label)
    RULES.click_cell(terminal, *point)
    terminal.hover(0, 0)


def fixed_controls(terminal, words):
    return refresh_position(terminal), label_position(terminal, words["providers.close"])


def check_filtered_scroll(preview, terminal, output, words, args, total):
    RULES.search(terminal, "scroll-")
    terminal.wait(words["providers.filtered_count"] % (len(SCROLL_SOURCES), total))
    first = SCROLL_SOURCES[0]
    for width, height in SIZES:
        terminal.resize(width, height)
        terminal.settle()
        terminal.key(b"\x1b[H")
        terminal.wait(first)
        terminal.settle()
        fixed = fixed_controls(terminal, words)
        x, y = RULES.position(terminal, first)
        wheel(terminal, x + 1, y + 1, count=8)
        terminal.wait_absent(first)
        assert fixed_controls(terminal, words) == fixed, "panel controls scrolled"
        preview.capture(terminal, output, "providers-scrolled-%dx%d" % (width, height), args)
        terminal.key(b"\x1b[H")
        terminal.wait(first)
        preview.capture(terminal, output, "providers-filtered-%dx%d" % (width, height), args)


def calls(report):
    return json.loads(report.read_text())


def exercise(preview, binary, output, language, profile, args):
    output.mkdir(parents=True)
    words = RULES.labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile)
    try:
        terminal.wait("PTY rule providers")
        terminal.key(b"5")
        terminal.wait("source.example.invalid")
        RULES.search(terminal, "source")
        terminal.key(b"\x1b[F")
        terminal.settle()
        terminal.wait("source-59.example.invalid")
        main_positions = rule_positions(terminal)
        assert "source.example.invalid" not in main_positions, "main-list fixture never scrolled"
        click_label(terminal, words["providers.title.rules"], header=True)
        terminal.wait("remote_rules")
        terminal.wait("local_rules")
        terminal.wait(words["providers.close"])
        assert "inline_rules" not in terminal.screen.text()
        sources = ["remote_rules", "local_rules", *SCROLL_SOURCES]
        preview.capture(terminal, output, "providers-clean", args)

        # A modal owns normal keys, clicks and wheels. Neither navigation nor
        # service shortcuts may reach the dimmed main page behind it.
        controls = fixed_controls(terminal, words)
        terminal.key(b"123r?")
        terminal.settle()
        nav_x, nav_y = RULES.position(terminal, words["dashboard.page.profiles"], max_column=20)
        RULES.click_cell(terminal, nav_x, nav_y)
        wheel(terminal, 24, 20, count=6)
        terminal.wait("remote_rules")
        assert fixed_controls(terminal, words) == controls, "background input displaced modal controls"
        terminal.key(b"/")
        terminal.key(b"q123")
        terminal.settle()
        terminal.wait(words["providers.no_matches.rules"])
        terminal.key(b"\x1b")  # Finish input, retaining the modal.
        terminal.settle()
        terminal.wait(words["providers.close"])
        clear = no_matches_clear_position(terminal, words["providers.no_matches.rules"])
        preview.capture(terminal, output, "providers-no-matches-160x45", args)
        RULES.click_cell(terminal, *clear)
        terminal.wait("remote_rules")
        terminal.wait_absent(words["providers.no_matches.rules"])
        terminal.key(b"\x1b")  # Clearing returns to the search editor.
        terminal.settle()
        terminal.wait("remote_rules")

        # A long external-provider fixture verifies independent body scrolling. The
        # title/actions and footer stay fixed while body rows leave the screen.
        first_x, first_y = RULES.position(terminal, "remote_rules")
        wheel(terminal, first_x + 2, first_y + 1, count=8)
        terminal.wait_absent("remote_rules")
        assert fixed_controls(terminal, words) == controls, "modal title or footer scrolled with providers"
        preview.capture(terminal, output, "providers-scrolled", args)
        terminal.key(b"\x1b[H")
        terminal.settle()
        # Home selects the first source in the backend's observed order.
        terminal.key(b"u")
        RULES.wait_until(terminal, lambda: report.exists() and calls(report)["provider_updates"] == ["remote_rules"], "single HTTP provider update did not finish")
        terminal.wait(words["providers.entries.rules"] % "21")
        click_refresh(terminal, words["providers.update_all"])
        expected = ["remote_rules", *sources]
        RULES.wait_until(terminal, lambda: len(calls(report)["provider_attempts"]) == len(expected),
                         "Update all did not attempt its external providers")
        failure = words["providers.failed"] % "fixture local source read failed"
        terminal.wait(failure)
        terminal.settle()
        partial = calls(report)
        assert sorted(partial["provider_attempts"]) == sorted(expected), partial
        assert sorted(partial["provider_updates"] + ["local_rules"]) == sorted(expected), partial
        assert partial["provider_failures"] == ["local_rules"], partial
        preview.capture(terminal, output, "providers-partial-failure", args)
        click_refresh(terminal, words["providers.retry"], "local_rules")
        RULES.wait_until(terminal, lambda: len(calls(report)["provider_attempts"]) == len(expected) + 1,
                         "failed File source did not retry independently")
        terminal.wait_absent(failure)
        terminal.settle()
        assert calls(report)["provider_attempts"][-1] == "local_rules"
        assert sorted(calls(report)["provider_updates"]) == sorted(expected), calls(report)
        preview.capture(terminal, output, "providers-updated", args)
        terminal.key(b"/")
        RULES.paste(terminal, "remote_rules")
        terminal.wait(words["providers.filtered_count"] % (1, len(sources)))
        terminal.key(b"\x1b[Z")  # Shift+Tab moves from search to the matching batch.
        terminal.wait(words["providers.update_matches"])
        preview.capture(terminal, output, "providers-matching-only", args)
        terminal.key(b"\r")
        RULES.wait_until(terminal, lambda: len(calls(report)["provider_updates"]) == len(expected) + 1,
                         "filtered update did not finish")
        assert calls(report)["provider_attempts"][len(expected) + 1:] == ["remote_rules"], "filtered update touched a hidden source"
        RULES.search(terminal, "inline")
        terminal.wait(words["providers.no_matches.rules"])
        terminal.wait(words["providers.filtered_count"] % (0, len(sources)))
        # A just-completed update can still name its source in a toast.
        no_matches_clear_position(terminal, words["providers.no_matches.rules"])
        assert "inline_rules" not in terminal.screen.text()
        RULES.click_cell(terminal, *refresh_position(terminal))
        terminal.key(b"u")
        terminal.settle()
        assert len(calls(report)["provider_attempts"]) == len(expected) + 2, "hidden sources were updated"
        check_filtered_scroll(preview, terminal, output, words, args, len(sources))
        click_label(terminal, words["providers.close"])
        terminal.wait("source-59.example.invalid")
        assert rule_positions(terminal) == main_positions, "closing modal lost the main rule-list position"
        assert any(re.search(r"(?:^|\s)source\s+" + r"x" + r"(?:\s|$)", row) for row in terminal.screen.text().splitlines()), "closing modal lost the main rule search"
        preview.capture(terminal, output, "main-rules-restored", args)
        terminal.key(b"\r")  # Focus returns to the original header button.
        terminal.wait(SCROLL_SOURCES[0])
        terminal.wait(words["providers.filtered_count"] % (len(SCROLL_SOURCES), len(sources)))
        terminal.key(b"q")
        terminal.wait_absent(SCROLL_SOURCES[0])
        terminal.settle()
        terminal.wait("source-59.example.invalid")
        assert rule_positions(terminal) == main_positions, "q-close lost the main rule-list position"
        terminal.exit()
        result = calls(report)
        assert result["service_changes"] == result["modes"] == result["selections"] == 0, result
        raw = bytes(terminal.raw)
        check_color_profile(raw, profile)
        (output / "pty.raw").write_bytes(raw)
        summary = result
        print("PASS %s/%s: modal input ownership, independent scrolling, partial failure/retry, main-list restoration and five sizes; %s" %
            (language, profile, json.dumps(summary)), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, help="Use an existing TUI test binary (default: build a temporary one)")
    parser.add_argument("--lang", choices=["en", "zh-Hans"], action="append")
    parser.add_argument("--profile", choices=["truecolor", "256", "no-color"], action="append")
    import pty_driver as preview
    preview.capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite, preview)


def run_suite(args, parser, preview):
    preview.configure_fonts(parser, args)
    output = args.output.resolve() / (time.strftime("%Y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:6])
    for language in args.lang or ("en", "zh-Hans"):
        for profile in args.profile or ("truecolor",):
            exercise(preview, args.binary, output / language / profile, language, profile, args)


if __name__ == "__main__":
    main()
