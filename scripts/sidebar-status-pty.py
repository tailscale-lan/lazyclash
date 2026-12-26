#!/usr/bin/env python3
"""Verify global core status through a real controlling PTY.

Uses the Overview and Logs in-memory test fixtures. No managed data, core, network or system service is touched. Optional
PNGs redraw actual PTY cells and colors, not a native terminal screenshot.
"""
import argparse
import importlib.util
import json
from pathlib import Path
import re
import sys
import time
import uuid

from tui_layout import sidebar_visible


SIZES = ((160, 45), (120, 32), (120, 30), (120, 29), (120, 28), (120, 27),
         (120, 26), (120, 25), (120, 18), (120, 14), (120, 13), (120, 12),
         (120, 11), (120, 10), (120, 9), (114, 24), (80, 24), (40, 16), (160, 45))
PAGES = ("overview", "proxies", "profiles", "connections", "rules", "logs", "settings")


def module(name, filename):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(filename))
    result = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(result)
    return result


def status_positions(terminal, label):
    return list(terminal.screen.text_positions(label))


CLOCK = re.compile(r"[0-9]{2,}:[0-5][0-9]:[0-5][0-9]")


def assert_status(terminal, words, state="running", drawer=False):
    width, height = terminal.screen.columns, terminal.screen.rows
    header_y = 1 if height >= 24 else 0
    symbol = {"running": "●", "stopped": "○", "unknown": "!"}[state]
    label = symbol + " " + words["dashboard.status." + state]
    cells = terminal.screen.cells
    header = "".join(cells[header_y])
    sidebar_rows = ["".join(row[:20]) for row in cells]
    if sidebar_visible(width, height):
        matches = [y for y, row in enumerate(sidebar_rows) if row.strip() == label]
        assert len(matches) == 1, "missing or repeated sidebar state: " + repr(matches)
        y = matches[0]
        assert height - 3 <= y <= height - 2, "core state is outside the fixed sidebar footer"
        row = cells[y][:20]
        left = next(x for x, cell in enumerate(row) if cell != " ")
        right = next(x for x, cell in enumerate(reversed(row)) if cell != " ")
        assert abs(left - right) <= 1, "sidebar state is not centered"
        assert label not in header, "wide page title repeated global state"
        assert not any(CLOCK.fullmatch(row.strip()) for row in sidebar_rows), "sidebar repeated uptime"

        rates = [row for row in sidebar_rows if row.strip().startswith(("↑ ", "↓ "))]
        if state == "running" and height >= 12:
            gap = 0 if height in (12, 13, 28, 29) else 1
            assert len(rates) == 2 and rates == sidebar_rows[y-gap-2:y-gap], repr(sidebar_rows)
            if gap:
                assert not sidebar_rows[y-1].strip(), "missing space above the service status"
            for row, arrow in zip(rates, "↑↓"):
                assert row[:5] == "  " + arrow + "  " and row[11:13] == row[18:] == "  ", repr(row)
                number, unit = row[5:11].lstrip(), row[13:18].rstrip()
                assert (number == "—" and not unit) or (re.fullmatch(r"[0-9.]+", number)
                        and re.fullmatch(r"(?:[KMGTPE]i)?B/s", unit)), repr(row)
        else:
            assert not rates, "short terminals and inactive cores only need the status"
    else:
        y = None
        assert label in header and not CLOCK.search(header), "compact header must show only core state"
        if drawer:
            assert not any(row.strip() == label or CLOCK.fullmatch(row.strip())
                           for row in sidebar_rows[header_y + 1:]), "navigation drawer repeated core information"
    assert len(cells) == height
    assert all(len(row) == width for row in cells)
    return y


def assert_title(terminal, words, page):
    header_y = 1 if terminal.screen.rows >= 24 else 0
    assert words["dashboard.page." + page] in "".join(terminal.screen.cells[header_y]), \
        "page navigation did not preserve its header"


def exercise_overview(preview, overview, binary, output, language, profile, args):
    output.mkdir(parents=True)
    words = overview.labels(language)
    report = output / "calls.json"
    terminal = overview.fixture_terminal(preview, binary, report, language, profile, "running")
    try:
        terminal.wait("日常订阅 · 工作与生活.yaml")
        terminal.wait_until(lambda: any(" ".join("".join(row[:20]).split()) == "↓ 2.2 MiB/s"
                                        for row in terminal.screen.cells),
                            "Sidebar did not receive the first traffic sample")
        baseline = None
        for number, page in enumerate(PAGES, 1):
            overview.return_navigation(terminal, words)
            terminal.key(str(number).encode())
            terminal.settle()
            assert_title(terminal, words, page)
            status_y = assert_status(terminal, words)
            if baseline is None:
                baseline = status_y
            assert status_y == baseline, "changing pages moved the sidebar core status"
            for offset, speed in ((-3, "12.0 KiB/s"), (-2, "2.2 MiB/s")):
                row = "".join(terminal.screen.cells[status_y + offset][:20])
                assert " ".join(row[5:18].split()) == speed, f"{page} missing the live rate: {row!r}"
            preview.capture(terminal, output, "page-" + page, args)

        # A stationary pointer on another page should see a live clock without
        # introducing another service control or changing keyboard focus.
        prefix = words["dashboard.core.uptime"].split("%s")[0]
        clock = re.compile(re.escape(prefix) + CLOCK.pattern)
        terminal.hover(9, status_y)
        terminal.wait_until(lambda: clock.search(terminal.screen.text()), "Missing sidebar uptime")
        initial = clock.search(terminal.screen.text()).group()
        terminal.wait_until(lambda: (match := clock.search(terminal.screen.text())) and match.group() != initial,
                            "Sidebar uptime did not advance during hover")
        for offset, arrow in ((-3, "↑"), (-2, "↓")):
            assert terminal.screen.cells[status_y + offset][2] == arrow, "Uptime tooltip covered a traffic rate"
        preview.capture(terminal, output, "uptime-hover", args)
        terminal.hover(0, status_y)
        terminal.wait_absent(prefix)
        assert_status(terminal, words)

        overview.return_navigation(terminal, words)
        terminal.key(b"6")
        for index, (width, height) in enumerate(SIZES):
            terminal.resize(width, height)
            terminal.settle()
            assert_title(terminal, words, "logs")
            assert_status(terminal, words)
            preview.capture(terminal, output, "%02d-logs-%dx%d" % (index, width, height), args)
            if (width, height) == (120, 9):
                overview.return_navigation(terminal, words)
                terminal.key(b"\x1b[F")
                terminal.settle()
                assert_title(terminal, words, "settings")
                assert any(x < 20 for x, _ in status_positions(terminal, words["dashboard.page.settings"])), \
                    "short sidebar could not reveal its last navigation destination"
                assert_status(terminal, words)
                preview.capture(terminal, output, "short-sidebar-last-page", args)
                terminal.key(b"\x1b[H")
                terminal.settle()
                assert_title(terminal, words, "overview")
                terminal.key(b"6")
            if (width, height) == (80, 24):
                terminal.click_text(words["dashboard.menu"])
                terminal.settle()
                assert_status(terminal, words, drawer=True)
                preview.capture(terminal, output, "compact-drawer", args)
                terminal.click_text(words["dashboard.page.settings"])
                terminal.settle()
                assert_title(terminal, words, "settings")
                assert_status(terminal, words)
                overview.return_navigation(terminal, words)
                terminal.key(b"6")

        terminal.key(b"\x14")  # Status must survive hidden key hints.
        terminal.settle()
        assert_status(terminal, words)
        assert words["dashboard.footer.quit"] not in terminal.screen.text().splitlines()[-1], \
            "Ctrl+T did not hide key hints"
        preview.capture(terminal, output, "hints-hidden", args)
        terminal.resize(80, 24)
        terminal.settle()
        assert_status(terminal, words)
        preview.capture(terminal, output, "compact-hints-hidden", args)
        terminal.key(b"\x14")
        terminal.exit()
        calls = json.loads(report.read_text())
        assert all(calls[key] == 0 for key in ("service_changes", "modes", "selections", "tun_changes", "settings_writes")), calls
        overview.check_profile(preview, terminal, profile)
        (output / "pty.raw").write_bytes(terminal.raw)
        print("PASS %s/%s: seven pages, %d resizes, short navigation, compact drawer, hidden hints; %s" %
              (language, profile, len(SIZES), json.dumps(calls)), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def exercise_logs(preview, overview, logs, binary, output, language, profile, args):
    output.mkdir(parents=True)
    words = logs.labels(language)
    report = output / "calls.json"
    terminal = logs.fixture_terminal(preview, binary, report, language, profile)
    try:
        terminal.wait("Logs preview")
        terminal.key(b"6")
        terminal.wait(words["logs.capturing"])
        for width, height in ((160, 45), (80, 24)):
            terminal.settle()  # Finish the live log frame at its original size.
            terminal.resize(width, height)
            terminal.settle()
            assert_status(terminal, words)
            terminal.wait(words["logs.capturing"])
            preview.capture(terminal, output, "live-%dx%d" % (width, height), args)
            terminal.click_text(words["logs.pause_display"])
            terminal.wait(words["logs.resume_display"])
            terminal.wait(words["logs.display_paused"])
            assert words["header.paused"] not in "".join(terminal.screen.cells[1]), "header repeated pause status"
            assert_status(terminal, words)
            preview.capture(terminal, output, "paused-%dx%d" % (width, height), args)
            terminal.click_text(words["logs.resume_display"])
            terminal.wait(words["logs.capturing"])
        terminal.exit()
        calls = json.loads(report.read_text())
        assert all(calls[key] == 0 for key in ("service_changes", "modes", "selections")), calls
        overview.check_profile(preview, terminal, profile)
        (output / "pty.raw").write_bytes(terminal.raw)
        print("PASS %s/%s: Logs Live/Paused are independent of global core status; %s" %
              (language, profile, json.dumps(calls)), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def exercise_inactive(preview, overview, binary, output, language, profile, args):
    words = overview.labels(language)
    for scenario, state in (("stopped", "stopped"), ("unavailable", "unknown")):
        directory = output / scenario
        directory.mkdir(parents=True)
        terminal = overview.fixture_terminal(preview, binary, directory / "calls.json", language, profile, scenario)
        try:
            terminal.wait("日常订阅 · 工作与生活.yaml")
            terminal.settle()
            assert_status(terminal, words, state=state)
            preview.capture(terminal, directory, "wide", args)
            terminal.resize(80, 24)
            terminal.settle()
            assert_status(terminal, words, state=state)
            preview.capture(terminal, directory, "compact", args)
            terminal.exit()
        finally:
            terminal.cleanup()
    print("PASS %s/%s: stopped and unknown states with no rates" % (language, profile), flush=True)


def main():
    sys.dont_write_bytecode = True
    import pty_driver as preview
    overview = module("sidebar_status_overview", "overview-pty.py")
    logs = module("sidebar_status_logs", "logs-pty.py")
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, help="Use an existing TUI test binary (default: build a temporary one)")
    parser.add_argument("--lang", choices=["en", "zh-Hans"], action="append")
    parser.add_argument("--profile", choices=["truecolor", "no-color"], action="append")
    preview.capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite, logs, overview, preview)


def run_suite(args, parser, logs, overview, preview):
    preview.configure_fonts(parser, args)
    output = args.output.resolve() / (time.strftime("%Y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:6])
    for language in args.lang or ("en", "zh-Hans"):
        for profile in args.profile or ("truecolor", "no-color"):
            exercise_overview(preview, overview, args.binary, output / language / profile / "navigation", language, profile, args)
            exercise_logs(preview, overview, logs, args.binary, output / language / profile / "logs", language, profile, args)
            exercise_inactive(preview, overview, args.binary, output / language / profile, language, profile, args)


if __name__ == "__main__":
    main()
