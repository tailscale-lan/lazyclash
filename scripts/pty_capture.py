"""PTY screen captures and best-effort failure evidence."""
from pathlib import Path
import sys
import unicodedata


DEFAULT_STYLE = ("#d8dee9", "#303841", False, 0)


def _cjk_faces(load):
    # PingFang defaults to HK, which can leave some zh-Hans glyphs blank.
    # A collection may put the heavier face before the regular one.
    regular = None
    bold = {}
    for index in range(32):
        try:
            face = load(index)
        except OSError:
            if index == 0:
                raise
            break
        family, weight = face.getname()
        if index == 0 or ("SC" in family and weight == "Regular"):
            regular = face
        if weight in ("Bold", "Semibold", "SemiBold", "W6"):
            bold[family] = face
    return regular, bold.get(regular.getname()[0], regular)


def png(screen, path, font_path, cjk_path, size):
    from PIL import Image, ImageDraw, ImageFont
    font = ImageFont.truetype(str(font_path), size)
    if cjk_path and cjk_path.suffix.lower() == ".ttc":
        cjk, cjk_bold = _cjk_faces(lambda index: ImageFont.truetype(str(cjk_path), size, index=index))
    else:
        cjk = cjk_bold = ImageFont.truetype(str(cjk_path), size) if cjk_path else font
    emoji_path = Path("/System/Library/Fonts/Apple Color Emoji.ttc")
    emoji = ImageFont.truetype(str(emoji_path), 20) if emoji_path.is_file() else None
    bold = font
    if font_path.suffix.lower() == ".ttc":
        for index in range(1, 8):
            try:
                candidate = ImageFont.truetype(str(font_path), size, index=index)
            except OSError:
                break
            if candidate.getname()[1] == "Bold":
                bold = candidate
                break
    cell_w = round(font.getlength("M"))
    ascent, descent = font.getmetrics()
    underline_y = ascent + descent + 1
    double_underline = any(style[3] == 2 for row in screen.styles for style in row)
    cell_h = underline_y + (3 if double_underline else 2)
    # Terminals fall back to a symbol font for the one-cell information icon.
    # Menlo has no circled i; its CJK fallback contains the glyph at full width.
    info_font = cjk.font_variant(size=cell_w)
    # A terminal can fall back to Apple Symbols for locate, paste and copy.
    symbols_path = Path("/System/Library/Fonts/Apple Symbols.ttf")
    symbols = ImageFont.truetype(str(symbols_path), cell_w + 2) if symbols_path.is_file() else None
    image = Image.new("RGB", (screen.columns * cell_w, screen.rows * cell_h), DEFAULT_STYLE[1])
    draw = ImageDraw.Draw(image)
    for y, row in enumerate(screen.cells):
        for x, text in enumerate(row):
            if not text:
                continue
            fg, bg, heavy, underline = screen.styles[y][x]
            cells = 2 if unicodedata.east_asian_width(text[0]) in "WF" else 1
            left, top = x * cell_w, y * cell_h
            draw.rectangle((left, top, left + cells * cell_w - 1, top + cell_h - 1), fill=bg)
            # Nerd Fonts uses both the BMP and supplementary private use areas.
            # Those glyphs come from the requested terminal face, not CJK fallback.
            if ord(text[0]) >= 0x2E80 and unicodedata.category(text[0]) != "Co":
                chosen = cjk_bold if heavy else cjk
            else:
                chosen = bold if heavy else font
            if 0x2800 <= ord(text[0]) <= 0x28FF:
                dots = ord(text[0]) - 0x2800
                radius = max(1, cell_w // 10)
                for bit, (column, row) in enumerate(((0, 0), (0, 1), (0, 2), (1, 0), (1, 1), (1, 2), (0, 3), (1, 3))):
                    if dots & (1 << bit):
                        center_x = left + round(cell_w * (column + 1) / 3)
                        center_y = top + round(cell_h * (row + 1) / 5)
                        draw.ellipse((center_x - radius, center_y - radius, center_x + radius, center_y + radius), fill=fg)
            elif text in "│─┌┐└┘├┤┬┴┼":
                center_x, center_y = left + cell_w // 2, top + cell_h // 2
                if text in "│┌┐├┤┬┼":
                    draw.line((center_x, center_y, center_x, top + cell_h - 1), fill=fg)
                if text in "│└┘├┤┴┼":
                    draw.line((center_x, top, center_x, center_y), fill=fg)
                if text in "─┐┘┤┬┴┼":
                    draw.line((left, center_y, center_x, center_y), fill=fg)
                if text in "─┌└├┬┴┼":
                    draw.line((center_x, center_y, left + cell_w - 1, center_y), fill=fg)
            elif (text == "ⓘ" and cjk_path) or (text in ("⌖", "⎘", "⧉") and symbols):
                face = info_font if text == "ⓘ" else symbols
                x0, y0, x1, y1 = face.getbbox(text)
                draw.text((left + (cell_w - x1 - x0) // 2, top + (cell_h - y1 - y0) // 2),
                          text, font=face, fill=fg)
            elif text == "💤" and emoji:
                draw.text((left + max(0, (cells * cell_w - 20) // 2), top + max(0, (cell_h - 20) // 2)),
                          text, font=emoji, embedded_color=True)
            elif text == "▔":
                draw.rectangle((left, top, left + cell_w - 1, top + max(1, round(cell_h / 8)) - 1), fill=fg)
            elif text in ("▆", "▂"):
                height = round(cell_h * (3 if text == "▆" else 1) / 4)
                draw.rectangle((left, top + cell_h - height, left + cell_w - 1, top + cell_h - 1), fill=fg)
            elif text in ("▄", "▀", "▗", "▝", "▖", "▘"):
                first_x = left + round(cell_w / 2) if text in ("▗", "▝") else left
                last_x = left + (max(1, round(cell_w / 2)) if text in ("▖", "▘") else cell_w) - 1
                half_height = cell_h // 2
                first_y = top if text in ("▀", "▝", "▘") else top + cell_h - half_height
                draw.rectangle((first_x, first_y, last_x, first_y + half_height - 1), fill=fg)
            elif text == "▌":
                draw.rectangle((left, top, left + max(1, round(cell_w / 2)) - 1, top + cell_h - 1), fill=fg)
            elif text in ("\ue0b6", "\ue0b4"):
                # Match the cell-sized Powerline shapes of terminals with
                # built-in glyphs, even when the capture font lacks them.
                x0 = left if text == "\ue0b6" else left - cell_w
                start = 90 if text == "\ue0b6" else 270
                draw.pieslice((x0, top, x0 + 2 * cell_w - 1, top + cell_h - 1),
                              start, start + 180, fill=fg)
            else:
                # The selected font already paints the text glyph. Some Pillow
                # backends otherwise draw VS15 itself as a missing glyph.
                draw.text((left, top + 1), text.replace("\ufe0e", ""), font=chosen, fill=fg)
            if underline:
                # Leave room for CJK fallback glyphs below the Latin baseline.
                line_y = top + underline_y
                draw.line((left, line_y, left + cells * cell_w - 1, line_y), fill=fg)
                if underline == 2:
                    draw.line((left, line_y + 2, left + cells * cell_w - 1, line_y + 2), fill=fg)
    image.save(path)


def capture_arguments(parser):
    parser.add_argument("--png", action="store_true", help="Also redraw actual PTY cell states as PNG (requires Pillow)")
    parser.add_argument("--font", type=Path, help="Monospace TTF/TTC; defaults to Menlo or DejaVu Sans Mono")
    parser.add_argument("--cjk-font", type=Path, help="Chinese TTF/TTC; defaults to installed PingFang or Noto CJK")
    parser.add_argument("--font-size", type=int, default=18)


def configure_fonts(parser, args):
    if not args.png:
        return
    from PIL import Image  # noqa: F401
    fonts = [args.font] if args.font else [Path("/System/Library/Fonts/Menlo.ttc"), Path("/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf")]
    args.font = next((font for font in fonts if font.is_file()), None)
    if args.font is None:
        parser.error("--font must select an existing monospace TTF/TTC file")
    cjk_fonts = ([args.cjk_font] if args.cjk_font else
                 [Path("/System/Library/Fonts/PingFang.ttc"),
                  *Path("/System/Library/AssetsV2").glob("com_apple_MobileAsset_Font*/*/AssetData/PingFang.ttc"),
                  Path("/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc"),
                  Path("/System/Library/Fonts/Supplemental/Songti.ttc")])
    args.cjk_font = next((font for font in cjk_fonts if font.is_file()), None)


def save_snapshot(terminal, output, name, args=None, *, transcript=False, newline=True):
    """Save the current cells without reading or waiting on the child process."""
    if transcript:
        (output / (name + ".ansi")).write_bytes(terminal.raw)
    (output / (name + ".txt")).write_text(terminal.screen.text() + ("\n" if newline else ""))
    if args is not None and args.png:
        png(terminal.screen, output / (name + ".png"), args.font, args.cjk_font, args.font_size)


def capture(terminal, output, name, args):
    terminal.settle(description="PTY did not settle")
    # Keep the cumulative transcript once, at session end or on failure.
    save_snapshot(terminal, output, name, args, transcript=name in ("failed", "final"))


def capture_failure(terminal, output, args=None, *, name="failed"):
    """Preserve the original exception even if evidence writing or PNG rendering fails."""
    artifacts = [
        ("ansi", lambda path: path.write_bytes(terminal.raw)),
        ("txt", lambda path: path.write_text(terminal.screen.text() + "\n")),
    ]
    if args is not None and args.png:
        artifacts.append(("png", lambda path: png(terminal.screen, path, args.font, args.cjk_font, args.font_size)))
    for extension, write in artifacts:
        path = output / (name + "." + extension)
        try:
            write(path)
        except Exception as error:
            print("Could not save PTY failure evidence:", path, error, file=sys.stderr)
