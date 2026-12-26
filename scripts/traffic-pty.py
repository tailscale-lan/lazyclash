#!/usr/bin/env python3
"""Verify the real traffic chart through an isolated controlling PTY.

The opt-in fixture observes traffic at wall-clock times. The waiting scenario keeps the
first frame pending. PNGs redraw captured VT cells.
"""
import argparse
import json
from pathlib import Path
import re
import sys
import time
import uuid

from tui_layout import sidebar_visible

from pty_checks import check_color_profile, load_labels


SIZES = ((160, 49), (160, 47), (160, 46), (125, 32), (120, 32), (94, 32), (93, 32),
         (80, 24), (60, 20), (40, 16), (40, 15), (40, 14), (120, 14), (120, 15), (160, 45))
RATE_KEYS = ("dashboard.overview.upload", "dashboard.overview.download")
TOTAL_KEYS = ("dashboard.overview.totalUpload", "dashboard.overview.totalDownload")
RESOURCE_KEYS = ("dashboard.field.connections", "dashboard.field.coreMemory")


def labels(language):
    return load_labels(language)


def wait_until(terminal, predicate, description, timeout=15):
    terminal.wait_until(predicate, description, timeout, interval=0.05, require_complete=True)


def progress(report):
    try:
        return json.loads(Path(str(report) + ".progress").read_text())
    except (FileNotFoundError, json.JSONDecodeError):
        return {}


def fixture_terminal(preview, binary, report, language, profile, scenario):
    environment = {"LAZYCLASH_TRAFFIC_PTY_REPORT": str(report),
                   "LAZYCLASH_TRAFFIC_PTY_LANGUAGE": language,
                   "LAZYCLASH_TRAFFIC_PTY_SCENARIO": scenario}
    return preview.Terminal.fixture(
        binary, "TestTrafficPTYFixture", environment=environment, language=language,
        profile=profile, screen_type=preview.StyledScreen)


def return_navigation(terminal, words):
    terminal.settle()
    wide = sidebar_visible(terminal.screen.columns, terminal.screen.rows)
    prefix = words["navigation.sidebar" if wide else "navigation.menu"].split(" · ")[0]
    if terminal.screen.text().splitlines()[-1].lstrip().startswith(prefix):
        return
    terminal.key(b"\x1b")
    wait_until(terminal, lambda: terminal.screen.text().splitlines()[-1].lstrip().startswith(prefix),
               "Esc did not restore navigation focus", timeout=6)


def show_traffic(terminal, words):
    # End focuses the full-width traffic card at the bottom of the overview.
    return_navigation(terminal, words)
    terminal.key(b"\t")
    terminal.settle()
    terminal.key(b"\x1b[F")
    terminal.settle()
    # End scrolls the overview until the whole monitor is visible.
    terminal.wait(words["dashboard.traffic.title"])


def braille_cells(terminal):
    result = []
    for y, row in enumerate(terminal.screen.cells):
        for x, value in enumerate(row):
            if value and 0x2800 < ord(value[0]) <= 0x28ff:
                result.append((x, y, value, terminal.screen.styles[y][x][0]))
    return result


def rgb(value):
    if isinstance(value, str):
        return tuple(int(value[index:index + 2], 16) for index in (1, 3, 5))
    return tuple(value)


def locate(screen, label):
    for y, row in enumerate(screen.cells):
        for x, char in enumerate(row):
            if char == label[0] and "".join(row[x:]).startswith(label):
                return x, y
    raise AssertionError("missing label: " + label + "\n" + screen.text())


def value_pattern(key, scenario):
    if scenario == "waiting":
        return "—"
    if key in RATE_KEYS:
        return "0 B/s" if scenario == "zero" else r"[\d.]+ (?:[KMGTPE]i)?B/s"
    if key == "dashboard.field.connections":
        return r"\d+"
    return r"[\d.]+ (?:[KMGTPE]i)?B"


def stacked_readings(screen, geometry, columns):
    keys = RATE_KEYS + TOTAL_KEYS + RESOURCE_KEYS
    if columns == 3:
        keys = RATE_KEYS + RESOURCE_KEYS[:1] + TOTAL_KEYS + RESOURCE_KEYS[1:]
    first = geometry["visible_edge_rows"][-1] - 2 * (len(keys) // columns)
    start, width = geometry["left"] + 2, geometry["width"] - 4
    for i, key in enumerate(keys):
        row, col = divmod(i, columns)
        left = start + col * width // columns
        right = start + (col + 1) * width // columns
        y = first + 2 * row
        label, value = ("".join(screen.cells[line][left:right]).strip() for line in (y, y + 1))
        yield key, y, label, value


def assert_inline_readings(screen, geometry, words, scenario, axis_y):
    compact = screen.columns == 40
    positions = []
    for key in RATE_KEYS + TOTAL_KEYS + RESOURCE_KEYS:
        label = words[key][0] if compact and key in RATE_KEYS else words[key]
        x, y = locate(screen, label)
        assert geometry["left"] < x < geometry["right"] and y in geometry["visible_edge_rows"], key
        assert y > axis_y, f"{key} must be below the time axis"
        line = "".join(screen.cells[y][x:geometry["right"]])
        pattern = re.escape(label) + " +" + value_pattern(key, scenario) + r"(?=\s|$)"
        assert re.match(pattern, line), (key, line)
        positions.append((x, y))
    assert positions[0][1] == positions[1][1], positions
    if compact:
        assert len({y for _, y in positions}) == 5, positions
    else:
        assert positions[0][1] == positions[4][1], positions
        for top, bottom in ((0, 2), (1, 3), (4, 5)):
            x, y = positions[top]
            assert positions[bottom] == (x, y + 1), positions


def assert_plot(terminal, words, language, profile, scenario, colors=True):
    geometry = assert_fullwidth(terminal)
    cells = braille_cells(terminal)
    assert cells, "plot omitted its Braille reference grid"
    text = terminal.screen.text()
    rows = text.splitlines()
    plot_top = min(cell[1] for cell in cells)
    plot_bottom = max(cell[1] for cell in cells)
    screen = terminal.screen
    now_label = words["dashboard.overview.trafficNow"]
    _, axis_y = locate(screen, now_label)
    axis = "".join(screen.cells[axis_y][:geometry["right"] - 1])
    assert axis.endswith(now_label) and axis_y == plot_bottom + 1, "chart lost its right-aligned time axis"
    # The plot spans the card except for the two-cell inset and the rate axis.
    inset = geometry["left"] + 2
    axis_width = 12 if geometry["width"] - 4 >= 72 else 10
    assert locate(screen, "-60s") == (inset + axis_width, axis_y), "chart lost its full content width"
    assert words["dashboard.overview.historyWindow"] in text
    if screen.columns == 40 or (screen.columns, screen.rows) == (120, 14):
        assert_inline_readings(screen, geometry, words, scenario, axis_y)
    else:
        columns = 2 if screen.columns == 60 and language == "en" else 3
        for key, y, label, value in stacked_readings(screen, geometry, columns):
            assert y > axis_y and label == words[key], (key, y, label)
            assert re.fullmatch(value_pattern(key, scenario), value), (key, value)
    for state, key in (("waiting", "dashboard.overview.trafficWaiting"), ("zero", "dashboard.overview.trafficIdle")):
        present = words[key] in "\n".join(rows[plot_top:plot_bottom + 1])
        assert present == (scenario == state), "unexpected plot status for " + scenario + ": " + words[key]
    # The midpoint falls two dots lower in the middle cell of odd-height plots.
    height = axis_y - plot_top
    grid = {plot_top: "⠉", plot_top + height // 2: "⠤" if height % 2 else "⠉", plot_bottom: "⣀"}
    if height == 2:
        grid[plot_bottom] = "⣉"  # The middle and bottom ticks share the last cell.
    if scenario in ("zero", "waiting"):
        assert all(grid.get(y) == glyph for _, y, glyph, _ in cells), "zero samples drew a data curve"
        if profile != "no-color":
            assert all(max(rgb(cell[3])) < 128 for cell in cells), "zero samples drew bright data-colored dots"
    elif profile == "no-color" or not colors:
        assert any(grid.get(y) != glyph for _, y, glyph, _ in cells), "reference grid was mistaken for data history"
    elif colors:
        hues = [rgb(cell[3]) for cell in cells]
        assert any(r > 190 and r >= g > b and g >= 110 for r, g, b in hues), "upload curve lost its orange dots"
        assert any(b > 190 and r < 180 and b > r + 40 and g > 120 for r, g, b in hues), "download curve lost its blue dots"
    return geometry


def assert_fullwidth(terminal):
    width, height = terminal.screen.columns, terminal.screen.rows
    wide = sidebar_visible(width, height)
    left, card_width = (22, width - 25) if wide else (2, width - 4)
    right = left + card_width - 1
    edges = {"┌": "┐", "│": "│", "└": "┘"}
    rows = [y for y, row in enumerate(terminal.screen.cells)
            if row[left] in edges and row[right] == edges[row[left]]]
    assert rows and terminal.screen.cells[rows[0]][left] == "┌" and terminal.screen.cells[rows[-1]][left] == "└", \
        "complete traffic card should fit on screen:\n" + terminal.screen.text()
    return {"left": left, "right": right, "width": card_width, "visible_edge_rows": rows}


def check_profile(preview, terminal, profile):
    raw = bytes(terminal.raw)
    check_color_profile(raw, profile)


def check_overview_scroll(terminal, words):
    # At 160×45 the full card extends two rows past the bottom of the overview.
    title = words["dashboard.traffic.title"]
    terminal.wait(title)
    terminal.settle()
    x, top = locate(terminal.screen, title)
    for wheel in (True, False):
        if wheel:
            terminal.mouse_event(65, x, top)
        else:
            terminal.key(b"\x1b[6~")  # PgDn
        terminal.settle()
        assert locate(terminal.screen, title) == (x, top - 2), "overview did not scroll two rows"
        terminal.wait("16.0 MiB")
        _, bottom = locate(terminal.screen, words[RESOURCE_KEYS[1]])
        assert "16.0 MiB" in "".join(terminal.screen.cells[bottom + 1]), "last value did not scroll into view"
        if wheel:
            terminal.mouse_event(64, x, top)
        else:
            terminal.key(b"\x1b[5~")  # PgUp
        terminal.settle()
        assert locate(terminal.screen, title) == (x, top), "overview did not scroll back"


def exercise(preview, binary, output, language, profile, scenario, args):
    output.mkdir(parents=True)
    words = labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile, scenario)
    try:
        terminal.wait("subscription.example")
        if scenario == "steady":
            check_overview_scroll(terminal, words)
        show_traffic(terminal, words)
        if scenario == "gap":
            # The backend publishes progress before Bubble Tea draws that sample.
            # The chart remains visible throughout the gap, so check the values too.
            frame = assert_fullwidth(terminal)

            def displayed(phase):
                if progress(report).get("phase") != phase:
                    return False
                state = "waiting" if phase == "gap" else scenario
                return all(label == words[key] and re.fullmatch(value_pattern(key, state), value)
                           for key, _, label, value in stacked_readings(terminal.screen, frame, 3)
                           if key in RATE_KEYS + TOTAL_KEYS)

            wait_until(terminal, lambda: displayed("gap"), "missing samples did not clear the live readings")
            preview.capture(terminal, output, "traffic-missing-samples", args)
            wait_until(terminal, lambda: displayed("recovered"), "traffic readings did not recover after missing samples")
        elif scenario == "waiting":
            terminal.wait(words["dashboard.overview.trafficWaiting"])
        else:
            wait_until(terminal, lambda: progress(report).get("runtime_queries", 0) >= args.samples,
                       "fixture did not collect enough real-time traffic samples", timeout=max(20, args.samples * 2))
        wait_until(terminal, lambda: bool(braille_cells(terminal)), "Braille traffic history was not visible")
        geometry = {"initial": assert_plot(terminal, words, language, profile, scenario)}
        preview.capture(terminal, output, "traffic-wide-focus", args)
        return_navigation(terminal, words)
        assert not any(value in terminal.screen.text() for value in "┌┐└┘"), "traffic outline persisted after returning to navigation"
        preview.capture(terminal, output, "traffic-wide", args)
        if scenario == "restart":
            wait_until(terminal, lambda: progress(report).get("phase") == "restarted", "fixture did not observe its replacement process")
            show_traffic(terminal, words)
            wait_until(terminal, lambda: bool(braille_cells(terminal)) and "MiB/s" not in terminal.screen.text(),
                       "restarted process retained the previous traffic peak")
            preview.capture(terminal, output, "traffic-after-restart", args)
        for width, height in SIZES:
            terminal.resize(width, height)
            terminal.settle()
            show_traffic(terminal, words)
            wait_until(terminal, lambda: bool(braille_cells(terminal)), "resize hid all collected traffic history")
            geometry["%dx%d" % (width, height)] = assert_plot(terminal, words, language, profile, scenario, colors=width >= 60)
            preview.capture(terminal, output, "traffic-focus-%dx%d" % (width, height), args)
            return_navigation(terminal, words)
            assert not any(value in terminal.screen.text() for value in "┌┐└┘"), "card outline persisted after focus changed"
            preview.capture(terminal, output, "traffic-%dx%d" % (width, height), args)
            footer = terminal.screen.text().splitlines()[-1]
            if width == 40:
                # The compact footer prioritizes opening the menu and entering
                # the card controls over global commands.
                menu, _, controls, *_ = words["navigation.menu"].split(" · ")
                assert menu in footer and controls in footer, "Missing compact navigation hints: " + footer
            else:
                assert words["dashboard.footer.quit"] in footer, "Quit hint left the footer"
        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["service_changes"] == calls["modes"] == calls["selections"] == calls["tun_changes"] == 0, calls
        if scenario == "waiting":
            assert calls["runtime_queries"] == 0, calls
        else:
            assert calls["runtime_queries"] >= args.samples, calls
        if scenario == "gap":
            assert calls["missing_samples"] == 3, calls
        if scenario == "restart":
            assert calls["pid"] == 4243, calls
        if scenario == "zero":
            assert calls["missing_samples"] == 0, calls
        check_profile(preview, terminal, profile)
        (output / "geometry.json").write_text(json.dumps(geometry, indent=2) + "\n")
        (output / "pty.raw").write_bytes(terminal.raw)
        print("PASS %s/%s/%s: actual-time Braille history, responsive monitor, resize and restore; %s" %
              (language, profile, scenario, json.dumps(calls)), flush=True)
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
    parser.add_argument("--scenario", choices=["steady", "gap", "restart", "zero", "waiting"], action="append")
    parser.add_argument("--samples", type=int, default=5, help="Minimum actual one-second observations before the first capture")
    sys.dont_write_bytecode = True
    import pty_driver as preview
    preview.capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite, preview)


def run_suite(args, parser, preview):
    if args.samples < 3:
        parser.error("--samples must be at least 3")
    preview.configure_fonts(parser, args)
    output = args.output.resolve() / (time.strftime("%Y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:6])
    for language in args.lang or ("en", "zh-Hans"):
        for profile in args.profile or ("truecolor", "256", "no-color"):
            for scenario in args.scenario or ("steady",):
                exercise(preview, args.binary, output / language / profile / scenario, language, profile, scenario, args)


if __name__ == "__main__":
    main()
