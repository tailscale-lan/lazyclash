package about

import (
	"strings"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/sleepcat"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/version"
)

type palette struct {
	bg, ink, soft, accent, key string
}

func (m *Model) palette() palette {
	// Fade the entire surround along with the sky.
	t := m.scene.Daylight()
	bg := m.scene.Background()
	if t == 5 {
		return palette{bg, "#fff9ff", "#fff4f3", "#fff6d3", "#532d50"}
	}
	if t == 6 {
		return palette{bg, "#130f28", "#241933", "#18123a", "#ffd9be"}
	}
	if m.scene.Daytime() {
		return palette{bg, "#12294c", "#334f78", "#01499a", "#c9e4ff"}
	}
	return palette{bg, "#e0eeff", "#adc3e5", "#6ad9ff", "#173459"}
}

func (m *Model) pixels() bool {
	return !m.noColor && m.profile >= colorprofile.ANSI256 && m.width >= 40 && m.height >= 8
}

func (m *Model) render() {
	if m.width < 1 || m.height < 1 {
		return
	}
	pixels := m.pixels()
	if !pixels {
		m.scene.Transition = 0
	}
	p := m.palette()
	colored := !m.noColor && m.profile >= colorprofile.ANSI256
	style := func(s, ink, bg string) string {
		if !colored {
			return s
		}
		return theme.Render(s, ink, bg, false)
	}
	var footer layout.Block
	name := "lazyclash"
	label := version.Display()
	if m.width < len(name)+1+len(label) {
		label = version.Current
	}
	if m.width >= len(name)+1+len(label) {
		name = style(name, p.ink, p.bg) + " " + style(label, p.accent, p.bg)
	}
	tagline := m.locale.T("about.tagline")
	if m.height >= 3 {
		if m.height >= 15 {
			footer.Blank()
		}
		if ansi.StringWidth(name)+ansi.StringWidth(tagline)+5 <= m.width {
			name += style("  ·  "+tagline, p.soft, p.bg)
			footer.Lines = append(footer.Lines, name)
		} else {
			footer.Lines = append(footer.Lines, name)
			if m.height >= 13 && ansi.StringWidth(tagline) <= m.width {
				footer.Lines = append(footer.Lines, style(tagline, p.soft, p.bg))
			}
		}
		address := project
		if m.width < len(address) {
			address = strings.TrimPrefix(address, "https://")
		}
		if m.height >= 8 && m.width >= len(address) {
			footer.Lines = append(footer.Lines, style(address, p.soft, p.bg))
		}
		if m.height >= 13 {
			footer.Blank()
		}
	}
	if m.updateStatus != "" && m.height >= 8 {
		for line := range strings.SplitSeq(ansi.Hardwrap(m.updateStatus, m.width, true), "\n") {
			if len(footer.Lines) >= m.height-3 {
				break
			}
			footer.Lines = append(footer.Lines, style(line, p.accent, p.bg))
		}
	}
	footer.Append(m.keys(p, style))
	if m.height >= 26 {
		footer.Blank()
	}

	space := m.height - len(footer.Lines)
	var body layout.Block
	if pixels {
		o := &m.scene
		// Leave room above the water for the stacked logo and face at 80 × 24.
		water := min(space/5, max(2, space-18), max(0, space-14))
		o.Width, o.Height = m.width, space-water
		o.Indexed = m.profile == colorprofile.ANSI256
		body.Lines = append(sleepcat.Render(*o), sleepcat.Lake(*o, water)...)
		cat, sky := sleepcat.Regions(*o)
		cat.ID, sky.ID = petID, skyID
		body.Targets = []layout.Region{cat, sky}
	} else if space > 0 {
		body = m.lineCat(space)
	}
	body.Append(footer)
	canvas := layout.Center(body, m.width, m.height)
	m.targets = canvas.Targets
	m.screen = style(strings.Join(canvas.Lines, "\n"), p.ink, p.bg)
	if colored {
		m.screen = theme.Adapt(m.screen, m.profile, false)
	}
}

func (m *Model) keys(p palette, style func(string, string, string) string) layout.Block {
	sky := "dashboard.setup.day"
	if m.scene.Light {
		sky = "dashboard.setup.night"
	}
	// Reserve the longer label in either direction so the clickable keys
	// stay under the pointer as the sky changes.
	width := max(ansi.StringWidth(m.locale.T("dashboard.setup.day")), ansi.StringWidth(m.locale.T("dashboard.setup.night")))
	labels := []string{m.locale.T("about.close"), layout.Pad(m.locale.T(sky), width), m.locale.T("dashboard.setup.pet")}
	if len(m.controls) > len(sceneControls) {
		labels = append(labels, m.locale.T("about.update"))
	}
	gap := "   "
	if m.width < 40 {
		gap = " "
	}
	// Keep the update label readable in compact drawers and narrow terminals.
	split := len(labels) > len(sceneControls) && ansi.StringWidth(strings.Join(labels, gap))+4*len(labels) > m.width && m.height >= 8
	first := labels
	if split {
		first = labels[:len(sceneControls)]
	}
	compact := ansi.StringWidth(strings.Join(first, gap))+4*len(first) > m.width
	var lines []string
	var row string
	var hits []layout.Region
	for i, c := range m.controls {
		if split && c.id == updateID {
			lines = append(lines, row)
			row = ""
			compact = ansi.StringWidth(labels[i])+4 > m.width
		}
		k := c.Help().Key
		if m.width >= 11 {
			if c.id == m.focus {
				k = "[" + k + "]"
			} else {
				k = " " + k + " "
			}
		}
		face := style(k, p.accent, p.key)
		if c.id == m.focus {
			face = style(k, p.bg, p.accent)
		}
		if !compact {
			face += style(" "+labels[i], p.ink, p.bg)
		}
		if row != "" {
			row += gap
		}
		hits = append(hits, layout.Region{ID: c.id, Y: len(lines), X: ansi.StringWidth(row), W: ansi.StringWidth(face), H: 1})
		row += face
	}
	return layout.Block{Lines: append(lines, row), Targets: hits}
}

func (m *Model) lineCat(height int) layout.Block {
	face, mark := "(-.-)", "z"
	if m.scene.Pet > 0 {
		face, mark = "(^.^)", "~"
	}
	if m.width < 22 || height < 5 {
		return layout.Block{Lines: []string{face}, Targets: []layout.Region{{ID: petID, W: 5, H: 1}}}
	}
	sky, light := "    .     *         ) ", "       "+mark+"          *   "
	if m.scene.Light {
		sky, light = "    _     _       \\|/ ", "       "+mark+"         -O-  "
	}
	lines := []string{
		sky, light,
		"    /\\_/\\______   __  ",
		"    " + face + "      \\ / _) ",
		"   (___/___)____)_/   ",
	}
	return layout.Block{Lines: lines, Targets: []layout.Region{{ID: skyID, X: 16, W: 6, H: 2}, {ID: petID, X: 3, Y: 2, W: 18, H: 3}}}
}
