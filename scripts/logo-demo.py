#!/usr/bin/env python3
"""Capture and verify the static sidebar logo and About shortcut in a real PTY.

The demo opens Profiles in an isolated lazyclash home. It
does not install a core, create a service, change network settings, or read a
real user home. Pass --size repeatedly to verify multiple terminal sizes.
"""
import argparse
import json
import os
from pathlib import Path
import sys
import tempfile
import time


from tui_layout import SIDEBAR_MIN_HEIGHT, SIDEBAR_MIN_WIDTH, sidebar_visible

import pty_driver as SMOKE


# Locale and terminal capability changes belong only to the disposable child.
WRAPPER = "import os, sys; os.environ['LC_ALL'] = 'C'; os.execv(sys.argv[1], sys.argv[1:])"
LOGO = "lazyClash"
SIDEBAR_WIDTH = 20


def prepare_settings(config):
    """Keep logo-only captures independent of the startup release lookup."""
    config.mkdir(parents=True)
    (config / "settings.json").write_text(json.dumps({"StartPage": "profiles"}) + "\n")


def wait_until(terminal, predicate, label, timeout=10):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if not terminal.screen.synchronized and terminal.screen.state == "text" and predicate():
            return
        terminal.read(min(0.02, max(0.0, deadline - time.monotonic())))
        if terminal.closed:
            break
    raise AssertionError(label + "\n" + terminal.screen.text())


def locate_logo(terminal, height):
    """The nine-cell logo rounds right in the sidebar."""
    y = 1 if height >= 24 else 0
    x = (SIDEBAR_WIDTH - len(LOGO) + 1) // 2
    if "".join(terminal.screen.cells[y][x:x + len(LOGO)]) != LOGO:
        raise AssertionError("complete static logo is missing or off-center in the sidebar")
    return x, y


def open_and_close_about(terminal, origin):
    x, y = origin
    terminal.send(("\x1b[<0;%d;%dM\x1b[<0;%d;%dm" % (x + 1, y + 1, x + 1, y + 1)).encode())
    terminal.wait("github.com/tailscale-lan/lazyclash")
    terminal.send(b"q")
    terminal.wait_absent("github.com/tailscale-lan/lazyclash")


def capture(binary, output, size):
    columns, rows = size
    output.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="lazyclash-logo-demo-") as temporary:
        config = Path(temporary) / "config"
        prepare_settings(config / "lazyclash")
        command = [sys.executable, "-c", WRAPPER, "/usr/bin/env",
                   f"XDG_DATA_HOME={temporary}", f"XDG_CONFIG_HOME={config}", str(binary)]
        terminal = SMOKE.Terminal(command)
        try:
            terminal.wait("Profiles")
            terminal.resize(columns, rows)

            def ready():
                lines = terminal.screen.text().splitlines()
                # The new bottom-right footer proves SIGWINCH was painted.
                # Waiting only for Overview would accept the old 120x40 frame.
                return (len(lines) == rows and lines[-1].find("q Quit") == columns - 8
                        and any("Overview" in line[:SIDEBAR_WIDTH] for line in lines)
                        and LOGO in lines[1 if rows >= 24 else 0]
                        and "Loading state" not in terminal.screen.text()
                        and "Cancel in progress notice" not in terminal.screen.text())

            wait_until(terminal, ready, "startup or resize did not finish")
            origin = locate_logo(terminal, rows)
            (output / "sidebar.txt").write_text(terminal.screen.text() + "\n")
            open_and_close_about(terminal, origin)
            wait_until(terminal, ready, "About did not return to Profiles")
            locate_logo(terminal, rows)
            (output / "restored.txt").write_text(terminal.screen.text() + "\n")
            terminal.exit()
        finally:
            terminal.cleanup()


def size_arg(value):
    try:
        columns, rows = (int(part) for part in value.lower().split("x"))
    except ValueError as exc:
        raise argparse.ArgumentTypeError("use columnsxrows, such as 160x45") from exc
    if not sidebar_visible(columns, rows):
        raise argparse.ArgumentTypeError(f"the persistent sidebar requires at least {SIDEBAR_MIN_WIDTH}x{SIDEBAR_MIN_HEIGHT}")
    return columns, rows


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--size", type=size_arg, action="append", help="terminal size; repeat for a matrix (default: 160x45)")
    args = parser.parse_args()
    if not args.binary.is_file() or not os.access(args.binary, os.X_OK):
        parser.error("--binary must point to an executable")
    sizes = args.size or [(160, 45)]
    for size in sizes:
        output = args.output.resolve()
        if len(sizes) > 1:
            output /= "%dx%d" % size
        capture(args.binary.resolve(), output, size)
        print("verified %dx%d; wrote captures to %s" % (*size, output))


if __name__ == "__main__":
    main()
