#!/usr/bin/env python3
"""Verify first-run installation guidance through a real controlling PTY.

Uses disposable XDG data directories. The production binary
shows inline guidance and its read-only version check, without installing
a core or starting a service. --test-binary selects an explicit in-memory Go
fixture that also exercises one-click installation and cancellation, with no
network, executable or service. Captures current VT screens and raw ANSI.
Optional --png redraws the actual PTY cell state with Pillow; these are not
native terminal-app screenshots.
"""
import argparse
import base64
import json
import os
from pathlib import Path
import re
import sys
import tempfile
import time
import uuid


from tui_layout import sidebar_visible

from pty_checks import RGB, check_color_profile
from pty_capture import (
    capture, capture_arguments, capture_failure, configure_fonts, png, save_snapshot,
)

import pty_driver as SMOKE
from pty_driver import StyledScreen, WRAPPER


SIZES = [(160, 45), (120, 32), (80, 24), (60, 20), (120, 18)]
FIRST_INSTALL_CASES = ("unsupported", "service-conflict", "start-port", "resolve-retry", "prepare-retry", "local-retry", "pinned", "import")
# Rounded tracks use coloured spaces and one optional internal end cap. The
# measured width must still cover the full track at 0%, in flight and at 100%.
TRACK = re.compile(r"[▂━─]{3,}|\ue0b6[ \ue0b4]{2,}\ue0b4")
FOCUS = r"›[ \t]*(?:[\[\ue0b6][ \t]*)?"


def settle(terminal):
    terminal.settle(description="PTY did not settle")


def assert_uninstalled(home):
    if (home / "installation").exists():
        raise AssertionError("PTY exercise installed a core")


def summary_card(screen):
    """Full-screen installs use the summary until a detailed result is needed."""
    return (body_edges(screen)[0] == 0
            and not re.search(r"GeoData  (?:已就绪|Ready) ", screen.text()))


def body_edges(screen):
    """The overview's first content column and exclusive right edge."""
    # A fresh install can occupy the whole terminal. Read the actual heading
    # since leaving setup and returning restores navigation at the same size.
    header = "".join(screen.cells[1 if screen.rows >= 24 else 0])
    if screen.columns >= 46 and screen.rows >= 16 and "概览" not in header and "Overview" not in header:
        return 0, screen.columns
    if sidebar_visible(screen.columns, screen.rows):
        return 22, screen.columns - 3
    return 2, screen.columns - 2


def expect_floating_card(screen):
    # These scenarios show the standard form or summary with a visible footer.
    left, right = body_edges(screen)
    if left == 0:
        return screen.columns >= 96 and screen.rows >= 31
    # The overview also reserves three rows for its title.
    return right - left >= 112 and screen.rows - 4 >= 34


def wide_setup(screen):
    return expect_floating_card(screen) and screen.columns >= 112


def check_card_bounds(screen):
    """Measure the card directly from its title and panel backgrounds."""
    left, right = body_edges(screen)
    body_top = 3 if left else 0
    assert "首次启动" not in screen.text() and "First start" not in screen.text(), screen.text()
    if left == 0:
        assert "lazyClash" not in screen.text(), screen.text()
    title_row = next(y for y in range(body_top, screen.rows)
                     if "".join(screen.cells[y][left:right]).strip())
    line = "".join(screen.cells[title_row][left:right])
    inset = len(line) - len(line.lstrip())
    if line.lstrip().startswith("▎"):
        inset += 2
    assert inset >= 2, line
    end = right - left - inset
    if expect_floating_card(screen):
        padding = 3 if wide_setup(screen) else 2
        panel = screen.styles[title_row][left + inset - 1][1]
        end = max(x for x in range(left, right) if screen.styles[title_row][x][1] == panel) + 1 - left - padding
        assert abs(right - left - end - inset) <= 1, line
        if wide_setup(screen):
            # The page must use the viewport without stretching controls
            # indefinitely on an ultrawide display.
            assert min(180, (right - left) * 4 // 5) <= end - inset <= 182, line
        else:
            assert screen.columns - 12 == end - inset, line
        for x in (left + inset - padding - 1, left + end + padding):
            assert screen.styles[title_row][x][1] != panel, (x, title_row, line)
        # Measure both gutters inside the body, excluding navigation and title.
        body_rows = range(body_top, screen.rows - 1)
        rows = [y for y in body_rows if screen.styles[y][left + inset - 1][1] == panel]
        top, bottom = rows[0], rows[-1]
        above, below = top - body_top, screen.rows - 2 - bottom
        if left:
            assert above >= 1 and 0 <= below - 2 * above <= 2, (top, bottom, screen.text())
        else:
            assert above >= 2 and abs(above - below) <= 1, (top, bottom, screen.text())
        if wide_setup(screen):
            assert bottom - top + 1 >= 17 and title_row == top + 2, screen.text()
            for y in (top, top + 1):
                assert not "".join(screen.cells[y][left:right]).strip(), screen.text()
                assert screen.styles[y][left + inset][1] == screen.styles[y][left + end - 1][1] == panel, screen.text()
        for y in body_rows:
            cells = screen.cells[y][left:right]
            margin = cells if y < top or y > bottom else cells[:inset - padding] + cells[end + padding:]
            assert not "".join(margin).strip(), (y, line, screen.text())
    else:
        # The full-width form caps at 120 columns. Equal gutters can cost one column.
        room = right - left - 4
        assert min(room, 119) <= end - inset <= min(room, 120), line
    return left + inset, left + end


def exercise_install_language(terminal, output, name, language, args):
    screen = terminal.screen
    destination, back = ("English", "简体中文") if language == "zh-Hans" else ("简体中文", "English")
    other = words("en" if language == "zh-Hans" else "zh-Hans")

    def footer(label):
        point = screen.require_text("L " + label, first_row=screen.rows - 1)
        assert list(screen.text_positions("L " + label)) == [point], screen.text()
        assert "S " not in "".join(screen.cells[-1]) and "Z " not in "".join(screen.cells[-1]), screen.text()
        assert screen.find_text(back if label == destination else destination) is None, screen.text()
        assert screen.find_text(label, last_row=screen.rows - 1) is None, screen.text()
        return point

    def hidden():
        assert all(screen.find_text(text) is None for text in ("F2", destination, back)), screen.text()

    shortcut = footer(destination)
    terminal.click_text(destination)
    terminal.wait(other["install_title"])
    terminal.wait(other["install"])
    capture(terminal, output, name + "-language", args)
    assert footer(back) == shortcut, screen.text()
    assert "v1.19.33" in screen.text(), screen.text()
    terminal.key(b"\x14")  # Ctrl+T
    terminal.wait_absent("L " + back)
    capture(terminal, output, name + "-hidden", args)
    hidden()
    terminal.key(b"l" if language == "zh-Hans" else b"L")  # Hidden shortcuts stay active.
    terminal.wait(words(language)["install_title"])
    settle(terminal)
    hidden()
    terminal.key(b"\x14")
    terminal.wait("L " + destination)
    settle(terminal)
    assert footer(destination) == shortcut, screen.text()
    assert "v1.19.33" in screen.text(), screen.text()


def exercise_install_layout(terminal, output, name, labels, profile, args):
    screen = terminal.screen
    assert "▀" not in screen.text() and "(-.-)" not in screen.text(), screen.text()
    if profile == "no-color":
        assert not summary_card(screen), screen.text()
        return
    size = (screen.columns, screen.rows)
    if size in SIZES or size == (239, 54):
        assert summary_card(screen) and body_edges(screen) == (0, screen.columns), screen.text()
    if not summary_card(screen):
        return
    point = screen.require_text(labels["install"])
    if size == (160, 45):
        for resized, suffix in (((239, 54), "-expanded"), ((80, 24), "-compact"), ((60, 20), "-narrow"), (size, "-restored")):
            terminal.resize(*resized)
            terminal.wait_until(lambda: labels["quit"] in "".join(screen.cells[-1]), "Resize did not reach the footer")
            capture(terminal, output, name + suffix, args)
            assert body_edges(screen) == (0, screen.columns), screen.text()
            check_install_frame(screen, labels, profile)
    assert screen.require_text(labels["install"]) == point, screen.text()
    assert re.search(FOCUS + re.escape(labels["install"]), screen.text()), screen.text()


def check_install_frame(screen, labels, profile, *, supported=True):
    text = screen.text()
    title = labels["install_title"]
    assert "▀" not in text and "(-.-)" not in text, text
    assert not re.search(r"\b[MSZ] ", "".join(screen.cells[-1])), text
    if supported:
        if labels["check_failed"] not in text and labels["cancelled"] not in text:
            assert labels["source_help"] in text, text
        for key in ("manual", "source", "network", "install"):
            assert labels[key] in text, (key, text)
    left, right = body_edges(screen)
    if supported and profile != "no-color" and right - left >= 46 and screen.rows - (4 if left else 1) >= 15:
        heading, end = check_card_bounds(screen)
        if wide_setup(screen):
            for key in ("environment", "manager", "optional"):
                assert labels[key] in text, (key, text)
            side = screen.require_text(labels["environment"])[0]
            assert side > screen.columns // 2, text
            for key in ("source", "network", "install"):
                assert screen.require_text(labels[key])[0] + SMOKE.cell_width(labels[key]) < side, text
        if expect_floating_card(screen):
            padding = 3 if wide_setup(screen) else 2
            left, right = heading - padding, end + padding
    else:
        right = min(right, left + 72)
        heading = left + (3 if right - left == 72 else 2)
    lines = screen.text().splitlines()
    row = next(y for y, line in enumerate(lines) if title in line)
    assert SMOKE.cell_width(lines[row].split(title)[0]) == heading, lines[row]
    if profile != "no-color":
        backgrounds = [cell[1] for cell in screen.styles[row]]
        if left == 0:
            assert backgrounds[0] == backgrounds[right - 1] == backgrounds[heading], backgrounds
        elif wide_setup(screen):
            assert backgrounds[left - 1] != backgrounds[left] == backgrounds[heading], backgrounds
            assert backgrounds[right - 1] != backgrounds[right], backgrounds
        else:
            assert backgrounds[left - 1] != backgrounds[left] == backgrounds[right - 1] != backgrounds[right], backgrounds


def exercise_pending_lookup(terminal, output, name, labels, profile, args, report):
    """The fixture releases this lookup only after the first usable frame."""
    screen = terminal.screen
    terminal.wait(labels["checking"])
    terminal.wait(labels["install"])
    terminal.wait_until(lambda: "L " in "".join(screen.cells[-1]), "Missing first-frame language switch",
                        read_first=False)
    # Inspect the complete stream up to the first usable frame. This catches
    # a discarded opening even if several frames arrive in the same PTY read.
    assert "▀" not in terminal.text(), "A landscape preceded the install form"
    check_install_frame(screen, labels, profile)
    point = screen.require_text(labels["install"])
    assert not re.search(FOCUS + re.escape(labels["install"]), screen.text()), screen.text()
    assert "v1.19.33" not in screen.text() and "Enter" not in "".join(screen.cells[-1]), screen.text()
    save_snapshot(terminal, output, name + "-first", args, transcript=True)
    terminal.key(b"\r")
    terminal.click(*point)
    # The unavailable primary action must not eat the next real input.
    focus_control(terminal, labels["checking"])
    terminal.key(b"\r")
    terminal.wait(labels["specific"])
    terminal.wait(labels["local"])
    capture(terminal, output, name + "-pending-options", args)
    terminal.key(b"\x1b")
    # A menu opening upwards can erase its options in an earlier PTY read
    # than the one restoring the selector and footer.
    terminal.wait_until(lambda: labels["specific"] not in screen.text() and
                        labels["checking"] in screen.text() and "L " in "".join(screen.cells[-1]),
                        "Closing the menu did not restore the pending lookup", read_first=False)
    Path(str(report) + ".checking").touch()
    terminal.wait("v1.19.33")
    settle(terminal)
    assert re.search(FOCUS + re.escape(labels["stable"]), screen.text()), screen.text()
    assert screen.require_text(labels["install"]) == point, screen.text()
    focus_control(terminal, labels["install"])


def focus_control(terminal, label):
    """Use the real focus order; focused controls may scroll into view."""
    def markers():
        return [(y, line) for y, line in enumerate(terminal.screen.text().splitlines()) if "›" in line]

    for _ in range(24):
        settle(terminal)
        if re.search(FOCUS + re.escape(label), terminal.screen.text()):
            return
        # A quiet PTY alone does not mean the previous Tab was rendered.
        # Wait for its focus change before another Tab can overshoot the target.
        before = markers()
        terminal.key(b"\t")
        terminal.wait_until(lambda: markers() != before, "Tab did not move focus towards " + label,
                            read_first=False)
    raise AssertionError("Control is not keyboard accessible: " + label + "\n" + terminal.screen.text())


def reveal_install_text(terminal, needle, rows_after=0):
    """Find a transfer row or footer in a compact, scrollable installation card."""
    def visible():
        lines = terminal.screen.text().splitlines()
        return any(needle in line and (not rows_after or row + rows_after < terminal.screen.rows - 1)
                   for row, line in enumerate(lines))

    settle(terminal)
    if visible():
        return
    terminal.key(b"\x1b[H")
    for _ in range(10):
        settle(terminal)
        if visible():
            return
        # A visible file name can still have its wrapped metrics below the
        # viewport. Scroll by one row so the whole transfer stays in view.
        terminal.key(b"\x1b[B" if needle in terminal.screen.text() else b"\x1b[6~")
    raise AssertionError(f"Cannot scroll to {needle!r}\n{terminal.screen.text()}")


def check_group_heading(terminal, labels, ready, *, downloading=False, downloaded=None):
    terminal.key(b"\x1b[H")
    if summary_card(terminal.screen) and downloaded is not None:
        terminal.wait(f'{labels["downloaded"]} {downloaded}/4')
        settle(terminal)
        lines = terminal.screen.text().splitlines()
        positions = []
        for name in ("geoip.metadb", "GeoSite.dat", "GeoIP.dat", "ASN.mmdb"):
            row = next(i for i, line in enumerate(lines) if name in line)
            match = TRACK.search(lines[row])
            assert match, lines[row]
            positions.append((row, SMOKE.cell_width(lines[row][:match.start()]), len(match.group())))
        first, x, width = positions[0]
        spacing = 2 if wide_setup(terminal.screen) else 1
        assert positions == [(first + i * spacing, x, width) for i in range(4)], positions
        return
    phase = labels["downloading"] + " · " if downloading else ""
    expected = f'GeoData  {phase}{labels["ready"]} {ready}/4'
    terminal.wait(expected)
    settle(terminal)
    lines = terminal.screen.text().splitlines()
    heading_index = next(i for i, line in enumerate(lines) if expected in line)
    heading = lines[heading_index]
    group_col = SMOKE.cell_width(heading.split("GeoData")[0])
    # The scrollbar can cross this separator in the expanded narrow view.
    # Only its own column may be nonblank, and only with a track or thumb.
    separator = terminal.screen.cells[heading_index + 1]
    right = body_edges(terminal.screen)[1]
    assert not "".join(separator[group_col:right - 1]).strip(), lines[heading_index + 1]
    assert separator[right - 1] in (" ", "│", "┃"), lines[heading_index + 1]
    assert "geoip.metadb" in lines[heading_index + 2], lines[heading_index + 2]
    bars = []
    for name in ("Mihomo", "geoip.metadb"):
        index = next(i for i, line in enumerate(lines) if name in line and labels["download_title"] not in line)
        line = lines[index]
        assert SMOKE.cell_width(line.split(name)[0]) == group_col + 2, line
        bar_line = index + int(not TRACK.search(line))
        match = TRACK.search(lines[bar_line])
        assert match, lines[bar_line]
        bars.append((bar_line - index, SMOKE.cell_width(lines[bar_line][:match.start()])))
    assert bars[0] == bars[1], bars
    if terminal.screen.columns <= 60:
        assert bars[0] == (1, group_col + 2), bars
    elif terminal.screen.columns >= 120:
        assert bars[0][0] == 0, bars


def check_ready_result_files(terminal, labels, output, name, args):
    summary = f'GeoData {labels["ready"]} 4/4'
    closed, opened = "▸ " + summary, "▾ " + summary
    focus_control(terminal, closed)
    files = ("geoip.metadb", "GeoSite.dat", "GeoIP.dat", "ASN.mmdb")
    assert all(filename not in terminal.screen.text() for filename in files), terminal.screen.text()
    terminal.key(b"\r")
    terminal.wait(opened)
    for filename in files:
        reveal_install_text(terminal, filename)
        line = next(line for line in terminal.screen.text().splitlines() if filename in line)
        assert "✓" in line and not TRACK.search(line), line
    capture(terminal, output, name + "-result-files", args)
    focus_control(terminal, opened)
    terminal.key(b"\r")
    terminal.wait(closed)
    settle(terminal)


def check_staged_files(terminal, labels, scenario):
    staged = "✓" if summary_card(terminal.screen) else labels["downloaded"]
    terminal.wait(staged)
    # The worker has finished the last transfer before publication can start.
    reveal_install_text(terminal, "ASN.mmdb")
    deadline = time.monotonic() + 3
    while not re.search(r"ASN\.mmdb[^\n]*" + staged, terminal.screen.text()):
        if time.monotonic() > deadline:
            raise AssertionError("Last transfer never reached staging\n" + terminal.screen.text())
        terminal.read(0.1)
    check_group_heading(terminal, labels, 0, downloaded=3 if scenario == "partial" else 4)
    terminal.wait(labels["preparing_geo"])
    for filename in ("geoip.metadb", "GeoSite.dat", "GeoIP.dat", "ASN.mmdb"):
        if scenario == "partial" and filename == "GeoSite.dat":
            continue
        reveal_install_text(terminal, filename)
        assert re.search(re.escape(filename) + r"[^\n]*" + staged, terminal.screen.text()), terminal.screen.text()


def check_installed_core(terminal, labels, profile, theme, status="installed"):
    lines = terminal.screen.text().splitlines()
    row = next(i for i, line in enumerate(lines) if "Mihomo" in line)
    if status == "installed":
        assert labels["geo_title"] in terminal.screen.text(), lines
        if summary_card(terminal.screen):
            assert labels[status] in lines[row], lines[row]
    else:
        row = next(i for i, line in enumerate(lines) if labels["complete"] in line)
        assert labels[status] in terminal.screen.text(), lines
    assert "✓" in lines[row], lines[row]
    if profile != "no-color":
        column = terminal.screen.cells[row].index("✓")
        if theme == "light":
            green = (0x34, 0x6a, 0x3a) if profile == "truecolor" else SMOKE.palette(22)
        else:
            green = (0x99, 0xc7, 0x94) if profile == "truecolor" else SMOKE.palette(114)
        assert terminal.screen.styles[row][column][0] == green, terminal.screen.styles[row][column]


def check_transfer_metrics(terminal, filename, percent, size, rate, eta=None):
    lines = terminal.screen.text().splitlines()
    index = next(i for i, line in enumerate(lines) if filename in line and percent in line)
    row = lines[index]
    assert percent in row, row
    if summary_card(terminal.screen):
        if filename == "Mihomo":
            assert "▂" in lines[index + 1] and size in lines[index + 2] and rate not in lines[index + 2], lines[index:index+3]
            title = next(line for line in lines if "下载速度" in line or "Download speed" in line)
            assert rate in title, title
            assert SMOKE.cell_width(title.split(rate)[0] + rate) == SMOKE.cell_width(row.split(percent)[0] + percent), (row, title)
        else:
            assert TRACK.search(row) and rate in row, row
            if terminal.screen.columns >= 80:
                assert size in row, row
            if eta:
                assert eta in terminal.screen.text(), terminal.screen.text()
        return
    if terminal.screen.columns <= 60:
        assert TRACK.search(lines[index + 1]), lines[index + 1]
        assert size in lines[index + 2] and rate in lines[index + 3], lines[index:index + 4]
        if eta:
            assert eta in lines[index + 3], lines[index + 3]
    elif terminal.screen.columns >= 120:
        assert TRACK.search(row) and row.index(percent) < row.index(size) < row.index(rate), row
        if eta and terminal.screen.columns >= 160:
            assert row.index(rate) < row.index(eta), row


def visible_tracks(screen):
    lines = screen.text().splitlines()
    tracks = {}
    for filename in ("Mihomo", "geoip.metadb", "GeoSite.dat", "GeoIP.dat", "ASN.mmdb"):
        for i, line in enumerate(lines):
            if filename not in line:
                continue
            for row in range(i, min(i + 2, len(lines))):
                bar = TRACK.search(lines[row])
                if bar:
                    tracks[filename] = (row + 1, SMOKE.cell_width(lines[row][:bar.start()]) + 1, len(bar.group()))
                    break
            if filename in tracks:
                break
    assert "Mihomo" in tracks, screen.text()
    return tracks


def elapsed_seconds(terminal, label):
    screen = terminal.screen.text()
    clocks = re.findall(re.escape(label) + r"\s+(\d+(?::\d{2}){1,2})", screen)
    assert len(clocks) == 1, screen
    seconds = 0
    for part in clocks[0].split(":"):
        seconds = seconds * 60 + int(part)
    return seconds


def check_clock_position(terminal, labels, placement):
    lines = terminal.screen.text().splitlines()
    pattern = re.compile(re.escape(labels["elapsed"]) + r" +(\d+(?::\d{2}){1,2})")
    clocks = [(i, match) for i, line in enumerate(lines) for match in pattern.finditer(line)]
    assert len(clocks) == 1, terminal.screen.text()
    row, match = clocks[0]
    columns = terminal.screen.columns
    right = columns if columns < 38 else body_edges(terminal.screen)[1] - 2
    if placement != "pinned" and summary_card(terminal.screen):
        heading, right = check_card_bounds(terminal.screen)
        if wide_setup(terminal.screen):
            if placement == "transfer":
                # Both panels end two rows below the cancel button and clock.
                panel = terminal.screen.styles[row][heading][1]
                for x in (heading, right - 1):
                    assert all(terminal.screen.styles[y][x][1] == panel for y in (row + 1, row + 2)), lines
                    assert terminal.screen.styles[row + 3][x][1] != panel, lines
            # The clock ends at the right padding of the progress column.
            styles = terminal.screen.styles[row]
            right = next(x for x in range(heading, right) if styles[x][1] != styles[heading][1]) - 3
    assert SMOKE.cell_width(lines[row][:match.end()]) == right, lines[row]
    if placement == "transfer":
        assert not terminal.screen.text().split("\n")[-1].strip(), terminal.screen.text()
        cancel = next((i for i, line in enumerate(lines) if labels["cancel"] in line), None)
        if cancel is not None:
            assert re.search(r"Esc +" + re.escape(labels["cancel"]), lines[cancel]), lines[cancel]
        if cancel is not None or summary_card(terminal.screen):
            assert row == cancel and lines[row].index(labels["cancel"]) < match.start(), terminal.screen.text()
        else:
            assert row < 3, terminal.screen.text()
    elif placement == "pinned":
        assert row < 3 and labels["complete"] not in terminal.screen.text(), terminal.screen.text()
    else:
        title = labels["download_title"] if placement == "wrapped" else labels["complete"]
        title_row = next(i for i, line in enumerate(lines) if title in line)
        if placement == "wrapped":
            assert row > title_row, terminal.screen.text()
        elif columns >= 80:
            assert row == title_row, terminal.screen.text()
        else:
            first_file = next(i for i, line in enumerate(lines) if "Mihomo" in line or "geoip.metadb" in line)
            assert title_row <= row < first_file, terminal.screen.text()
    return row


def words(language):
    return ({"overview": "概览", "complete": "安装完成", "install_title": "安装 Mihomo 内核", "absent": "未安装", "stopped": "已停止", "network_card": "代理设置",
             "install": "下载并安装", "elapsed": "已用时", "cancelled": "已取消安装",
             "installed": "已安装", "downloading": "下载中", "downloaded": "已下载", "ready": "已就绪", "missing": "部分订阅规则", "timeout": "连接超时",
             "profiles": "订阅", "quit": "q 退出", "details": "显示详情",
             "download_title": "正在下载 Mihomo", "geo_title": "正在下载 GeoData",
             "preparing_geo": "正在准备 GeoData",
             "source": "内核来源", "specific": "指定版本", "identifier": "版本标签",
             "local": "本地内核", "path": "可执行文件绝对路径", "configure": "配置下载方式",
             "network": "下载方式", "prefix": "加速地址", "mirror_hint": "输入可信镜像地址",
             "mirror_link": "候选镜像地址", "mirror_url": "https://lazyclash.pages.dev/guide/start/#候选镜像地址",
             "mirror_copy": "复制链接",
             "environment": "安装环境", "manager": "服务管理", "optional": "导入配置（可选）",
             "source_help": "也可以使用本机已有的内核", "manual": "安装后请手动启动内核",
             "checking": "正在查询版本…", "path_hint": "请输入以 / 开头",
             "check_failed": "版本查询失败", "change_method": "更改下载方式", "specify_file": "填写内核路径",
             "choices": ("直连", "GitHub 加速", "指定代理"), "retry": "重试", "view": "查看概览",
             "start": "启动内核", "starting": "正在启动", "running": "运行中",
             "refresh_failed": "服务状态刷新失败", "refresh": "刷新", "reading": "正在读取内核状态", "go_install": "前往安装",
             "save": "保存", "proxy": "代理服务器地址", "stable": "稳定版", "import": "导入订阅",
             "url": "订阅链接或配置文件路径", "conflict": "启动端口冲突", "manual_port": "手动修改",
             "start_port": "使用该端口启动", "cancel": "取消"}
            if language == "zh-Hans" else
            {"overview": "Overview", "complete": "Installation complete", "install_title": "Install Mihomo core", "absent": "Not installed", "stopped": "Stopped", "network_card": "Proxy Settings",
             "install": "Download and install", "elapsed": "Elapsed", "cancelled": "Installation canceled.",
             "installed": "Installed", "downloading": "Downloading", "downloaded": "Downloaded", "ready": "Ready", "missing": "Some subscription rules", "timeout": "Connection timed out",
             "profiles": "Profiles", "quit": "q Quit", "details": "Show details",
             "download_title": "Downloading Mihomo", "geo_title": "Downloading GeoData",
             "preparing_geo": "Preparing GeoData",
             "source": "Core source", "specific": "Specific version", "identifier": "Version tag",
             "local": "Local core", "path": "Absolute executable path", "configure": "Configure download method",
             "network": "Download method", "prefix": "Acceleration URL", "mirror_hint": "Trusted mirror URL",
             "mirror_link": "URLs", "mirror_url": "https://lazyclash.pages.dev/en/guide/start/#mirror-urls",
             "mirror_copy": "Copy link",
             "environment": "Installation environment", "manager": "Service manager", "optional": "Optional profile",
             "source_help": "Use a local Mihomo binary.", "manual": "Start Mihomo manually.",
             "checking": "Checking version…", "path_hint": "Enter an absolute",
             "check_failed": "Version check failed", "change_method": "Change download method", "specify_file": "Enter core path",
             "choices": ("Direct", "GitHub acceleration", "Custom proxy"), "retry": "Retry", "view": "View overview",
             "start": "Start core", "starting": "Starting", "running": "Running",
             "refresh_failed": "Could not refresh the service status", "refresh": "Refresh", "reading": "Reading core status", "go_install": "Go to installation",
             "save": "Save", "proxy": "Proxy server address", "stable": "Stable", "import": "Import subscription",
             "url": "Subscription URL or config path", "conflict": "Start port conflict", "manual_port": "Edit manually",
             "start_port": "Use this port and start", "cancel": "Cancel"})


def check_delayed_refresh(terminal, output, name, labels, report, args):
    reveal_install_text(terminal, labels["reading"])
    screen = terminal.screen.text()
    assert labels["stopped"] not in screen and labels["downloading"] not in screen, screen
    assert "Cancel GeoData download" not in screen and "取消 GeoData 下载" not in screen, screen
    finished = elapsed_seconds(terminal, labels["elapsed"])
    terminal.key(b"\x1b")  # The backend has already finished the installation.
    deadline = time.monotonic() + 2
    while time.monotonic() < deadline:
        terminal.read(0.15)
    assert elapsed_seconds(terminal, labels["elapsed"]) == finished, terminal.screen.text()
    capture(terminal, output, name + "-reading-status", args)
    Path(str(report) + ".refresh").touch()
    reveal_install_text(terminal, labels["refresh_failed"])
    focus_control(terminal, labels["refresh"])
    assert labels["start"] not in terminal.screen.text(), terminal.screen.text()
    capture(terminal, output, name + "-status-unknown", args)
    # The failure notification can cover the clock at any window size.
    terminal.click_text("×")
    terminal.wait_absent("×")
    terminal.key(b"\x1b[H")
    terminal.wait(labels["complete"])
    terminal.wait(labels["elapsed"])
    assert elapsed_seconds(terminal, labels["elapsed"]) == finished, terminal.screen.text()
    Path(str(report) + ".service").write_text("inactive")
    focus_control(terminal, labels["refresh"])
    terminal.key(b"\r")
    terminal.wait(labels["start"])
    terminal.wait_absent(labels["refresh_failed"])
    if "×" in terminal.screen.text():  # The failure notification can cover the pinned clock.
        terminal.click_text("×")
        terminal.wait_absent("×")


def check_external_changes(terminal, output, name, labels, report, args):
    service = Path(str(report) + ".service")
    service.write_text("active")
    Path(str(report) + ".watch").touch()
    terminal.wait(labels["running"])
    reveal_install_text(terminal, labels["view"])
    terminal.wait_absent(labels["start"])
    capture(terminal, output, name + "-externally-started", args)
    service.write_text("inactive")
    terminal.wait(labels["start"])
    capture(terminal, output, name + "-externally-stopped", args)
    terminal.key(b"3")
    terminal.wait_absent(labels["import"])
    service.write_text("absent")
    terminal.key(b"g")
    terminal.wait(labels["go_install"])
    terminal.click_text(labels["go_install"])
    terminal.wait(labels["install"])
    terminal.wait("v1.19.33")
    terminal.wait_absent(labels["import"])
    assert not re.search(FOCUS + re.escape(labels["start"]), terminal.screen.text()), terminal.screen.text()
    capture(terminal, output, name + "-externally-uninstalled", args)


def check_mirror_guide(terminal, labels, draft, output, name, args, *, click=False):
    before = len(terminal.raw)
    if click:
        terminal.click_text(labels["mirror_link"])
    else:
        terminal.key(b"\r")
    terminal.wait(labels["mirror_copy"])
    terminal.wait(labels["mirror_url"])
    capture(terminal, output, name + "-guide", args)
    if click:
        terminal.click_text(labels["mirror_copy"])
        copied = base64.b64encode(labels["mirror_url"].encode())
        terminal.wait_until(lambda: copied in terminal.raw[before:], "Missing guide dialog clipboard request",
                            require_complete=False)
    terminal.key(b"\x1b" if click else b"\r")
    terminal.wait_absent(labels["mirror_url"])
    terminal.wait(draft)
    if b"\x1b[?1049l" in terminal.raw[before:]:
        raise AssertionError("Mirror guide left the alternate screen")


def exercise_options(terminal, output, name, labels, args):
    original_size = terminal.screen.columns, terminal.screen.rows
    terminal.wait(labels["source"])
    terminal.wait(labels["network"])

    # With no saved address, selecting acceleration only opens the editor.
    terminal.click_text(labels["choices"][0])
    terminal.click_text("GitHub")
    terminal.wait(labels["prefix"])
    terminal.wait(labels["mirror_hint"])
    capture(terminal, output, name + "-inline-empty", args)
    terminal.click_text("GitHub")
    terminal.click_text(labels["choices"][0])
    terminal.wait_absent(labels["choices"][2])
    terminal.wait_absent(labels["prefix"])

    def configure_route():
        terminal.click_text(labels["choices"][0])
        terminal.wait(labels["choices"][2])
        terminal.key(b"\x1b[F")  # Last menu entry opens custom settings.
        terminal.key(b"\r")
        terminal.wait(labels["choices"][2])

    configure_route()
    for label in labels["choices"]:
        terminal.wait(label)
    capture(terminal, output, name + "-network-direct", args)
    terminal.key(b"\x1b[C")  # Direct -> GitHub acceleration
    terminal.wait(labels["prefix"])
    terminal.wait(labels["mirror_hint"])
    capture(terminal, output, name + "-network-empty", args)
    prefix = "https://pty.invalid/"
    terminal.enter_acceleration_url(prefix)
    capture(terminal, output, name + "-network-accelerated", args)
    terminal.key(b"\t")  # Clear address
    terminal.key(b"\t")  # View mirror URLs
    check_mirror_guide(terminal, labels, prefix, output, name, args)
    terminal.key(b"\t")  # Copy guide URL
    terminal.key(b"\r")
    copied = base64.b64encode(labels["mirror_url"].encode())
    terminal.wait_until(lambda: copied in terminal.raw, "Missing mirror guide clipboard request",
                        require_complete=False)
    terminal.key(b"\t")  # Preview full URL
    terminal.key(b"\r")
    for _ in range(12):
        settle(terminal)
        if "checksums.txt" in terminal.screen.text():
            break
        terminal.key(b"\x1b[B")
    terminal.wait("checksums.txt")
    capture(terminal, output, name + "-network-url-preview", args)
    terminal.key(b"\x1b[Z")  # Copy guide URL
    terminal.key(b"\x1b[Z")  # View mirror URLs
    terminal.key(b"\x1b[Z")  # Clear address
    terminal.key(b"\x1b[Z")  # Address field
    settle(terminal)
    for columns, rows in ((60, 20), (80, 24), (120, 32)):
        terminal.resize(columns, rows)
        settle(terminal)
        terminal.wait(prefix)
        terminal.key(b"x")
        terminal.wait(prefix + "x")
        terminal.key(b"\x7f")
        terminal.wait_absent(prefix + "x")
        capture(terminal, output, name + "-network-resize-%dx%d" % (columns, rows), args)
    terminal.key(b"\x1b")
    terminal.wait_absent(labels["prefix"])
    # Reopening must restore the applied direct method and discard the draft.
    configure_route()
    terminal.wait_absent(prefix)
    terminal.wait_absent(labels["prefix"])
    capture(terminal, output, name + "-network-discarded", args)
    terminal.click_text(labels["choices"][2])
    terminal.wait(labels["proxy"])
    terminal.key(b"\t")
    proxy_url = "socks5://127.0.0.1:18080"
    terminal.key(proxy_url.encode())
    terminal.wait(proxy_url)
    capture(terminal, output, name + "-network-proxy", args)
    terminal.click_text(labels["save"])
    terminal.wait_absent(labels["choices"][1])
    terminal.wait(labels["choices"][2])
    terminal.wait("v1.19.33")
    capture(terminal, output, name + "-network-applied", args)
    terminal.resize(*original_size)
    settle(terminal)
    terminal.click_text("v1.19.33")
    terminal.wait(labels["specific"])
    terminal.key(b"\x1b[B")
    terminal.key(b"\r")
    terminal.wait(labels["identifier"])
    terminal.key(b"v1.19.32")
    terminal.wait("v1.19.32")
    capture(terminal, output, name + "-specific", args)
    terminal.click_text(labels["specific"])
    terminal.wait(labels["local"])
    terminal.key(b"\x1b[F")
    terminal.key(b"\r")
    terminal.wait(labels["path"])
    # The editor owns both cases of the setup shortcuts.
    terminal.key(b"/opt/")
    for letter in "lLsSzZ":
        terminal.key(letter.encode())
    terminal.wait("/opt/lLsSzZ")
    terminal.wait_absent(labels["identifier"])
    capture(terminal, output, name + "-local", args)
    # Both inputs are drafts. Leave input editing before the shared page
    # navigation and exit checks, so their shortcuts do not enter the path.
    terminal.key(b"\x1b")


def check_start_action(screen, labels):
    start = re.search(FOCUS + re.escape(labels["start"]), screen)
    assert start and labels["view"] not in screen and screen.index(labels["import"]) < start.start(), screen


def exercise_first_install(terminal, output, name, labels, args, report, scenario, expected):
    if scenario == "unsupported":
        for key in (b"i", b"b", b"\t", b"\r"):
            terminal.key(key)
            settle(terminal)
            screen = terminal.screen.text()
            assert labels["checking"] not in screen and labels["install"] not in screen, screen
        terminal.key(b"\x1b")
        terminal.key(b"1")
        expected["checks"] = 0
        return
    if scenario == "start-port":
        screen = terminal.screen.text()
        assert "127.0.0.1:7897" not in screen and labels["conflict"] not in screen, screen
    if scenario == "local-retry":
        terminal.key(b"b")
        terminal.wait(labels["path"])
        terminal.key(b"/opt/mihomo")
        terminal.wait("/opt/mihomo")
    elif scenario == "pinned":
        reveal_install_text(terminal, labels["stable"])
        terminal.click_text(labels["stable"])
        terminal.wait(labels["specific"])
        terminal.key(b"\x1b[B")
        terminal.key(b"\r")
        terminal.wait(labels["identifier"])
        terminal.key(b"v1.19.32")
        terminal.wait("v1.19.32")
        capture(terminal, output, name + "-specific", args)
    else:
        focus_control(terminal, labels["install"])
    # No transfer checkpoint is needed for these interaction cases.
    for stage in ("download", "geo"):
        Path(str(report) + "." + stage).touch()
    terminal.key(b"\r")
    expected.update(resolves=int(scenario != "local-retry"), prepares=1, installs=1)
    if scenario == "service-conflict":
        expected["installs"] = 0
        terminal.wait("lazyclash-mihomo.service")
        terminal.wait("lazyclash core uninstall")
        settle(terminal)
        assert labels["install"] not in terminal.screen.text()
        if terminal.screen.columns >= 112 and terminal.screen.rows >= 34 and summary_card(terminal.screen):
            terminal.wait(labels["environment"])
        capture(terminal, output, name + "-blocked", args)
        terminal.key(b"\r")
        terminal.wait_absent("lazyclash-mihomo.service")
        terminal.wait(labels["install"])
        return
    if scenario in ("resolve-retry", "prepare-retry", "local-retry"):
        failed = "resolve" if scenario == "resolve-retry" else "prepare"
        terminal.wait("fixture " + failed + " failed")
        capture(terminal, output, name + "-failed-stage", args)
        focus_control(terminal, labels["retry"])
        terminal.key(b"\r")
        expected[failed + "s"] += 1
    terminal.wait(labels["import"])
    settle(terminal)
    screen = terminal.screen.text()
    check_start_action(screen, labels)
    capture(terminal, output, name + "-result", args)
    if scenario == "start-port":
        assert "127.0.0.1:7897" not in screen and labels["conflict"] not in screen, screen
        terminal.key(b"\r")
        expected["starts"] = 1
        terminal.wait(labels["conflict"])
        terminal.wait("7898")
        terminal.wait(labels["manual_port"])
        terminal.wait(labels["start_port"])
        settle(terminal)
        screen = terminal.screen.text()
        assert re.search(FOCUS + re.escape(labels["cancel"]), screen), screen
        capture(terminal, output, name + "-conflict", args)
        terminal.key(b"\r")
        terminal.wait_absent(labels["conflict"])
        terminal.wait(labels["import"])
        terminal.key(b"\x1b")
    elif scenario == "import":
        terminal.key(b"\x1b[Z")
        focus_control(terminal, labels["import"])
        terminal.key(b"\r")
        terminal.wait(labels["url"])
        if sidebar_visible(terminal.screen.columns, terminal.screen.rows):
            terminal.wait_until(lambda: terminal.screen.find_text(labels["overview"], last_column=20),
                                "The subscription page did not restore the sidebar")
        terminal.wait_absent(labels["complete"])
        assert "▀" not in terminal.screen.text(), terminal.screen.text()
        capture(terminal, output, name + "-input", args)
        terminal.key(b"/tmp/onboarding-subscription.yaml")
        # A narrow input scrolls to the end. The fixture checks the complete submitted path.
        terminal.wait("subscription.yaml")
        terminal.key(b"\r\r")  # Both submissions precede the validation result.
        terminal.wait_absent(labels["complete"])
        capture(terminal, output, name + "-importing", args)
        Path(str(report) + ".import").touch()
        terminal.wait("First subscription")
        terminal.wait_absent(labels["complete"])
        capture(terminal, output, name + "-imported", args)
        expected["imports"] = 1
        terminal.key(b"1")
        terminal.wait(labels["stopped"])
        terminal.wait_absent(labels["complete"])
    else:
        terminal.key(b"\x1b")
        terminal.wait(labels["stopped"])


def run(binary, output, language, profile, sizes, args, scenario):
    labels = words(language)
    with tempfile.TemporaryDirectory(prefix="lazyclash-onboarding-pty-") as temporary:
        home = Path(temporary) / "lazyclash"
        for columns, rows in sizes:
            name = "%s-%s-%sx%s-%s" % (language, profile, columns, rows, scenario)
            if args.theme == "light":
                name += "-light"
            report = Path(temporary) / (name + "-calls.json")
            if args.test_binary:
                environment = {"LAZYCLASH_INSTALL_PTY_REPORT": str(report),
                               "LAZYCLASH_INSTALL_PTY_SCENARIO": scenario,
                               "LAZYCLASH_INSTALL_PTY_THEME": args.theme,
                               "LAZYCLASH_INSTALL_PTY_LANGUAGE": language}
                if scenario in ("options", "mirror"):
                    environment["SSH_CONNECTION"] = "192.0.2.1 2222 192.0.2.2 22"
                terminal = SMOKE.Terminal.fixture(
                    binary, "TestInstallFlowPTYFixture", environment=environment, language=language,
                    profile=profile, screen_type=StyledScreen, columns=columns, rows=rows)
            else:
                command = [sys.executable, "-c", WRAPPER, str(columns), str(rows), profile, language,
                           "/usr/bin/env", f"XDG_DATA_HOME={temporary}", f"XDG_CONFIG_HOME={temporary}/config", str(binary), "--lang", language]
                terminal = SMOKE.Terminal(command)
                terminal.screen = StyledScreen(columns, rows)
            expected = {"checks": 1, "resolves": 0, "prepares": 0, "installs": 0, "starts": 0, "imports": 0}
            try:
                terminal.wait(labels["install_title"])
                terminal.wait(labels["absent"])
                if scenario == "phases":
                    exercise_pending_lookup(terminal, output, name, labels, profile, args, report)
                expected_hint = "Enter" if columns < 54 else labels["quit"]
                terminal.wait_until(lambda: expected_hint in "".join(terminal.screen.cells[-1]),
                                    f"Missing setup hint {expected_hint}", read_first=False)
                if scenario == "unsupported":
                    terminal.wait("Linux")
                elif scenario in ("check-retry", "check-local", "pinned"):
                    actions = [labels[key] for key in ("change_method", "specify_file", "retry")]
                    if scenario == "check-local":
                        terminal.wait(labels["checking"])
                        capture(terminal, output, name + "-checking", args)
                        for label in actions:
                            assert label not in terminal.screen.text(), terminal.screen.text()
                        Path(str(report) + ".checking").touch()
                    terminal.wait(labels["check_failed"])
                    for label in actions:
                        terminal.wait(label)
                    text = terminal.screen.text()
                    positions = [text.index(label) for label in actions]
                    assert positions == sorted(positions), text
                    assert "Fixture version check failed" not in text, text
                else:
                    terminal.wait(labels["install"])
                    if args.test_binary:
                        terminal.wait("v1.19.33")
                if args.test_binary and scenario in ("cancel", "resume"):
                    # Do not settle, move focus, send a skip key or wait on a timer.
                    # The first focused frame must accept one Enter or one click.
                    terminal.wait_until(lambda: re.search(FOCUS + re.escape(labels["install"]), terminal.screen.text()),
                                        "First ready frame did not focus the install button", read_first=False)
                    save_snapshot(terminal, output, name + "-initial", args, transcript=True)
                else:
                    capture(terminal, output, name + "-initial", args)
                check_install_frame(terminal.screen, labels, profile, supported=scenario != "unsupported")
                if scenario == "phases" and summary_card(terminal.screen):
                    check_card_bounds(terminal.screen)
                    initial_body_edges = body_edges(terminal.screen)
                screen = terminal.screen.text()
                if labels["network_card"] in screen:
                    raise AssertionError("Fresh overview displayed an installed-only card")
                # The compact footer keeps the focused action ahead of global hints.
                if expected_hint not in screen.splitlines()[-1]:
                    raise AssertionError(f"{expected_hint} hint is not in the final terminal row")
                if scenario in FIRST_INSTALL_CASES:
                    exercise_first_install(terminal, output, name, labels, args, report, scenario, expected)
                elif scenario == "mirror":
                    terminal.wait(labels["choices"][1])
                    # The text input scrolls to the end of long values on narrow terminals.
                    draft = "mirror.test/" if columns <= 60 else "https://mirror.test/"
                    terminal.wait(draft)
                    check_mirror_guide(terminal, labels, draft, output, name, args, click=True)
                    terminal.click_text(labels["choices"][1])
                    terminal.wait(labels["choices"][0])
                    terminal.click_text(labels["choices"][0])
                    terminal.wait_absent("mirror.test/")
                    terminal.wait("v1.19.33")
                    expected["checks"] = 2
                elif scenario == "options":
                    exercise_options(terminal, output, name, labels, args)
                    expected["checks"] = 2
                elif scenario == "check-local":
                    terminal.click_text(labels["specify_file"])
                    terminal.wait(labels["path"])
                    terminal.wait("/usr/local/bin/mihomo")
                    terminal.wait_absent(labels["check_failed"])
                    terminal.wait_absent(labels["path_hint"])
                    capture(terminal, output, name + "-file-empty", args)
                    terminal.key(b"opt/mihomo")
                    terminal.wait(labels["path_hint"])
                    capture(terminal, output, name + "-file-relative", args)
                    terminal.key(b"\x01/")  # Prefix the existing draft with a slash.
                    terminal.wait("/opt/mihomo")
                    terminal.wait_absent(labels["path_hint"])
                    capture(terminal, output, name + "-file-path", args)
                    terminal.key(b"\x1b")
                elif args.test_binary:
                    if scenario == "check-retry":
                        terminal.click_text(labels["change_method"])
                        focus_control(terminal, labels["choices"][0])
                        terminal.key(b"\r")  # Open the focused download-method selector.
                        terminal.wait(labels["choices"][2])
                        terminal.key(b"\x1b")
                        terminal.wait_absent(labels["choices"][2])
                        terminal.wait(labels["check_failed"])
                        focus_control(terminal, labels["retry"])
                        terminal.key(b"\r")
                        terminal.wait("v1.19.33")
                        terminal.wait_absent(labels["check_failed"])
                        expected["checks"] = 2
                        capture(terminal, output, name + "-retried", args)
                        focus_control(terminal, labels["install"])
                    if scenario == "phases":
                        exercise_install_language(terminal, output, name, language, args)
                        focus_control(terminal, labels["install"])
                        exercise_install_layout(terminal, output, name, labels, profile, args)
                        terminal.key(b"\r")
                    elif scenario == "cancel":
                        terminal.key(b"\r")
                    else:
                        terminal.click_text(labels["install"])
                    terminal.wait(labels["elapsed"])
                    # Verify the default viewport before any Home or scrolling.
                    terminal.wait("60%")
                    settle(terminal)
                    summary = summary_card(terminal.screen)
                    if summary:
                        screen = terminal.screen.text()
                        for item in ("Mihomo", "12.0 / 20.0 MiB", "2.0 MiB/s", "下载速度" if language == "zh-Hans" else "Download speed"):
                            assert item in screen, screen
                        assert "geoip.metadb" not in screen and "▀" not in screen, screen
                        assert "S " not in screen.splitlines()[-1] and "Z " not in screen.splitlines()[-1], screen
                        if scenario == "phases":
                            check_card_bounds(terminal.screen)
                            assert body_edges(terminal.screen) == initial_body_edges, screen
                    else:
                        check_group_heading(terminal, labels, 0)
                    check_transfer_metrics(terminal, "Mihomo", "60%", "12.0 / 20.0 MiB", "2.0 MiB/s")
                    download_heading = labels["download_title"]
                    terminal.wait(download_heading)
                    clock_row = check_clock_position(terminal, labels, "transfer")
                    if scenario == "slow-stall" and elapsed_seconds(terminal, labels["elapsed"]) == 0:
                        terminal.wait(labels["elapsed"] + " 0:01")
                    core_elapsed = elapsed_seconds(terminal, labels["elapsed"])
                    capture(terminal, output, name + "-download", args)
                    if scenario == "phases":
                        tracks = visible_tracks(terminal.screen)
                        # Kitty identifies repeats; legacy terminals send ordinary CRs.
                        terminal.key(b"\x1b[13;1:2u\r\r")
                    if scenario == "success" and (columns, rows) == (60, 20):
                        for small_width in (38, 20):
                            terminal.resize(small_width, rows)
                            settle(terminal)
                            terminal.key(b"\x1b[H")
                            terminal.wait(labels["download_title"])
                            settle(terminal)
                            check_clock_position(terminal, labels, "wrapped")
                            capture(terminal, output, f"{name}-clock-{small_width}x{rows}", args)
                        terminal.resize(columns, rows)
                        reveal_install_text(terminal, "60%")
                    expected.update(resolves=1, prepares=1, installs=1)
                    if scenario != "cancel":
                        Path(str(report) + ".download").touch()
                        if scenario == "phases":
                            titles = (("正在解压", "正在检查可执行文件", "正在安装 Mihomo") if language == "zh-Hans"
                                      else ("Extracting", "Checking executable", "Installing"))
                            for stage, label in zip(("extract", "verify", "deploy"), titles):
                                terminal.wait(label)
                                # A PTY read may end after the title, before the archive row.
                                staged = "已下载" if language == "zh-Hans" else "Downloaded"
                                terminal.wait(staged)
                                archive = next(line for line in terminal.screen.text().splitlines() if "Mihomo" in line and staged in line)
                                assert "✓" not in archive and staged in archive, archive
                                capture(terminal, output, name + "-" + stage, args)
                                assert visible_tracks(terminal.screen) == tracks, terminal.screen.text()
                                assert check_clock_position(terminal, labels, "transfer") == clock_row
                                Path(str(report) + "." + stage).touch()
                        if scenario in ("resume", "restart"):
                            terminal.wait("Mihomo 安装包下载中断" if language == "zh-Hans" else "Mihomo package download interrupted")
                            for label in (labels["change_method"], labels["retry"]):
                                terminal.wait(label)
                            capture(terminal, output, name + "-interrupted", args)
                            terminal.click_text(labels["retry"])
                            terminal.wait(labels["download_title"])
                            terminal.wait("60%" if scenario == "resume" else "5%")
                            capture(terminal, output, name + "-retry-transfer", args)
                            expected["installs"] = 2
                            Path(str(report) + ".retry").touch()
                        terminal.key(b"\x1b[H")
                        terminal.wait("75%")
                        if scenario == "phases" and summary:
                            terminal.wait(labels["geo_title"])
                            settle(terminal)
                            check_card_bounds(terminal.screen)
                            assert body_edges(terminal.screen) == initial_body_edges, terminal.screen.text()
                        check_group_heading(terminal, labels, 0, downloading=True, downloaded=0)
                        check_installed_core(terminal, labels, profile, args.theme)
                        assert check_clock_position(terminal, labels, "transfer") == clock_row
                        if scenario == "phases" and not summary:
                            assert visible_tracks(terminal.screen) == tracks, terminal.screen.text()
                        geo_elapsed = elapsed_seconds(terminal, labels["elapsed"])
                        assert geo_elapsed >= core_elapsed, terminal.screen.text()
                        reveal_install_text(terminal, "25%")
                        capture(terminal, output, name + "-geodata", args)
                        if "ASN.mmdb" not in terminal.screen.text():
                            terminal.key(b"\x1b[F")
                        for filename in ("GeoIP.dat", "ASN.mmdb"):
                            terminal.wait(filename)
                        if scenario == "slow-stall":
                            terminal.key(b"\x1b[H")
                            reveal_install_text(terminal, "GeoSite.dat", rows_after=3 if columns <= 60 and not summary else 0)
                            Path(str(report) + ".sample").touch()
                            eta = "约剩" if language == "zh-Hans" else "min left"
                            idle = "秒未收到数据" if language == "zh-Hans" else "No data for"
                            terminal.wait(eta)
                            terminal.wait("KiB/s")
                            check_transfer_metrics(terminal, "GeoSite.dat", "25%", "/ 8.0 MiB", "KiB/s", eta)
                            capture(terminal, output, name + "-slow", args)
                            terminal.wait(idle)
                            terminal.wait_absent(eta)
                            terminal.wait_absent("KiB/s")
                            capture(terminal, output, name + "-stalled", args)
                            # The backend is blocked on resume-data. Page and
                            # download state are fixed while the UI clock ticks.
                            if columns == 60 and rows == 20 and not summary:
                                terminal.key(b"\x1b[H")
                                terminal.wait(labels["geo_title"])
                                terminal.wait(labels["elapsed"])
                                assert "ASN.mmdb" not in terminal.screen.text()
                                check_clock_position(terminal, labels, "transfer")
                                first = elapsed_seconds(terminal, labels["elapsed"])
                                deadline = time.monotonic() + 5
                                while time.monotonic() < deadline:
                                    terminal.read(0.15)
                                    if (not terminal.screen.synchronized and terminal.screen.state == "text" and
                                            elapsed_seconds(terminal, labels["elapsed"]) >= first + 2):
                                        break
                                else:
                                    raise AssertionError("Installation timer did not advance while stalled\n" + terminal.screen.text())
                                capture(terminal, output, name + "-stalled-clock", args)
                                terminal.key(b"\x1b[F")
                                terminal.wait("ASN.mmdb")
                                settle(terminal)
                                terminal.wait(labels["elapsed"])
                                check_clock_position(terminal, labels, "transfer")
                                assert elapsed_seconds(terminal, labels["elapsed"]) >= first + 2
                                capture(terminal, output, name + "-scrolled-clock", args)
                                terminal.key(b"\x1b[H")
                                terminal.wait(labels["geo_title"])
                            reveal_install_text(terminal, "GeoSite.dat", rows_after=3 if columns <= 60 and not summary else 0)
                            Path(str(report) + ".resume-data").touch()
                            terminal.wait("16.0 KiB/s")
                            terminal.wait_absent(idle)
                            terminal.wait_absent(eta)
                            capture(terminal, output, name + "-receiving-again", args)
                        if scenario == "check-retry":
                            terminal.key(b"3")
                            terminal.wait_absent(labels["geo_title"])
                        if scenario == "geo-cancel":
                            cancel_geo = "取消 GeoData 下载" if language == "zh-Hans" else "Cancel GeoData download"
                            reveal_install_text(terminal, cancel_geo)
                            terminal.click_text(cancel_geo)
                        else:
                            Path(str(report) + ".geo").touch()
                        if scenario in ("success", "partial"):
                            terminal.key(b"\x1b[F")
                            terminal.wait("50%")
                            check_group_heading(terminal, labels, 0, downloading=True, downloaded=1 if scenario == "partial" else 2)
                            check_installed_core(terminal, labels, profile, args.theme)
                            terminal.key(b"\x1b[F")
                            terminal.wait("50%")
                            capture(terminal, output, name + "-geodata-remaining", args)
                            for filename in ("GeoIP.dat", "ASN.mmdb"):
                                assert re.search(re.escape(filename) + r"[^\n]*50%", terminal.screen.text()), terminal.screen.text()
                            Path(str(report) + ".geo-remaining").touch()
                        if scenario in ("success", "partial", "publish-fail"):
                            check_staged_files(terminal, labels, scenario)
                            capture(terminal, output, name + "-staged", args)
                            Path(str(report) + ".publish").touch()
                        if scenario == "result-sync":
                            check_delayed_refresh(terminal, output, name, labels, report, args)
                        if scenario == "check-retry":
                            terminal.wait(labels["stopped"])
                            assert labels["complete"] not in terminal.screen.text(), "Background completion switched pages"
                            terminal.key(b"1")
                        reveal_install_text(terminal, labels["import"])
                        terminal.wait(labels["elapsed"])
                        screen = terminal.screen.text()
                        assert screen.index(labels["elapsed"]) < screen.index(labels["import"]), screen
                        check_clock_position(terminal, labels, "header" if labels["complete"] in screen else "pinned")
                        finished = elapsed_seconds(terminal, labels["elapsed"])
                        assert finished >= geo_elapsed, screen
                        if scenario == "phases":
                            if summary:
                                check_card_bounds(terminal.screen)
                                assert body_edges(terminal.screen) == initial_body_edges, screen
                            capture(terminal, output, name + "-result", args)
                        if scenario == "slow-stall" and columns == 60 and rows == 20:
                            deadline = time.monotonic() + 2
                            while time.monotonic() < deadline:
                                terminal.read(0.15)
                            settle(terminal)
                            assert elapsed_seconds(terminal, labels["elapsed"]) == finished, terminal.screen.text()
                        if scenario in ("partial", "geo-cancel", "publish-fail"):
                            terminal.wait(labels["missing"])
                            check_group_heading(terminal, labels, {"geo-cancel": 0, "partial": 3, "publish-fail": 0}[scenario])
                            capture(terminal, output, name + "-result-files", args)
                        else:
                            assert labels["missing"] not in terminal.screen.text(), terminal.screen.text()
                            check_ready_result_files(terminal, labels, output, name, args)
                            terminal.key(b"\x1b[H")
                            terminal.wait(labels["complete"])
                        check_clock_position(terminal, labels, "header")
                        check_installed_core(terminal, labels, profile, args.theme, "stopped")
                        if scenario == "partial":
                            reveal_install_text(terminal, labels["timeout"])
                            reveal_install_text(terminal, "2.0 / 8.0 MiB")
                        elif scenario == "geo-cancel":
                            reveal_install_text(terminal, "712.0 KiB / 9.0 MiB")
                        elif scenario == "publish-fail":
                            reveal_install_text(terminal, "服务在校验配置时发生变化" if language == "zh-Hans" else "service changed while validating")
                            capture(terminal, output, name + "-publication-error", args)
                        # Allow a snapshot refresh, then navigate away and back.
                        # Neither background completion nor re-entry acknowledges the result.
                        terminal.key(b"3")
                        terminal.wait_absent(labels["import"])
                        terminal.key(b"1")
                        reveal_install_text(terminal, labels["import"])
                        terminal.wait(labels["start"])
                        screen = terminal.screen.text()
                        check_start_action(screen, labels)
                        capture(terminal, output, name + "-success", args)
                        if scenario == "result-sync":
                            check_external_changes(terminal, output, name, labels, report, args)
                            expected["checks"] += 1
                        elif scenario in ("start", "start-retry"):
                            terminal.click_text(labels["start"])
                            if scenario == "start-retry":
                                terminal.wait("fixture listener occupied")
                                reveal_install_text(terminal, labels["start"])
                                capture(terminal, output, name + "-start-error", args)
                                terminal.click_text(labels["start"])
                            terminal.wait(labels["starting"])
                            terminal.wait(labels["import"])
                            capture(terminal, output, name + "-starting", args)
                            terminal.key(b"\r")  # A second activation must not start twice.
                            Path(str(report) + ".start").touch()
                            expected["starts"] = 2 if scenario == "start-retry" else 1
                            terminal.wait(labels["running"])
                            terminal.wait_absent(labels["import"])
                            assert "▀" not in terminal.screen.text(), terminal.screen.text()
                        else:
                            terminal.key(b"\x1b")
                            terminal.wait(labels["stopped"])
                        terminal.wait_absent(labels["import"])
                        if scenario != "result-sync":
                            terminal.wait(labels["network_card"])
                    else:
                        terminal.key(b"\x1b")
                        terminal.wait(labels["cancelled"])
                        terminal.wait("v1.19.33")
                        capture(terminal, output, name + "-cancelled", args)
                uninstalled = scenario in ("options", "mirror", "cancel", "check-local", "unsupported", "result-sync", "service-conflict")
                terminal.wait(labels["install_title"] if uninstalled else labels["network_card"])
                capture(terminal, output, name + "-overview", args)
                terminal.key(b"3")
                terminal.wait(labels["profiles"])
                capture(terminal, output, name + "-profiles", args)
                if args.test_binary and scenario == "cancel":
                    # Returning to Overview uses the regular dashboard body.
                    terminal.wait_absent(labels["install_title"])
                    terminal.key(b"1")
                    terminal.wait(labels["install_title"])
                    terminal.wait("v1.19.33")
                    capture(terminal, output, name + "-returned", args)
                    assert body_edges(terminal.screen)[0] > 0, terminal.screen.text()
                    check_install_frame(terminal.screen, labels, profile)
                terminal.exit()
                assert_uninstalled(home)
                if args.test_binary:
                    report_text = report.read_text()
                    (output / report.name).write_text(report_text)
                    calls = json.loads(report_text)
                    if calls != expected:
                        raise AssertionError("Installation flow duplicated or skipped a backend stage: expected %r, got %r" % (expected, calls))
                raw = bytes(terminal.raw)
                (output / (name + ".ansi")).write_bytes(raw)
                check_color_profile(raw, profile, require_rgb=profile == "truecolor",
                                    require_indexed=profile == "256", allow_combined_resets=True)
                print("PASS:", name, expected, flush=True)
            except Exception:
                capture_failure(terminal, output, args, name=name + "-failed")
                raise
            finally:
                terminal.cleanup()


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--test-binary", action="store_true", help="Use an opt-in TUI test binary with in-memory install/check fixture; no real network, core or service")
    parser.add_argument("--theme", choices=["light", "dark"], default="dark", help="Initial theme for the test fixture (default: dark)")
    parser.add_argument("--lang", choices=["en", "zh-Hans"], action="append", help="Repeat to select languages; default: both")
    parser.add_argument("--profile", choices=["truecolor", "256", "no-color"], action="append", help="Repeat to select capabilities; default: all")
    parser.add_argument("--size", action="append", help="Repeat COLSxROWS; default: 160x45,120x32,80x24,60x20,120x18")
    parser.add_argument("--scenario", choices=["cancel", "success", "start", "start-retry", "check-retry", "check-local", "options", "mirror", "partial", "geo-cancel", "resume", "restart", "slow-stall", "phases", "publish-fail", "result-sync", *FIRST_INSTALL_CASES], action="append", help="Default: cancel (unsupported on non-Linux product builds). Other cases require --test-binary")
    capture_arguments(parser)
    test_artifacts.run_pty(parser, run_suite)


def run_suite(args, parser):
    sizes = []
    for value in args.size or []:
        try:
            size = tuple(int(value) for value in value.lower().split("x"))
            if len(size) != 2 or min(size) < 12:
                raise ValueError()
            sizes.append(size)
        except ValueError:
            parser.error("--size must be COLSxROWS with both dimensions at least 12")
    configure_fonts(parser, args)
    if not args.test_binary and args.theme != "dark":
        parser.error("selecting the light theme requires --test-binary")
    default_scenario = "unsupported" if not args.test_binary and sys.platform != "linux" else "cancel"
    if not args.test_binary and any(scenario != default_scenario for scenario in args.scenario or []):
        parser.error(f"the product binary on this platform supports --scenario {default_scenario}")
    binary = args.binary.resolve()
    if not binary.is_file() or not os.access(binary, os.X_OK):
        parser.error("--binary must select an already built executable")
    output = args.output.resolve() / (time.strftime("%Y%m%d-%H%M%S") + "-" + uuid.uuid4().hex[:6])
    output.mkdir(parents=True)
    for language in args.lang or ["en", "zh-Hans"]:
        for profile in args.profile or ["truecolor", "256", "no-color"]:
            for scenario in args.scenario or [default_scenario]:
                run(binary, output, language, profile, sizes or SIZES, args, scenario)


if __name__ == "__main__":
    main()
