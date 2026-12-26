"""Shared VT screens and controlling-PTY driver for terminal regression scripts."""
import codecs
import errno
import fcntl
import os
import pty
import re
import select
import signal
import struct
import termios
import time
import unicodedata

from pty_capture import (
    DEFAULT_STYLE, capture, capture_arguments, capture_failure, configure_fonts, png,
)
from pty_checks import RGB, palette


ANSI = re.compile(r"\x1b\][^\x07]*(?:\x07|\x1b\\)|\x1b\[[0-?]*[ -/]*[@-~]|\x1b[@-_]")


PROFILE_UPDATE_ICON = "↻"


WRAPPER = """import fcntl, os, struct, sys, termios
for key in ('NO_COLOR', 'COLORTERM', 'CLICOLOR', 'CLICOLOR_FORCE', 'TERM_PROGRAM', 'TMUX', 'TMUX_PANE',
            'LAZYCLASH_SWITCH_STYLE', 'LAZYCLASH_ICONS', 'STY', 'ZELLIJ'):
    os.environ.pop(key, None)
os.environ.update(TERM='xterm-256color', LC_ALL='C' if sys.argv[4] == 'en' else 'zh_CN.UTF-8')
if sys.argv[3] == 'truecolor': os.environ['COLORTERM'] = 'truecolor'
if sys.argv[3] == '256': os.environ['COLORTERM'] = '256color'
if sys.argv[3] == 'no-color': os.environ['NO_COLOR'] = '1'
fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack('HHHH', int(sys.argv[2]), int(sys.argv[1]), 0, 0))
os.execv(sys.argv[5], sys.argv[5:])
"""


def char_width(char):
    if unicodedata.combining(char) or char in "\ufe0e\ufe0f\u200d":
        return 0
    return 2 if unicodedata.east_asian_width(char) in ("W", "F") else 1


def cell_width(text):
    return sum(char_width(char) for char in text)


class Screen:
    """Small VT screen for the cursor/erase operations used by Bubble Tea.

    Assertions read the current screen, so a cell renderer's changed characters
    are never mistaken for complete appended lines. This uses no host packages.
    """
    def __init__(self, columns, rows):
        self.columns, self.rows = columns, rows
        self.cells = [[" "] * columns for _ in range(rows)]
        self.x = self.y = 0
        self.top, self.bottom = 0, rows - 1
        self.saved = (0, 0)
        self.insert_mode = False
        self.synchronized = False
        self.state, self.sequence = "text", ""
        self.decoder = codecs.getincrementaldecoder("utf-8")("replace")

    def resize(self, columns, rows):
        self.cells = [(line[:columns] + [" "] * columns)[:columns] for line in self.cells[:rows]]
        self.cells.extend([[" "] * columns for _ in range(rows - len(self.cells))])
        self.columns, self.rows = columns, rows
        self.x, self.y = min(self.x, columns - 1), min(self.y, rows - 1)
        self.saved = (min(self.saved[0], columns - 1), min(self.saved[1], rows - 1))
        self.top, self.bottom = 0, rows - 1

    @staticmethod
    def cell_offset(row, text_offset):
        """Map a Python string offset to a leading terminal cell, skipping wide continuations."""
        consumed = 0
        for column, cell in enumerate(row):
            if not cell:
                continue
            if consumed >= text_offset:
                return column
            consumed += len(cell)
        return len(row)

    def text_positions(self, label, *, first_row=0, last_row=None, last_column=None):
        """Yield literal matches in visual order, within the caller's search bounds."""
        for y, row in enumerate(self.cells[first_row:last_row], first_row):
            cells = row[:last_column]
            for x, cell in enumerate(cells):
                if cell and "".join(cells[x:]).startswith(label):
                    yield x, y

    def find_text(self, label, **bounds):
        return next(self.text_positions(label, **bounds), None)

    def require_text(self, label, *, description=None, **bounds):
        point = self.find_text(label, **bounds)
        if point is None:
            raise AssertionError((description or "Visible text missing: " + label) + "\n" + self.text())
        return point

    def setting_control(self, heading, label):
        """Find a setting's control on its heading row or its compact continuation."""
        for y, row in enumerate(self.cells):
            if heading not in "".join(row):
                continue
            start = next(x for x, cell in enumerate(row) if cell and "".join(row[x:]).startswith(heading))
            end = next((x for x in range(start, self.columns) if row[x] == "│"), self.columns)
            for line in range(y, min(self.rows, y + 3)):
                cells = self.cells[line]
                if line > y and (cells[start] != " " or not "".join(cells[start:end]).strip()):
                    break
                for x in range(start, end):
                    if cells[x] and "".join(cells[x:]).startswith(label):
                        return x, line
        return None

    def scroll(self, top, bottom, count):
        count = max(-(bottom - top + 1), min(count, bottom - top + 1))
        region = self.cells[top:bottom + 1]
        blank = [[" "] * self.columns for _ in range(abs(count))]
        self.cells[top:bottom + 1] = (region[count:] + blank) if count >= 0 else (blank + region[:count])

    def newline(self):
        if self.y == self.bottom:
            self.scroll(self.top, self.bottom, 1)
        else:
            self.y = min(self.rows - 1, self.y + 1)

    def feed(self, chunk):
        for char in self.decoder.decode(chunk):
            if self.state == "osc":
                if char == "\x07":
                    self.state = "text"
                elif char == "\x1b":
                    self.state = "osc-end"
                continue
            if self.state == "osc-end":
                self.state = "text" if char == "\\" else "osc"
                continue
            if self.state == "charset":
                self.state = "text"
                continue
            if self.state == "escape":
                self.state = "text"
                if char == "[":
                    self.state, self.sequence = "csi", ""
                elif char in "]_":  # OSC and APC strings are not printable text.
                    self.state = "osc"
                elif char in "()":
                    self.state = "charset"
                elif char == "7":
                    self.saved = self.x, self.y
                elif char == "8":
                    self.x, self.y = self.saved
                elif char == "D":
                    self.newline()
                elif char == "M":
                    if self.y == self.top:
                        self.scroll(self.top, self.bottom, -1)
                    else:
                        self.y = max(0, self.y - 1)
                elif char == "E":
                    self.x = 0
                    self.newline()
                continue
            if self.state == "csi":
                if "@" <= char <= "~":
                    self.csi(char, self.sequence)
                    self.state = "text"
                else:
                    self.sequence += char
                continue
            if char == "\x1b":
                self.state = "escape"
            elif char == "\r":
                self.x = 0
            elif char == "\n":
                self.newline()
            elif char == "\b":
                self.x = max(0, self.x - 1)
            elif char == "\t":
                self.x = min(self.columns - 1, (self.x // 8 + 1) * 8)
            elif ord(char) >= 32 and char != "\x7f":
                width = char_width(char)
                if width == 0:
                    if self.x > 0:
                        pos = min(self.x - 1, self.columns - 1)
                        if pos > 0 and self.cells[self.y][pos] == "":
                            pos -= 1
                        self.cells[self.y][pos] += char
                    continue
                if self.x + width > self.columns:
                    self.x = 0
                    self.newline()
                if self.insert_mode:
                    # ICH shifts both cells and their attributes in styled screens.
                    self.csi("@", str(width))
                self.cells[self.y][self.x] = char
                if width == 2:
                    self.cells[self.y][self.x + 1] = ""
                self.x += width

    def csi(self, final, sequence):
        if sequence.startswith(("?", ">", "<", "=")):
            if sequence == "?2026":
                self.synchronized = final == "h"
            if final == "h" and sequence in ("?1049", "?1047"):
                self.cells = [[" "] * self.columns for _ in range(self.rows)]
                self.x = self.y = 0
                self.top, self.bottom = 0, self.rows - 1
            return
        values = sequence.split(";")
        numbers = [int(value) if value.isdigit() else 0 for value in values]
        n = numbers[0] or 1
        if final in ("h", "l") and 4 in numbers:
            self.insert_mode = final == "h"
        elif final in ("H", "f"):
            self.y = min(self.rows - 1, max(0, numbers[0] - 1))
            self.x = min(self.columns - 1, max(0, (numbers[1] if len(numbers) > 1 else 1) - 1))
        elif final == "A": self.y = max(0, self.y - n)
        elif final in ("B", "e"): self.y = min(self.rows - 1, self.y + n)
        elif final in ("C", "a"): self.x = min(self.columns - 1, self.x + n)
        elif final == "D": self.x = max(0, self.x - n)
        elif final == "E": self.y, self.x = min(self.rows - 1, self.y + n), 0
        elif final == "F": self.y, self.x = max(0, self.y - n), 0
        elif final in ("G", "`"): self.x = min(self.columns - 1, n - 1)
        elif final == "d": self.y = min(self.rows - 1, n - 1)
        elif final == "Z": self.x = max(0, ((min(self.x, self.columns - 1) - 1) // 8 - (n - 1)) * 8)
        elif final == "J":
            mode = numbers[0]
            if mode in (2, 3):
                self.cells = [[" "] * self.columns for _ in range(self.rows)]
            elif mode == 0:
                self.cells[self.y][self.x:] = [" "] * (self.columns - self.x)
                for row in range(self.y + 1, self.rows): self.cells[row] = [" "] * self.columns
            elif mode == 1:
                for row in range(self.y): self.cells[row] = [" "] * self.columns
                self.cells[self.y][:self.x + 1] = [" "] * (self.x + 1)
        elif final == "K":
            mode = numbers[0]
            start, end = (0, self.columns) if mode == 2 else ((0, self.x + 1) if mode == 1 else (self.x, self.columns))
            self.cells[self.y][start:end] = [" "] * (end - start)
        elif final == "X":
            end = min(self.columns, self.x + n)
            self.cells[self.y][self.x:end] = [" "] * (end - self.x)
        elif final == "P":
            self.cells[self.y] = (self.cells[self.y][:self.x] + self.cells[self.y][self.x + n:] + [" "] * n)[:self.columns]
        elif final == "@":
            self.cells[self.y] = (self.cells[self.y][:self.x] + [" "] * n + self.cells[self.y][self.x:])[:self.columns]
        elif final in ("L", "M"):
            if self.top <= self.y <= self.bottom:
                self.scroll(self.y, self.bottom, -n if final == "L" else n)
        elif final in ("S", "T"):
            self.scroll(self.top, self.bottom, n if final == "S" else -n)
        elif final == "r":
            top = (numbers[0] or 1) - 1
            bottom = (numbers[1] if len(numbers) > 1 and numbers[1] else self.rows) - 1
            if 0 <= top < bottom < self.rows:
                self.top, self.bottom = top, bottom
                self.x = self.y = 0
        elif final == "s": self.saved = self.x, self.y
        elif final == "u": self.x, self.y = self.saved

    def text(self):
        return "\n".join("".join(line).rstrip() for line in self.cells)


class Terminal:
    def __init__(self, command, *, columns=120, rows=40, screen_type=Screen, environment=None):
        self.raw = bytearray()
        self.screen = screen_type(columns, rows)
        self.closed = False
        self.status = None
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", rows, columns, 0, 0))
            env = os.environ.copy()
            env.update(TERM="xterm-256color", NO_COLOR="1", LC_ALL="C")
            for key, value in (environment or {}).items():
                if value is None:
                    env.pop(key, None)
                else:
                    env[key] = value
            os.execvpe(command[0], command, env)
        os.set_blocking(self.fd, False)

    @classmethod
    def fixture(cls, binary, test_name, *, environment, language, profile,
                screen_type=Screen, columns=160, rows=45):
        """Start a Go fixture with matching PTY/screen geometry and isolated color settings."""
        env = dict.fromkeys(('NO_COLOR', 'COLORTERM', 'CLICOLOR', 'CLICOLOR_FORCE',
                             'TERM_PROGRAM', 'TMUX', 'TMUX_PANE', 'LAZYCLASH_SWITCH_STYLE', 'LAZYCLASH_ICONS', 'STY', 'ZELLIJ'))
        env.update(TERM="xterm-256color", LC_ALL="C" if language == "en" else "zh_CN.UTF-8")
        if profile == "truecolor":
            env['COLORTERM'] = 'truecolor'
        if profile == "256":
            env['COLORTERM'] = '256color'
        if profile == "no-color":
            env['NO_COLOR'] = '1'
        env.update(environment)
        command = [str(binary.resolve()), "-test.run=^" + test_name + "$", "-test.count=1"]
        return cls(command, columns=columns, rows=rows, screen_type=screen_type, environment=env)

    def read(self, timeout=0.1):
        if self.closed or not select.select([self.fd], [], [], timeout)[0]:
            return
        try:
            chunk = os.read(self.fd, 65536)
        except OSError as exc:
            if exc.errno == errno.EIO:
                self.closed = True
                return
            raise
        if not chunk:
            self.closed = True
            return
        self.raw.extend(chunk)
        self.screen.feed(chunk)
        # Answer the terminal queries which can be issued during startup.
        if b"\x1b[6n" in chunk:
            self.send(b"\x1b[1;1R")
        if b"\x1b]11;?" in chunk:
            self.send(b"\x1b]11;rgb:0000/0000/0000\x07")

    def text(self):
        return ANSI.sub("", self.raw.decode("utf-8", errors="replace"))

    def send(self, data):
        # Large pastes can exceed the nonblocking PTY's input buffer.
        # A successful write may still cover just a prefix.
        while data:
            try:
                count = os.write(self.fd, data)
            except BlockingIOError:
                if not select.select([], [self.fd], [], 4)[1]:
                    raise TimeoutError("PTY input did not drain")
                continue
            if not count:
                raise BrokenPipeError("PTY closed during write")
            data = data[count:]

    def wait_until(self, predicate, description, timeout=10, *, interval=0.05,
                   require_complete=True, read_first=True, stop_on_close=True):
        """Poll a page condition with the caller's existing frame and read ordering."""
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            if read_first:
                self.read(interval)
            ready = not self.screen.synchronized and (not require_complete or self.screen.state == "text")
            if ready and predicate():
                return
            if not read_first:
                self.read(interval)
            if stop_on_close and self.closed:
                break
        raise AssertionError(description + "\n" + self.screen.text())

    def wait(self, needle, timeout=20, after=0):
        self.wait_until(
            lambda: needle in self.screen.text() and (not after or len(self.text()) > after),
            "PTY did not render expected text: " + repr(needle) + "\nCurrent terminal screen:",
            timeout, interval=0.1, require_complete=False, read_first=False)

    def wait_absent(self, needle, timeout=10):
        self.wait_until(lambda: needle not in self.screen.text(),
                        "PTY did not close expected screen: " + repr(needle), timeout,
                        interval=0.1, require_complete=False, read_first=False, stop_on_close=False)

    def wait_selected_proxy(self, name, timeout=20):
        selected = re.compile(r"▌[ ›]" + re.escape(name) + r"(?=[ \t]{2,}|$)")
        self.wait_until(lambda: any(selected.search(line) for line in self.screen.text().splitlines()),
                        "PTY did not confirm selected proxy: " + repr(name), timeout,
                        interval=0.1, require_complete=False, read_first=False)

    def resize(self, columns, rows):
        changed = (columns, rows) != (self.screen.columns, self.screen.rows)
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, columns, 0, 0))
        self.screen.resize(columns, rows)
        os.kill(self.pid, signal.SIGWINCH)
        if changed:
            # A quiet PTY before the first SIGWINCH redraw is not a settled
            # frame. Give the program a chance to replace the clipped old view.
            self.read(0.5)

    def key(self, data):
        self.send(data)
        self.read(0.08)

    def settle(self, timeout=4, *, interval=0.03, description="PTY did not finish a frame"):
        """Drain two quiet reads of complete frames before inspecting an input/focus change."""
        deadline, quiet = time.monotonic() + timeout, 0
        while time.monotonic() < deadline:
            before = len(self.raw)
            self.read(interval)
            complete = not self.screen.synchronized and self.screen.state == "text"
            quiet = quiet + 1 if len(self.raw) == before and complete else 0
            if quiet == 2:
                return
        raise AssertionError(description + "\n" + self.screen.text())

    def mouse_event(self, button, x, y, final="M", *, count=1):
        """Send one batch of SGR mouse events using zero-based screen coordinates."""
        self.key(f"\x1b[<{button};{x+1};{y+1}{final}".encode() * count)

    def click(self, x, y, *, button=0):
        # Keep press and release in one key call, with one read afterwards.
        self.key(f"\x1b[<{button};{x+1};{y+1}M\x1b[<{button};{x+1};{y+1}m".encode())

    def hover(self, x, y):
        self.mouse_event(35, x, y)

    def paste(self, value):
        self.key(b"\x1b[200~" + value.encode() + b"\x1b[201~")

    def header_icon(self, icon, *, click=False):
        """Find a fixed page action even when a scrolling card uses the same icon."""
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline:
            if not self.screen.synchronized:
                header = self.screen.cells[:3]
                for y, row in enumerate(header):
                    line = "".join(row)
                    offset = line.find(icon)
                    if offset >= 0:
                        if click:
                            x = self.screen.cell_offset(row, offset)
                            self.click(x, y)
                        return y
                if any("×" in row for row in header):
                    self.click_text("×")  # A notification can cover the action.
            self.read()
            if self.closed:
                break
        raise AssertionError("Missing page header icon: " + icon + "\n" + self.screen.text())

    def click_text(self, label):
        self.wait(label)
        point = self.screen.find_text(label)
        if point is None:
            raise AssertionError("Current PTY screen has no clickable text: " + label)
        self.click(*point)

    def click_settings_gear(self, label):
        self.wait_until(lambda: self.screen.setting_control(label, "⚙"),
                        "Missing settings gear beside " + label)
        self.click(*self.screen.setting_control(label, "⚙"))

    def enter_acceleration_url(self, address):
        self.key(b"\t")  # Move from the selected method to its empty address.
        self.key(address.encode("ascii"))
        self.wait(address)

    def local_ready(self, source):
        # The initial footer may paint before the asynchronous state read ends.
        # Wait for the ready preparation view before sending its local shortcut.
        self.wait("Download and install")
        self.key(b"1")  # Explicitly enter Overview content from navigation.
        self.key(b"b")
        self.wait("Absolute executable path")
        self.key(os.fsencode(source))
        # Typing a long path produces multiple incremental frames. Waiting for
        # its visible suffix and draining them prevents later Tab checks from
        # inspecting old input frames, especially with notifications present.
        self.wait(os.fsdecode(source)[-16:])
        self.settle()
        # The local source shortcut focuses the path input. Follow real Tab
        # navigation so the viewport reveals the focused installation action.
        for _ in range(16):
            self.key(b"\t")
            self.settle()
            if re.search(r"›\s*(?:\[\s*)?Install from file(?:\s*\])?(?=\s{2,}|$)", self.screen.text(), re.MULTILINE):
                return
        raise AssertionError("Local installation action is not keyboard accessible\n" + self.screen.text())

    def exit(self, key=b"q"):
        self.send(key)
        self.wait_exit()

    def wait_exit(self, expected=0):
        end = time.monotonic() + 15
        while time.monotonic() < end:
            self.read()
            got, status = os.waitpid(self.pid, os.WNOHANG)
            if got:
                self.status = status
                code = os.waitstatus_to_exitcode(status)
                if code != expected:
                    raise AssertionError(f"TUI exited with {code}, expected {expected}")
                return
        raise AssertionError("TUI failed to exit and clean up within 15 seconds")

    def cleanup(self):
        # The PTY child created its own session. Also reap any of its children
        # after an abrupt parent exit so a failed cancellation test cannot leak.
        try:
            os.killpg(self.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        if self.status is None:
            try:
                os.waitpid(self.pid, 0)
            except ChildProcessError:
                pass
        os.close(self.fd)


class StyledScreen(Screen):
    """Keep SGR attributes alongside the existing, tested VT cell geometry."""
    def __init__(self, columns, rows):
        super().__init__(columns, rows)
        self.style = DEFAULT_STYLE
        self.styles = [[self.style] * columns for _ in range(rows)]
        self.style_decoder = codecs.getincrementaldecoder("utf-8")("replace")

    def resize(self, columns, rows):
        self.styles = [(row[:columns] + [self.style] * columns)[:columns] for row in self.styles[:rows]]
        self.styles.extend([[self.style] * columns for _ in range(rows - len(self.styles))])
        super().resize(columns, rows)

    def scroll(self, top, bottom, count):
        count = max(-(bottom - top + 1), min(count, bottom - top + 1))
        region = self.styles[top:bottom + 1]
        blank = [[self.style] * self.columns for _ in range(abs(count))]
        self.styles[top:bottom + 1] = region[count:] + blank if count >= 0 else blank + region[:count]
        super().scroll(top, bottom, count)

    def feed(self, chunk):
        for char in self.style_decoder.decode(chunk):
            width = char_width(char) if self.state == "text" and ord(char) >= 32 and char != "\x7f" else 0
            super().feed(char.encode("utf-8"))
            if width:
                self.styles[self.y][self.x - width:self.x] = [self.style] * width

    def csi(self, final, sequence):
        if final == "m":
            params = [[int(value) if value.isdigit() else 0 for value in group.split(":")]
                      for group in sequence.split(";")]
            fg, bg, bold, underline = self.style
            index = 0
            while index < len(params):
                code, *subparams = params[index]
                if code == 0:
                    fg, bg, bold, underline = DEFAULT_STYLE
                elif code in (1, 22):
                    bold = code == 1
                elif code == 4:
                    underline = subparams[0] if subparams else 1
                elif code == 24:
                    underline = 0
                elif code == 39:
                    fg = DEFAULT_STYLE[0]
                elif code == 49:
                    bg = DEFAULT_STYLE[1]
                elif code in (38, 48, 58):
                    color_params = subparams or [group[0] for group in params[index + 1:index + 5]]
                    mode = color_params[0] if color_params else 0
                    length = 3 if mode == 2 else (1 if mode == 5 else 0)
                    if length and len(color_params) > length:
                        start = 2 if subparams and mode == 2 and len(color_params) >= 5 else 1
                        channels = color_params[start:start + length]
                        color = tuple(channels) if mode == 2 else palette(channels[0])
                        if code == 38:
                            fg = color
                        elif code == 48:
                            bg = color
                        if not subparams:
                            index += length + 1
                elif 30 <= code <= 37 or 90 <= code <= 97:
                    fg = palette(code - 30 if code < 90 else code - 90 + 8)
                elif 40 <= code <= 47 or 100 <= code <= 107:
                    bg = palette(code - 40 if code < 100 else code - 100 + 8)
                index += 1
            self.style = fg, bg, bold, underline
            return
        if sequence.startswith("?") and final == "h" and sequence in ("?1049", "?1047"):
            self.styles = [[self.style] * self.columns for _ in range(self.rows)]
        numbers = [int(value) if value.isdigit() else 0 for value in sequence.split(";")]
        n = numbers[0] or 1
        if final == "J":
            mode = numbers[0]
            if mode in (2, 3):
                self.styles = [[self.style] * self.columns for _ in range(self.rows)]
            elif mode == 0:
                self.styles[self.y][self.x:] = [self.style] * (self.columns - self.x)
                for row in range(self.y + 1, self.rows):
                    self.styles[row] = [self.style] * self.columns
            elif mode == 1:
                for row in range(self.y):
                    self.styles[row] = [self.style] * self.columns
                self.styles[self.y][:self.x + 1] = [self.style] * (self.x + 1)
        elif final == "K":
            start, end = (0, self.columns) if numbers[0] == 2 else ((0, self.x + 1) if numbers[0] == 1 else (self.x, self.columns))
            self.styles[self.y][start:end] = [self.style] * (end - start)
        elif final == "X":
            end = min(self.columns, self.x + n)
            self.styles[self.y][self.x:end] = [self.style] * (end - self.x)
        elif final == "P":
            self.styles[self.y] = (self.styles[self.y][:self.x] + self.styles[self.y][self.x + n:] + [self.style] * n)[:self.columns]
        elif final == "@":
            self.styles[self.y] = (self.styles[self.y][:self.x] + [self.style] * n + self.styles[self.y][self.x:])[:self.columns]
        super().csi(final, sequence)
