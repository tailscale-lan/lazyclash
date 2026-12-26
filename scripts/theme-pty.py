#!/usr/bin/env python3
"""Verify Dark theme rendering through an isolated, real controlling PTY.

Requires an already built --binary (absolute path). For notification tests, run
on Linux with --mihomo-bin to install a stopped core in a temporary instance.
First-run guidance may perform its automatic read-only stable-version check.
Use --keep-artifacts with --output to export per-profile PTY captures and screen snapshots.
Pass --notifications-only to exercise feedback, compact layouts and cancellation.
Pass --colors-only to check the startup palette on the Overview screen.
"""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import time
import uuid

from e2e_instance import UserInstance

from pty_capture import save_snapshot
from pty_checks import SGR, RGB, INDEXED, check_color_profile

import pty_driver as PREVIEW


SMOKE = PREVIEW

# Terminal deliberately defaults to NO_COLOR for the lifecycle test suite. This
# child-only wrapper selects each color capability without changing that suite,
# the caller's environment, or shell startup files.
WRAPPER = """
import os, sys
profile = sys.argv[1]
for name in ('NO_COLOR', 'COLORTERM', 'CLICOLOR', 'CLICOLOR_FORCE', 'TERM_PROGRAM', 'TMUX', 'TMUX_PANE', 'STY'):
    os.environ.pop(name, None)
os.environ['TERM'] = 'xterm-256color'
if profile == 'truecolor':
    os.environ['COLORTERM'] = 'truecolor'
elif profile == '256':
    os.environ['COLORTERM'] = '256color'
elif profile == 'termius':
    os.environ['TERM_PROGRAM'] = 'Termius'
elif profile == 'no-color':
    os.environ['NO_COLOR'] = '1'
os.execv(sys.argv[2], sys.argv[2:])
"""
SIZES = [(160, 45), (120, 32), (80, 24), (60, 20), (120, 18)]
PREFIX = "https://pty.example.invalid/"


def save_screen(terminal, output, profile, name):
    settle(terminal)
    save_snapshot(terminal, output, profile + "-" + name)


def check_overview_colors(screen, profile):
    if profile == "no-color":
        return  # The raw output check also rejects styled cells outside this page.
    canvas, card = ((48, 48, 48), (38, 38, 38)) if profile == "256" else ((46, 56, 66), (38, 45, 52))
    # Sample the header before the sidebar's duplicate Overview label.
    for label, expected, limit in (("Overview", canvas, 2), ("Mihomo core", card, None)):
        x, y = screen.require_text(label, last_row=limit)
        background = screen.styles[y][x][1]
        assert background == expected, (profile, label, background, expected)


def settle(terminal):
    terminal.settle()


def enter_network(terminal):
    terminal.key(b"n")
    terminal.wait("GitHub acceleration")


def focused_prefix(terminal):
    settle(terminal)
    terminal.wait("Acceleration URL")
    # The input draws its native cursor immediately after the typed URL.
    screen = terminal.screen
    row = screen.cells[screen.y]
    cursor_shown = terminal.raw.rfind(b"\x1b[?25h") > terminal.raw.rfind(b"\x1b[?25l")
    return cursor_shown and "".join(row[:screen.x]).endswith(PREFIX)


def check_card_hints(terminal):
    # Keyboard help belongs to the final terminal row, outside the cards.
    if any("Esc Collapse" in row or "Esc Back" in row for row in terminal.screen.text().splitlines()[:-1]):
        raise AssertionError("An Escape hint still occupies a card row\n" + terminal.screen.text())


def error_corner(terminal):
    """Read wrapped lines from the marked error, excluding the underlying page and close icon."""
    settle(terminal)
    check_card_hints(terminal)
    screen = terminal.screen
    for y, row in enumerate(screen.cells[:screen.rows // 2]):
        if "!" not in row or "×" not in row[-12:]:
            continue
        x = row.index("!")
        if screen.columns >= 100 and x < screen.columns // 2:
            continue
        close = max(i for i in range(x, screen.columns) if row[i] == "×")
        lines = ["".join(row[x + 2:close]).strip()]
        # Continuation rows can also use the cell of padding to the right of ×.
        lines.extend("".join(cells[x:close+2]).strip() for cells in screen.cells[y+1:-1])
        return (close, y), lines
    raise AssertionError("Expected an upper-right error with Close on its first line\n" + screen.text())


def click_close(terminal, point):
    terminal.click(*point)


def focus_notice(terminal, hint):
    for _ in range(100):
        settle(terminal)
        if hint in terminal.screen.text().splitlines()[-1]:
            return
        terminal.key(b"\t")
    raise AssertionError("Notification action unreachable with Tab: " + hint + "\n" + terminal.screen.text())


def empty_shortcut(terminal, underlying):
    terminal.wait(underlying)
    terminal.key(b"\x0e")
    settle(terminal)
    screen = terminal.screen.text()
    if underlying not in screen or "No notifications" in screen or "Notifications" in "\n".join(screen.splitlines()[:5]):
        raise AssertionError("Ctrl+N opened an empty surface or left the original page\n" + screen)


def check_service_shortcuts(terminal):
    empty_shortcut(terminal, "General")
    for key in (b"s", b"r", b"x"):
        terminal.key(key)
        settle(terminal)
        screen = terminal.screen.text()
        if any(label in screen for label in ("Start service:", "Restart service:", "Stop service:")):
            raise AssertionError("An unqualified key reached service control\n" + screen)


def exercise_notifications(terminal, output, profile):
    # Each file is missing. Three explicit updates share a cause but must
    # retain the identity of the subscription and preserve newest-first order.
    contexts = []
    for y, row in enumerate(terminal.screen.cells):
        if SMOKE.PROFILE_UPDATE_ICON not in row:
            continue
        x = row.index(SMOKE.PROFILE_UPDATE_ICON)
        card = re.search(r"Lab-\d{2}", "".join(row[:x]))
        if card:
            context = "Update · " + card[0] + ":"
            terminal.click(x, y)
            terminal.wait(context)
            settle(terminal)
            contexts.insert(0, context)
            if len(contexts) == 3:
                break
    screen = terminal.screen.text()
    if (len(contexts) != 3 or screen.count("subscription file") != 3 or
            not all(label + " cannot read" in screen for label in contexts)):
        raise AssertionError("Missing subscription or error context\n" + screen)
    if "Error · Profiles" in screen or "Details" in screen:
        raise AssertionError("A complete error with a repeated cause added a title or details\n" + screen)
    if sorted(contexts, key=screen.index) != contexts:
        raise AssertionError("Newest error did not appear first")
    terminal.key(b"\x0e")
    settle(terminal)
    if "Expand" in terminal.screen.text() or "Notifications" in terminal.screen.text():
        raise AssertionError("Unexpected notification list")
    save_screen(terminal, output, profile, "notification-stack")
    for columns, rows in SIZES + [(40, 24), (40, 13)]:
        terminal.resize(columns, rows)
        terminal.wait(contexts[0])
        settle(terminal)
        close, _ = error_corner(terminal)
        if contexts[0] not in "".join(terminal.screen.cells[close[1]]):
            raise AssertionError("Newest error lost priority on resize\n" + terminal.screen.text())
        save_screen(terminal, output, profile, f"notification-{columns}x{rows}")
    for context in contexts:
        terminal.wait(context)
        close, _ = error_corner(terminal)
        click_close(terminal, close)
        terminal.wait_absent(context)
    terminal.resize(160, 45)
    empty_shortcut(terminal, "Profiles")


def exercise_profile_forms(terminal, output, profile):
    terminal.key(b"3")
    terminal.wait("Profiles")
    terminal.key(b"a")
    terminal.key(b"1243\r")
    validation = "Enter an HTTP(S) URL"
    terminal.wait(validation)
    terminal.wait("1243")
    if "Error ·" in terminal.screen.text() or "Expand" in terminal.screen.text():
        raise AssertionError("input validation generated a global notification")
    save_screen(terminal, output, profile, "notification-local-validation")
    terminal.key(b"\x01\x0bhttps://example.invalid/sub")
    terminal.wait_absent(validation)
    terminal.key(b"\t")  # End editing before using a page shortcut.
    terminal.key(b"7")
    terminal.wait("General")
    terminal.wait_absent(validation)

    terminal.key(b"a")
    terminal.wait("Add subscription")
    terminal.key(b"\r")
    terminal.wait("Subscription source is required")
    terminal.key(b"\x1b")
    terminal.wait_absent("Add subscription")
    terminal.wait_absent("Subscription source is required")
    empty_shortcut(terminal, "General")
    save_screen(terminal, output, profile, "notification-canceled")
    terminal.resize(160, 45)
    terminal.wait("General")


def exercise_profile_updates(terminal, output, profile, command, directory):
    # Refresh the same local subscriptions before and after removing their source
    # to exercise both an ordinary success and a scrollable multiline diagnostic.
    source = directory / "notice-source.yaml"
    few = directory / "first-two.yaml"
    for path in (few, source):
        path.write_text('rules: ["MATCH,DIRECT"]\n')
    for i in range(1, 19):
        path = few if i <= 2 else source
        subprocess.run([*command, "profile", "add", str(path), "--name", f"Lab-{i:02d}"],
                       check=True, capture_output=True, timeout=10)
    # Default order is by opaque stable ID, independent of display name.
    records = subprocess.run([*command, "profile", "list"], check=True, capture_output=True, timeout=10)
    names = [item["name"] for item in json.loads(records.stdout)]
    first, last = names[0], names[-1]
    terminal.key(b"g")
    terminal.key(b"3")
    terminal.wait(first)
    terminal.header_icon(SMOKE.PROFILE_UPDATE_ICON)
    success = "Profiles updated: 18"
    for columns, rows in ((160, 45), (40, 24)):
        start = len(terminal.raw)
        terminal.header_icon(SMOKE.PROFILE_UPDATE_ICON, click=True)
        terminal.wait(success)
        if profile == "truecolor":
            paints = [match.group(1).replace(b":", b";") for match in SGR.finditer(terminal.raw[start:])]
            for color in (b"48;2;78;99;119", b"38;2;239;244;248", b"38;2;197;232;185"):
                if not any(color in paint for paint in paints):
                    raise AssertionError("Missing success notification color: " + color.decode())
        terminal.resize(columns, rows)
        terminal.wait("Overview" if columns >= 100 else "Menu")
        terminal.wait(success)
        settle(terminal)
        lines = terminal.screen.text().splitlines()
        summaries = [line for line in lines if success in line]
        corner = "\n".join(lines[:10])
        if len(summaries) != 1 or not re.search(r"✓\s+" + re.escape(success) + r"\s+×", summaries[0]) or "Details" in corner or "Done ·" in corner:
            raise AssertionError("Short success needs one message and its own close button\n" + terminal.screen.text())
        save_screen(terminal, output, profile, f"notification-success-{columns}x{rows}")
        if columns == 160:
            focus_notice(terminal, "Enter Dismiss notice")
            terminal.key(b"\r")
        else:
            terminal.click_text("×")
        terminal.wait_absent(success)
        empty_shortcut(terminal, "Profiles")
    terminal.resize(139, 38)
    # The VT starts with cells padded from its compact layout. Click only
    # after the sidebar and the relocated header action have been repainted.
    terminal.wait("Overview")
    settle(terminal)
    few.unlink()
    terminal.header_icon(SMOKE.PROFILE_UPDATE_ICON, click=True)
    summary = "16 succeeded, 2 failed"
    terminal.wait(summary)
    for columns, rows in ((139, 38), (40, 24)):
        terminal.resize(columns, rows)
        terminal.wait("Overview" if columns >= 100 else "Menu")
        close, lines = error_corner(terminal)
        # Stop at the blank padding row before the underlying page resumes.
        body = []
        for line in lines[1:]:
            if not line:
                break
            body.append(line)
        expected = " ".join(f"{name}: cannot read subscription file" for name in names if name in ("Lab-01", "Lab-02"))
        if lines[0] != summary or " ".join(body) != expected or "Details" in terminal.screen.text():
            raise AssertionError("Expected the batch counts and only the two failures\n" + terminal.screen.text())
        save_screen(terminal, output, profile, f"profiles-update-failed-{columns}x{rows}")
    click_close(terminal, close)
    terminal.wait_absent(summary)

    terminal.resize(160, 45)
    terminal.wait("Overview")
    terminal.header_icon(SMOKE.PROFILE_UPDATE_ICON)
    source.unlink()
    settle(terminal)
    exercise_notifications(terminal, output, profile)
    terminal.header_icon(SMOKE.PROFILE_UPDATE_ICON, click=True)
    terminal.wait("18 failed")
    terminal.key(b"7")
    terminal.wait("General")
    # An installed core adds settings rows. Limit the viewport so the full
    # batch result must expand, even if the underlying settings page is tall.
    terminal.resize(160, 24)
    terminal.click_text("Details")
    terminal.wait_absent("Details")
    close, content = error_corner(terminal)
    if content[0] != "18 failed" or f"{first}: cannot read subscription file" not in " ".join(" ".join(content[1:]).split()):
        raise AssertionError("Expected only the failure count above the per-profile reasons\n" + terminal.screen.text())
    save_screen(terminal, output, profile, "notification-detail-160x24")
    terminal.key(b"\x1b[F")  # End
    terminal.wait(last)
    if terminal.screen.cells[close[1]][close[0]] != "×":
        raise AssertionError("Scrolling the wide detail displaced its close button")
    terminal.key(b"\x1b")
    terminal.wait("Details")
    terminal.wait("General")

    terminal.resize(40, 24)
    terminal.wait("Menu")
    terminal.wait("Details")
    focus_notice(terminal, "Enter Details")
    terminal.key(b"\r")
    terminal.wait(first)
    close, _ = error_corner(terminal)
    save_screen(terminal, output, profile, "notification-detail-40x24")
    if last in terminal.screen.text():
        raise AssertionError("Long detail did not require scrolling at 40×24")
    for _ in range(40):
        terminal.mouse_event(65, close[0], close[1] + 1)
        if last in terminal.screen.text():
            break
    terminal.wait(last)
    if terminal.screen.cells[close[1]][close[0]] != "×":
        raise AssertionError("Scrolling the narrow detail displaced its close button")
    click_close(terminal, close)
    terminal.wait_absent(last)
    terminal.wait_absent("×")
    empty_shortcut(terminal, "Settings")
    terminal.resize(160, 45)
    terminal.key(b"1")
    terminal.wait("Core Status")


def exercise_network(terminal, output, profile):
    # Network setup is a single method choice. Prefixes are visible
    # public URLs, and abandoning the modal discards the complete draft.
    enter_network(terminal)
    terminal.key(b"\x1b[C")  # Direct -> GitHub acceleration
    terminal.wait("Acceleration URL")
    terminal.enter_acceleration_url(PREFIX)
    for columns, rows in SIZES:
        mark = len(terminal.text())
        terminal.resize(columns, rows)
        terminal.wait(PREFIX, after=mark)
        if not focused_prefix(terminal):
            raise AssertionError("resize lost the draft input or its focus at %sx%s" % (columns, rows))
        terminal.wait("Esc")
        save_screen(terminal, output, profile, "network-%sx%s" % (columns, rows))
    terminal.resize(120, 32)
    settle(terminal)
    terminal.wait(PREFIX)
    terminal.key(b"\x1b")
    terminal.wait_absent("Acceleration URL")
    enter_network(terminal)
    terminal.wait("Direct")
    terminal.wait_absent("Acceleration URL")
    terminal.wait_absent(PREFIX)
    terminal.key(b"\x1b")
    terminal.wait_absent("GitHub acceleration")
    terminal.wait("Core Status")


def exercise(binary, output, profile, notifications_only, colors_only, mihomo_bin):
    terminal = None
    with tempfile.TemporaryDirectory(prefix="lazyclash-theme-pty-") as temporary:
        home = Path(temporary) / ("lazyclash" if colors_only else "home")
        prefs = ((Path(temporary) / "config" / "lazyclash") if colors_only else home) / "settings.json"
        # The palette check measures the normal overview, including its
        # header. The first-run artwork has its own onboarding PTY suite.
        initial_prefs = json.dumps({"HasRun": True} if colors_only else {"StartPage": "settings"})
        prefs.parent.mkdir(parents=True, exist_ok=True)
        prefs.write_text(initial_prefs)
        service = "lazyclash-theme-" + uuid.uuid4().hex[:12]
        instance = UserInstance(binary, home, service)
        product = (["/usr/bin/env", f"XDG_DATA_HOME={temporary}", f"XDG_CONFIG_HOME={temporary}/config", str(binary)]
                   if colors_only else instance.product())
        command = [sys.executable, "-c", WRAPPER, profile, *product]
        try:
            terminal = SMOKE.Terminal(command)
            if colors_only:
                terminal.screen = PREVIEW.StyledScreen(terminal.screen.columns, terminal.screen.rows)
            terminal.wait("Overview")
            terminal.wait_absent("Loading state")
            terminal.wait("q Quit")
            mark = len(terminal.text())
            terminal.resize(160, 45)
            if colors_only:
                ready_text = ("Download and install" if sys.platform.startswith("linux")
                              else "core management requires Linux")
                terminal.wait(ready_text, after=mark)
                save_screen(terminal, output, profile, "overview")
                check_overview_colors(terminal.screen, profile)
            else:
                terminal.wait("General", after=mark)
                check_service_shortcuts(terminal)
                with instance.stopped_core(mihomo_bin):
                    terminal.key(b"g")
                    terminal.wait("Stopped")
                    exercise_profile_forms(terminal, output, profile)
                    exercise_profile_updates(terminal, output, profile, instance.fixture(), Path(temporary))
                    if not notifications_only:
                        exercise_network(terminal, output, profile)
            terminal.exit()

            raw = bytes(terminal.raw)
            check_color_profile(raw, profile, require_rgb=profile in ("truecolor", "termius"),
                                require_indexed=profile == "256")
            if (home / "installation").exists() or (prefs.read_text() if prefs.exists() else None) != initial_prefs:
                raise AssertionError("theme exercise left a core installed or changed preferences")
            return {"profile": profile, "status": "passed", "sizes": [(160, 45)] if colors_only else SIZES + [(40, 24), (40, 13)],
                    "notifications_only": notifications_only,
                    "rgb": bool(RGB.search(raw)), "indexed": bool(INDEXED.search(raw))}
        finally:
            if terminal is not None:
                try:
                    (output / (profile + ".ansi")).write_bytes(terminal.raw)
                finally:
                    terminal.cleanup()


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True, help="Absolute path to an already built lazyclash")
    parser.add_argument("--mihomo-bin", type=Path, help="Local Mihomo executable for notification tests on Linux")
    parser.add_argument("--profile", choices=("all", "truecolor", "termius", "256", "no-color"), default="all")
    group = parser.add_mutually_exclusive_group()
    group.add_argument("--notifications-only", action="store_true", help="Run just the notification checks through the product TUI")
    group.add_argument("--colors-only", action="store_true", help="Check the startup palette without exercising notification or network controls")
    test_artifacts.run_pty(parser, run_suite)


def run_suite(args, parser):
    if not args.binary.is_absolute() or not args.binary.is_file() or not os.access(args.binary, os.X_OK):
        parser.error("--binary must be an absolute path to an executable file")
    if not args.colors_only and (not sys.platform.startswith("linux") or not args.mihomo_bin):
        parser.error("notification checks require Linux and --mihomo-bin")
    args.output.mkdir(parents=True, exist_ok=True)
    profiles = ("truecolor", "termius", "256", "no-color") if args.profile == "all" else (args.profile,)
    results = [exercise(args.binary, args.output, profile, args.notifications_only, args.colors_only, args.mihomo_bin) for profile in profiles]
    (args.output / "results.json").write_text(json.dumps(results, indent=2) + "\n")
    for result in results:
        print("Dark theme PTY %s: passed (%s sizes)" % (result["profile"], len(result["sizes"])))


if __name__ == "__main__":
    main()
