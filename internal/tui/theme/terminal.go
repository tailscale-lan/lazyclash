package theme

import (
	"image/color"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// SSH often forwards only TERM, including for RGB clients that cannot report
// their color depth on request. Use RGB for an otherwise unidentified XTerm
// session. An explicit color hint or a multiplexer selects its own profile.
func ColorEnvironment(env uv.Environ) uv.Environ {
	if env.Getenv("TERM") != "xterm-256color" || env.Getenv("COLORTERM") != "" ||
		env.Getenv("NO_COLOR") != "" || env.Getenv("TMUX") != "" || env.Getenv("STY") != "" {
		return env
	}
	switch strings.ToLower(env.Getenv("TERM_PROGRAM")) {
	case "", "termius", "ghostty", "otty", "windows_terminal":
		return append(env, "COLORTERM=truecolor")
	}
	return env
}

// Profile keeps a late terminal capability response from overriding the
// user's explicit request for no color. NO_COLOR uses its standard nonempty
// value semantics rather than treating the value as a boolean.
func Profile(environ []string, detected colorprofile.Profile) colorprofile.Profile {
	for _, entry := range environ {
		if value, ok := strings.CutPrefix(entry, "NO_COLOR="); ok && value != "" {
			return colorprofile.ASCII
		}
	}
	return detected
}

// Apply the selected palette and terminal capability to the final composed screen,
// including nested Bubbles controls. Only control sequences require decoding.
func Adapt(screen string, profile colorprofile.Profile, light bool) string {
	if !light && (profile == colorprofile.TrueColor || profile == colorprofile.Unknown) {
		return screen
	}
	if profile != colorprofile.Unknown && profile <= colorprofile.ASCII {
		return ansi.Strip(screen)
	}
	return mapColors(screen, framePalette{profile, light}.color)
}

// ShadeBackdrop blends both halves of a pixel cell with the same opaque veil.
// Resolve UI colors before blending so the rail and its end caps match on
// Mist. Leave quantization to Adapt, after the dialog has been composited.
func ShadeBackdrop(screen string, profile colorprofile.Profile, light bool) string {
	palette := framePalette{colorprofile.TrueColor, light}
	veil := color.RGBA{8, 15, 26, 255}
	if light {
		veil = color.RGBA{157, 177, 197, 255}
	} else if profile == colorprofile.ANSI256 {
		// Keep the primary action above the first blue step in the xterm cube.
		veil = color.RGBA{18, 25, 36, 255}
	}
	blend := func(ink, cover uint8) uint8 {
		return uint8((45*int(ink) + 55*int(cover) + 50) / 100)
	}
	return mapColors(Render(screen, Foreground, Background, false), func(c color.Color, role int) color.Color {
		ink := rgba(palette.color(c, role))
		r, g, b := blend(ink.R, veil.R), blend(ink.G, veil.G), blend(ink.B, veil.B)
		if profile == colorprofile.ANSI256 && max(r, g, b)-min(r, g, b) < 32 {
			// Near-neutral fills can otherwise jump to saturated cyan or blue.
			return color.Gray{Y: uint8((int(r) + int(g) + int(b)) / 3)}
		}
		return color.RGBA{r, g, b, 255}
	})
}

// Map each distinct SGR sequence once, preserving graphemes and cell positions.
func mapColors(screen string, transform func(color.Color, int) color.Color) string {
	var out strings.Builder
	out.Grow(len(screen))
	styles := make(map[string]string)
	parser := ansi.GetParser()
	defer ansi.PutParser(parser)
	for len(screen) > 0 {
		// In a UTF-8 string raw C1 control bytes (CSI, OSC, etc.) decode as
		// RuneError. Copy regular text in runs without splitting CJK or emoji.
		start := strings.IndexFunc(screen, func(r rune) bool { return r == ansi.ESC || r == utf8.RuneError })
		if start < 0 {
			out.WriteString(screen)
			break
		}
		out.WriteString(screen[:start])
		seq, _, n, _ := ansi.DecodeSequence(screen[start:], ansi.NormalState, nil)
		screen = screen[start+n:]
		if !ansi.HasCsiPrefix(seq) || seq[len(seq)-1] != 'm' {
			out.WriteString(seq)
			continue
		}
		value, ok := styles[seq]
		if !ok {
			value = seq
			parser.Reset()
			ansi.DecodeSequence(seq, ansi.NormalState, parser)
			if parser.Command() == 'm' {
				value = mapStyle(parser.Params(), transform)
			}
			styles[seq] = value
		}
		out.WriteString(value)
	}
	return out.String()
}

type framePalette struct {
	profile colorprofile.Profile
	light   bool
}

func mapStyle(params ansi.Params, transform func(color.Color, int) color.Color) string {
	var style ansi.Style
	for i := 0; i < len(params); i++ {
		param := params[i].Param(0)
		if param == 38 || param == 48 || param == 58 {
			var c color.Color
			if n := ansi.ReadStyleColor(params[i:], &c); n > 0 && c != nil {
				c = transform(c, param)
				switch param {
				case 38:
					style = style.ForegroundColor(c)
				case 48:
					style = style.BackgroundColor(c)
				case 58:
					style = style.UnderlineColor(c)
				}
				i += n - 1
				continue
			}
		}
		// Preserve non-color attributes, including colon-separated subparameters
		// such as curly underlining, without changing their meaning.
		value := strconv.Itoa(param)
		for params[i].HasMore() && i+1 < len(params) {
			i++
			value += ":" + strconv.Itoa(params[i].Param(0))
		}
		style = append(style, value)
	}
	return style.String()
}

func ForegroundForProfile(c color.Color, profile colorprofile.Profile, light bool) color.Color {
	return (framePalette{profile, light}).color(c, 38)
}
