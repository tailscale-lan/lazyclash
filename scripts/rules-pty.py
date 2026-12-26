#!/usr/bin/env python3
"""Verify Rules in a real controlling PTY using an opt-in memory backend.

No core, network,
managed data or service is used. Optional PNGs redraw captured VT cells and
colors; they are not native terminal-app screenshots.
"""
import argparse
import json
from pathlib import Path
import re
import sys
import time
import uuid

from pty_checks import check_color_profile, load_labels


SIZES = ((160, 45), (120, 32), (84, 24), (80, 24), (60, 20), (48, 16), (47, 16), (40, 16), (160, 45))


def labels(language):
    return load_labels(language)


def wait_until(terminal, predicate, label, timeout=10):
    terminal.wait_until(predicate, label, timeout, interval=0.05, require_complete=True)


def wait_no_matches(terminal, words):
    # Empty-state titles wrap at narrow widths, with each row centered.
    message = words["rules.no_matches"]
    pattern = r"\s+".join(re.escape(word) for word in message.split())
    wait_until(terminal, lambda: re.search(pattern, terminal.screen.text()) is not None,
               "Missing empty search state: " + message)


def position(terminal, label, max_column=None):
    return terminal.screen.require_text(label, last_column=max_column)


def click_cell(terminal, x, y):
    terminal.click(x, y)
    terminal.settle()


def move_cell(terminal, x, y):
    terminal.hover(x, y)
    terminal.settle()


def paste(terminal, value):
    terminal.paste(value)


def search(terminal, value):
    terminal.key(b"/")
    terminal.key(b"\x15")
    paste(terminal, value)
    terminal.key(b"\r")
    terminal.settle()


def toggle(terminal, label):
    terminal.click_text(label)
    terminal.settle()


def rule_count(terminal, expected):
    if expected.isdecimal():
        x, y = position(terminal, ".*")
        row = terminal.screen.cells[y]
        if "│" not in row:
            assert "".join(row[x + 2:]).strip() == expected, "compact rule count lost its toolbar row"
            return x + 2, y
    # The count belongs beside the framed editor's text row, outside its hit
    # region. Use VT cells so Chinese placeholders do not skew coordinates.
    for y, row in enumerate(terminal.screen.cells):
        edges = [x for x, cell in enumerate(row) if cell == "│"]
        if not edges or "".join(row[edges[-1] + 1:]).strip().split(" · ", 1)[0] != expected:
            continue
        edge = edges[-1]
        assert terminal.screen.cells[y - 1][edge] == "╮", "rule count is not aligned with the input text"
        assert terminal.screen.cells[y + 1][edge] == "╯", "rule count is not aligned with the input text"
        assert row[edge + 1:edge + 3] == [" ", " "], "rule count touches the search frame"
        for label in ("Aa", "ab", ".*"):
            x, _ = position(terminal, label)
            assert x + len(label) <= edge, "rule count overlaps a search control"
        screen = terminal.screen.text()
        assert "Matching order" not in screen and "按匹配顺序" not in screen, "standalone rule summary remains"
        return edge + 3, y
    raise AssertionError("Rule count is not beside the search input: " + expected + "\n" + terminal.screen.text())


def fixture_terminal(preview, binary, report, language, profile, count=60):
    environment = {"LAZYCLASH_RULES_PTY_REPORT": str(report), "LAZYCLASH_RULES_PTY_LANGUAGE": language}
    environment["LAZYCLASH_RULES_PTY_COUNT"] = str(count)
    return preview.Terminal.fixture(
        binary, "TestRulesPTYFixture", environment=environment, language=language,
        profile=profile, screen_type=preview.StyledScreen)


def exercise(preview, binary, output, language, profile, args):
    output.mkdir(parents=True)
    words = labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile)
    query_report = Path(str(report) + ".queries")

    def wait_read(count):
        # The previous snapshot stays visible during a reload or page return.
        wait_until(terminal, lambda: query_report.is_file() and query_report.read_text() == str(count),
                   f"Rules backend did not complete read {count}")

    try:
        terminal.wait("Rules preview")
        terminal.key(b"5")
        terminal.wait("private_ip")
        wait_read(1)
        terminal.settle()
        rule_count(terminal, "60")
        preview.capture(terminal, output, "rules-wide", args)
        # A short rule fits beside its target even when a longer neighbor
        # wraps. Verify both layouts using the same expanded search frame.
        for width, height, metadata_offset in ((160, 45, 0), (80, 24, 0), (48, 16, 1)):
            terminal.resize(width, height)
            terminal.settle()
            terminal.wait("private_ip")
            rows = terminal.screen.text().splitlines()
            first_y = position(terminal, "private_ip")[1]
            metadata = rows[first_y]
            assert "RuleSet" in metadata and "全球直连" in metadata, "rule metadata does not follow the responsive row layout"
            for payload, label in (("qichiyu.com", "qichiyu.com"), ("jumpdesktop.com", "Jump Desktop")):
                x, y = position(terminal, label)
                assert y == position(terminal, payload)[1] + (metadata_offset if label != payload else 0), "metadata is detached from its rule"
                click_cell(terminal, x, y)
                screen = terminal.screen.text()
                assert "private_ip" in screen and "Rule details" not in screen and "规则详情" not in screen, "rule click left the list"
                assert "›" not in screen.splitlines()[position(terminal, payload)[1]], "click left a keyboard marker on the rule"
            preview.capture(terminal, output, "row-clicks-%dx%d" % (width, height), args)
        terminal.resize(160, 45)
        terminal.settle()
        footer = terminal.screen.text().splitlines()[-1]
        assert "Ctrl+R" not in footer, "rules footer retained the manual reload hint"
        assert "Enter" not in footer, "complete short rule still advertised an expansion"
        preview.capture(terminal, output, "row-clicks-focus", args)

        # Stay on the rules list beyond its former polling interval. The final
        # exact query count detects any automatic reload during this idle time
        # or while searching, browsing, expanding and resizing below.
        idle_end = time.monotonic() + 6.2
        while time.monotonic() < idle_end:
            terminal.read(0.1)
            assert not terminal.closed, "rules fixture exited while idle"
        terminal.settle()
        preview.capture(terminal, output, "rules-idle-without-polling", args)

        # Navigation owns focus after returning. Remembering a cursor position
        # must not make a read-only rule look enabled or currently in use.
        click_cell(terminal, *position(terminal, words["dashboard.page.connections"], 20))
        terminal.wait_absent("private_ip")
        click_cell(terminal, *position(terminal, words["dashboard.page.rules"], 20))
        terminal.wait("private_ip")
        wait_read(2)
        terminal.settle()
        marker_y = position(terminal, "jumpdesktop.com")[1]
        assert "▌" not in terminal.screen.text(), "return decorated an inactive rule with a selection bar"
        preview.capture(terminal, output, "inactive-rule-after-page-return", args)
        terminal.key(b"\r")  # Enter the list, restoring its yellow focus arrow.
        terminal.settle()
        marker_x, focus_y = position(terminal, "›", max_column=40)
        assert focus_y == marker_y, "content focus did not return to the remembered rule"
        assert terminal.screen.cells[marker_y][marker_x] == "›", "content focus did not return to the remembered rule"
        assert terminal.screen.cells[marker_y + 1][marker_x] == " ", "focus arrow leaked onto the second row"
        preview.capture(terminal, output, "remembered-rule-focused", args)
        target_position = position(terminal, "Jump Desktop")
        before_enter = terminal.screen.text()
        terminal.key(b"\r")
        terminal.settle()
        terminal.wait("jumpdesktop.com")
        terminal.wait("Jump Desktop")
        assert position(terminal, "Jump Desktop") == target_position, "Enter on a complete rule moved its target group"
        assert terminal.screen.text() == before_enter, "Enter changed a rule with no hidden content"
        preview.capture(terminal, output, "complete-rule-enter-unchanged", args)

        search(terminal, "GITHUB")
        terminal.wait("github_domain")
        rule_count(terminal, "1 / 60")
        assert "private_ip" not in terminal.screen.text(), "case-insensitive search kept an unrelated rule"
        assert words["navigation.rules.expand"] in terminal.screen.text().splitlines()[-1], "rule-set count did not advertise full content"
        terminal.key(b"\r")
        terminal.settle()
        terminal.wait("github_domain")
        assert "Aa" in terminal.screen.text(), "inline inspection removed the fixed search controls"
        assert words["navigation.rules.collapse"] in terminal.screen.text().splitlines()[-1], "expanded rule-set count did not advertise collapse"
        terminal.key(b"\x1b")
        terminal.settle()
        terminal.wait("github_domain")
        terminal.settle()
        assert "GITHUB" in terminal.screen.text(), "return discarded the search query"
        assert words["navigation.rules.expand"] in terminal.screen.text().splitlines()[-1], "collapsed rule-set did not restore its full-content hint"
        preview.capture(terminal, output, "filtered-return", args)
        assert words["navigation.rules.open_proxy"] in terminal.screen.text().splitlines()[-1], "focused group link has no keyboard hint"
        terminal.key(b"\x1b[C")
        terminal.wait_selected_proxy("GH-PTY")
        terminal.wait("GitHub")
        terminal.wait_absent("github_domain")
        wait_until(terminal, lambda: "Backspace" in terminal.screen.text().splitlines()[-1],
                   "missing return-to-rule binding")
        terminal.settle()
        preview.capture(terminal, output, "group-opened-with-right", args)
        terminal.key(b"\x7f")
        terminal.wait("github_domain")
        wait_read(3)
        terminal.settle()
        rule_count(terminal, "1 / 60")
        assert any("›" in row and "github_domain" in row for row in terminal.screen.text().splitlines()), "keyboard return lost the filtered rule focus"

        # Case and word options are independent and clear only removes text.
        search(terminal, "CaseSensitive")
        terminal.wait("CaseSensitive.example.invalid")
        terminal.wait("casesensitive.example.invalid")
        rule_count(terminal, "2 / 60")
        move_cell(terminal, *position(terminal, "Aa"))
        terminal.wait(words["tooltip.matchCase"])
        terminal.settle()
        assert terminal.screen.text().count(words["tooltip.matchCase"]) == 1, "duplicate filter help"
        toggle(terminal, "Aa")
        terminal.wait_absent("casesensitive.example.invalid")
        terminal.wait("CaseSensitive.example.invalid")
        rule_count(terminal, "1 / 60")
        preview.capture(terminal, output, "case-sensitive", args)
        toggle(terminal, "Aa")
        search(terminal, "ai")
        terminal.key(b"\x1b[H")  # The current Domain rule can also match its type.
        terminal.settle()
        terminal.wait("private_domain")
        toggle(terminal, "ab")
        terminal.wait("ChatGPT")
        terminal.wait_absent("private_domain")
        preview.capture(terminal, output, "whole-word", args)
        toggle(terminal, "ab")

        search(terminal, "[")
        toggle(terminal, ".*")
        message = words["rules.invalid_regex"]
        for width, height in ((160, 45), (40, 9)):
            terminal.resize(width, height)
            terminal.settle()
            terminal.wait(message)
            count_x, input_y = rule_count(terminal, "0 / 60")
            error_x, error_y = position(terminal, message)
            assert error_y > input_y + 1, "regex error did not move into the list body"
            assert terminal.screen.text().count(message) == 1, "regex error appeared twice"
            if profile != "no-color":
                assert terminal.screen.styles[input_y][count_x - 3][0] == terminal.screen.styles[error_y][error_x][0], "search border does not use the error color"
            terminal.wait(words["empty.rules.clear_search"])
            preview.capture(terminal, output, "invalid-regex-%dx%d" % (width, height), args)
        terminal.resize(160, 45)
        terminal.settle()
        search(terminal, "(github|youtube)_domain")
        terminal.wait("github_domain")
        terminal.wait("youtube_domain")
        terminal.wait_absent(words["rules.invalid_regex"])
        assert "private_ip" not in terminal.screen.text(), "regex search kept an unrelated rule"
        rule_count(terminal, "2 / 60")
        preview.capture(terminal, output, "regex-results", args)
        toggle(terminal, ".*")

        search(terminal, "no-such-rule-pty")
        wait_no_matches(terminal, words)
        rule_count(terminal, "0 / 60")
        assert words["empty.rules.clear_search"] not in terminal.screen.text(), "no-match state has a second clear action"
        preview.capture(terminal, output, "no-matches", args)
        terminal.resize(28, 18)
        terminal.settle()
        wait_no_matches(terminal, words)
        assert words["empty.rules.clear_search"] not in terminal.screen.text(), "narrow no-match state has a second clear action"
        clear_x, clear_y = position(terminal, " x │")
        terminal.key(b"\t")
        wait_until(terminal, lambda: terminal.screen.cells[clear_y][clear_x] == "›", "Tab did not focus the inline clear action")
        preview.capture(terminal, output, "no-matches-28x18", args)
        terminal.key(b"\r\r")  # Clear, then finish editing.
        terminal.settle()
        terminal.wait("private_ip")
        terminal.resize(160, 45)
        terminal.settle()
        rule_count(terminal, "60")

        terminal.resize(28, 18)
        terminal.settle()
        frame = position(terminal, "╮")
        controls_y = position(terminal, ".*")[1]
        for query, expected in (("", "60"), ("private", "2 / 60"), ("", "60")):
            search(terminal, query)
            terminal.wait("private_ip")
            assert position(terminal, "╮") == frame, "changing the query moved the search frame"
            rows = terminal.screen.text().splitlines()
            assert rows[controls_y + 1].strip() == expected, "count did not wrap below the matching controls"
            suffix = "".join(terminal.screen.cells[frame[1] + 1][frame[0] + 1:])
            assert not suffix.strip(), "wrapped count still appears beside the input"
            if query:
                preview.capture(terminal, output, "wrapped-rule-count-28x18", args)

        # Scroll the list while its search options stay at their fixed cells.
        for width, height in SIZES:
            terminal.resize(width, height)
            terminal.hover(0, 0)  # Move away from filter help tooltips.
            terminal.settle()
            search(terminal, "private")
            terminal.wait("private_ip")
            rule_count(terminal, "2 / 60")
            preview.capture(terminal, output, "filtered-count-%dx%d" % (width, height), args)
            search(terminal, "")
            terminal.key(b"\x1b[H")
            terminal.settle()
            terminal.wait("private_ip")
            count_position = rule_count(terminal, "60")
            if width in (40, 47, 48, 80):
                rows = terminal.screen.text().splitlines()
                first = position(terminal, "private_ip")[1]
                if width < 48:
                    assert words["rules.search_compact"] in rows[first - 1], "compact search did not share the control row"
                else:
                    assert "╰" in rows[first - 1], "full search frame disappeared above inline rules"
                assert "RuleSet" in rows[first] and "全球直连" in rows[first], "short rule did not fit on a single line"
                if width == 80:
                    assert "PROXY" in rows[position(terminal, "CaseSensitive.example.invalid")[1]], "17th domain was clipped"
                else:
                    assert position(terminal, "Jump Desktop")[1] == position(terminal, "jumpdesktop.com")[1] + 1, "longer rule lost its destination"
                if width in (47, 48):
                    assert ("ChatGPT" if width == 47 else "YouTube") in rows[-2], "lost short rules at search frame boundary"
            toolbar = {label: position(terminal, label) for label in ("Aa", "ab", ".*")}
            for _ in range(5):
                terminal.mouse_event(65, width - 4, height // 2 - 1)
            terminal.settle()
            terminal.wait_absent("private_ip")
            assert count_position == rule_count(terminal, "60"), "rule count moved with the list"
            assert toolbar == {label: position(terminal, label) for label in toolbar}, "search options moved with the list"
            assert "▌" not in terminal.screen.text(), "scrolled rules retained a selection bar"
            preview.capture(terminal, output, "scrolled-%dx%d" % (width, height), args)
            terminal.key(b"\x1b[H")
            terminal.settle()
            terminal.wait("private_ip")
            preview.capture(terminal, output, "rules-%dx%d" % (width, height), args)

        # A long rule expands its full payload without enabled/hit diagnostics.
        search(terminal, "long-")
        assert words["navigation.rules.expand"] in terminal.screen.text().splitlines()[-1], "truncated long rule did not advertise full content"
        terminal.key(b"\r")
        terminal.wait("example.invalid")
        terminal.wait(words["rules.disabled_suffix"])
        terminal.settle()
        assert "4 / 9" not in terminal.screen.text(), "expanded rule retained hit diagnostics"
        assert "Aa" in terminal.screen.text(), "expanded rule replaced the list toolbar"
        assert words["navigation.rules.collapse"] in terminal.screen.text().splitlines()[-1], "expanded long rule did not advertise collapse"
        preview.capture(terminal, output, "long-disabled-inline", args)
        terminal.key(b"\x1b")
        search(terminal, "")
        terminal.key(b"\x1b[H")
        terminal.settle()
        terminal.key(b"g")
        terminal.wait("private_ip")
        wait_read(4)
        terminal.settle()

        # Hover and click a group name on a filtered, scrolled rule. The
        # arrow still focuses the row when the metadata is below the payload.
        for query, (width, height, metadata_offset) in enumerate(((160, 45, 0), (80, 24, 0), (48, 16, 1)), start=5):
            terminal.resize(width, height)
            move_cell(terminal, 0, 0)
            search(terminal, "rule-")
            terminal.key(b"\x1b[F")
            payload = "rule-39.example.invalid"
            terminal.wait(payload)
            terminal.settle()
            terminal.wait_absent("rule-00.example.invalid")
            source = position(terminal, payload)
            meta_y = source[1] + metadata_offset
            metadata = terminal.screen.cells[meta_y]
            arrow_x = metadata.index("→")
            group_x = metadata.index("默", arrow_x + 1)
            assert re.match(r"默认代理(?:\s|$)", "".join(metadata[group_x:])), "wrong target on the scrolled rule"
            if profile != "no-color":
                assert not terminal.screen.styles[meta_y][group_x][3], "group name is underlined at rest"
                arrow_style = terminal.screen.styles[meta_y][arrow_x]
                move_cell(terminal, group_x + 1, meta_y)
                styles = terminal.screen.styles[meta_y]
                assert styles[group_x][3] and not styles[arrow_x][3], "hover did not underline only the group name"
                assert styles[arrow_x] == arrow_style, "group hover changed the rest of the rule"
                preview.capture(terminal, output, "group-link-hover-%dx%d" % (width, height), args)
                move_cell(terminal, arrow_x, meta_y)
                styles = terminal.screen.styles[meta_y]
                assert not (styles[group_x][3] or styles[arrow_x][3]), "underline remained after moving to the routing arrow"
            click_cell(terminal, arrow_x, meta_y)
            assert "›" not in terminal.screen.cells[source[1]], "clicking the arrow left a keyboard marker"
            click_cell(terminal, group_x + 1, meta_y)  # Second terminal cell of the first Chinese character.
            terminal.wait_selected_proxy("Rule-PTY")
            terminal.wait("默认代理")
            terminal.wait_absent(payload)
            terminal.settle()
            preview.capture(terminal, output, "group-opened-with-click-%dx%d" % (width, height), args)
            return_match = re.search(r"‹ [^\n]*?#\d+", "\n".join(terminal.screen.text().splitlines()[:3]))
            assert return_match, "missing return-to-rule button"
            click_cell(terminal, *position(terminal, return_match.group()))
            terminal.wait(payload)
            wait_read(query)
            terminal.settle()
            assert position(terminal, payload) == source, "return moved the scrolled rule"
            assert terminal.screen.cells[source[1]].count("›") == 1, "return lost focus on the linked rule"
            count_x, count_y = rule_count(terminal, "40 / 60")
            assert "rule-" in "".join(terminal.screen.cells[count_y][:count_x]), "return lost the search query"
            preview.capture(terminal, output, "rule-return-after-click-%dx%d" % (width, height), args)

        search(terminal, "direct")
        click_cell(terminal, *position(terminal, "DIRECT"))
        terminal.key(b"\x1b[C")
        terminal.settle()
        rule_count(terminal, "1 / 60")
        assert words["navigation.rules.open_proxy"] not in terminal.screen.text().splitlines()[-1], "DIRECT advertised a group link"
        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["queries"] == 7, ("expected initial entry, five page returns and manual reload only", calls)
        assert calls["service_changes"] == calls["modes"] == calls["selections"] == 0, calls
        raw = bytes(terminal.raw)
        check_color_profile(raw, profile)
        (output / "pty.raw").write_bytes(raw)
        print("PASS %s/%s: rule counts, event-triggered reads, inline expansion, search, resize, group link hover and return position; %s" %
            (language, profile, json.dumps(calls)), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def visible_rule_numbers(terminal):
    # The 160-column fixture prints the number and type on the same row.
    result = []
    for row in terminal.screen.text().splitlines():
        if not re.search(r"\b(?:RuleSet|DomainSuffix|Domain|Match)\b", row):
            continue
        match = re.search(r"(?:^|\s)(\d+)\s{2,}\S", row)
        if match:
            result.append(int(match.group(1)))
    return result


def background(terminal, point):
    x, y = point
    color = terminal.screen.styles[y][x][1]
    if isinstance(color, str):
        return tuple(int(color[index:index + 2], 16) for index in (1, 3, 5))
    return tuple(color)


def measure_batch(terminal, payload, predicate, label, timeout=60):
    # One write deliberately batches terminal protocol events. This measures
    # local PTY -> app -> VT rendering, not a physical trackpad's event stream.
    start = time.monotonic()
    terminal.send(payload)
    wait_until(terminal, predicate, label, timeout)
    return round((time.monotonic() - start) * 1000, 3)


def exercise_scroll(preview, binary, output, count, args):
    output.mkdir(parents=True)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, "zh-Hans", "truecolor", count)
    metrics = {"rules": count, "size": "160x45", "motion_events": args.event_count + 1,
               "wheel_events_per_direction": args.event_count // 2,
               "measurement": "local PTY event batches through visible VT output; not physical trackpad input"}
    try:
        terminal.wait("Rules preview")
        terminal.key(b"5")
        terminal.wait("private_ip")
        terminal.settle()
        points = [position(terminal, value) for value in ("private_ip", "private_domain", "jumpdesktop.com")]
        hover = (60, 68, 76)
        assert all(background(terminal, point) != hover for point in points), "fixture began with an unexpected rule hover"
        payload = bytearray()
        # Consecutive positions in each row exercise redundant motion, while
        # crossing rows exercises distinct targets. Only the final event uses
        # row three, so observing that hover acknowledges the complete batch.
        for index in range(args.event_count):
            x, y = points[(index // 2) % 2]
            payload.extend(("\x1b[<35;%d;%dM" % (x + 1 + index % 2, y + 1)).encode())
        x, y = points[2]
        payload.extend(("\x1b[<35;%d;%dM" % (x + 1, y + 1)).encode())
        metrics["motion_batch_ms"] = measure_batch(terminal, bytes(payload),
            lambda: background(terminal, points[2]) == hover and all(background(terminal, point) != hover for point in points[:2]),
            "motion batch did not finish at its last rule")
        preview.capture(terminal, output, "motion-final-target", args)

        wheel_count = args.event_count // 2
        toolbar = {label: position(terminal, label) for label in ("Aa", "ab", ".*")}
        initial = visible_rule_numbers(terminal)
        visible_count = len(initial)
        assert initial and initial == list(range(1, visible_count + 1)), "incomplete initial rule window"
        # Each wheel event scrolls three rows. Waiting for a smaller offset
        # could acknowledge an intermediate frame while events are queued.
        expected_down = 1 + 3 * wheel_count
        if count < expected_down + visible_count - 1:
            raise ValueError("--count must leave room for the full wheel batch and visible rules")
        for button, expected, label in ((65, expected_down, "down"), (64, 1, "up")):
            payload = ("\x1b[<%d;150;25M" % button).encode() * wheel_count
            expected_range = list(range(expected, expected + visible_count))
            metrics["wheel_" + label + "_batch_ms"] = measure_batch(terminal, payload,
                lambda: visible_rule_numbers(terminal) == expected_range,
                "wheel %s batch did not reach rule %d" % (label, expected))
            assert toolbar == {key: position(terminal, key) for key in toolbar}, "wheel batch moved the fixed toolbar"
            metrics["wheel_" + label + "_visible_rules"] = visible_rule_numbers(terminal)
            pointer_hover = background(terminal, (149, 24)) == hover
            metrics["wheel_" + label + "_pointer_hover"] = pointer_hover
            if args.require_wheel_hover:
                assert pointer_hover, "wheel did not update hover at its current pointer position"
            preview.capture(terminal, output, "wheel-" + label + "-complete", args)

        # After the final acknowledgement, no queued motion or wheel event may
        # change the list. Poll for longer than a normal terminal refresh cycle.
        stable = terminal.screen.text(), tuple(tuple(row) for row in terminal.screen.styles)
        idle_start = time.monotonic()
        while time.monotonic() - idle_start < 1.2:
            terminal.read(0.03)
            if terminal.screen.synchronized:
                continue
            assert stable == (terminal.screen.text(), tuple(tuple(row) for row in terminal.screen.styles)), "view continued moving after the final input batch"
        metrics["idle_observation_ms"] = round((time.monotonic() - idle_start) * 1000, 3)
        metrics["idle_stable"] = True
        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["rules"] == count, calls
        assert calls["service_changes"] == calls["modes"] == calls["selections"] == 0, calls
        metrics["backend"] = calls
        (output / "timings.json").write_text(json.dumps(metrics, indent=2) + "\n")
        (output / "pty.raw").write_bytes(terminal.raw)
        print("PASS scroll batch: " + json.dumps(metrics), flush=True)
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
    parser.add_argument("--scenario", choices=["main", "scroll"], action="append", help="Default: main. Scroll runs fixed Chinese/TrueColor 160x45 event batches")
    parser.add_argument("--count", type=int, action="append", help="Rule count for scroll scenario; default: 670 and 2000")
    parser.add_argument("--event-count", type=int, default=24, help="Even motion-event count; each wheel batch has half this many events")
    parser.add_argument("--require-wheel-hover", action="store_true", help="Assert that wheel hover follows its current pointer cell (omit for pre-fix baselines)")
    sys.dont_write_bytecode = True
    import pty_driver as preview
    preview.capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite, preview)


def run_suite(args, parser, preview):
    if args.event_count < 2 or args.event_count % 2:
        parser.error("--event-count must be an even integer of at least 2")
    if any(count < 60 for count in args.count or []):
        parser.error("--count must be at least 60")
    preview.configure_fonts(parser, args)
    output = args.output.resolve() / (time.strftime("%Y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:6])
    if "main" in (args.scenario or ("main",)):
        for language in args.lang or ("en", "zh-Hans"):
            for profile in args.profile or ("truecolor",):
                exercise(preview, args.binary, output / language / profile, language, profile, args)
    if "scroll" in (args.scenario or ()):
        for count in args.count or (670, 2000):
            exercise_scroll(preview, args.binary, output / ("scroll-%d" % count), count, args)


if __name__ == "__main__":
    main()
