"""Shared locale loading and terminal color-protocol checks for PTY suites."""
import json
from pathlib import Path
import re


LOCALES = Path(__file__).resolve().parents[1] / "internal" / "i18n" / "locales"
SGR = re.compile(rb"\x1b\[([0-9;:]*)m")
RGB = re.compile(rb"\x1b\[[0-9;:]*[34]8[;:]2[;:]")
INDEXED = re.compile(rb"\x1b\[[0-9;:]*[34]8[;:]5[;:]")
OSC_SET = re.compile(rb"\x1b\](?:10|11);(?!\?)")
CAPSULE_EDGES = str.maketrans("\ue0b6\ue0b4", "[]")


def button_text(row):
    """Match rounded and plain button labels without moving the cell coordinates."""
    return row.translate(CAPSULE_EDGES)


def load_labels(language):
    labels = {}
    for path in LOCALES.glob(language + ".*.json"):
        labels.update(json.loads(path.read_text()))
    return labels


def segmented_faces(titles, counts=None, *, screen=None):
    """Locate each segment's first cell, including its marker and title padding."""
    # Trailing spaces reserve room for growing counts without shifting the face.
    counts = {mode: str(value) for mode, value in (counts or {}).items()}
    reserve = {mode: 1 + max(2, len(count)) for mode, count in counts.items()}
    visible = {mode: 1 + len(count.rstrip()) for mode, count in counts.items()}
    widest = max(width + reserve.get(mode, 0) for mode, (_, _, width) in titles.items())
    compact = {
        mode: (x - 1 - (widest - width - visible.get(mode, 0)) // 2, y)
        for mode, (x, y, width) in titles.items()
    }
    # Look one cell outside the compact face for a cap or a plain marker.
    # This works even when all titles have wrapped onto separate rows.
    pad = int(screen is not None and any(
        x > 0 and screen.cells[y][x - 1] in ("\ue0b6", "*", "+", "›") for x, y in compact.values()))
    return {mode: (x - pad, y, widest + 2 + 2 * pad) for mode, (x, y) in compact.items()}


def segment_focused(terminal, titles, segment, profile, counts=None):
    x, y, width = titles[segment]
    if profile == "no-color":
        left, _, _ = segmented_faces(titles, counts, screen=terminal.screen)[segment]
        return terminal.screen.cells[y][left] in ("›", "+")
    return all(style[3] == 1 for style in terminal.screen.styles[y][x:x + width])


def check_segmented_selection(terminal, titles, selected, profile, counts=None, *, focused=None):
    """Check selection and keyboard focus independently, including wrapped rows."""
    segments = segmented_faces(titles, counts, screen=terminal.screen)
    backgrounds = {}
    positions = list(segments.values())
    for (x, y, width), (next_x, next_y, _) in zip(positions, positions[1:]):
        if y == next_y:
            assert x + width == next_x, "adjacent segments must touch without a divider"
    for segment, (x, y, width) in titles.items():
        left, _, face_width = segments[segment]
        has_focus = segment_focused(terminal, titles, segment, profile, counts)
        if focused is not None:
            assert has_focus == (segment == focused), (segment, "wrong segment focus", focused)
        if profile == "no-color":
            marker = terminal.screen.cells[y][left]
            assert (marker in ("*", "+")) == (segment == selected), (segment, marker)
            continue
        styles = terminal.screen.styles[y]
        background = styles[x][1]
        right = left + face_width - 1
        cells = terminal.screen.cells[y]
        if segment == selected:
            assert (cells[left], cells[right]) == ("\ue0b6", "\ue0b4"), "selected capsule lost an end cap"
        for col in range(left, right + 1):
            glyph = cells[col]
            assert glyph != "›", "capsule focus replaced a rail cell"
            assert styles[col][3] == int(has_focus and x <= col < x + width), "focus must underline only the title"
            # Powerline end caps draw the segment fill in the foreground.
            cap = (col == left and glyph == "\ue0b6") or (col == right and glyph == "\ue0b4")
            assert styles[col][0 if cap else 1] == background, (segment, col, "incomplete segment fill")
        assert all(bool(style[2]) == (segment == selected)
                   for style in styles[x:x + width]), "wrong segment label emphasis"
        backgrounds[segment] = background
    if backgrounds:
        chosen = backgrounds.pop(selected)
        assert all(other != chosen for other in backgrounds.values()), "selected segment has no distinct fill"


def check_color_profile(raw, profile, *, require_rgb=False, require_indexed=False, check_palette=True, allow_combined_resets=False):
    if check_palette:
        assert not OSC_SET.search(raw), "application changed the terminal palette"
    if profile in ("256", "ansi256"):
        assert not RGB.search(raw), "ANSI256 emitted RGB styling"
    if profile == "no-color":
        values = SGR.findall(raw)
        if allow_combined_resets:
            values = [part for value in values for part in value.split(b";")]
        styled = [value for value in values if value not in (b"", b"0")]
        assert not styled, "NO_COLOR emitted styling: " + repr(styled[:4])
    if require_rgb:
        assert RGB.search(raw), "True Color profile emitted no RGB styling"
    if require_indexed:
        assert INDEXED.search(raw), "ANSI256 emitted no indexed styling"


def palette(index):
    base = ["#000000", "#800000", "#008000", "#808000", "#000080", "#800080", "#008080", "#c0c0c0",
            "#808080", "#ff0000", "#00ff00", "#ffff00", "#0000ff", "#ff00ff", "#00ffff", "#ffffff"]
    if index < 16:
        return base[index]
    if index >= 232:
        return (8 + (index - 232) * 10,) * 3
    index -= 16
    cube = [0, 95, 135, 175, 215, 255]
    return cube[index // 36], cube[index // 6 % 6], cube[index % 6]
