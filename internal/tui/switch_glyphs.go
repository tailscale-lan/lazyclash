package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// Keep capability discovery local to the active terminal. A client may
// render both semicircles without implementing either coverage protocol.
type switchGlyphs struct {
	probe       switchProbe
	left, right bool
}

type switchProbe uint8

const (
	probeSupport switchProbe = iota + 1
	probeCoverage
)

// OSC 7771 uses decimal codepoints. Glyph Protocol uses hex and requires a
// support reply before any query. DA1 ends discovery on other terminals.
const (
	switchGlyphProbe = "\x1b]7771;?;57526;57524\x1b\\" + "\x1b_25a1;s\x1b\\" + ansi.RequestPrimaryDeviceAttributes
	switchGlyphQuery = "\x1b_25a1;q;cp=e0b6\x1b\\\x1b_25a1;q;cp=e0b4\x1b\\"
)

func (g switchGlyphs) capsule() bool { return g.left && g.right }

func detectSwitchGlyphs(env tea.EnvMsg) (switchGlyphs, tea.Cmd) {
	if env.Getenv("NO_COLOR") != "" {
		return switchGlyphs{}, nil
	}
	capsule := switchGlyphs{left: true, right: true}
	switch strings.ToLower(env.Getenv("LAZYCLASH_SWITCH_STYLE")) {
	case "capsule":
		return capsule, nil
	case "pixel":
		return switchGlyphs{}, nil
	}

	term := strings.ToLower(env.Getenv("TERM"))
	if term == "" || term == "dumb" || term == "linux" {
		return switchGlyphs{}, nil
	}
	// Multiplexers can consume APC as a pane title. Don't send a probe
	// that won't reach the renderer. Low-color modes use pixels in View.
	if switchMultiplexer(env) {
		return capsule, nil
	}

	capsule.probe = probeSupport
	return capsule, tea.Raw(switchGlyphProbe)
}

func switchMultiplexer(env tea.EnvMsg) bool {
	term := strings.ToLower(env.Getenv("TERM"))
	return strings.HasPrefix(term, "tmux") || strings.HasPrefix(term, "screen") ||
		env.Getenv("TMUX") != "" || env.Getenv("STY") != "" || env.Getenv("ZELLIJ") != ""
}

func (g *switchGlyphs) update(msg tea.Msg) (cmd tea.Cmd) {
	switch v := msg.(type) {
	case tea.EnvMsg:
		*g, cmd = detectSwitchGlyphs(v)
	case uv.UnknownOscEvent:
		if g.probe == probeSupport {
			g.oscCoverage(string(v))
		}
	case uv.PrimaryDeviceAttributesEvent:
		if g.probe == probeSupport {
			g.probe = 0
		}
	case uv.UnknownApcEvent:
		body, ok := strings.CutSuffix(string(v), "\x1b\\")
		if !ok {
			break
		}
		if g.probe == probeSupport && strings.HasPrefix(body, "\x1b_25a1;s;fmt=") {
			// Once the terminal offers coverage reports, require both halves.
			*g = switchGlyphs{probe: probeCoverage}
			return tea.Raw(switchGlyphQuery)
		}
		if reply, ok := strings.CutPrefix(body, "\x1b_25a1;q;cp="); ok && g.probe == probeCoverage {
			g.coverage(reply)
		}
	}
	return cmd
}

func (g *switchGlyphs) oscCoverage(event string) {
	reply, ok := strings.CutPrefix(event, "\x1b]7771;!")
	if !ok {
		return
	}
	body, ok := strings.CutSuffix(reply, "\x1b\\")
	if !ok {
		body, ok = strings.CutSuffix(reply, "\a")
	}
	if !ok || (body != "" && body[0] != ';') {
		return
	}
	// Missing codepoints can be omitted or leave an empty field.
	var found switchGlyphs
	for cp := range strings.SplitSeq(body, ";") {
		switch cp {
		case "57526":
			found.left = true
		case "57524":
			found.right = true
		case "":
		default:
			return // A report for another query.
		}
	}
	*g = found
}

func (g *switchGlyphs) coverage(reply string) {
	cp, result, ok := strings.Cut(reply, ";")
	if !ok || (cp != "e0b6" && cp != "e0b4") {
		return
	}
	// These codepoints are outside the registration block. Only the
	// regular font chain ("system") can provide them. Errors lack status.
	status, ok := strings.CutPrefix(result, "status=")
	if !ok || !slices.Contains(strings.Split(status, ","), "system") {
		*g = switchGlyphs{}
		return
	}
	if cp == "e0b6" {
		g.left = true
	} else {
		g.right = true
	}
	if g.capsule() {
		g.probe = 0
	}
}
