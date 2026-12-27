#!/usr/bin/env python3
"""Verify Settings in a real controlling PTY with an opt-in memory backend.

The port picker only probes local sockets. No core, managed files or service is used. Optional PNGs redraw actual
PTY cells and colors; they are not native terminal-app screenshots.
"""
import argparse
import json
from pathlib import Path
import re
import sys
import time
import uuid

from tui_layout import select_option, select_trigger, sidebar_visible

from pty_checks import check_color_profile, load_labels


SIZES = ((240, 45), (200, 40), (160, 45), (120, 32), (105, 32), (104, 32),
         (100, 28), (99, 28), (84, 24), (83, 24), (80, 24), (60, 20), (40, 16), (240, 45))


def labels(language):
    return load_labels(language)


def position(terminal, label):
    return terminal.screen.require_text(label)


def click(terminal, point):
    terminal.click(*point)


def check_dialog_heading(terminal, words, title, body):
    # The account editor and its settings row have the same title. Match it
    # above the dialog body, at the body's left inset.
    x, body_y = position(terminal, words[body])
    matches = [y for y, row in enumerate(terminal.screen.cells[:body_y])
               if "".join(row[x:]).startswith(words[title])]
    assert matches, (title, x, body_y)
    y = matches[-1]
    # At a two-cell inset the no-color modal outline occupies the outer cell.
    assert "".join(terminal.screen.cells[y][x-2:x]) in ("  ", "│ "), "unexpected title marker"
    assert terminal.screen.cells[y+1][x] == "─", "missing divider below title"


def port_controls(terminal, field):
    _, right, y = field
    shuffle = terminal.screen.cells[y].index("⤨", right + 1)
    return (shuffle, y), (shuffle + 4, y)


def check_port_row(terminal, words, key, *, value=None, enabled=None):
    label = words["access." + key + (".short" if terminal.screen.columns <= 40 else "")]
    x, y = position(terminal, label)
    row = terminal.screen.cells[y]
    left = row.index("│", x)
    right = row.index("│", left + 1)
    value = value or dict(mixed="7897", http="7890", socks="7891", redir="7892", tproxy="7893")[key]
    assert "".join(row[left+1:right]).strip() == value, (key, y, row[left:right+1])
    caption = "".join(row[x:left]).strip()
    expected = label + ("" if key == "http" else " ⓘ")
    assert caption == expected, (key, caption)
    assert "×" not in row[left:right], "port fields must not offer a clear action"
    field = left, right, y
    _, (switch, _) = port_controls(terminal, field)
    assert "".join(row[switch:switch+4]) == switch_track(key == "mixed" if enabled is None else enabled)
    return field


def check_port_frames(terminal, fields, *, framed):
    rows = terminal.screen.cells
    for left, right, y in fields:
        corners = (rows[y-1][left], rows[y-1][right], rows[y+1][left], rows[y+1][right])
        if framed:
            assert corners == ("╭", "╮", "╰", "╯"), ("field frame", y, corners)
        else:
            assert corners[0] != "╭" and corners[2] != "╰", ("compact field", y, corners)


def check_wide_port_spacing(terminal, words, fields):
    check_port_frames(terminal, fields, framed=True)
    rows = terminal.screen.cells
    start, standard_y = position(terminal, words["access.standard"])
    _, transparent_y = position(terminal, words["access.transparent"])
    right = fields[0][1]
    # Only check cells inside the modal. The dashboard is still visible outside.
    def blank(y):
        assert not "".join(rows[y][start:right+1]).strip(), ("expected blank row", y)

    for heading, group in ((standard_y, fields[:3]), (transparent_y, fields[3:])):
        first_y = group[0][2]
        blank(heading + 1)
        assert first_y - 1 == heading + 2, ("heading to input", heading, first_y)
        for previous, current in zip(group, group[1:]):
            assert current[2] - previous[2] == 3, ("within group", previous, current)
    socks_bottom = fields[2][2] + 1
    blank(socks_bottom + 1)
    blank(socks_bottom + 2)
    assert transparent_y == socks_bottom + 3, ("between groups", socks_bottom, transparent_y)
    last_bottom = fields[-1][2] + 1
    blank(last_bottom + 1)
    assert rows[last_bottom+2][start] == "─", "missing footer separator after bottom margin"


def hover(terminal, x, y):
    terminal.hover(x, y)
    terminal.settle()


def switch_track(enabled, capsule=False):
    if capsule:
        return "\ue0b6 \ue0b6\ue0b4" if enabled else "\ue0b6\ue0b4 \ue0b4"
    return "░░██" if enabled else "██░░"


def wait_switch_slide(terminal, point, enabled, capsule):
    # Several switches share the same track. Wait for this thumb to arrive
    # even if a color-only frame is followed by a quiet interval.
    x, y = point
    goal = switch_track(enabled, capsule)
    terminal.wait_until(lambda: "".join(terminal.screen.cells[y][x:x+len(goal)]) == goal,
                        f"Switch at {point} did not reach {goal!r}", read_first=False)
    terminal.settle()


def card_bounds(screen, label_x):
    sidebar = sidebar_visible(screen.columns, screen.rows)
    left, end = (22, screen.columns - 3) if sidebar else (2, screen.columns - 2)
    if end - left >= 80:
        split = left + (end - left - 2) // 2
        if label_x < split:
            end = split
        else:
            left = split + 2
    return left, end


def aligned_dropdown(row, right, profile):
    # Plain controls keep a closing bracket before the two-cell card inset.
    suffix = ["▾", "]"] if profile == "no-color" else ["▾"]
    return row[right - 2 - len(suffix):right - 2] == suffix


def check_card_stacks(terminal, words, columns):
    screen = terminal.screen
    starts = []
    for column in columns:
        previous = None
        for heading in column:
            x, y = position(terminal, words["settings." + heading])
            left, end = card_bounds(screen, x)
            assert x == left + 2, heading
            if previous is None:
                starts.append((x, y))
            else:
                prev_heading, prev_x, prev_y = previous
                assert x == prev_x and y > prev_y, heading + " is out of order"
                # Bottom padding, inter-card gap and top padding.
                assert all(not "".join(row[left:end]).strip() for row in screen.cells[y-3:y]), heading
                if prev_heading == "interface" and len(columns) == 2:
                    # The flat list shares the tallest core tab's reserved height.
                    last = position(terminal, words["about.title"])[1]
                    assert last == prev_y + 20 and last <= y - 4
                elif prev_heading != "mihomo":
                    assert "".join(screen.cells[y-4][left:end]).strip(), heading + " has trailing blank rows"
            previous = heading, x, y
    if len(starts) == 2:
        (left_x, left_y), (right_x, right_y) = starts
        assert left_x < right_x and left_y == right_y


def check_switch(terminal, words, key, enabled, profile, *, capsule=False):
    label_x, y = position(terminal, words[key])
    row = terminal.screen.cells[y]
    _, right = card_bounds(terminal.screen, label_x)
    track = switch_track(enabled, capsule)
    track_end = right - 2
    track_x = track_end - len(track)
    assert "".join(row[track_x:right]) == track + "  ", (key, row[track_x:right])
    before_track = "".join(row[label_x:track_x])
    annotated = key in ("dashboard.interface.keyHints", "settings.scrollbars", "settings.ipv6", "settings.unifiedDelay", "settings.tcpConcurrent",
                        "settings.etagSupport", "settings.storeFakeIP", "settings.geoAutoUpdate")
    label = words[key] + (" ⓘ" if annotated else "")
    assert before_track.startswith(label) and before_track[len(label):].strip(" ›") == "", (key, before_track)
    if profile != "no-color":
        styles = terminal.screen.styles[y]
        rail_x, thumb_x = (track_x + 1, track_end - 2) if enabled else (track_x + 2, track_x + 1)
        rail = styles[rail_x]
        assert rail[0] == rail[1] and rail[1] != styles[right-1][1], (key, "rail", rail)
        assert styles[thumb_x][0] != rail[0], (key, "thumb", styles[thumb_x])
        if capsule:
            assert styles[thumb_x][1] == rail[1], (key, "inner half", styles[thumb_x])
            assert styles[track_x][1] == styles[track_end-1][1] == styles[right-1][1], (key, "caps")
    return track_x, y


def open_setting_select(terminal, words, key, arrow="▾"):
    label_x, y = position(terminal, words[key])
    _, right = card_bounds(terminal.screen, label_x)
    # The trigger wraps below the label in compact layouts.
    for row_y in range(y, min(y+4, len(terminal.screen.cells))):
        row = terminal.screen.cells[row_y]
        if arrow in row[label_x:right]:
            click(terminal, (row.index(arrow, label_x, right), row_y))
            return
    raise AssertionError("Missing dropdown for " + key)


def settings_gear(terminal, label):
    terminal.wait(label)
    point = terminal.screen.setting_control(label, "⚙")
    assert point, "Missing settings gear beside " + label
    return point


def open_lan_editor(terminal, words):
    click(terminal, settings_gear(terminal, words["settings.allowLAN"]))
    terminal.wait(words["settings.bindAddress"])
    assert "bind-address" not in terminal.screen.text(), "LAN editor duplicated the label with the YAML key"


def save_lan_toggle(terminal, words):
    open_lan_editor(terminal, words)
    terminal.key(b" ")
    terminal.settle()
    terminal.click_text(words["profile_settings.save"])


def apply_settings_review(terminal, words):
    terminal.wait(words["ports.apply"])
    terminal.settle()
    _, footer_y = position(terminal, words["ports.back_edit"])
    click(terminal, terminal.screen.require_text(words["ports.apply"], first_row=footer_y))
    terminal.wait_absent(words["ports.back_edit"])
    dismiss_toasts(terminal)


def toggle_setting(terminal, words, key, enabled, profile, *, capsule=False):
    point = check_switch(terminal, words, key, enabled, profile, capsule=capsule)
    # Exercise the outermost cell of the thumb in both directions.
    x, y = point
    click(terminal, (x + len(switch_track(enabled, capsule)) - 1 if enabled else x, y))
    dismiss_toasts(terminal)
    wait_switch_slide(terminal, point, not enabled, capsule)
    check_switch(terminal, words, key, not enabled, profile, capsule=capsule)


def focus(terminal, label, row_label, footer_hint=""):
    pattern = re.compile(r"›\s*(?:[<\[]\s*)?" + re.escape(label))
    if label in (switch_track(True), switch_track(False)):
        # Several settings share the same rail. Match the focused rail on its own row.
        pattern = re.compile(re.escape(row_label) + r"[^\n]*› *" + re.escape(label))
    row_marker = re.compile(r"› +" + re.escape(row_label.split()[0]))
    for _ in range(36):
        terminal.settle()
        screen = terminal.screen.text()
        if terminal.screen.columns <= 40 and footer_hint:
            # A narrow footer may omit the focused action. Match the marker
            # to the control on its own row to distinguish identical switches.
            if any(row_label in row and label in row and (pattern.search(row) or row_marker.search(row))
                   for row in screen.splitlines()[:-1]):
                return
        if (pattern.search(screen) or row_marker.search(screen)) and label in screen and footer_hint in screen.splitlines()[-1]:
            return
        terminal.key(b"\t")
    raise AssertionError("Tab did not reveal " + label + "\n" + terminal.screen.text())


def dismiss_toasts(terminal):
    for _ in range(8):
        terminal.settle()
        # A save can publish its new snapshot before its busy footer closes.
        # Wait for the next action to be enabled before returning to the caller.
        if "Ctrl+C" in terminal.screen.text().splitlines()[-1]:
            terminal.wait_absent("Ctrl+C")
            continue
        close = next((icon for icon in ("×", "\U000f0156") if icon in terminal.screen.text()), None)
        if not close:
            return
        click(terminal, position(terminal, close))
    raise AssertionError("Toasts still cover the Settings cards")


def fixture_terminal(preview, binary, report, language, profile, *, no_bind_ips=False, switches=False, keepalive=False):
    environment = {"LAZYCLASH_SETTINGS_PTY_REPORT": str(report), "LAZYCLASH_SETTINGS_PTY_LANGUAGE": language}
    if switches:
        environment["LAZYCLASH_SETTINGS_PTY_SWITCHES"] = "1"
        environment["TERM_PROGRAM"] = "FutureTerm"
        if profile == "truecolor":
            environment.update(TERM_PROGRAM="Termius", COLORTERM=None)
    else:
        # Other scenarios locate the pixel track explicitly.
        environment["LAZYCLASH_SWITCH_STYLE"] = "pixel"
    if keepalive:
        environment["LAZYCLASH_SETTINGS_PTY_KEEPALIVE_RESTART"] = "1"
    if no_bind_ips:
        environment["LAZYCLASH_SETTINGS_PTY_NO_BIND_IPS"] = "1"
    return preview.Terminal.fixture(
        binary, "TestSettingsPTYFixture", environment=environment, language=language,
        profile=profile, screen_type=preview.StyledScreen)


def check_row_hover(terminal, y, left, right, points, profile, *, control_start=None, row_only=()):
    screen = terminal.screen
    hover(terminal, left - 1, y)
    cells, styles = screen.cells[y][left:right], screen.styles[y][left:right]
    for x in (*points, *row_only):
        hover(terminal, x, y)
        assert screen.cells[y][left:right] == cells, ("hover changed row text", x, y)
        current = screen.styles[y][left:right]
        if profile == "no-color":
            assert current == styles, "hover added styling in monochrome"
            continue
        background = current[0][1]
        assert background == current[-1][1] != styles[0][1], ("missing full-row hover", x, y)
        if control_start is not None:
            start = control_start - left
            assert all(style[1] == background for style in current[:start]), ("missing label hover", x, y)
            changed = current[start:-2] != styles[start:-2]
            assert changed == (x in points), ("wrong control hover", x, y, changed)
            assert all(style[1] != background for style in current[start:-2]), ("control blended into row", x, y)
    hover(terminal, left - 1, y)
    terminal.wait_until(lambda: screen.styles[y][left:right] == styles,
                        f"hover persisted outside the row at {left - 1}, {y}", read_first=False)


def check_tab_hover(preview, terminal, names, starts, left, right, profile, output, args):
    screen = terminal.screen
    x, y = position(terminal, names[0])
    selected = starts[2]
    widths = [preview.cell_width(name) for name in names]
    rail = ["─"] * (selected - x) + ["━"] * widths[2] + ["─"] * (right - 2 - selected - widths[2])
    hover(terminal, left, y)
    panel = screen.styles[y][left][1]
    labels = screen.cells[y][left:right]
    idle = screen.styles[y][left:right]
    rule = screen.styles[y+1][left:right]
    accent = screen.styles[y][selected][0]
    if profile != "no-color":
        assert all(style[1] == panel for style in idle + rule), "pointer-away left a highlighted cell"
        assert accent[2] > accent[0] and all(
            style[0] == accent for style in screen.styles[y+1][selected:selected+widths[2]]
        ), "the selected segment does not share the title accent"
        assert all(style[0] != accent for style in
                   screen.styles[y+1][x:selected] + screen.styles[y+1][selected+widths[2]:right-2]
                   ), "the selected segment exceeds the title"
        assert screen.styles[y][selected][2] and not screen.styles[y][x][2]

    for tab, state in ((0, "access-hover"), (2, "current-hover"), (None, "pointer-away")):
        if tab is None:
            points = [left]
        else:
            start, end = starts[tab]-1, starts[tab]+widths[tab]
            points = [start, end, starts[tab]]
        for target in points:
            hover(terminal, target, y)
            assert screen.cells[y][left:right] == labels, ("hover changed tab text", state, target)
            assert screen.cells[y+1][x:right-2] == rail, "hover moved the active underline"
            assert screen.styles[y+1][left:right] == rule, "hover recolored the underline"
            assert screen.styles[y][left:right] == idle, ("hover recolored a tab", state, target)
        preview.capture(terminal, output, "resources-focused-%s-%dx%d" % (state, screen.columns, screen.rows), args)


def check_section_shortcuts(preview, terminal, words, output, args):
    terminal.settle()  # Finish painting the previous frame before shrinking the PTY.
    for width, height in ((40, 16), (160, 45)):
        terminal.resize(width, height)
        terminal.settle()
        section_button = "/ " + words["settings.sections"]
        header = "\n".join(terminal.screen.text().splitlines()[:3])
        assert (section_button in header) == (width == 40), header
        terminal.key(b"/")
        select_option(terminal, words["settings.network"])
        preview.capture(terminal, output, "sections-%dx%d" % (width, height), args)
        terminal.key(b"\x1b[F\x1b[A\r")  # Proxy Settings precedes maintenance.
        terminal.wait(words["terminal.title"])
        terminal.settle()
        assert position(terminal, words["settings.network"])[1] < position(terminal, words["terminal.title"])[1]

        if width == 40:
            terminal.click_text(section_button)
        else:
            terminal.key(b"/")
        select_option(terminal, words["settings.network"], checked=True)
        terminal.click_text(select_option(terminal, words["settings.mihomo"]))
        terminal.wait(words["settings.proxyPorts"])
        terminal.wait("7897 ❯")
        terminal.settle()
        assert position(terminal, words["settings.mihomo"])[1] < position(terminal, words["settings.proxyPorts"])[1]


def check_request_preferences(preview, terminal, words, output, args):
    editor_x, editor_y = position(terminal, words["settings.editor"])
    _, end = card_bounds(terminal.screen, editor_x)
    arrow = terminal.screen.cells[editor_y].index("❯", editor_x, end)

    def check_row(title):
        x, y = position(terminal, title)
        cells = terminal.screen.cells[y]
        assert x == editor_x and cells[arrow] == "❯"
        assert "".join(cells[x:arrow]).rstrip() == title

    terminal.click_text(words["settings.editor"])
    terminal.wait(words["settings.editorCommand"] + " ⓘ")
    assert "$VISUAL" not in terminal.screen.text()
    preview.capture(terminal, output, "settings-editor", args)
    terminal.key(b"\x1bOP")
    terminal.wait("$VISUAL")
    terminal.key(b"\x1b")
    terminal.wait_absent("$VISUAL")
    terminal.key(b"\x1b")
    terminal.wait_absent(words["settings.editorCommand"])
    terminal.settle()  # The title may disappear before the rows under the form repaint.

    advanced = words["settings.advanced"]

    def open_advanced():
        terminal.click_text(advanced)
        terminal.wait(words["settings.subscriptionsGroup"])
        terminal.wait(words["settings.delayGroup"])

    def focus_input(label):
        terminal.click_text(label)
        terminal.settle()
        x, y = position(terminal, label)
        row = terminal.screen.cells[y]
        assert "".join(row[x:row.index("│", x)]).rstrip() == label + " ⓘ", "misplaced help beside " + label

    for first, second, value, seconds in (
        ("userAgent", "timeout", "Preview/1", "75"),
        ("delayURL", "delayTimeout", "https://example.invalid/test", "12"),
    ):
        check_row(advanced)
        field = words["settings.app." + first]
        timeout = words["settings.app." + second]
        open_advanced()
        terminal.wait(field)
        terminal.wait(timeout)
        preview.capture(terminal, output, "settings-" + first, args)
        prefix = words["settings.app." + first + ".hint"][:12]
        assert prefix not in terminal.screen.text()
        focus_input(field)
        terminal.key(b"\x1bOP")
        terminal.wait(prefix)
        preview.capture(terminal, output, "settings-" + first + "-help", args)
        terminal.key(b"\x1b")
        terminal.wait_absent(prefix)
        terminal.resize(40, 16)
        terminal.settle()
        terminal.wait(words["settings.delayGroup"])
        preview.capture(terminal, output, "settings-" + first + "-40x16", args)
        terminal.resize(160, 45)
        terminal.settle()
        focus_input(field)
        terminal.key(b"\x15" + value.encode())
        focus_input(timeout)
        terminal.key(b"\x1bOP")
        terminal.wait("1–")
        terminal.key(b"\x1b")
        terminal.wait_absent("1–")
        terminal.key(b"\x15" + seconds.encode())
        terminal.click_text(words["profile_settings.save"])
        terminal.wait_absent(field)
        terminal.settle()
        check_row(advanced)
        open_advanced()
        terminal.wait(value)
        terminal.wait(seconds)
        focus_input(field)
        terminal.key(b"\x05\x15")
        focus_input(timeout)
        terminal.key(b"\x05\x15")
        terminal.click_text(words["profile_settings.save"])
        terminal.wait_absent(field)
        terminal.settle()
        check_row(advanced)


def check_tab_strip(preview, terminal, words, profile, output, args):
    terminal.resize(200, 46)
    terminal.settle()
    click(terminal, position(terminal, words["settings.tab.access"]))
    for width, height in ((200, 46), (189, 46), (157, 40), (40, 24)):
        terminal.resize(width, height)
        terminal.settle()
        names = [words["settings.tab." + tab] for tab in ("access", "network", "resources")]
        if names[0] not in terminal.screen.text():
            names = [words["settings.tab." + tab + ".compact"] for tab in ("access", "network", "resources")]
        # Reveal the complete Access pane in the single-column viewport.
        if width == 40:
            for _ in range(8):
                if position(terminal, names[0])[1] <= 6:
                    break
                terminal.mouse_event(65, 36, 11)
                terminal.settle()
        x, y = position(terminal, names[0])
        left, right = card_bounds(terminal.screen, x)
        assert x == left + 2, "the first tab should start at the card inset"
        strip = "".join(terminal.screen.cells[y][x:right])
        starts = []
        for name in names:
            prefix, found, _ = strip.partition(name)
            assert found, name
            starts.append(x + preview.cell_width(prefix))
        gaps = [b - a - preview.cell_width(name) for a, b, name in zip(starts, starts[1:], names)]
        if width >= 189:
            assert gaps == [4, 4], gaps
        else:
            assert gaps[0] == gaps[1] and min(gaps) >= 1, gaps
        if (width, height) == (157, 40):
            controls = ("dashboard.language.title", "settings.startPage", "settings.theme", "settings.iconStyle",
                        "dashboard.interface.keyHints", "settings.scrollbars", "settings.editor", "settings.downloadSettings",
                        "settings.advanced", "about.title")
            ys = [position(terminal, words[key])[1] for key in controls]
            assert all(b - a == 2 for a, b in zip(ys, ys[1:])), ys
            position(terminal, words["settings.network"])
        items = ["proxyInbound", "proxyPorts", "allowLAN", "accessRules",
                 "proxyAuth", "proxyAddress", "controlAPI", "externalControl"]
        points = [position(terminal, words["settings." + item]) for item in items]
        offsets = [b[1]-a[1] for a, b in zip(points, points[1:])]
        if width >= 189:
            assert offsets == [2] * len(offsets), (points, offsets)
        else:
            assert all(delta >= 1 for delta in offsets), (points, offsets)

        def check_first_group(key):
            if width < 189:
                return
            rows = terminal.screen.cells
            tab_y = position(terminal, names[0])[1]
            assert "━" in rows[tab_y+1][x:right], "tab underline is missing"
            assert "".join(rows[tab_y+2][x:right]).strip() == words["settings." + key], (width, height, key)
            assert tab_y == position(terminal, words["settings.mihomo"])[1] + 2
            assert tab_y == position(terminal, words["dashboard.language.title"])[1]

        check_first_group("proxyInbound")
        assert points[2][0] == points[3][0] == points[4][0], "LAN access, access rules and authentication should align"
        address = "http://127.0.0.1:7897"
        assert address in terminal.screen.text(), "missing local proxy address"
        summary = words["settings.authNotConfigured"] + " ❯"
        auth_x, auth_y = points[4]
        wraps = preview.cell_width(words["settings.proxyAuth"] + " ⓘ  " + summary) > right-2-auth_x
        assert position(terminal, summary) == (right-2-preview.cell_width(summary), auth_y+int(wraps))
        # In the single column, the General card's height affects how many
        # wheel steps are needed to reveal Proxy Settings.
        def next_card_position():
            steps = 0
            while width == 40 and words["settings.network"] not in terminal.screen.text() and steps < height:
                terminal.mouse_event(65, 36, 11)
                terminal.settle()
                steps += 1
            row = position(terminal, words["settings.network"])[1]
            for _ in range(steps):
                terminal.mouse_event(64, 36, 11)
                terminal.settle()
            return steps, row

        next_card_y = next_card_position()
        preview.capture(terminal, output, "ports-access-%dx%d" % (width, height), args)
        row_x, row_y = points[1]
        check_row_hover(terminal, row_y, left, right, (row_x, right-3), profile)
        lan_x, lan_y = points[2]
        # The gear and switch share the row highlight but have separate actions.
        gear_x, gear_y = settings_gear(terminal, words["settings.allowLAN"])
        assert gear_y == lan_y
        assert "".join(terminal.screen.cells[lan_y][lan_x:gear_x]).rstrip(" ›[") == words["settings.allowLAN"] + " ⓘ"
        check_row_hover(terminal, lan_y, left, right, (gear_x, right-6, right-3), profile,
                        row_only=(left, lan_x, right-7, right-1))
        if width == 157:
            hover(terminal, lan_x, lan_y)
            preview.capture(terminal, output, "settings-row-hover", args)
            click(terminal, (lan_x, lan_y))
            terminal.settle()
            assert position(terminal, words["settings.allowLAN"]) == (lan_x, lan_y)
        # Keyboard focus stays on the selected tab as the mouse moves.
        for key, group in (("settings.ipv6", "networkGroup"), ("settings.geodataLoader", "runtimeGroup")):
            terminal.key(b"\x1b[C")
            terminal.wait(words[key])
            terminal.settle()
            check_first_group(group)
            assert next_card_position() == next_card_y, "tab switch moved the next card"
        x, y = position(terminal, names[0])
        check_tab_hover(preview, terminal, names, starts, left, right, profile, output, args)
        click(terminal, (x, y))
        terminal.settle()
    terminal.resize(160, 45)
    terminal.settle()
    click(terminal, position(terminal, words["settings.tab.access"]))
    terminal.wait(words["settings.proxyPorts"])


def check_proxy_auth(preview, terminal, words, output, args):
    # These names must be unique, including the settings rows behind the dialog.
    usernames = ("desktop-pty", "tablet-pty")
    passwords = ("demo-desktop", "demo-tablet")

    def check_summary_redaction():
        assert all(password not in terminal.screen.text() for password in passwords), "summary displayed a proxy password"

    def check_count(count):
        if count == 0:
            label = words["settings.authNotConfigured"]
        elif count == 1:
            label = words["settings.authOneUser"]
        else:
            label = words["settings.authUserCount"] % count
        terminal.wait(label + " ❯")
        title = words["settings.proxyAuth"] + " ⓘ"
        x, y = position(terminal, title)
        _, end = card_bounds(terminal.screen, x)
        row = "".join(terminal.screen.cells[y][x:end])
        assert row[len(title):].strip() == label + " ❯", row
        assert all(name not in row for name in usernames), "settings row exposed account details"
        check_summary_redaction()

    def open_editor():
        terminal.click_text(words["settings.proxyAuth"])
        terminal.wait(words["access.authTitle"])
        terminal.wait(words["access.authAdd"])
        check_dialog_heading(terminal, words, "access.authTitle", "access.authHint")

    def review():
        # Removing an account resizes the dialog and moves its action row.
        terminal.settle()
        terminal.click_text(words["profile_settings.save"])
        terminal.wait(words["ports.reviewed"])
        terminal.settle()
        check_summary_redaction()

    def apply_count(count):
        apply_settings_review(terminal, words)
        check_count(count)

    check_count(0)
    preview.capture(terminal, output, "proxy-auth-not-configured", args)
    x, y = position(terminal, words["settings.proxyAuth"])
    hover(terminal, terminal.screen.cells[y].index("ⓘ", x), y)
    hint = words["settings.proxyAuth.tooltip"][:12]
    terminal.wait(hint)
    terminal.wait("authentication")
    preview.capture(terminal, output, "proxy-auth-help", args)
    hover(terminal, x, y)
    terminal.wait_absent(hint)
    open_editor()
    for index, (username, password) in enumerate(zip(usernames, passwords)):
        if index:
            terminal.click_text(words["access.authAdd"])
        terminal.key(username.encode())
        terminal.wait(username)
        terminal.key(b"\t" + password.encode())
        terminal.wait(password)
        account_row = next(row for row in terminal.screen.cells if username in "".join(row))
        assert password in "".join(account_row), "wide account fields should share a row and show the password"
    preview.capture(terminal, output, "proxy-auth-edit", args)
    terminal.click_text(words["access.authBypass"])
    terminal.wait("skip-auth-prefixes")
    terminal.key(b"\t192.0.2.0/24")
    terminal.wait("192.0.2.0/24")
    preview.capture(terminal, output, "auth-exceptions-160x45", args)
    terminal.resize(40, 24)
    terminal.settle()
    terminal.wait("192.0.2.0/24")
    assert words["profile_settings.save"] in terminal.screen.text()
    preview.capture(terminal, output, "auth-exceptions-40x24", args)
    terminal.resize(160, 45)
    terminal.settle()
    review()
    terminal.wait("192.0.2.0/24")
    assert all(word in terminal.screen.text() for word in words["access.authPrefixAdded"].split())
    for username in usernames:
        terminal.wait(username)
    preview.capture(terminal, output, "proxy-auth-review", args)
    apply_count(2)
    preview.capture(terminal, output, "proxy-auth-count", args)
    open_editor()
    for username in usernames:
        terminal.wait(username)
    terminal.wait(words["access.authOnePrefix"])
    actions = []
    for password in passwords:
        terminal.wait(password)
        _, y = position(terminal, password)
        copy_x, _ = terminal.screen.require_text("⧉", first_row=y, last_row=y+1)
        remove_x, _ = terminal.screen.require_text(words["access.authRemove"], first_row=y, last_row=y+1)
        assert remove_x-copy_x-preview.cell_width("⧉") == 4, "unexpected gap between Copy and Remove"
        assert terminal.screen.styles[y][copy_x][1] == terminal.screen.styles[y][remove_x][1], "Copy should use the dialog background beside the password"
        actions.append(((copy_x, y), (remove_x, y)))
    preview.capture(terminal, output, "proxy-auth-saved-160x45", args)
    cancel = position(terminal, words["ports.cancel"])
    terminal.click(*actions[0][0])
    notice = words["notification.copyRequested"]
    terminal.wait(notice)
    x, y = position(terminal, notice)
    assert x > terminal.screen.columns // 2 and y < actions[0][0][1], "copy notification should appear in the upper right"
    assert "✓" in terminal.screen.cells[y][:x] and "×" in terminal.screen.cells[y][x:], "missing notification controls"
    preview.capture(terminal, output, "proxy-auth-copy-notification-160x45", args)
    terminal.wait_absent(notice)
    assert position(terminal, words["ports.cancel"]) == cancel
    for (cx, y), (rx, _) in actions:
        assert terminal.screen.require_text("⧉", first_row=y, last_row=y+1) == (cx, y)
        assert terminal.screen.require_text(words["access.authRemove"], first_row=y, last_row=y+1) == (rx, y)
    terminal.click(*actions[1][0])
    terminal.wait(notice)
    terminal.click_text("×")
    terminal.wait_absent(notice)
    terminal.wait(passwords[1])
    terminal.click_text(usernames[0])
    terminal.resize(40, 16)
    terminal.settle()
    terminal.wait(words["access.authTitle"])
    preview.capture(terminal, output, "proxy-auth-40x16", args)
    for _ in range(6):
        if usernames[1] in terminal.screen.text():
            break
        terminal.key(b"\t")
        terminal.settle()
    assert usernames[1] in terminal.screen.text(), "compact viewport did not reveal the second account"
    terminal.resize(160, 45)
    terminal.settle()
    terminal.click_text(words["access.authRemove"])
    terminal.wait_absent(usernames[0])
    terminal.settle()
    terminal.click_text(words["ports.cancel"])
    terminal.wait_absent(words["access.authAdd"])
    terminal.wait(words["settings.proxyAuth"])
    terminal.settle()
    check_count(2)
    open_editor()
    for username in usernames:
        terminal.wait(username)
    for remaining, removed in ((1, usernames[0]), (0, usernames[1])):
        terminal.click_text(words["access.authRemove"])
        terminal.wait_absent(removed)
        terminal.settle()
        if remaining == 0:
            terminal.click_text(words["access.authBypass"])
            terminal.wait(words["access.authBypassReadOnly"])
            terminal.wait("192.0.2.0/24")
            review()
            terminal.wait(words["ports.lastUser"])
            apply_count(remaining)
        else:
            terminal.click_text(words["profile_settings.save"])
            terminal.wait_absent(words["access.authAdd"])
            dismiss_toasts(terminal)
            check_count(remaining)
        if remaining:
            open_editor()
            terminal.wait(usernames[1])
    open_editor()
    terminal.click_text(words["access.authBypass"])
    terminal.wait(words["access.authBypassReadOnly"])
    terminal.wait("192.0.2.0/24")
    terminal.key(b"\x1b")
    terminal.wait_absent(words["access.authAdd"])
    check_summary_redaction()


def check_bind_address(preview, binary, output, language, profile, args, no_ips):
    output.mkdir(parents=True)
    words = labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile, no_bind_ips=no_ips)
    ipv6 = "[2001:db8:1234:5678:abcd:1234:5678:1979]"

    def commit_edit():
        terminal.click_text(words["profile_settings.save"])
        terminal.wait_absent(words["ports.cancel"])
        dismiss_toasts(terminal)

    def reveal_rules():
        for _ in range(terminal.screen.rows):
            if words["settings.accessRules"] in terminal.screen.text():
                return
            terminal.mouse_event(65, 36, 11)
            terminal.settle()

    def check_summary(summary):
        label = words["settings.accessRules"] + " ⓘ"
        x, y = position(terminal, label)
        right = card_bounds(terminal.screen, x)[1]
        actual = "".join(terminal.screen.cells[y][x:right]).removeprefix(label).strip()
        if not actual:
            actual = "".join(terminal.screen.cells[y + 1][x:right]).strip()
        assert actual == summary, (actual, summary, terminal.screen.text())

    def ipv6_hit_point():
        x, first = position(terminal, "[2001:")
        rows = terminal.screen.cells
        left = max(i for i in range(x) if rows[first][i] == "│") + 1
        right = rows[first].index("│", x)
        label = ""
        for y in range(first, len(rows)):
            if rows[y][left-1] != "│" or rows[y][right] != "│":
                break
            cells = rows[y][left:right]
            label += "".join(cells).replace(" ", "").strip("›✓")
            if label.endswith("eth0"):
                break
        assert label == ipv6 + "eth0", (label, terminal.screen.text())
        if terminal.screen.columns == 40:
            assert y > first, "The long IPv6 option should wrap at 40 columns"
        return left + next(i for i, cell in enumerate(cells) if cell.strip()), y

    try:
        terminal.wait("Settings preview")
        terminal.key(b"7")
        terminal.wait(words["settings.allowLAN"])
        for width, height in ((160, 45), (40, 24)):
            terminal.resize(160, 45)
            terminal.settle()
            terminal.click_text(words["settings.tab.access"])
            terminal.resize(width, height)
            terminal.settle()
            reveal_rules()
            check_summary(words["access.rulesDefault"] + " ❯")
            open_lan_editor(terminal, words)
            if width == 40:
                terminal.key(b" ")  # Inspect the disabled draft after the wide-screen save.
            terminal.wait("127.0.0.1")
            assert words["access.allInterfaces"] not in terminal.screen.text()
            preview.capture(terminal, output, f"lan-readonly-{width}x{height}", args)
            terminal.key(b" ")
            terminal.key(b"\t")  # The enabled switch is followed by the address.
            terminal.settle()
            if no_ips:
                terminal.wait(words["access.allInterfaces"])
                assert "192.0.2.20" not in terminal.screen.text()
                preview.capture(terminal, output, f"manual-{width}x{height}", args)
                terminal.key(b"\x05\x15invalid")
                terminal.wait(words["diagnostic.settings.bindAddress"][:9])
                terminal.key(b"\x05\x15" + (b"192.0.2.71" if width == 160 else b"fd00::71"))
                terminal.settle()
                terminal.click_text(words["access.allInterfaces"])
                terminal.settle()
                assert "invalid" not in terminal.screen.text()
                terminal.key(b"\x05\x15" + (b"192.0.2.71" if width == 160 else b"fd00::71"))
            else:
                terminal.key(b"\x1b[B")
                terminal.wait("192.0.2.20")
                terminal.wait("[2001:")
                terminal.settle()
                last_line = ipv6_hit_point()
                preview.capture(terminal, output, f"dropdown-{width}x{height}", args)
                if width == 160:
                    terminal.mouse_event(65, 0, 0)  # Outside the centered dialog.
                    terminal.key(b"\r")
                    terminal.wait_absent("192.0.2.20")
                    terminal.wait_absent("[2001:")
                    assert "│ *" in terminal.screen.text()
                    preview.capture(terminal, output, "outside-wheel-enter", args)
                    terminal.key(b"\x1b[B")  # Reopen on the retained wildcard.
                    terminal.wait("192.0.2.20")
                    x, y = position(terminal, "192.0.2.20")
                else:
                    x, y = last_line  # The last line of the wrapped IPv6 option.
                terminal.mouse_event(65, x, y)
                terminal.key(b"\r")
                terminal.settle()
                if width == 160:
                    terminal.wait("192.0.2.20")
                    terminal.wait_absent("[2001:")
                else:
                    terminal.wait_absent("eth0")
                    terminal.wait("2001:db8:")
                    terminal.key(b"\x1b[B")
                    terminal.wait("eth0")
                    click(terminal, last_line)
            terminal.settle()
            commit_edit()
            if no_ips or width == 160:
                value = ("192.0.2.71" if width == 160 else "[fd00::71]") if no_ips else "192.0.2.20"
                # The binding lives in the editor, not in the switch row.
                open_lan_editor(terminal, words)
                terminal.wait(value)
                terminal.key(b"\x1b")
                terminal.wait_absent(words["settings.bindAddress"])
                terminal.settle()
            if not no_ips:
                reveal_rules()
                terminal.click_text(words["settings.accessRules"])
                terminal.wait("0.0.0.0/0")
                terminal.key(b"\t")
                terminal.wait("192.168.1.50/32")
                terminal.click_text("192.168.1.50/32")
                terminal.key(b"192.0.2.90/32")
                terminal.settle()
                commit_edit()
                check_summary(words["access.rulesCounts"] % (2, 1) + " ❯")
                preview.capture(terminal, output, f"custom-{width}x{height}", args)
                terminal.click_text(words["settings.accessRules"])
                terminal.wait(words["access.rulesReset"])
                terminal.click_text(words["access.rulesReset"])
                terminal.settle()
                commit_edit()
                check_summary(words["access.rulesDefault"] + " ❯")
        terminal.exit()
        saved = json.loads(report.read_text())
        assert saved["port_applies"] == (2 if no_ips else 6)
        assert saved["bind_address"] == ("[fd00::71]" if no_ips else ipv6)
    finally:
        terminal.cleanup()


def check_download_settings(preview, terminal, words, output, args):
    # Start on the Settings row. Test and preview use the in-memory release
    # fixture, so these checks never depend on a public accelerator or proxy.
    terminal.click_text(words["settings.downloadSettings"])
    terminal.wait(words["wizard.network.direct_help"])
    preview.capture(terminal, output, "download-direct-160x45", args)
    terminal.click_text(words["wizard.method.accelerated"])
    terminal.wait(words["wizard.network.prefix"])
    terminal.enter_acceleration_url("https://mirror.example/")
    terminal.click_text(words["wizard.network.preview_toggle"])
    terminal.wait("https://mirror.example/https://github.com/")
    preview.capture(terminal, output, "download-preview-160x45", args)
    terminal.click_text(words["wizard.test_connection"])
    terminal.wait(words["wizard.network.tests_passed"])
    assert words["wizard.network.file_download"] not in terminal.screen.text()
    terminal.click_text(words["wizard.network.tests_passed"])
    terminal.wait(words["wizard.network.file_download"])
    preview.capture(terminal, output, "download-tests-160x45", args)
    terminal.click_text(words["wizard.method.proxy"])
    terminal.wait(words["wizard.network.proxy_url"])
    terminal.key(b"\t")
    terminal.key(b"socks5://127.0.0.1:1088")
    terminal.wait("127.0.0.1:1088")
    terminal.resize(40, 24)
    terminal.settle()
    terminal.wait("127.0.0.1:1088")
    preview.capture(terminal, output, "download-proxy-40x24", args)
    terminal.click_text(words["wizard.network.save"])
    terminal.wait_absent(words["wizard.network.proxy_url"])
    terminal.resize(160, 45)
    terminal.settle()
    terminal.wait(words["wizard.method.proxy"] + " ❯")
    terminal.click_text(words["settings.downloadSettings"])
    terminal.wait("socks5://127.0.0.1:1088")
    terminal.click_text(words["wizard.method.direct"])
    terminal.wait(words["wizard.network.direct_help"])
    terminal.click_text(words["wizard.cancel"])
    terminal.wait_absent(words["wizard.network.direct_help"])
    terminal.wait(words["wizard.method.proxy"] + " ❯")


def check_icons(preview, terminal, words, output, args):
    key = "settings.iconStyle"
    basic, nerd = words[key + ".basic"], words[key + ".nerd"]
    arrow, settings = "\U000f035d", "\U000f0493"
    # Shortcut, page, inactive sidebar icon, active sidebar and header icon.
    page_icons = (
        (b"2", "proxies", "\U000f059f", "\U000f059f"),
        (b"5", "rules", "\U000f09be", "\U000f09bb"),
        (b"6", "logs", "\U000f018d", "\U000f018d"),
    )
    select_trigger(terminal, basic)
    assert settings not in terminal.screen.text()
    preview.capture(terminal, output, "basic-160x45", args)
    open_setting_select(terminal, words, key)
    select_option(terminal, basic, checked=True)
    preview.capture(terminal, output, "styles-160x45", args)
    terminal.click_text(select_option(terminal, nerd))
    terminal.wait(words[key + ".preview"])
    terminal.wait("\U000f0241  " + words["tooltip.testLatency"])
    terminal.wait("\U000f102b  " + words[key + ".config"])
    assert terminal.screen.text().count(settings) == 1, "preview leaked into the dashboard"
    terminal.resize(120, 32)
    terminal.wait(words[key + ".confirm"])
    preview.capture(terminal, output, "preview-120x32", args)
    terminal.resize(40, 16)
    terminal.settle()
    position(terminal, words[key + ".confirm"])
    position(terminal, words["wizard.cancel"])
    preview.capture(terminal, output, "preview-40x16", args)
    terminal.resize(120, 32)
    terminal.settle()
    terminal.key(b"\r")  # Cancel is the safe default.
    terminal.wait_absent(words[key + ".preview"])
    select_trigger(terminal, basic)
    terminal.key(b"\r")
    select_option(terminal, nerd)
    terminal.key(b"\x1b[B\r")
    terminal.wait(words[key + ".preview"])
    terminal.click_text(words[key + ".confirm"])
    terminal.wait(settings)
    dismiss_toasts(terminal)
    terminal.wait(arrow)
    preview.capture(terminal, output, "nerd-120x32", args)
    terminal.resize(80, 24)
    terminal.wait(words[key])
    preview.capture(terminal, output, "nerd-80x24", args)
    terminal.resize(160, 45)
    terminal.wait(settings + "  " + words["dashboard.page.settings"])
    for _, page, icon, _ in page_icons:
        terminal.wait(icon + "  " + words["dashboard.page." + page])
    terminal.wait("\U000f1518  " + words["dashboard.page.profiles"])
    terminal.wait("\U000f04e1  " + words["dashboard.page.connections"])
    terminal.wait(words[key] + " \U000f02fd")
    terminal.settle()
    preview.capture(terminal, output, "nerd-160x45", args)
    # Help sits over a clickable settings row. Neither half should open it.
    label_x, y = position(terminal, words["settings.allowLAN"])
    help_x = terminal.screen.cells[y].index("\U000f02fd", label_x)
    assert help_x == label_x + preview.cell_width(words["settings.allowLAN"]) + 1
    hint = words["settings.allowLAN.tooltip"][:12]
    for x in (help_x, help_x + 1):
        terminal.hover(x, y)
        terminal.wait(hint)
        if x == help_x + 1:
            preview.capture(terminal, output, "nerd-help-160x45", args)
        terminal.click(x, y)
        hover(terminal, label_x, y)
        terminal.wait_absent(hint)
        assert words["settings.bindAddress"] not in terminal.screen.text(), "help opened the LAN editor"
    terminal.key(b"3")
    terminal.wait("\U000f1517  " + words["dashboard.page.profiles"])
    for shortcut, page, _, active_icon in page_icons:
        terminal.key(shortcut)
        label = active_icon + "  " + words["dashboard.page." + page]
        # The same glyph appears in the sidebar and the active page header.
        terminal.wait_until(lambda: terminal.screen.text().count(label) == 2,
                            f"missing {page} icon in the sidebar or header")
        preview.capture(terminal, output, page + "-160x45", args)
    terminal.wait("\U000f09be  " + words["dashboard.page.rules"])
    terminal.wait("\U000f1518  " + words["dashboard.page.profiles"])
    terminal.key(b"1")
    terminal.wait("\U000f056e  " + words["dashboard.page.overview"])
    for icon, label in (
        ("\U000f035b", "dashboard.overview.service"),
        ("\U000f1518", "dashboard.profile.active"),
        ("\U000f1542", "dashboard.overview.network"),
        ("\U000f046a", "dashboard.overview.route"),
        ("\U000f04c5", "dashboard.website.title"),
        ("\U000f01e7", "dashboard.overview.ipInfo"),
        ("\U000f012a", "dashboard.traffic.title"),
    ):
        terminal.wait(icon + "  " + words[label])
    preview.capture(terminal, output, "overview-160x45", args)
    terminal.key(b"7")
    terminal.wait(words[key])
    open_setting_select(terminal, words, key, arrow)
    terminal.wait("\U000f012c")
    terminal.key(b"\x1b[A\r")
    terminal.wait_absent(settings)
    dismiss_toasts(terminal)
    select_trigger(terminal, basic)
    # This fixture forces pixel switches, so no glyph queries should be sent.
    assert b"\x1b]7771;" not in terminal.raw and b"\x1b_25a1;" not in terminal.raw


def check_switch_interactions(preview, terminal, words, profile, output, args):
    hints = "dashboard.interface.keyHints"
    capsule = profile != "no-color"

    def check_hints(enabled):
        return check_switch(terminal, words, hints, enabled, profile, capsule=capsule)

    probe = b"\x1b]7771;?;57526;57524\x1b\\\x1b_25a1;s\x1b\\\x1b[c"
    assert (probe in terminal.raw) == capsule
    if profile == "256":
        # Feed actual terminal replies through the PTY and the input decoder.
        # Once support is advertised both semicircles must be confirmed.
        before = check_hints(True)
        terminal.key(b"\x1b_25a1;s;fmt=vg\x1b\\\x1b[?62;4c")
        queries = b"\x1b_25a1;q;cp=e0b6\x1b\\\x1b_25a1;q;cp=e0b4\x1b\\"
        terminal.wait_until(lambda: queries in terminal.raw, "Missing semicircle queries")
        terminal.key(b"\x1b_25a1;q;cp=e0b6;status=system\x1b\\")
        terminal.settle()
        assert check_switch(terminal, words, hints, True, profile) == before
        terminal.key(b"\x1b_25a1;q;cp=e0b4;status=system\x1b\\")
        terminal.wait(switch_track(True, capsule=True))
        assert check_hints(True) == before

    track = check_hints(True)
    left, right = card_bounds(terminal.screen, track[0])
    check_row_hover(terminal, track[1], left, right, (track[0], right-3), profile)
    hover(terminal, *track)
    click(terminal, check_hints(True))
    terminal.wait("\ue0b6 ◌\ue0b4" if capsule else "░░◌")
    terminal.key(b" ?\r")
    # The footer remains visible and the waiting marker stays on the confirmed side.
    assert words["dashboard.footer.quit"] in terminal.screen.text().splitlines()[-1]
    preview.capture(terminal, output, "preference-save-pending", args)
    terminal.wait("write failed")
    preview.capture(terminal, output, "failed-write-restored", args)
    dismiss_toasts(terminal)
    point = check_hints(True)
    terminal.key(b"\x14")
    wait_switch_slide(terminal, point, False, capsule)
    click(terminal, check_hints(False))
    wait_switch_slide(terminal, point, True, capsule)
    check_hints(True)

    save_lan_toggle(terminal, words)
    terminal.wait(words["ports.confirmSave"])
    terminal.resize(40, 24)
    terminal.settle()
    # English values and Chinese labels can wrap across the modal's frame.
    review = re.sub(r"[\s│┃]", "", terminal.screen.text())
    for key in ("access.lanListenAddress", "access.lanSources", "access.lanAllSources",
                "access.lanAuth", "access.lanNoAccounts", "ports.back_edit", "ports.apply"):
        assert re.sub(r"\s", "", words[key]) in review, (key, terminal.screen.text())
    cancel_x, cancel_y = position(terminal, words["ports.back_edit"])
    enable_x, enable_y = terminal.screen.require_text(words["ports.apply"], first_row=cancel_y)
    assert (cancel_y, cancel_x) < (enable_y, enable_x)
    preview.capture(terminal, output, "allow-lan-confirm-40x24", args)
    terminal.key(b"\r")
    terminal.wait_absent(words["ports.reviewed"])
    terminal.resize(160, 45)
    terminal.settle()
    terminal.click_text(words["profile_settings.save"])
    terminal.wait(words["ports.confirmSave"])
    apply_settings_review(terminal, words)
    terminal.wait("http://" + words["settings.lanIP"] + ":7897")
    save_lan_toggle(terminal, words)
    terminal.wait_absent(words["ports.cancel"])
    terminal.wait("http://127.0.0.1:7897")
    click(terminal, position(terminal, words["settings.tab.network"]))
    terminal.wait(words["settings.tcpKeepAlive"])
    toggle_setting(terminal, words, "settings.ipv6", True, profile, capsule=capsule)
    toggle_setting(terminal, words, "settings.ipv6", False, profile, capsule=capsule)
    preview.capture(terminal, output, "settings-switches-160x45", args)

    terminal.resize(80, 24)
    terminal.settle()
    terminal.key(b"\x1b[H")
    terminal.settle()
    terminal.wait(words[hints])
    before = check_hints(True)
    preview.capture(terminal, output, "settings-switches-80x24", args)
    # The settings card overflows at this width. The two outer columns
    # stay outside the card even when the scrollbar is hidden.
    rail_x = terminal.screen.columns - 2
    assert "┃" in [row[rail_x] for row in terminal.screen.cells]
    toggle_setting(terminal, words, "settings.scrollbars", True, profile, capsule=capsule)
    assert all(row[rail_x] == " " for row in terminal.screen.cells[3:-1])
    preview.capture(terminal, output, "scrollbars-hidden-80x24", args)
    toggle_setting(terminal, words, "settings.scrollbars", False, profile, capsule=capsule)
    assert "┃" in [row[rail_x] for row in terminal.screen.cells]
    if profile == "truecolor":
        # A late OSC 7771 response with an empty right slot must switch
        # to pixels without moving the target, even on a known client.
        terminal.key(b"\x1b]7771;!;57526;\x07")
        terminal.wait(switch_track(True))
        assert check_switch(terminal, words, hints, True, profile) == before
        preview.capture(terminal, output, "missing-glyph-80x24", args)


def save_core_editor(terminal, words):
    # The descriptive text can also contain the translated word for Save.
    terminal.settle()
    _, button_y = position(terminal, words["ports.cancel"])
    click(terminal, terminal.screen.require_text(words["profile_settings.save"], first_row=button_y))


def open_keepalive(terminal, words):
    terminal.click_text(words["settings.tcpKeepAlive"])
    terminal.wait(words["keepalive.enable"])
    terminal.wait(words["settings.keepAliveIdle"])
    terminal.settle()


def check_keepalive_restart(preview, terminal, words, output, args):
    terminal.click_text(words["settings.tab.network"])
    terminal.wait(words["settings.tcpKeepAlive"])
    open_keepalive(terminal, words)
    preview.capture(terminal, output, "keepalive-edit", args)
    terminal.key(b"\t\x05\x1552")
    save_core_editor(terminal, words)
    terminal.wait(words["settings.keepAliveRestartTitle"])
    terminal.resize(40, 24)
    terminal.settle()
    body = re.sub(r"[\s│┃]", "", terminal.screen.text())
    for value in (words["settings.keepAliveIdle"], words["settings.seconds"] % "52",
                  words["ports.restart_warning"], words["ports.back_edit"], words["ports.apply_restart"]):
        assert re.sub(r"\s", "", value) in body, (value, terminal.screen.text())
    back_x, back_y = position(terminal, words["ports.back_edit"])
    apply_x, apply_y = position(terminal, words["ports.apply_restart"])
    assert (back_y, back_x) < (apply_y, apply_x)
    preview.capture(terminal, output, "keepalive-restart-40x24", args)
    terminal.key(b"\r")
    terminal.wait_absent(words["settings.keepAliveRestartTitle"])
    terminal.resize(160, 45)
    terminal.wait(words["keepalive.enable"])
    terminal.wait("52")
    save_core_editor(terminal, words)
    terminal.wait(words["ports.apply_restart"])
    terminal.click_text(words["ports.apply_restart"])
    terminal.wait_absent(words["settings.keepAliveRestartTitle"])
    dismiss_toasts(terminal)
    open_keepalive(terminal, words)
    terminal.wait("52")
    terminal.key(b"\x1b")
    terminal.wait_absent(words["keepalive.enable"])


def check_dns_override(preview, terminal, words, output, args):
    terminal.click_text(words["settings.dnsOverride"])
    terminal.wait(words["dns.enable"])
    terminal.key(b" ")
    terminal.wait(words["dns.upstreamRule"])
    # Keyboard selection and multiline paste in the real Bubbles textarea.
    terminal.key(b"\t\x1b[C\r")
    terminal.key(b"\t\x1b[C\x1b[C\r\t")
    terminal.paste("192.0.2.53\nhttps://resolver.example/dns-query")
    terminal.wait("resolver.example")
    preview.capture(terminal, output, "dns-override-160x45", args)
    terminal.resize(40, 24)
    preview.capture(terminal, output, "dns-override-40x24", args)
    # In monochrome the dialog border separates the two halves of a wrapped hint.
    assert "".join(words["dns.upstreamRule"].split()) in "".join(terminal.screen.text().replace("│", "").split())
    terminal.key(b"\t\t\r")
    terminal.wait_absent("resolver.example")
    terminal.resize(160, 45)
    terminal.wait("Fake-IP ❯")
    dismiss_toasts(terminal)
    assert "192.0.2.53" not in terminal.screen.text()
    terminal.click_text(words["settings.dnsOverride"])
    terminal.wait("resolver.example")
    terminal.key(b" ")
    save_core_editor(terminal, words)
    terminal.wait_absent(words["dns.enable"])
    terminal.wait(words["settings.dnsInherited"] + " ❯")
    dismiss_toasts(terminal)
    terminal.click_text(words["settings.dnsOverride"])
    terminal.wait(words["dns.enable"])
    terminal.key(b" ")
    terminal.wait("resolver.example")
    terminal.key(b"\x1b")
    terminal.wait_absent(words["dns.enable"])


def check_proxy_ports(preview, terminal, words, output, args, *, controller_port):
    click(terminal, position(terminal, words["settings.proxyPorts"]))
    terminal.wait(words["access.proxyTitle"])
    terminal.wait(words["access.tproxy"])
    terminal.settle()
    keys = ("mixed", "http", "socks", "redir", "tproxy")
    check_dialog_heading(terminal, words, "access.proxyTitle", "access.standard")
    fields = [check_port_row(terminal, words, key) for key in keys]
    assert len({(left, right) for left, right, _ in fields}) == 1, fields
    ys = [y for _, _, y in fields]
    assert ys == sorted(set(ys)), fields
    assert position(terminal, words["access.standard"])[1] < ys[0]
    assert ys[2] < position(terminal, words["access.transparent"])[1] < ys[3]
    check_wide_port_spacing(terminal, words, fields)
    preview.capture(terminal, output, "proxy-ports-wide", args)
    shuffle, switch = port_controls(terminal, fields[0])
    sx, sy = switch
    resting = terminal.screen.styles[sy][sx-2:sx+4]
    hover(terminal, *switch)
    assert terminal.screen.styles[sy][sx-2:sx+4] == resting, "switch hover changed the background"
    preview.capture(terminal, output, "proxy-ports-hover", args)
    hover(terminal, *shuffle)
    terminal.wait(words["access.randomPort"])
    preview.capture(terminal, output, "proxy-ports-shuffle", args)
    hover(terminal, fields[0][0], fields[0][2])
    terminal.wait_absent(words["access.randomPort"])
    tip_text = words["access.mixed.tooltip"][:12]
    label_x, label_y = position(terminal, words["access.mixed"])
    icon_x = terminal.screen.cells[label_y].index("ⓘ", label_x)
    hover(terminal, icon_x, label_y)
    terminal.wait(tip_text)
    preview.capture(terminal, output, "proxy-ports-tooltip", args)
    hover(terminal, label_x, label_y)
    terminal.wait_absent(tip_text)
    terminal.key(b"\x1bOP")  # F1 shows the focused field's explanation.
    terminal.wait(tip_text)
    terminal.key(b"\x1b")
    terminal.wait_absent(tip_text)
    terminal.wait(words["access.proxyTitle"])
    terminal.resize(200, 46)
    terminal.settle()
    wider = [check_port_row(terminal, words, key) for key in keys]
    assert len({(left, right) for left, right, _ in wider}) == 1, wider
    check_wide_port_spacing(terminal, words, wider)
    preview.capture(terminal, output, "proxy-ports-200x46", args)
    terminal.resize(120, 32)
    terminal.settle()
    check_port_frames(terminal, [check_port_row(terminal, words, key) for key in keys], framed=True)
    preview.capture(terminal, output, "proxy-ports-120x32", args)
    terminal.resize(80, 24)
    terminal.settle()
    compact = [check_port_row(terminal, words, key) for key in keys]
    check_port_frames(terminal, compact, framed=False)
    assert all(b[2] - a[2] >= 2 for a, b in zip(compact, compact[1:])), "adjacent switches touch"
    preview.capture(terminal, output, "proxy-ports-80x24", args)
    terminal.resize(40, 24)
    terminal.settle()
    mixed = check_port_row(terminal, words, "mixed")
    check_port_frames(terminal, [mixed], framed=False)
    left, right, _ = mixed
    terminal.wait(words["profile_settings.save"])
    preview.capture(terminal, output, "proxy-ports-40x24", args)
    for key in keys[1:]:
        # Only the mixed listener is enabled. Its shuffle and switch
        # precede the other rows' switches in keyboard order.
        terminal.key(b"\t\t\t" if key == "http" else b"\t")
        terminal.settle()
        field = check_port_row(terminal, words, key)
        check_port_frames(terminal, [field], framed=False)
        assert field[:2] == (left, right), (key, field)
    terminal.resize(40, 16)
    terminal.settle()
    check_port_frames(terminal, [check_port_row(terminal, words, "tproxy")], framed=False)
    terminal.wait(words["profile_settings.save"])
    preview.capture(terminal, output, "proxy-ports-40x16", args)
    terminal.resize(160, 45)
    terminal.settle()
    shuffle, switch = port_controls(terminal, fields[1])
    click(terminal, shuffle)
    terminal.settle()
    check_port_row(terminal, words, "http")
    click(terminal, switch)
    wait_switch_slide(terminal, switch, True, False)
    assert check_port_row(terminal, words, "http", enabled=True) == fields[1]
    http_left, http_right, http_y = fields[1]

    def http_value():
        return "".join(terminal.screen.cells[http_y][http_left+1:http_right]).strip()

    picked = "7890"
    for _ in range(3):
        click(terminal, shuffle)
        terminal.wait_until(lambda: http_value().isdigit() and http_value() != picked, "random port did not change")
        terminal.settle()
        picked = http_value()
        assert 1024 <= int(picked) <= 65535 and picked not in ("7897", controller_port)
        assert check_port_row(terminal, words, "http", value=picked, enabled=True) == fields[1]
        assert check_port_row(terminal, words, "socks") == fields[2], "next port moved after shuffle"
        check_wide_port_spacing(terminal, words, fields)
    preview.capture(terminal, output, "proxy-ports-random", args)
    click(terminal, switch)
    wait_switch_slide(terminal, switch, False, False)
    check_port_row(terminal, words, "http", value=picked, enabled=False)
    click(terminal, switch)
    wait_switch_slide(terminal, switch, True, False)
    check_port_row(terminal, words, "http", value=picked, enabled=True)
    click(terminal, ((http_left+http_right)//2, http_y))
    terminal.key(b"\x05\x1565536\r")
    terminal.wait(words["access.portRange"])
    _, error_y = position(terminal, words["access.portRange"])
    # A full-height field has a bottom border below the label/value row.
    assert error_y == position(terminal, words["access.http"])[1] + 2
    preview.capture(terminal, output, "proxy-ports-invalid", args)
    # An enabled port must be nonzero even after leaving the field.
    terminal.key(b"\x05\x150\t")
    terminal.settle()
    terminal.wait(words["access.portRange"])
    terminal.key(b"\x1b[Z\x05\x158880")
    terminal.wait_absent(words["access.portRange"])
    terminal.settle()
    terminal.wait("8880")
    preview.capture(terminal, output, "proxy-ports-save", args)
    terminal.key(b"\r")
    terminal.wait_absent(words["access.proxyTitle"])
    terminal.settle()
    port_summary = "7897 ❯"
    terminal.wait(port_summary)


def exercise(preview, binary, output, language, profile, args):
    if args.bind_only:
        for no_ips in (False, True):
            check_bind_address(preview, binary, output / ("manual" if no_ips else "options"),
                               language, profile, args, no_ips)
        print(f"PASS {language}/{profile}: bind address selection and manual fallback, access rules, 160x45 and 40x24", flush=True)
        return
    output.mkdir(parents=True)
    words = labels(language)
    report = output / "calls.json"
    terminal = fixture_terminal(preview, binary, report, language, profile, switches=args.switches_only,
                                keepalive=args.keepalive_only)
    try:
        terminal.wait("Settings preview")
        terminal.key(b"7")
        terminal.wait(words["settings.interface"])
        terminal.settle()
        if args.ports_only:
            check_proxy_ports(preview, terminal, words, output, args, controller_port="9097")
            terminal.exit()
            calls = json.loads(report.read_text())
            assert calls["port_applies"] == 1, calls
            print(f"PASS {language}/{profile}: proxy switches, random port, responsive layout and save", flush=True)
            return
        if args.icons_only:
            check_icons(preview, terminal, words, output, args)
            terminal.exit()
            calls = json.loads(report.read_text())
            assert calls["icon_saves"] == 2 and calls["icon_style"] == "basic", calls
            print(f"PASS {language}/{profile}: icon preview, save, icon spacing and return to basic", flush=True)
            return
        if args.dns_only:
            terminal.click_text(words["settings.tab.network"])
            terminal.wait(words["settings.dnsOverride"])
            check_dns_override(preview, terminal, words, output, args)
            terminal.exit()
            print(f"PASS {language}/{profile}: DNS modal, keyboard, paste, inherit and restore at 160x45 and 40x24", flush=True)
            return
        if args.keepalive_only:
            check_keepalive_restart(preview, terminal, words, output, args)
            terminal.exit()
            calls = json.loads(report.read_text())
            assert calls["core_changes"] == [["keep-alive-idle", "52"]], calls
            print(f"PASS {language}/{profile}: keepalive restart, default Back and explicit Apply at 40x24", flush=True)
            return
        if args.download_only:
            check_download_settings(preview, terminal, words, output, args)
            terminal.exit()
            print(f"PASS {language}/{profile}: download tabs, URL preview, connection test, Save and Cancel at 160x45 and 40x24", flush=True)
            return
        if args.switches_only:
            check_switch_interactions(preview, terminal, words, profile, output, args)
            terminal.exit()
            calls = json.loads(report.read_text())
            assert calls["hint_saves"] == 3 and not calls["hints_hidden"], calls
            assert calls["scrollbar_saves"] == 2 and not calls["scrollbars_hidden"], calls
            assert calls["core_changes"] == [["ipv6", "off"], ["ipv6", "on"]], calls
            assert calls["port_applies"] == 2, calls
            print(f"PASS {language}/{profile}: preference retry, LAN confirmation at 40x24, IPv6 controls and scrollbars at 80x24", flush=True)
            return
        for heading in ("settings.interface", "settings.mihomo", "settings.core"):
            terminal.wait(words[heading])
        port_summary = "7897 ❯"
        terminal.wait(port_summary)
        download = words["settings.downloadSettings"]
        method = words["wizard.method.direct"] + " ❯"
        version_x, version_y = position(terminal, words["settings.coreVersion"])
        manager_x, manager_y = position(terminal, words["settings.coreManager"])
        auto_x, auto_y = position(terminal, words["settings.autostart"])
        status_x, status_y = position(terminal, words["settings.coreStatus"])
        assert version_x == manager_x == auto_x == status_x and version_y < manager_y < auto_y < status_y
        assert "systemd" in "".join(terminal.screen.cells[manager_y][manager_x:])
        status = "".join(terminal.screen.cells[status_y][status_x:]).strip()
        assert "● " + words["dashboard.status.running"] in status, status
        assert status.rstrip("]").endswith(words["dashboard.action.restart"]), status
        check_switch(terminal, words, "settings.autostart", True, profile)
        download_x, download_y = position(terminal, download)
        editor_x, editor_y = position(terminal, words["settings.editor"])
        advanced_x, advanced_y = position(terminal, words["settings.advanced"])
        assert editor_x == download_x == advanced_x and editor_y < download_y < advanced_y
        assert download_x < version_x
        assert words["about.update"] not in terminal.screen.text()
        assert words["core_update.check"] not in "".join(terminal.screen.cells[version_y][version_x:])
        assert position(terminal, method)[1] == download_y
        assert "lazyclash doctor" not in terminal.screen.text()
        check_card_stacks(terminal, words, (("interface", "network"), ("mihomo", "core")))
        preview.capture(terminal, output, "settings-wide", args)
        left, right = card_bounds(terminal.screen, status_x)
        restart_x, restart_y = position(terminal, words["dashboard.action.restart"])
        assert restart_y == status_y
        check_row_hover(terminal, status_y, left, right, (restart_x, right-3), profile,
                        control_start=restart_x-1, row_only=(status_x, restart_x-2))
        hover(terminal, restart_x, status_y)
        preview.capture(terminal, output, "settings-restart-hover", args)
        logo = position(terminal, "lazyClash")
        about_x, about_y = position(terminal, words["about.title"])
        _, end = card_bounds(terminal.screen, about_x)
        row = "".join(terminal.screen.cells[about_y][about_x:end]).rstrip()
        assert row.endswith(" ❯"), row
        client_version = row[len(words["about.title"]):-2].strip()
        assert client_version, row
        terminal.click_text(words["about.title"])
        terminal.wait("github.com/tailscale-lan/lazyclash")
        terminal.wait("lazyclash " + client_version)
        terminal.wait(words["about.update"])
        assert words["client_update.checking"] not in terminal.screen.text()
        preview.capture(terminal, output, "about", args)
        terminal.key(b"q")
        terminal.wait_absent(words["about.update"])
        terminal.wait(words["settings.interface"])
        terminal.settle()
        click(terminal, logo)
        terminal.wait(words["about.update"])
        terminal.key(b"\x1b")
        terminal.wait(words["settings.interface"])
        terminal.settle()
        check_request_preferences(preview, terminal, words, output, args)
        click(terminal, (download_x, download_y))
        terminal.wait(words["wizard.method.accelerated"])
        preview.capture(terminal, output, "download-settings", args)
        terminal.key(b"\x1b")
        terminal.wait_absent(words["wizard.method.accelerated"])
        terminal.wait(words["settings.proxyAuth"])
        if not args.modals_only:
            check_section_shortcuts(preview, terminal, words, output, args)
            check_tab_strip(preview, terminal, words, profile, output, args)
        if args.tabs_only:
            terminal.exit()
            print("PASS %s/%s: row spacing, tab spacing, keyboard selection and pointer hover at 200x46, 189x46, 157x40 and 40x24" % (language, profile), flush=True)
            return
        check_proxy_auth(preview, terminal, words, output, args)
        if args.auth_only:
            terminal.exit()
            assert json.loads(report.read_text())["auth_changes"] == [2, 1, 0]
            print("PASS %s/%s: proxy users, editable passwords, review, persistence, cancel, removal and compact viewport" % (language, profile), flush=True)
            return
        # A tall single column lets the same terminal frame expose the entire reading order.
        terminal.resize(80, 80)
        terminal.settle()
        check_card_stacks(terminal, words, (("interface", "mihomo", "network", "core"),))
        preview.capture(terminal, output, "settings-single-column", args)
        terminal.resize(160, 45)
        terminal.settle()

        tab_y = position(terminal, words["settings.core"])[1]

        def select_tab(tab):
            click(terminal, position(terminal, words["settings.tab." + tab]))
            first_setting = {"access": "proxyPorts", "network": "ipv6", "resources": "geodataLoader"}
            terminal.wait(words["settings." + first_setting[tab]])
            terminal.settle()
            assert position(terminal, words["settings.core"])[1] == tab_y, "tab switch moved the next card"

        def wait_controller_switch(enabled):
            # The field group changes height before the switch finishes sliding.
            x, y = position(terminal, words["access.controlEnabled"])
            track = switch_track(enabled)
            terminal.wait_until(lambda: track in "".join(terminal.screen.cells[y][x:]),
                                "controller switch did not reach " + track, read_first=False)

        click(terminal, settings_gear(terminal, words["settings.externalControl"]))
        terminal.wait(words["access.controlTitle"])
        terminal.wait(words["access.controlEnabled"])
        check_dialog_heading(terminal, words, "access.controlTitle", "access.controlEnabled")
        terminal.wait("example-api-key")
        terminal.key(b" ")
        terminal.wait(words["access.controlReadOnly"])
        wait_controller_switch(False)
        terminal.wait_absent(words["access.random"])
        terminal.wait("127.0.0.1:9097")
        preview.capture(terminal, output, "external-control-paused-draft", args)
        terminal.key(b" ")
        terminal.wait(words["access.random"])
        wait_controller_switch(True)
        preview.capture(terminal, output, "external-control-wide", args)
        random_x, key_y = position(terminal, words["access.random"])
        copy_x, _ = terminal.screen.require_text("⧉", first_row=key_y, last_row=key_y+1)
        for x in (random_x, copy_x):
            assert terminal.screen.styles[key_y][x][1] == terminal.screen.styles[key_y-1][x][1], "Key actions should use the dialog background"
        terminal.click(random_x, key_y)

        # A partial redraw can already have replaced the first few characters.
        def full_key_visible():
            key_row = "".join(terminal.screen.cells[key_y])
            return "example-api-key" not in key_row and any(
                re.fullmatch(r"[A-Za-z0-9_-]{32}", word) for word in key_row.split())

        terminal.wait_until(full_key_visible, "random key was not displayed in full")
        terminal.key(b"\x1b")
        terminal.wait_absent(words["access.controlTitle"])
        click(terminal, settings_gear(terminal, words["settings.externalControl"]))
        terminal.wait("example-api-key")
        terminal.click_text(words["access.tlsSection"])
        terminal.wait(words["access.cert"])
        preview.capture(terminal, output, "external-control-tls", args)
        terminal.resize(40, 24)
        terminal.settle()
        terminal.wait(words["profile_settings.save"])
        preview.capture(terminal, output, "external-control-40x24", args)
        terminal.resize(160, 45)
        terminal.settle()
        terminal.click_text(words["access.address"])
        terminal.key(b"\x05\x15127.0.0.1:9098")
        terminal.wait("127.0.0.1:9098")
        terminal.key(b"\r")
        terminal.wait(words["ports.reviewed"])
        terminal.wait("127.0.0.1:9098")
        assert "example-api-key" not in terminal.screen.text(), "review displayed the API access key"
        preview.capture(terminal, output, "external-control-review", args)
        terminal.click_text(words["ports.apply_restart"])
        terminal.wait_absent(words["access.controlTitle"])
        dismiss_toasts(terminal)
        check_proxy_ports(preview, terminal, words, output, args, controller_port="9098")
        if args.modals_only:
            terminal.exit()
            calls = json.loads(report.read_text())
            assert calls["auth_changes"] == [2, 1, 0] and calls["port_applies"] == 2, calls
            print("PASS %s/%s: three access dialogs, TLS disclosure, responsive field layout, review, apply and cancel" % (language, profile), flush=True)
            return
        for host in (words["settings.lanIP"], "127.0.0.1"):
            save_lan_toggle(terminal, words)
            if host == words["settings.lanIP"]:
                terminal.wait(words["ports.confirmSave"])
                apply_settings_review(terminal, words)
            else:
                terminal.wait_absent(words["ports.cancel"])
            terminal.wait("http://" + host + ":7897")
        select_tab("network")
        terminal.wait(words["settings.tcpKeepAlive"])
        preview.capture(terminal, output, "settings-connections", args)
        tip_x, tip_y = position(terminal, words["settings.tcpConcurrent"])
        icon_x = terminal.screen.cells[tip_y].index("ⓘ", tip_x)
        tip_text = words["settings.tcpConcurrent.tooltip"][:8]
        hover(terminal, icon_x, tip_y)
        terminal.wait(tip_text)
        hover(terminal, tip_x, tip_y)
        terminal.wait_absent(tip_text)

        def set_number(key, value, formatted):
            click(terminal, position(terminal, words[key]))
            terminal.key(b"\x05\x15" + value.encode() + b"\r")
            terminal.wait(formatted)
            dismiss_toasts(terminal)

        check_dns_override(preview, terminal, words, output, args)
        open_keepalive(terminal, words)
        terminal.key(b"\t\x05\x1557\t\x05\x159")
        terminal.wait("57")
        preview.capture(terminal, output, "keepalive-edit", args)
        save_core_editor(terminal, words)
        terminal.wait_absent(words["keepalive.enable"])
        dismiss_toasts(terminal)
        switch_defaults = {
            "dashboard.interface.keyHints": True, "settings.scrollbars": True, "settings.autostart": True,
            "settings.ipv6": True, "settings.unifiedDelay": False,
            "settings.tcpConcurrent": False, "settings.storeFakeIP": False,
        }
        for key in ("dashboard.language.title", "settings.startPage", "settings.theme", "settings.iconStyle", *switch_defaults):
            x, y = position(terminal, words[key])
            row = terminal.screen.cells[y]
            left, right = card_bounds(terminal.screen, x)
            inset = 4 if key in ("settings.ipv6", "settings.unifiedDelay", "settings.tcpConcurrent", "settings.storeFakeIP") else 2
            assert x == left + inset and row[right-2:right] == [" ", " "], key
            if key in switch_defaults:
                check_switch(terminal, words, key, switch_defaults[key], profile)
            else:
                assert any(aligned_dropdown(line, right, profile) for line in terminal.screen.cells[y:y+2]), "misaligned dropdown: " + key

        toggle_setting(terminal, words, "settings.storeFakeIP", False, profile)
        select_tab("resources")
        terminal.wait(words["settings.geodataLoader"])
        for key in ("settings.logLevel", "settings.findProcessMode"):
            x, y = position(terminal, words[key])
            left, right = card_bounds(terminal.screen, x)
            assert x == left + 4 and aligned_dropdown(terminal.screen.cells[y], right, profile), key
        preview.capture(terminal, output, "settings-resources", args)
        click(terminal, check_switch(terminal, words, "settings.geoAutoUpdate", False, profile))
        dismiss_toasts(terminal)
        set_number("settings.geoUpdateInterval", "48", words["settings.hours"] % "48")
        open_setting_select(terminal, words, "settings.geodataLoader")
        terminal.click_text(select_option(terminal, words["settings.loaderStandard"]))
        dismiss_toasts(terminal)
        assert words["settings.etagHint"] not in terminal.screen.text()
        label_x, label_y = position(terminal, words["settings.etagSupport"])
        left, end = card_bounds(terminal.screen, label_x)
        track_x, _ = check_switch(terminal, words, "settings.etagSupport", True, profile)
        check_row_hover(terminal, label_y, left, end, (track_x, end-3), profile,
                        control_start=track_x, row_only=(track_x-1, label_x, end-1))
        hover(terminal, track_x, label_y)
        preview.capture(terminal, output, "settings-switch-hover", args)
        click(terminal, (label_x, label_y))
        check_switch(terminal, words, "settings.etagSupport", True, profile)
        select_tab("network")

        native = {"en": "English", "zh-Hans": "简体中文"}
        current = select_trigger(terminal, native[language])
        trigger_x, trigger_y = position(terminal, current)
        left, right = card_bounds(terminal.screen, trigger_x)
        styles = terminal.screen.styles[trigger_y]
        before = styles[trigger_x][1]
        row_background = styles[trigger_x - 4][1]
        if profile != "no-color":
            assert before != row_background, "closed dropdown should have a distinct background"
            assert styles[right-3][1] == before, "the value and arrow should share a background"
        for label in ("settings.startPage", "settings.theme", "settings.iconStyle"):
            _, y = position(terminal, words[label])
            assert aligned_dropdown(terminal.screen.cells[y], right, profile), "dropdown arrows are misaligned"
            assert terminal.screen.cells[y][trigger_x] not in (" ", ""), "dropdown values are misaligned"
        label_x, _ = position(terminal, words["dashboard.language.title"])
        check_row_hover(terminal, trigger_y, left, right, (trigger_x, right-3), profile,
                        control_start=trigger_x-1, row_only=(trigger_x-2, label_x, right-1))
        hover(terminal, trigger_x, trigger_y)
        preview.capture(terminal, output, "settings-select-hover", args)
        click(terminal, (label_x, trigger_y))
        terminal.settle()
        assert "▴" not in terminal.screen.cells[trigger_y][left:right], "clicking the label opened the dropdown"
        terminal.click_text(current)
        select_option(terminal, native[language], checked=True)
        terminal.key(b"\x1b")
        terminal.wait_absent("✓")
        terminal.resize(26, 24)
        terminal.settle()
        terminal.wait(current)
        label_x, label_y = position(terminal, words["dashboard.language.title"])
        trigger = position(terminal, current)
        # Wrapped selectors keep the same trailing edge as the other controls.
        left, right = card_bounds(terminal.screen, label_x)
        assert trigger[1] == label_y + 1 and aligned_dropdown(terminal.screen.cells[trigger[1]], right, profile), \
            "wrapped dropdown lost its right alignment below the label"
        preview.capture(terminal, output, "settings-wrapped-26x24", args)
        before = terminal.screen.styles[label_y][left][1]
        field = terminal.screen.styles[trigger[1]][trigger[0]]
        hover(terminal, label_x, label_y)
        if profile != "no-color":
            styles = terminal.screen.styles
            assert styles[label_y][left][1] == styles[trigger[1]][left][1] != before, "partial row hover"
            assert styles[trigger[1]][trigger[0]] == field, "label hover changed the dropdown"
        preview.capture(terminal, output, "settings-wrapped-label-hover-26x24", args)
        hover(terminal, *trigger)
        if profile != "no-color":
            styles = terminal.screen.styles
            assert styles[label_y][label_x][1] == styles[trigger[1]][left][1] != before, "wrapped label lost row hover"
        preview.capture(terminal, output, "settings-select-hover-26x24", args)
        click(terminal, trigger)
        select_option(terminal, native[language], checked=True)
        terminal.key(b"\x1b")
        terminal.wait_absent("✓")
        terminal.key(b"\t")
        terminal.key(b"\r")
        select_option(terminal, words["dashboard.page.overview"], checked=True)
        terminal.key(b"\x1b")
        terminal.wait_absent("✓")
        terminal.key(b"\t\t\t")  # Skip Theme and Icon style to focus the footer switch.
        terminal.settle()
        wrapped = position(terminal, switch_track(True))
        label = position(terminal, words["dashboard.interface.keyHints"].split()[0])
        assert wrapped[1] > label[1] and wrapped[0] == label[0] + 2, "switch did not wrap at the label inset"
        if profile == "no-color":
            assert terminal.screen.cells[label[1]][label[0]-2:label[0]] == ["›", " "]
            assert terminal.screen.cells[wrapped[1]][label[0]:wrapped[0]] == [" ", " "]
        else:
            assert terminal.screen.cells[wrapped[1]][label[0]:wrapped[0]] == ["›", " "]
        preview.capture(terminal, output, "switch-wrapped-26x24", args)
        click(terminal, wrapped)
        terminal.wait(switch_track(False))
        terminal.key(b"\x14")
        terminal.wait(switch_track(True))
        dismiss_toasts(terminal)
        terminal.resize(160, 45)
        terminal.settle()

        toggle_setting(terminal, words, "settings.ipv6", True, profile)
        toggle_setting(terminal, words, "settings.unifiedDelay", False, profile)
        preview.capture(terminal, output, "mihomo-settings-wide", args)
        toggle_setting(terminal, words, "settings.unifiedDelay", True, profile)

        select_tab("resources")
        terminal.click_text(select_trigger(terminal, "info"))
        select_option(terminal, "info", checked=True)
        for level in ("debug", "warning", "error", "silent"):
            select_option(terminal, level)
        preview.capture(terminal, output, "log-level-menu-wide", args)
        terminal.click_text(select_option(terminal, "debug"))
        debug_trigger = select_trigger(terminal, "debug")
        dismiss_toasts(terminal)

        select_tab("network")
        toggle_setting(terminal, words, "settings.tcpConcurrent", False, profile)
        open_keepalive(terminal, words)
        terminal.key(b" ")
        terminal.wait(words["settings.seconds"] % "57")
        terminal.wait(words["settings.seconds"] % "9")
        save_core_editor(terminal, words)
        terminal.wait_absent(words["keepalive.enable"])
        dismiss_toasts(terminal)

        select_tab("resources")
        toggle_setting(terminal, words, "settings.etagSupport", True, profile)

        open_setting_select(terminal, words, "settings.findProcessMode")
        select_option(terminal, words["settings.processAsNeeded"], checked=True)
        select_option(terminal, words["settings.processOff"])
        terminal.click_text(select_option(terminal, words["settings.processAlways"]))
        process_trigger = select_trigger(terminal, words["settings.processAlways"])
        dismiss_toasts(terminal)

        def check_canvas(rgb):
            if profile == "truecolor":
                color = tuple(bytes.fromhex(rgb))
                assert any(cell[1] == color for row in terminal.screen.styles for cell in row), rgb

        light = words["settings.theme.light"]
        dark = words["settings.theme.dark"]
        auto = words["settings.theme.auto"]
        dark_trigger = select_trigger(terminal, dark)
        terminal.click_text(dark_trigger)
        _, checked_y = position(terminal, select_option(terminal, dark, checked=True))
        assert position(terminal, select_option(terminal, light))[1] == checked_y - 1, "Light must precede Dark"
        assert position(terminal, select_option(terminal, auto))[1] == checked_y - 2, "Auto must precede Light"
        preview.capture(terminal, output, "theme-menu-wide", args)
        terminal.key(b"\x1b[A")
        terminal.key(b"\x1b")
        terminal.wait_absent("✓")
        terminal.wait(dark_trigger)

        terminal.key(b"\r")  # Canceling the dropdown returns focus to its trigger.
        select_option(terminal, dark, checked=True)
        terminal.key(b"\x1b[A")
        terminal.key(b"\r")
        light_trigger = select_trigger(terminal, light)
        check_canvas("eef2f5")
        # Keyboard focus is a marker in Mist. Hover can still fill that same row.
        x, y = position(terminal, light_trigger)
        left, right = card_bounds(terminal.screen, x)
        assert terminal.screen.cells[y][left] == "›", "theme lost its keyboard marker"
        check_row_hover(terminal, y, left, right, (x,), profile, control_start=x-1, row_only=(left, left+2))
        # In Mist, both the dropdown and the off rail must stand out from the row.
        x, y = position(terminal, process_trigger)
        left, right = card_bounds(terminal.screen, x)
        check_row_hover(terminal, y, left, right, (x,), profile, control_start=x-1, row_only=(left+4, right-1))
        hover(terminal, x, y)
        preview.capture(terminal, output, "settings-select-hover-light", args)
        x, y = check_switch(terminal, words, "settings.etagSupport", False, profile)
        check_row_hover(terminal, y, left, right, (x,), profile, control_start=x, row_only=(left+4, right-1))
        hover(terminal, *position(terminal, words["settings.etagSupport"]))
        preview.capture(terminal, output, "settings-row-hover-light", args)
        terminal.click_text(light_trigger)
        checked_x, checked_y = position(terminal, select_option(terminal, light, checked=True))
        pending_x, pending_y = position(terminal, select_option(terminal, auto))
        terminal.key(b"\x1b[A")
        terminal.settle()
        select_option(terminal, light, checked=True)
        select_option(terminal, auto)
        assert terminal.screen.cells[pending_y][pending_x-2] == "›", "light theme has no pending choice marker"
        assert terminal.screen.cells[checked_y][checked_x-2] == " ", "saved value retained the pending choice marker"
        mark = len(terminal.raw)
        terminal.key(b"\r")
        terminal.wait(words["settings.themeAuto"] % dark)
        terminal.settle()
        check_canvas("2e3842")
        assert b"\x1b]11;?" in terminal.raw[mark:], "Auto did not query the terminal background"
        terminal.send(b"\x1b]11;rgb:ffff/ffff/ffff\x07")
        terminal.wait(words["settings.themeAuto"] % light)
        check_canvas("eef2f5")
        terminal.key(b"\r")  # Reopen the theme control even when the language also reads Auto.
        select_option(terminal, auto, checked=True)
        terminal.click_text(select_option(terminal, dark))
        terminal.wait(dark_trigger)

        other = "zh-Hans" if language == "en" else "en"
        assert native[other] not in terminal.screen.text(), "closed language dropdown shows both languages"
        assert position(terminal, words["settings.startPage"])[1] == position(terminal, current)[1] + 2, "unexpected text below the language control"
        current_point = position(terminal, current)
        click(terminal, current_point)
        expanded = select_trigger(terminal, native[language], expanded=True)
        assert position(terminal, expanded) == current_point
        assert position(terminal, select_option(terminal, native[language], checked=True))[0] == current_point[0], "option label did not line up with the trigger"
        pending_option = select_option(terminal, native[other])
        pending_x, pending_y = position(terminal, pending_option)
        normal_style = terminal.screen.styles[pending_y][pending_x]
        preview.capture(terminal, output, "language-menu-wide", args)
        move = b"\x1b[B" if language == "en" else b"\x1b[A"
        terminal.key(move)
        terminal.settle()
        select_option(terminal, native[language], checked=True)
        select_option(terminal, native[other])
        assert terminal.screen.cells[pending_y][pending_x-2] == "›", "pending row lacks a visible cursor"
        if profile != "no-color":
            assert terminal.screen.styles[pending_y][pending_x][1] != normal_style[1], "pending row did not highlight"
        preview.capture(terminal, output, "language-menu-pending", args)
        terminal.key(b"\x1b")
        terminal.wait_absent(native[other])
        preview.capture(terminal, output, "language-focused", args)
        terminal.key(b"\r")
        select_option(terminal, native[language], checked=True)
        terminal.key(move)
        terminal.key(b"\r")
        click(terminal, current_point)  # The pending save disables the trigger.
        terminal.wait(labels(other)["settings.interface"])
        switched = select_trigger(terminal, native[other])
        terminal.settle()
        preview.capture(terminal, output, "language-switched", args)
        terminal.click_text(switched)
        select_option(terminal, native[other], checked=True)
        terminal.click_text(select_option(terminal, native[language]))
        terminal.wait(words["settings.interface"])
        terminal.settle()

        # The explanation is available from the icon and the focused switch,
        # including when the footer itself is hidden.
        x, y = check_switch(terminal, words, "dashboard.interface.keyHints", True, profile)
        label_x, _ = position(terminal, words["dashboard.interface.keyHints"])
        icon_x = terminal.screen.cells[y].index("ⓘ", label_x, x)
        tip_text = words["settings.keyHints.tooltip"][:8]
        assert tip_text not in terminal.screen.text()
        assert position(terminal, words["settings.theme"])[1] == y - 4
        assert position(terminal, words["settings.iconStyle"])[1] == y - 2
        hover(terminal, icon_x, y)
        terminal.wait(tip_text)
        preview.capture(terminal, output, "footer-hints-tooltip", args)
        hover(terminal, label_x, y)
        terminal.wait_absent(tip_text)
        focus(terminal, switch_track(True), words["dashboard.interface.keyHints"], words["navigation.controls.hideHints"])
        # The right margin is outside the four-cell switch.
        click(terminal, (x + 4, y))
        terminal.settle()
        check_switch(terminal, words, "dashboard.interface.keyHints", True, profile)
        click(terminal, (x + 3, y))
        wait_switch_slide(terminal, (x, y), False, False)
        check_switch(terminal, words, "dashboard.interface.keyHints", False, profile)
        preview.capture(terminal, output, "hints-hidden", args)
        terminal.key(b"?")
        terminal.wait(tip_text)
        terminal.key(b"\x1b")
        terminal.wait_absent(tip_text)
        terminal.key(b"\x14")
        wait_switch_slide(terminal, (x, y), True, False)
        check_switch(terminal, words, "dashboard.interface.keyHints", True, profile)

        # Completed preference Toasts can cover the right card's heading.
        # Close them through their real mouse targets before measuring layout.
        dismiss_toasts(terminal)

        select_tab("access")
        for width, height in SIZES:
            terminal.resize(width, height)
            terminal.settle()
            terminal.key(b"\x1b[H")
            terminal.settle()
            terminal.wait(words["settings.interface"])
            sidebar = sidebar_visible(width, height)
            left, right = (22, width - 4) if sidebar else (2, width - 3)
            columns = 2 if right - left + 1 >= 80 else 1
            title_x, title_y = position(terminal, words["settings.interface"])
            assert title_x == left + 2
            headings = "".join(terminal.screen.cells[title_y][left:right+1])
            assert (words["settings.mihomo"] in headings) == (columns == 2)
            tab_names = [words["settings.tab.access" + suffix] for suffix in ("", ".compact")]
            for y, row in enumerate(terminal.screen.cells[title_y:-1], title_y):
                cells = row[left:right+1]
                assert "┌" not in cells and "┐" not in cells, "card decorations in settings body"
                if "─" in cells or "━" in cells:
                    labels_row = "".join(terminal.screen.cells[y-1][left:right+1])
                    assert any(name in labels_row for name in tab_names), "unexpected separator outside the tab strip"
            preview.capture(terminal, output, "settings-%dx%d" % (width, height), args)

            # Scroll down and up in the body. The short view must reveal lower
            # groups; each Tab pass then reveals the exact focused control.
            before = terminal.screen.text()
            for _ in range(8):
                terminal.mouse_event(65, width - 4, height // 2 - 1)
            terminal.settle()
            if columns == 1:
                assert before != terminal.screen.text(), "wheel did not scroll the narrow Settings body"
            preview.capture(terminal, output, "scrolled-%dx%d" % (width, height), args)
            if width == 40:
                focus(terminal, current, words["dashboard.language.title"])
                terminal.key(b"\r")
                select_option(terminal, native[language], checked=True)
                preview.capture(terminal, output, "language-menu-compact", args)
                terminal.key(b"\x1b")
                terminal.wait_absent(native[other])
                focus(terminal, dark_trigger, words["settings.theme"])
                terminal.key(b"\r")
                select_option(terminal, dark, checked=True)
                preview.capture(terminal, output, "theme-menu-compact", args)
                terminal.key(b"\x1b")
                terminal.wait_absent("✓")
                focus(terminal, port_summary, words["settings.proxyPorts"], words["navigation.controls.editPorts"])
                terminal.key(b"\x1b[Z")  # The active tab precedes its pane.
                terminal.key(b"\x1b[C")
                focus(terminal, switch_track(False), words["settings.ipv6"])
                terminal.key(b"\r")
                dismiss_toasts(terminal)
                preview.capture(terminal, output, "mihomo-settings-40x16", args)
                terminal.key(b"\x1b[Z\x1b[C")  # Return to the strip, then open Runtime.
                focus(terminal, debug_trigger, words["settings.logLevel"])
                terminal.key(b"\r")
                select_option(terminal, "debug", checked=True)
                preview.capture(terminal, output, "log-level-menu-compact", args)
                terminal.key(b"\x1b")
                terminal.wait_absent("✓")
                terminal.settle()
                focus(terminal, process_trigger, words["settings.findProcessMode"])
                terminal.key(b"\r")
                select_option(terminal, words["settings.processAlways"], checked=True)
                preview.capture(terminal, output, "process-menu-40x16", args)
                terminal.key(b"\x1b")
                terminal.wait_absent("✓")
                terminal.key(b"\x1b[Z\x1b[Z\x1b[D\x1b[D")
                terminal.wait(port_summary)
            focus(terminal, method, download)
            preview.capture(terminal, output, "tab-download-%dx%d" % (width, height), args)
            if width == 40:
                # Reopening immediately verifies the trigger kept keyboard focus.
                for _ in range(2):
                    terminal.key(b"\r")
                    terminal.wait(words["wizard.method.accelerated"])
                    terminal.key(b"\x1b")
                    terminal.wait_absent(words["wizard.method.accelerated"])
            focus(terminal, port_summary, words["settings.proxyPorts"], words["navigation.controls.editPorts"])
            terminal.key(b"\r")
            terminal.wait(words["access.proxyTitle"])
            terminal.wait("7897")
            preview.capture(terminal, output, "ports-%dx%d" % (width, height), args)
            terminal.key(b"\x1b")
            terminal.wait_absent(words["access.proxyTitle"])
            terminal.settle()
            assert re.search(r"› +" + re.escape(words["settings.proxyPorts"]), terminal.screen.text()), "port return lost its trigger focus"
            for _ in range(8):
                terminal.mouse_event(64, width - 4, height // 2 - 1)
            terminal.key(b"\x1b[H")
            terminal.settle()

        # Logs remains reachable directly from the main navigation.
        terminal.key(b"6")
        terminal.wait("settings-pty readonly log")
        preview.capture(terminal, output, "navigation-open-logs", args)
        terminal.key(b"7")
        terminal.wait(words["settings.interface"])
        terminal.settle()
        preview.capture(terminal, output, "logs-return-settings", args)

        terminal.exit()
        calls = json.loads(report.read_text())
        assert calls["language_saves"] == 2 and calls["language"] == language, calls
        assert calls["hint_saves"] == 4 and not calls["hints_hidden"], calls
        assert calls["theme_saves"] == 3 and calls["theme"] == "dark", calls
        assert calls["core_changes"] == [["keep-alive-idle", "57"], ["keep-alive-interval", "9"],
                                         ["profile.store-fake-ip", "on"], ["geo-auto-update", "on"],
                                         ["geo-update-interval", "48"], ["geodata-loader", "standard"],
                                         ["ipv6", "off"], ["unified-delay", "on"],
                                         ["unified-delay", "off"], ["log-level", "debug"],
                                         ["tcp-concurrent", "on"], ["disable-keep-alive", "on"],
                                         ["etag-support", "off"], ["find-process-mode", "always"],
                                         ["ipv6", "on"]], calls
        assert calls["port_reads"] == len(SIZES) + 5, calls  # Includes reopening external control after cancel.
        assert calls["auth_changes"] == [2, 1, 0], calls
        assert calls["log_streams"] == 1, calls
        assert calls["service_changes"] == calls["mode_changes"] == 0 and calls["port_applies"] == 4, calls
        raw = bytes(terminal.raw)
        check_color_profile(raw, profile)
        (output / "pty.raw").write_bytes(raw)
        print("PASS %s/%s: equal-height tabs, proxy review, controller apply, LAN access, numeric values, resource controls, preferences, resize, focus and logs; %s" % (language, profile, json.dumps(calls)), flush=True)
    except Exception:
        preview.capture_failure(terminal, output, args)
        raise
    finally:
        terminal.cleanup()


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    scenario = parser.add_mutually_exclusive_group()
    scenario.add_argument("--icons-only", action="store_true", help="Verify icon preview, switching styles and sidebar spacing")
    scenario.add_argument("--switches-only", action="store_true", help="Verify pending, failed and confirmed slider actions")
    scenario.add_argument("--dns-only", action="store_true", help="Verify and capture the instance DNS override editor")
    scenario.add_argument("--keepalive-only", action="store_true", help="Verify the TCP keepalive restart confirmation")
    scenario.add_argument("--download-only", action="store_true", help="Verify and capture download methods, tests and saved selections")
    scenario.add_argument("--tabs-only", action="store_true", help="Verify and capture tab spacing, row spacing, focus and hover")
    scenario.add_argument("--auth-only", action="store_true", help="Verify and capture the proxy authentication editor")
    scenario.add_argument("--bind-only", action="store_true", help="Verify bind address choices, manual fallback and access rule summaries")
    scenario.add_argument("--ports-only", action="store_true", help="Verify proxy input, random port and listener switch rows")
    scenario.add_argument("--modals-only", action="store_true", help="Verify and capture all three port and access dialogs")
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
        for profile in args.profile or ("truecolor", "256", "no-color"):
            exercise(preview, args.binary, output / language / profile, language, profile, args)


if __name__ == "__main__":
    main()
