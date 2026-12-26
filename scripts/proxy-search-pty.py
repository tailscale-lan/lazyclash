#!/usr/bin/env python3
"""Exercise proxy search, current-node entry and compact layouts in a real PTY.

Uses the existing in-memory proxy fixture; no core, service or network changes.
"""
import argparse
import importlib.util
import json
from pathlib import Path
import re
import sys


def load(name, filename):
    spec = importlib.util.spec_from_file_location(name, Path(__file__).with_name(filename))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def visible_groups(terminal, proxy):
    groups = []
    for name in ("PROXY", "AUTO", "ChatGPT", "YouTube", "Hong Kong", "Japan", "BALANCE", "EMPTY", "CHAIN", "GLOBAL"):
        try:
            _, y, _, _ = proxy.group_header(terminal, name)
            groups.append((y, name))
        except AssertionError:
            continue
    return [name for _, name in sorted(groups)]


def view_context(terminal, proxy, words):
    _, _, _, header_bottom = proxy.proxy_header_positions(terminal, words)
    left = 22 if proxy.sidebar_visible(terminal.screen.columns, terminal.screen.rows) else 2
    # Retain row positions, group disclosure state and the focus marker. Ignore
    # header hover and context-sensitive footer text when comparing restoration.
    return ["".join(row[left:]).rstrip()
            for row in terminal.screen.cells[header_bottom + 1:-1]]


def search_placeholder(terminal, words, group):
    full = words["proxies.search_group_placeholder" if group else "proxies.search_placeholder"]
    return words["proxies.search_short"] if words["proxies.search_short"] in terminal.screen.text() else full


def open_search(terminal, proxy, words, method, *, group=None):
    placeholder = search_placeholder(terminal, words, group)
    assert placeholder not in terminal.screen.text(), "search was already open"
    if method == "slash":
        terminal.key(b"/")
    else:
        hint = words["navigation.proxies.searchKey"]
        row = terminal.screen.cells[-1]
        text_offset = "".join(row).find(hint)
        assert text_offset >= 0, "missing footer search hint: " + "".join(row)
        # Click the label itself so both the slash and its description must
        # belong to the same shortcut. Translate the text offset to PTY cells.
        x = terminal.screen.cell_offset(row, text_offset + len(hint) - 1)
        proxy.click_cell(terminal, x, terminal.screen.rows - 1)
    scope = words["proxies.search_in_group"] % group if group else words["proxies.search_all"]
    terminal.wait(scope)
    terminal.settle()
    placeholder = search_placeholder(terminal, words, group)
    x, y = proxy.control_position(terminal, placeholder)
    cells = terminal.screen.cells
    field_left = x - 2
    assert cells[y][field_left] == "│", "search text is outside its field"
    field_right = cells[y].index("│", x)
    assert scope in "".join(cells[y][field_right + 1:]), "search scope must follow the field"
    for offset, corner in ((-1, "╭"), (1, "╰")):
        assert (cells[y + offset][field_left] == corner) == (terminal.screen.rows > 24), (
            "unexpected search frame height at %dx%d" % (terminal.screen.columns, terminal.screen.rows))


def paste_query(terminal, value):
    terminal.paste(value)
    terminal.wait(value)
    terminal.settle()


def escape_restores(terminal, proxy, words, before, query):
    terminal.key(b"\x1b")
    terminal.wait_absent(words["proxies.search_placeholder"])
    terminal.wait_absent(words["proxies.search_group_placeholder"])
    proxy.wait_until(terminal, lambda: view_context(terminal, proxy, words) == before,
                     "Esc did not restore the original scroll, focus and expansions after %r" % query)


def assert_no_matches(terminal, proxy, words, query, *, group=None):
    title = words["proxies.search_no_members_match" if group else "proxies.search_no_match"]
    terminal.wait(title)
    query_x, search_y = proxy.control_position(terminal, query)
    rows = terminal.screen.cells
    columns, height = terminal.screen.columns, terminal.screen.rows
    sidebar = proxy.sidebar_visible(columns, height)
    left, right = (22, columns - 3) if sidebar else (2, columns - 2)
    top = search_y + (2 if height > 24 else 1)
    if group:
        assert words["proxies.search_in_group"] % group in terminal.screen.text(), "search lost the group title"
        assert visible_groups(terminal, proxy) == [group], "search left the active group"
        top = proxy.group_header(terminal, group)[1] + 2
    bottom = height - 1
    body = [(y, row) for y, row in enumerate(rows[top:bottom], top)
            if "".join(row[left:right]).strip()]
    assert ["".join(row[left:right]).strip() for _, row in body] == [title], (
        "proxy search body should contain just the no-match message\n" + terminal.screen.text())
    title_y, row = body[0]
    title_x = next(x for x in range(left, right) if row[x].strip())
    title_width = terminal.screen.cell_offset(row[title_x:], len(title))
    assert abs(2 * title_x + title_width - left - right) <= 2, "no-match message is not horizontally centered"
    assert abs(2 * title_y + 1 - top - bottom) <= 2, "no-match message is not vertically centered"

    search_row = rows[search_y]
    frame_right = search_row.index("│", query_x)
    clear_x = search_row.index("x", query_x + len(query), frame_right)
    return clear_x, search_y


def clear_no_matches(terminal, preview, output, words, args, clear, artifact, *, group=None):
    x, y = clear
    terminal.key(b"\r")
    terminal.key(b"\t")
    terminal.settle()
    assert terminal.screen.cells[y][x - 1:x + 1] == ["›", "x"], "Tab did not focus the inline clear control"
    terminal.wait(words["navigation.proxies.action.clear"])
    preview.capture(terminal, output, artifact, args)
    terminal.key(b"\r")
    terminal.wait_absent(words["proxies.search_no_members_match" if group else "proxies.search_no_match"])
    terminal.settle()
    terminal.wait(search_placeholder(terminal, words, group))


def collapsed_directory(terminal, proxy, preview, output, words, args):
    groups = visible_groups(terminal, proxy)
    assert len(groups) >= 4 and all(proxy.group_header(terminal, name)[3].rstrip().endswith(proxy.DISCLOSURE_COLLAPSED) for name in groups), (
        "fixture must start in a collapsed directory")
    proxy.assert_proxy_header(terminal, words)
    preview.capture(terminal, output, "directory-idle", args)

    terminal.key(b"\x14")
    terminal.settle()
    before = view_context(terminal, proxy, words)
    assert words["dashboard.footer.hideHints"] not in terminal.screen.text(), "footer is still visible"
    open_search(terminal, proxy, words, "slash")
    paste_query(terminal, "YouTube")
    escape_restores(terminal, proxy, words, before, "YouTube without footer")
    terminal.key(b"\x14")
    terminal.wait(words["dashboard.footer.hideHints"])

    terminal.resize(40, 16)
    terminal.settle()
    before = view_context(terminal, proxy, words)
    open_search(terminal, proxy, words, "slash")
    query = "q1stio"
    paste_query(terminal, query)
    clear = assert_no_matches(terminal, proxy, words, query)
    clear_no_matches(terminal, preview, output, words, args, clear, "no-match-directory-40x16")
    proxy.group_header(terminal, "PROXY")
    escape_restores(terminal, proxy, words, before, query)

    terminal.resize(80, 24)
    terminal.settle()
    before = view_context(terminal, proxy, words)
    open_search(terminal, proxy, words, "slash")
    paste_query(terminal, "US 01")
    assert "PROXY" in visible_groups(terminal, proxy), "directory search did not find a member across groups"
    assert not proxy.candidate_order(terminal), "directory search showed cards before entering a group"
    terminal.key(b"\r")
    terminal.key(b"\r")
    terminal.wait(words["proxies.search_group"] % "PROXY")
    terminal.settle()
    assert set(proxy.candidate_order(terminal)) == {"US 01"}, "entering a directory result lost its matching member"
    escape_restores(terminal, proxy, words, before, "US 01")


def expanded_restoration(terminal, proxy, preview, output, words, args):
    terminal.resize(160, 40)
    terminal.settle()
    proxy.open_group(terminal, "PROXY")
    proxy.open_group(terminal, "AUTO")
    auto_y = proxy.group_header(terminal, "AUTO")[1]
    terminal.key(b"\x1b[F")
    terminal.settle()
    before = view_context(terminal, proxy, words)
    assert proxy.group_header(terminal, "AUTO")[1] < auto_y, "restoration fixture did not scroll toward the last group"
    last_group = visible_groups(terminal, proxy)[-1]
    assert re.search(r"›\s*" + re.escape(last_group) + r"\b", proxy.group_header(terminal, last_group)[3]), "End did not focus the last group"
    preview.capture(terminal, output, "before-search-scrolled", args)

    open_search(terminal, proxy, words, "slash")
    placeholder = words["proxies.search_placeholder"]
    search_y = next(y for y, row in enumerate(terminal.screen.cells) if placeholder in "".join(row))
    heading_x, heading_y, arrow_x, heading = proxy.group_header(terminal, "PROXY")
    node_y = proxy.candidate_position(terminal, "US 01")[1]
    proxy.wheel_body(terminal)
    pinned_x, pinned_y, pinned_arrow, pinned = proxy.group_header(terminal, "PROXY")
    # The inline heading follows a blank row. On scroll it sticks directly
    # below the search frame, with both action columns unchanged.
    assert (heading_y, pinned_y) == (search_y + 3, search_y + 2)
    assert (pinned_x, pinned_arrow) == (heading_x, arrow_x), "pinning moved group actions"
    assert pinned.endswith(heading[heading.index("PROXY"):]), "the pinned search result lost group fields or actions"
    assert pinned_y < proxy.candidate_position(terminal, "US 01")[1] < node_y, "the matching nodes did not scroll below their header"
    assert placeholder in "".join(terminal.screen.cells[search_y]), "scrolling moved the pinned search field"
    preview.capture(terminal, output, "search-pinned-with-sticky-group", args)
    paste_query(terminal, "YouTube")
    assert visible_groups(terminal, proxy) == ["YouTube"], "group-name search retained unrelated groups"
    terminal.key(b"\r")
    terminal.settle()
    assert "YouTube" in terminal.screen.text(), "Enter discarded group search results"
    assert re.search(r"›\s*YouTube\b", terminal.screen.text()), "Enter did not focus the matching group"
    preview.capture(terminal, output, "group-name-results", args)
    escape_restores(terminal, proxy, words, before, "YouTube")
    preview.capture(terminal, output, "group-results-escape-restored", args)

    open_search(terminal, proxy, words, "click")
    paste_query(terminal, "hk 02")
    assert set(proxy.candidate_order(terminal)) == {"HK 02"}, "node-name search retained unrelated nodes"
    preview.capture(terminal, output, "node-name-editing", args)
    escape_restores(terminal, proxy, words, before, "hk 02")
    preview.capture(terminal, output, "node-editing-escape-restored", args)
    terminal.key(b"\x1b[H")
    terminal.settle()
    for name in ("PROXY", "AUTO"):
        assert proxy.group_header(terminal, name)[3].rstrip().endswith(proxy.DISCLOSURE_EXPANDED), "Esc lost the saved expansion of " + name
    preview.capture(terminal, output, "expansions-restored", args)
    proxy.collapse_all(terminal, words)


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, help="Use an existing TUI test binary (default: build a temporary one)")
    parser.add_argument("--lang", action="append", choices=("en", "zh-Hans"))
    sys.dont_write_bytecode = True
    proxy = load("proxy_search_fixture", "proxies-pty.py")
    import pty_driver as preview
    preview.capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite, preview, proxy)


def run_suite(args, parser, preview, proxy):
    preview.configure_fonts(parser, args)
    for language in args.lang or ("en", "zh-Hans"):
        output = args.output.resolve() / language
        output.mkdir(parents=True, exist_ok=True)
        report = output / "calls.json"
        words = proxy.labels(language)
        terminal = proxy.fixture_terminal(preview, args.binary, report, language, "truecolor")
        try:
            terminal.wait("PTY example")
            terminal.key(b"2")
            terminal.wait("PROXY")
            terminal.settle()
            collapsed_directory(terminal, proxy, preview, output, words, args)
            expanded_restoration(terminal, proxy, preview, output, words, args)
            proxy.open_group(terminal, "AUTO")
            terminal.key(b"\x1b[B")
            terminal.key(b"\x1b[C")
            terminal.settle()
            assert re.search(r"›\s*HK 02", terminal.screen.text()), "direction keys did not focus the group's current node"
            for index, (width, height) in enumerate(((160, 40), (80, 24), (60, 18), (120, 18), (160, 40))):
                terminal.resize(width, height)
                terminal.settle()
                narrow = width < proxy.SIDEBAR_MIN_WIDTH
                if width == 80:
                    terminal.key(b"\x1b")
                    terminal.settle()
                    proxy.open_group(terminal, "PROXY")
                    proxy.enter_reference(terminal, "AUTO")
                    terminal.wait("HK 02")
                if narrow:
                    terminal.wait("← AUTO")
                    assert words["proxies.search_group"] % "AUTO" not in terminal.screen.text(), "duplicate member title"
                terminal.key(b"\x1b[H")
                terminal.settle()
                before = view_context(terminal, proxy, words)
                first = visible_groups(terminal, proxy)[0]
                group = "AUTO" if narrow else None
                if not narrow:
                    assert words["proxies.search_group"] % first not in terminal.screen.text(), "visible wide heading has a duplicate group label"
                first_y = proxy.group_header(terminal, first)[1]
                open_search(terminal, proxy, words, "slash" if index % 2 == 0 else "click", group=group)
                # Searching inside a group restores its dedicated back button.
                search_rows = (3 if height > 24 else 1) + int(bool(group))
                assert proxy.group_header(terminal, first)[1] == first_y + search_rows, (
                    "opening search reserved the wrong number of rows")
                preview.capture(terminal, output, "search-empty-%dx%d" % (width, height), args)
                paste_query(terminal, "hk 02")
                assert set(proxy.candidate_order(terminal)) == {"HK 02"}, "search lost its match or retained unrelated nodes"
                if group:
                    assert visible_groups(terminal, proxy) == [group], "search left the active group"
                terminal.key(b"\r")
                terminal.settle()
                assert "hk 02" in terminal.screen.text(), "Enter discarded node search results"
                assert re.search(r"›\s*HK 02\b", terminal.screen.text()), "Enter did not focus the matching node"
                preview.capture(terminal, output, "search-%dx%d" % (width, height), args)
                escape_restores(terminal, proxy, words, before, "hk 02")
                preview.capture(terminal, output, "results-restored-%dx%d" % (width, height), args)
                open_search(terminal, proxy, words, "click" if index % 2 == 0 else "slash", group=group)
                # US 01 belongs to PROXY, not to its AUTO reference group.
                query = "US 01" if group else "q1stio"
                paste_query(terminal, query)
                clear = assert_no_matches(terminal, proxy, words, query, group=group)
                assert not terminal.closed, "search text triggered a global shortcut"
                preview.capture(terminal, output, "no-match-%dx%d" % (width, height), args)
                if group:
                    clear_no_matches(terminal, preview, output, words, args, clear,
                                     "no-match-from-group-%dx%d" % (width, height), group=group)
                    assert visible_groups(terminal, proxy) == [group], "clearing search left the active group"
                    assert {"HK 01", "HK 02"} <= set(proxy.candidate_order(terminal)), "clearing search did not restore the group members"
                escape_restores(terminal, proxy, words, before, query)
                preview.capture(terminal, output, "members-%dx%d" % (width, height), args)
                if width == 80:
                    terminal.key(b"\x1b")
                    terminal.settle()
                    assert "← PROXY" in terminal.screen.text(), "search cancellation lost the original reference history"
                    assert "US 01" in proxy.candidate_order(terminal), "reference Back did not restore the original PROXY members"
                    terminal.key(b"\x1b")
                    terminal.settle()
                    proxy.open_group(terminal, "AUTO")
            terminal.exit()
            calls = json.loads(report.read_text())
            assert calls["selections"] == calls["modes"] == calls["tests"] == 0, calls
            print("PASS %s: default collapsed directory, clickable footer, slash with footer hidden, three-row/one-row search, directory-wide and group-scoped filters, centered no-match and inline keyboard clearing, Enter keeps results, Esc closes search and restores scroll/focus/expansion; no backend mutations" % language, flush=True)
        except BaseException:
            preview.capture_failure(terminal, output, args)
            raise
        finally:
            terminal.cleanup()


if __name__ == "__main__":
    main()
