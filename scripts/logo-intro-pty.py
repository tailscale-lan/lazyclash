#!/usr/bin/env python3
"""Verify the static sidebar gradient and About shortcut in a real color PTY.

Uses disposable homes with startup guidance dismissed and random service names.
No core, service, or user configuration is installed or changed. Use --keep-artifacts with
--output to export the recording and requested screenshots.
"""
import argparse
import codecs
import importlib.util
import json
from pathlib import Path
import sys
import tempfile
import time
import uuid

import pty_driver as SMOKE

from pty_checks import check_color_profile


HERE = Path(__file__).resolve().parent
SPEC = importlib.util.spec_from_file_location("lazyclash_logo_demo", HERE / "logo-demo.py")
DEMO = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(DEMO)
LOGO = DEMO.LOGO
WRAPPER = """import fcntl, os, struct, sys, termios
for key in ('NO_COLOR', 'COLORTERM', 'CLICOLOR', 'CLICOLOR_FORCE', 'TERM_PROGRAM', 'TMUX', 'TMUX_PANE'):
    os.environ.pop(key, None)
os.environ.update(LC_ALL='C', TERM='xterm-256color')
if sys.argv[3] == 'truecolor': os.environ['COLORTERM'] = 'truecolor'
if sys.argv[3] == 'ansi256': os.environ['COLORTERM'] = '256color'
if sys.argv[3] == 'no-color': os.environ['NO_COLOR'] = '1'
fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack('HHHH', int(sys.argv[2]), int(sys.argv[1]), 0, 0))
os.execv(sys.argv[4], sys.argv[4:])
"""


class ColorScreen(SMOKE.Screen):
    """Retain foreground SGR only; reuse the existing VT geometry parser."""
    def __init__(self, columns, rows):
        super().__init__(columns, rows)
        self.foreground = None
        self.colors = [[None] * columns for _ in range(rows)]
        self.color_decoder = codecs.getincrementaldecoder("utf-8")("replace")

    def resize(self, columns, rows):
        self.colors = [(line[:columns] + [None] * columns)[:columns] for line in self.colors[:rows]]
        self.colors.extend([[None] * columns for _ in range(rows - len(self.colors))])
        super().resize(columns, rows)

    def scroll(self, top, bottom, count):
        count = max(-(bottom - top + 1), min(count, bottom - top + 1))
        region = self.colors[top:bottom + 1]
        blank = [[None] * self.columns for _ in range(abs(count))]
        self.colors[top:bottom + 1] = (region[count:] + blank) if count >= 0 else (blank + region[:count])
        super().scroll(top, bottom, count)

    def feed(self, chunk):
        for char in self.color_decoder.decode(chunk):
            width = SMOKE.char_width(char) if self.state == "text" and ord(char) >= 32 and char != "\x7f" else 0
            super().feed(char.encode("utf-8"))
            if width:
                self.colors[self.y][self.x - width:self.x] = [self.foreground] * width

    def csi(self, final, sequence):
        if final == "m":
            # Bubble Tea emits semicolon SGR; accept colon RGB forms as well.
            values = [int(value) if value.isdigit() else 0 for value in sequence.replace(":", ";").split(";")]
            index = 0
            while index < len(values):
                code = values[index]
                if code in (0, 39):
                    self.foreground = None
                elif code in (38, 48, 58) and index + 1 < len(values):
                    mode = values[index + 1]
                    length = 3 if mode == 2 else (1 if mode == 5 else 0)
                    start = index + 2
                    # ISO colon notation may include an empty colorspace slot.
                    if mode == 2 and ":" in sequence and index + 5 < len(values):
                        start += 1
                    if length and start + length <= len(values):
                        if code == 38:
                            self.foreground = tuple([mode] + values[start:start + length])
                        index = start + length - 1
                elif 30 <= code <= 37 or 90 <= code <= 97:
                    self.foreground = (code,)
                index += 1
            return
        if sequence.startswith("?") and final == "h" and sequence in ("?1049", "?1047"):
            self.colors = [[None] * self.columns for _ in range(self.rows)]
        values = sequence.split(";")
        numbers = [int(value) if value.isdigit() else 0 for value in values]
        n = numbers[0] or 1
        if final == "J":
            mode = numbers[0]
            if mode in (2, 3):
                self.colors = [[None] * self.columns for _ in range(self.rows)]
            elif mode == 0:
                self.colors[self.y][self.x:] = [None] * (self.columns - self.x)
                for row in range(self.y + 1, self.rows):
                    self.colors[row] = [None] * self.columns
            elif mode == 1:
                for row in range(self.y):
                    self.colors[row] = [None] * self.columns
                self.colors[self.y][:self.x + 1] = [None] * (self.x + 1)
        elif final == "K":
            mode = numbers[0]
            start, end = (0, self.columns) if mode == 2 else ((0, self.x + 1) if mode == 1 else (self.x, self.columns))
            self.colors[self.y][start:end] = [None] * (end - start)
        elif final == "X":
            end = min(self.columns, self.x + n)
            self.colors[self.y][self.x:end] = [None] * (end - self.x)
        elif final == "P":
            self.colors[self.y] = (self.colors[self.y][:self.x] + self.colors[self.y][self.x + n:] + [None] * n)[:self.columns]
        elif final == "@":
            self.colors[self.y] = (self.colors[self.y][:self.x] + [None] * n + self.colors[self.y][self.x:])[:self.columns]
        super().csi(final, sequence)


def spawn(binary, size, home, profile):
    config = home / "config"
    DEMO.prepare_settings(config / "lazyclash")
    columns, rows = size
    command = [sys.executable, "-c", WRAPPER, str(columns), str(rows), profile,
               "/usr/bin/env", f"XDG_DATA_HOME={home}", f"XDG_CONFIG_HOME={config}", str(binary)]
    terminal = SMOKE.Terminal(command)
    # The wrapper sets the actual window before exec, so startup is never
    # accidentally observed at Terminal's usual 120x40 default.
    terminal.screen = ColorScreen(columns, rows)
    terminal.logo_profile = profile
    return terminal


def observe(terminal, size, duration, phase, records, baseline=None, origin=None):
    x, y = origin or DEMO.locate_logo(terminal, size[1])
    deadline = time.monotonic() + duration
    previous = None
    while time.monotonic() < deadline:
        terminal.read(0.02)
        if terminal.closed:
            raise AssertionError("TUI exited during " + phase)
        if terminal.screen.synchronized or terminal.screen.state != "text":
            continue
        if "".join(terminal.screen.cells[y][x:x + len(LOGO)]) != LOGO:
            raise AssertionError(phase + " changed the wordmark")
        sample = tuple(terminal.screen.colors[y][x:x + len(LOGO)])
        if None in sample and terminal.logo_profile != "no-color":
            continue
        if baseline is None:
            baseline = sample
        if baseline != sample:
            raise AssertionError(phase + " changed the gradient")
        previous = sample
    if previous is None:
        raise AssertionError("no complete logo was rendered during " + phase)
    records.append({"phase": phase, "foreground": previous})
    return previous


def ready(terminal, size, page="Overview"):
    columns, rows = size
    def painted():
        lines = terminal.screen.text().splitlines()
        header_y = 1 if rows >= 24 else 0
        return (len(lines) == rows and lines[-1].find("q Quit") == columns - 8
                and "".join(terminal.screen.cells[header_y][DEMO.SIDEBAR_WIDTH:]).lstrip().startswith(page)
                and LOGO in lines[header_y])
    DEMO.wait_until(terminal, painted, "sidebar did not finish painting")


def color_rgb(color):
    if color is None:
        return 216, 222, 233
    if color[0] == 2:
        return color[1:]
    if color[0] == 5:
        index = color[1]
        if index >= 232:
            return (8 + (index - 232) * 10,) * 3
        if index >= 16:
            index -= 16
            cube = (0, 95, 135, 175, 215, 255)
            return cube[index // 36], cube[index // 6 % 6], cube[index % 6]
    raise AssertionError("unexpected logo color: " + repr(color))


def assert_gradient(colors, profile):
    if profile == "no-color":
        if any(color is not None for color in colors):
            raise AssertionError("NO_COLOR wordmark retained foreground colors")
        return
    mode = 2 if profile == "truecolor" else 5
    if any(color is None or color[0] != mode for color in colors):
        raise AssertionError("wordmark did not use its terminal color profile")
    if len(set(colors)) < 3:
        raise AssertionError("wordmark gradient collapsed to fewer than three colors")
    left, right = color_rgb(colors[0]), color_rgb(colors[-1])
    if not left[2] > left[0] or not right[0] > left[0]:
        raise AssertionError("wordmark did not move from blue toward purple")


def png_logo(screen, y, path):
    """Redraw the actual PTY wordmark cells; this is not a native screenshot."""
    from PIL import Image, ImageDraw, ImageFont
    font = ImageFont.truetype("/System/Library/Fonts/Menlo.ttc", 28, index=1)
    cell_width = round(font.getlength("M"))
    cell_height = sum(font.getmetrics()) + 6
    image = Image.new("RGB", (DEMO.SIDEBAR_WIDTH * cell_width, 3 * cell_height), "#1d2227")
    draw = ImageDraw.Draw(image)
    for column, char in enumerate(screen.cells[y][:DEMO.SIDEBAR_WIDTH]):
        if char.strip():
            draw.text((column * cell_width, cell_height), char, font=font, fill=color_rgb(screen.colors[y][column]))
    image.save(path)


def verify(binary, output, size, profile, png):
    output.mkdir()
    records = []
    with tempfile.TemporaryDirectory(prefix="lazyclash-logo-intro-") as temporary:
        terminal = spawn(binary, size, Path(temporary) / "home", profile)
        try:
            ready(terminal, size, "Profiles")
            baseline = observe(terminal, size, 1.3, "startup", records)
            assert_gradient(baseline, profile)
            if png:
                _, y = DEMO.locate_logo(terminal, size[1])
                png_logo(terminal.screen, y, output / "logo-gradient.png")
            (output / "sidebar.txt").write_text(terminal.screen.text() + "\n")
            for key, page in ((b"2", "Proxies"), (b"1", "Overview")):
                terminal.send(key)
                ready(terminal, size, page)
                observe(terminal, size, 1.2, "navigate-" + page.lower(), records, baseline)
            other = (size[0], 24 if size[1] == 20 else 20)
            for resized in (other, size):
                terminal.resize(*resized)
                ready(terminal, resized)
                observe(terminal, resized, 1.2, "resize-%dx%d" % resized, records, baseline)
            terminal.send(b"\x14")
            terminal.wait_absent("q Quit")
            terminal.send(b"\x14")
            ready(terminal, size)
            observe(terminal, size, 1.2, "restore-hints", records, baseline)
            DEMO.open_and_close_about(terminal, DEMO.locate_logo(terminal, size[1]))
            ready(terminal, size)
            observe(terminal, size, .25, "after-click", records, baseline)
            terminal.exit()
            return baseline
        finally:
            try:
                (output / "observations.json").write_text(json.dumps({"size": size, "profile": profile, "colors": records}, indent=2) + "\n")
                (output / "terminal.ansi").write_bytes(terminal.raw)
            finally:
                terminal.cleanup()
            check_color_profile(terminal.raw, profile, check_palette=False)


def verify_compact_start(binary, output, baseline, profile):
    output.mkdir()
    records = []
    with tempfile.TemporaryDirectory(prefix="lazyclash-logo-intro-compact-") as temporary:
        terminal = spawn(binary, (80, 24), Path(temporary) / "home", profile)
        try:
            terminal.wait(f"{LOGO} ▎ Profiles")
            # The marker and page title share the static wordmark's row.
            # Sidebar-only tail checks do not apply.
            origin = next((x, y) for y, row in enumerate(terminal.screen.cells[:2])
                          for x in range(terminal.screen.columns - len(LOGO) + 1)
                          if "".join(row[x:x + len(LOGO)]) == LOGO)
            observe(terminal, (80, 24), 1.3, "compact-start", records, baseline, origin)
            terminal.resize(160, 45)
            ready(terminal, (160, 45), "Profiles")
            observe(terminal, (160, 45), 1.4, "compact-start-then-expand", records, baseline)
            (output / "expanded.txt").write_text(terminal.screen.text() + "\n")
            terminal.exit()
        finally:
            try:
                (output / "observations.json").write_text(json.dumps(records, indent=2) + "\n")
                (output / "terminal.ansi").write_bytes(terminal.raw)
            finally:
                terminal.cleanup()


def main():
    import test_artifacts

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--size", type=DEMO.size_arg, action="append")
    parser.add_argument("--profile", action="append", choices=("truecolor", "ansi256", "no-color"),
                        help="Repeat for a profile matrix; defaults to True Color")
    parser.add_argument("--png", action="store_true", help="Redraw actual PTY wordmark cells with Pillow/Menlo on macOS")
    test_artifacts.run_pty(parser, run_suite)


def run_suite(args, parser):
    binary = args.binary.resolve()
    if not binary.is_file():
        parser.error("--binary must point to an executable")
    output = args.output.resolve() / (time.strftime("run-%Y%m%d-%H%M%S-") + uuid.uuid4().hex[:6])
    output.mkdir(parents=True)
    for profile in args.profile or ["truecolor"]:
        profile_output = output / profile
        profile_output.mkdir()
        baseline = None
        for size in args.size or [(160, 45), (120, 24), (115, 20)]:
            baseline = verify(binary, profile_output / ("%dx%d" % size), size, profile, args.png)
            print("verified %s %dx%d static gradient and About shortcut" % (profile, *size), flush=True)
        verify_compact_start(binary, profile_output / "80x24-start", baseline, profile)
        print("verified %s 80x24 static logo before and after expansion" % profile, flush=True)


if __name__ == "__main__":
    main()
