#!/usr/bin/env python3
"""Verify the Logs page in a real controlling PTY with synthetic live events.

No managed data, core, network or service is used. PNGs redraw captured VT cells
and colors; they are not native terminal-app screenshots.
"""
import argparse
import json
from pathlib import Path
import re
import sys
import time
import uuid

from tui_layout import select_option, select_trigger

from pty_checks import button_text, check_color_profile, load_labels


SIZES = ((160, 45), (120, 32), (80, 24), (60, 20), (40, 16), (160, 45))


def labels(language):
    words = load_labels(language)
    words["logs.latest"] += " ↓"
    return words


def wait_until(terminal, predicate, label, timeout=10):
    terminal.wait_until(predicate, label, timeout, interval=0.04, require_complete=True)


def observe(terminal, seconds):
    end = time.monotonic() + seconds
    while time.monotonic() < end:
        terminal.read(0.04)
    terminal.settle()


def calls(report):
    return json.loads(report.read_text()) if report.exists() else {}


def position(terminal, label):
    return terminal.screen.require_text(label)


def event_numbers(terminal):
    return [int(value) for value in re.findall(r"event-(\d+)", terminal.screen.text())]


def assert_log_controls(terminal, words):
    header = "\n".join(terminal.screen.text().splitlines()[:3])
    assert words["header.reconnect"] not in header and "↻" not in header, "Logs exposed a reconnect button"
    assert words["header.live"] not in header, "Logs repeated its normal live status"


def assert_log_toolbar(terminal, words, total=None):
    trigger = select_trigger(terminal, words["logs.level_all"])
    level_x, level_y = position(terminal, trigger)
    scope = "".join(terminal.screen.cells[level_y])
    recent = re.escape(words["logs.recent_count"]).replace("%s", r"(\d+)")
    match = re.search(recent, scope)
    assert match and 0 <= int(match.group(1)) <= 200, "missing retained count next to controls: " + scope
    if total is not None:
        assert int(match.group(1)) == total, "wrong retained log count: " + scope
    if terminal.screen.columns == 40:
        x, y = position(terminal, words["navigation.logs.search"])
        assert level_y == y and level_x < x and "│" not in scope, "compact search should share the level row"
        return x, y, level_x, level_y
    x, y = position(terminal, words["logs.placeholder"][:5])
    row = terminal.screen.cells[y]
    left = max(i for i, cell in enumerate(row[:x + 1]) if cell == "│")
    right = next(i for i in range(x, len(row)) if row[i] == "│")
    assert left + 2 == x, "log search lost its text inset"
    if level_y == y:
        assert level_x < left and re.search(recent, "".join(row[right + 1:])), "expected level, search, retained count"
    else:
        assert level_y < y - 1, "stacked level and count must precede the complete search frame"
    return left, right, y, level_x, level_y


def assert_log_toolbar_tab_order(terminal, words):
    # Level precedes the editor at every terminal width.
    terminal.key(b"/")
    terminal.key(b"\x1b[Z")
    terminal.key(b"\r")
    select_option(terminal, words["logs.level_all"], checked=True)
    # A single Tab cancels the pending level and continues to the editor.
    terminal.key(b"\x1b[B")
    terminal.key(b"\t")
    terminal.wait_absent("✓")
    select_trigger(terminal, words["logs.level_all"])
    terminal.key(b"\r")
    terminal.paste("tabok")
    terminal.wait("tabok")
    terminal.key(b"\r")
    search(terminal, "")


def assert_no_log_summary(terminal):
    text = terminal.screen.text()
    assert "Mihomo logs" not in text and "Mihomo 日志" not in text, "Logs retained its permanent summary row"
    assert not re.search(r"(?:Local|本地) \d\d:\d\d:\d\d", text), "Logs retained its observed-time hint"


def choose_level(terminal, words, index, mouse=False):
    terminal.key(b"l")
    terminal.wait("✓")
    if mouse:
        target = words[("logs.level_all", "logs.level_info", "logs.level_warn", "logs.level_error")[index]]
        terminal.click_text(select_option(terminal, target))
    else:
        terminal.key(b"\x1b[H")
        for _ in range(index):
            terminal.key(b"\x1b[B")
        terminal.key(b"\r")
    terminal.wait_absent("✓")
    terminal.settle()


def assert_stream(terminal, report, streams, canceled=0, failures=0):
    current = calls(report)
    assert current["streams"] == streams and current["canceled"] == canceled and current["failures"] == failures, current
    assert not re.search(r"\bGAP\b", terminal.screen.text()), "stream lifecycle leaked a synthetic GAP log entry"


def assert_continuing(terminal, report, seconds=0.8):
    before = calls(report)
    observe(terminal, seconds)
    after = calls(report)
    assert after["emitted"] > before["emitted"], "background collection stopped"
    assert_stream(terminal, report, before["streams"], before["canceled"], before["failures"])


def wait_long_payload(terminal):
    terminal.settle()
    terminal.wait("event-057")
    left, _ = position(terminal, "event-057")
    wait_until(terminal, lambda: "LONG-MESSAGE-END" in "".join(
        "".join(row[left:]).strip() for row in terminal.screen.cells), "word wrap lost the end of the payload")


def search(terminal, value):
    terminal.key(b"/")
    terminal.key(b"\x05")
    terminal.key(b"\x15")
    terminal.paste(value)
    terminal.key(b"\r")
    terminal.settle()


def wait_log_action(terminal, label):
    # Short Pause/暂停 labels must not match Paused/已暂停 in the status text.
    pattern = re.compile(r"(?<!\w)" + re.escape(label) + r"(?!\w)")
    wait_until(terminal, lambda: pattern.search(terminal.screen.text()) is not None,
               "log action missing: " + label)


def wait_log_footer(terminal, words, status_key, min_unread=0):
    status = words[status_key]
    label = re.escape(words["logs.latest"])
    latest = re.compile(r"\s+(?:›\s*)?(?:\[\s*" + label + r"\s*\]|" + label + r")$")
    unread = re.compile(re.escape(words["logs.new_count"]).replace("%d", r"(\d+)"))

    def matches():
        # Exclude the sidebar and shortcut legend.
        row = button_text("".join(terminal.screen.cells[-2])).strip()
        start = row.find(status[:5])
        if start < 0:
            return False
        row = row[start:]
        button = latest.search(row)
        if status_key not in ("logs.browsing", "logs.display_paused"):
            return button is None and row == status
        if button is None or not row.startswith(status):
            return False
        count = unread.search(row[:button.start()])
        return int(count.group(1) if count else 0) >= min_unread

    wait_until(terminal, matches, "unexpected log status or Latest button: " + status_key)


def assert_no_connection_notice_in_list(terminal, words):
    body = "\n".join("".join(row) for row in terminal.screen.cells[3:-2])
    for text in (words["logs.reconnecting"], words["logs.recovered"]):
        assert text not in body, "connection notice appeared in the log list: " + text


def fixture_terminal(preview, binary, report, language, profile):
    environment = {"LAZYCLASH_LOGS_PTY_REPORT": str(report), "LAZYCLASH_LOGS_PTY_LANGUAGE": language}
    return preview.Terminal.fixture(
        binary, "TestLogsPTYFixture", environment=environment, language=language,
        profile=profile, screen_type=preview.StyledScreen)


def exercise(preview, binary, output, language, profile, args):
    output.mkdir(parents=True)
    words = labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile)
    try:
        terminal.wait("Logs preview")
        wait_until(terminal, lambda: calls(report).get("emitted", 0) >= 60, "session did not collect logs before opening Logs")
        assert_continuing(terminal, report)
        preview.capture(terminal, output, "collecting-from-overview", args)
        terminal.key(b"6")
        terminal.wait("event-059")
        terminal.settle()
        assert_log_controls(terminal, words)
        wait_log_footer(terminal, words, "logs.capturing")
        assert_no_log_summary(terminal)
        for label in ("Aa", "ab", ".*"):
            position(terminal, label)
        assert_log_toolbar(terminal, words)
        preview.capture(terminal, output, "logs-wide", args)
        terminal.click_text(select_trigger(terminal, words["logs.level_all"]))
        select_option(terminal, words["logs.level_all"], checked=True)
        assert_continuing(terminal, report)
        terminal.key(b"q123")
        select_option(terminal, words["logs.level_all"], checked=True)
        preview.capture(terminal, output, "level-menu-capturing", args)
        terminal.key(b"\x1b")
        terminal.wait_absent("✓")
        rows = terminal.screen.text().splitlines()
        _, message_y = position(terminal, "event-059")
        assert re.search(r"\d\d:\d\d:\d\d.*ERROR.*event-059", rows[message_y]), "metadata and message are not on the same row"

        # Reading history freezes the viewport while the same stream continues.
        terminal.key(b"\x1b[H")
        terminal.wait("event-000")
        terminal.settle()
        retained = event_numbers(terminal)
        before = calls(report)
        observe(terminal, 1.2)
        after = calls(report)
        assert event_numbers(terminal) == retained, "new events pulled the browsing viewport to the tail"
        assert after["emitted"] > before["emitted"] and after["streams"] == 1 and after["canceled"] == 0, after
        wait_log_footer(terminal, words, "logs.browsing", min_unread=1)
        preview.capture(terminal, output, "browsing-live-stream", args)
        terminal.click_text(words["logs.latest"])
        wait_log_footer(terminal, words, "logs.capturing")
        assert max(event_numbers(terminal)) > max(retained), "clicking Latest did not leave the historical entries"

        # Navigation, a read-only busy refresh, hidden hints and a canceled form keep
        # the session's collector alive instead of replacing its HTTP request.
        terminal.key(b"1")
        terminal.settle()
        before = calls(report)
        terminal.key(b"g")
        wait_until(terminal, lambda: calls(report).get("snapshots", 0) > before["snapshots"], "Overview refresh did not run")
        assert_continuing(terminal, report)
        assert_stream(terminal, report, 1)
        terminal.key(b"6")
        terminal.key(b"\x1b[F")
        terminal.settle()
        terminal.key(b"\x14")
        terminal.wait_absent(words["dashboard.footer.quit"])
        terminal.wait(words["logs.capturing"])
        assert_continuing(terminal, report)
        preview.capture(terminal, output, "hints-hidden-continuing-stream", args)
        terminal.key(b"\x14")
        terminal.wait(words["dashboard.footer.quit"])
        terminal.settle()
        terminal.key(b"n")
        terminal.wait(words["wizard.network.title"])
        assert_continuing(terminal, report)
        preview.capture(terminal, output, "form-continuing-stream", args)
        terminal.key(b"\x1b")
        wait_until(terminal, lambda: words["wizard.network.title"] not in terminal.screen.text(), "network form did not close")
        terminal.settle()
        assert_stream(terminal, report, 1)

        # Filters operate on retained events without reconnecting or pausing.
        terminal.key(b"/")
        terminal.key(b"\x05")
        terminal.key(b"\x15")
        terminal.key(b"?q1234567-no-such-log")
        terminal.key(b"\r")
        terminal.settle()
        terminal.wait(words["logs.no_matches"])
        assert calls(report)["streams"] == 1 and calls(report)["canceled"] == 0, calls(report)
        preview.capture(terminal, output, "no-matches-input-isolation", args)
        search(terminal, "case-needle")
        terminal.wait("event-054")
        terminal.wait("Case-Needle")
        assert "ERROR-MARKER" not in terminal.screen.text(), "search retained unrelated messages"
        assert re.search(r"1 / \d+\s*$", terminal.screen.text(), re.M), "search lost its matched / total count"
        preview.capture(terminal, output, "case-insensitive-search", args)
        # Match controls share Rules' editor and remain local to the live cache.
        terminal.click_text("Aa")
        terminal.wait(words["logs.no_matches"])
        search(terminal, "Case-Needle")
        terminal.wait("event-054")
        terminal.key(b"/")
        terminal.key(b"\t\t")  # From the populated query, pass Clear to reach Aa.
        terminal.key(b" ")
        search(terminal, "Need")
        terminal.wait("event-054")
        terminal.click_text("ab")
        terminal.wait(words["logs.no_matches"])
        search(terminal, "Needle")
        terminal.wait("event-054")
        preview.capture(terminal, output, "whole-word-search", args)
        terminal.click_text("ab")
        search(terminal, "Case-[N]eedle")
        terminal.wait(words["logs.no_matches"])
        terminal.click_text(".*")
        terminal.wait("event-054")
        search(terminal, "[")
        terminal.wait(words["logs.invalid_regex"])
        preview.capture(terminal, output, "invalid-regex-search", args)
        search(terminal, "Case-[N]eedle")
        terminal.wait("event-054")
        assert words["logs.invalid_regex"] not in terminal.screen.text(), "valid expression kept its error"
        preview.capture(terminal, output, "corrected-regex-search", args)
        terminal.click_text(".*")
        search(terminal, "case-needle")
        terminal.wait("event-054")
        assert_continuing(terminal, report)
        search(terminal, "")
        terminal.key(b"\x1b[F")
        terminal.settle()
        for index, (expected, absent) in enumerate((("INFO-MARKER", ("WARNING-MARKER", "ERROR-MARKER")),
                                 ("WARNING-MARKER", ("INFO-MARKER", "ERROR-MARKER")),
                                 ("ERROR-MARKER", ("INFO-MARKER", "WARNING-MARKER"))), 1):
            choose_level(terminal, words, index, mouse=index == 2)
            terminal.wait(expected)
            terminal.settle()
            assert all(value not in terminal.screen.text() for value in absent), "level filter retained an unrelated level"
            assert re.search(r"\d+ / \d+\s*$", terminal.screen.text(), re.M), "level filter lost its matched / total count"
            preview.capture(terminal, output, "filter-" + expected.lower(), args)
        choose_level(terminal, words, 0)
        assert_log_toolbar(terminal, words)
        terminal.settle()

        # Long payloads wrap by default. The shortcut clips them to one row
        # and restores the full text while keeping the same filtered entry.
        search(terminal, "long-message-end")
        terminal.resize(80, 24)
        wait_long_payload(terminal)
        rows = terminal.screen.text().splitlines()
        _, message_y = position(terminal, "event-057")
        assert re.search(r"\d\d:\d\d:\d\d.*INFO.*event-057", rows[message_y]), "wrapped metadata is not inline with its message"
        preview.capture(terminal, output, "default-wrapped-long-message", args)
        terminal.key(b"v")
        wait_until(terminal, lambda: re.search(r"event-057[^\n]*…", terminal.screen.text()), "v did not clip the long log to one line")
        terminal.wait_absent("中文长日志")
        preview.capture(terminal, output, "single-line-long-message", args)
        terminal.key(b"v")
        wait_long_payload(terminal)
        terminal.resize(160, 45)
        search(terminal, "")

        # The four available rows should all be selectable, with no scrolling.
        terminal.resize(40, 9)
        terminal.settle()
        terminal.key(b"l")
        for level in ("all", "info", "warn", "error"):
            select_option(terminal, words["logs.level_" + level], checked=level == "all")
        preview.capture(terminal, output, "level-menu-40x9", args)
        terminal.key(b"\x1b")
        terminal.wait_absent("✓")

        # Both the fixed search and level controls stay in place during wheel
        # scrolling, including narrow terminals and restoring the original size.
        for width, height in SIZES:
            terminal.resize(width, height)
            terminal.hover(0, 0)
            terminal.settle()
            terminal.key(b"\x1b[H")
            terminal.wait("event-000")
            terminal.settle()
            assert_log_controls(terminal, words)
            placeholder = words["navigation.logs.search"] if width == 40 else words["logs.placeholder"]
            # A narrow input shows only the beginning of the placeholder.
            toolbar = position(terminal, placeholder[:min(5, len(placeholder))])
            option_geometry = assert_log_toolbar(terminal, words)
            old = event_numbers(terminal)
            for _ in range(5):
                terminal.mouse_event(65, width - 4, height // 2 - 1)
            terminal.settle()
            assert old != event_numbers(terminal), "wheel did not scroll the log viewport"
            assert toolbar == position(terminal, placeholder[:min(5, len(placeholder))]), "search field moved with the list"
            assert option_geometry == assert_log_toolbar(terminal, words), "scrolling moved the log toolbar"
            assert_no_log_summary(terminal)
            wait_log_footer(terminal, words, "logs.browsing", min_unread=1)
            preview.capture(terminal, output, "scrolled-%dx%d" % (width, height), args)
            terminal.key(b"l")
            select_option(terminal, words["logs.level_all"], checked=True)
            preview.capture(terminal, output, "level-menu-%dx%d" % (width, height), args)
            terminal.key(b"\x1b")
            terminal.wait_absent("✓")
            assert option_geometry == assert_log_toolbar(terminal, words), "menu moved the toolbar"
            assert_log_toolbar_tab_order(terminal, words)
            # A wrapped entry may end on a continuation without event-.
            # Click a viewport cell to restore list focus before following.
            terminal.click(width - 4, height - 4)
            terminal.key(b"\x1b[F")
            terminal.settle()
            wait_log_footer(terminal, words, "logs.capturing")
            preview.capture(terminal, output, "following-%dx%d" % (width, height), args)
            if width == 40:
                terminal.key(b"f")
                wait_log_footer(terminal, words, "logs.display_paused", min_unread=1)
                preview.capture(terminal, output, "paused-40x16", args)
                terminal.click_text(words["logs.latest"])
                wait_log_footer(terminal, words, "logs.capturing")
        assert calls(report)["streams"] == 1 and calls(report)["canceled"] == 0, calls(report)

        # Pause freezes the visible snapshot, while a large incoming burst
        # still enters the bounded cache. Resume reveals only the newest 200.
        terminal.key(b"f")
        wait_log_action(terminal, words["logs.resume_display"])
        terminal.settle()
        assert_log_controls(terminal, words)
        frozen = event_numbers(terminal)
        assert frozen, "pause lost the visible snapshot"
        (output / "burst-events").touch()
        wait_until(terminal, lambda: calls(report).get("burst_events") == 230, "paused view stopped the background burst")
        assert_continuing(terminal, report)
        assert event_numbers(terminal) == frozen, "paused display changed after cache eviction"
        assert_stream(terminal, report, 1)
        wait_log_footer(terminal, words, "logs.display_paused", min_unread=200)
        preview.capture(terminal, output, "display-paused-cache-continues", args)
        search(terminal, "event-%03d" % max(frozen))
        wait_log_footer(terminal, words, "logs.display_paused", min_unread=200)
        terminal.hover(*position(terminal, words["logs.clear"]))
        terminal.wait(words["logs.clear_hint"])
        preview.capture(terminal, output, "paused-filter-clear-scope", args)
        terminal.hover(0, 0)
        search(terminal, "")
        wait_log_footer(terminal, words, "logs.display_paused", min_unread=200)
        terminal.key(b" ")
        wait_log_action(terminal, words["logs.pause_display"])
        wait_until(terminal, lambda: event_numbers(terminal) and max(event_numbers(terminal)) > max(frozen) + 200, "Space did not resume the latest cached entries")
        wait_log_footer(terminal, words, "logs.capturing")
        assert_no_log_summary(terminal)
        assert_log_toolbar(terminal, words, total=200)
        terminal.key(b"\x1b[H")
        terminal.settle()
        assert min(event_numbers(terminal)) > max(frozen), "resumed cache retained evicted old entries"
        preview.capture(terminal, output, "resumed-cache-limit", args)
        terminal.key(b"\x1b[F")
        terminal.settle()
        terminal.click_text(words["logs.pause_display"])
        wait_log_action(terminal, words["logs.resume_display"])
        frozen = event_numbers(terminal)
        assert_continuing(terminal, report)
        assert event_numbers(terminal) == frozen, "Pause button failed to freeze display"
        terminal.key(b"\x1b[F")
        wait_log_action(terminal, words["logs.pause_display"])
        wait_log_footer(terminal, words, "logs.capturing")
        assert_stream(terminal, report, 1)
        preview.capture(terminal, output, "end-resumes-without-reconnect", args)

        # Clear affects the local buffer. The owned request must stay connected.
        before = calls(report)
        terminal.key(b"\x0c")
        wait_until(terminal, lambda: calls(report).get("emitted", 0) > before["emitted"], "clear stopped incoming events")
        terminal.settle()
        after = calls(report)
        assert_stream(terminal, report, 1)
        assert "event-000" not in terminal.screen.text(), "clear retained old entries"
        assert all(value >= before["emitted"] for value in event_numbers(terminal)), "clear retained old event IDs"
        assert_log_controls(terminal, words)
        preview.capture(terminal, output, "clear-continuing-stream", args)
        terminal.key(b"\x12")
        wait_until(terminal, lambda: calls(report).get("streams") == 2, "Ctrl+R did not replace the log request")
        next_event = calls(report)["emitted"]
        wait_until(terminal, lambda: any(index >= next_event for index in event_numbers(terminal)),
                   "replacement log stream did not render a new event")
        wait_log_footer(terminal, words, "logs.capturing")
        assert_no_connection_notice_in_list(terminal, words)
        assert_continuing(terminal, report)
        assert_stream(terminal, report, 2, 1)
        assert_log_controls(terminal, words)
        preview.capture(terminal, output, "manual-reconnect-once", args)

        # A single real backend error must recover without pressing Ctrl+R, and the
        # interruption belongs to status rather than an invented log record.
        (output / "break-stream").touch()
        wait_until(terminal, lambda: calls(report).get("failures") == 1, "fixture did not interrupt the active request")
        wait_log_footer(terminal, words, "logs.reconnecting")
        assert_no_connection_notice_in_list(terminal, words)
        preview.capture(terminal, output, "interrupted-retrying-status", args)
        wait_until(terminal, lambda: calls(report).get("streams") == 3, "interrupted stream did not reconnect automatically")
        wait_log_footer(terminal, words, "logs.recovered")
        assert_no_connection_notice_in_list(terminal, words)
        preview.capture(terminal, output, "automatic-recovery-status", args)
        assert_continuing(terminal, report)
        assert_stream(terminal, report, 3, 1, 1)
        assert_log_controls(terminal, words)
        wait_log_footer(terminal, words, "logs.capturing")
        assert_no_connection_notice_in_list(terminal, words)
        assert words["logs.recovered"] not in terminal.screen.text(), "restored notice did not expire"
        assert "synthetic log stream interrupted" not in terminal.screen.text(), "stale transport error survived recovery"
        preview.capture(terminal, output, "automatic-recovery-no-gap-entry", args)
        search(terminal, "GAP")
        terminal.wait(words["logs.no_matches"])
        preview.capture(terminal, output, "no-synthetic-gap-record", args)
        search(terminal, "")
        terminal.exit()
        final = calls(report)
        assert final["streams"] == 3 and final["canceled"] == 2 and final["failures"] == 1 and final["burst_events"] == 230, final
        assert final["service_changes"] == final["modes"] == final["selections"] == 0, final
        raw = bytes(terminal.raw)
        check_color_profile(raw, profile)
        (output / "pty.raw").write_bytes(raw)
        print("PASS %s/%s: default word wrap and v toggle, recent and matched counts alongside controls, shared level dropdown, local case/whole-word/regex search, session capture across navigation/hidden hints/form, frozen display with 200-entry live cache, fixed toolbar at five sizes, clear/manual reconnect/automatic recovery without GAP entries; %s" %
              (language, profile, json.dumps(final)), flush=True)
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
    sys.dont_write_bytecode = True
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
