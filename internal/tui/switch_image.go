package tui

import (
	"image"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type switchGraphics struct {
	caps         tea.ImageSupportMsg
	requested    bool
	synchronized bool
}

func (m *Model) updateSwitchCapabilities(msg tea.Msg) (cmd tea.Cmd) {
	glyphs, plain, images := m.switchGlyphs.capsule(), m.plainSwitch(), m.switchGraphics.available()
	switch v := msg.(type) {
	case tea.ImageSupportMsg:
		m.switchGraphics.caps = v
	case tea.ModeReportMsg:
		if v.Mode == ansi.ModeSynchronizedOutput && v.Value == ansi.ModeReset {
			m.switchGraphics.synchronized = true
		}
	case tea.EnvMsg:
		cmd = m.switchGlyphs.update(v)
		// Decide once, before font replies arrive. Rasterized switches don't
		// need either semicircle, but other text controls still need both.
		m.switchGraphics.requested = m.switchGlyphs.capsule() && !m.noColor && !switchMultiplexer(v)
		if m.switchGraphics.requested {
			// Both checks use DA1 as a terminator. Keep the glyph query first.
			cmd = tea.Sequence(cmd, tea.RequestImageSupport)
		}
		cmd = tea.Batch(querySSHSynchronizedOutput(v), cmd)
	default:
		cmd = m.switchGlyphs.update(v)
	}
	// Only the overview needs extra non-interactive regions for disabled tracks.
	layoutChanged := m.page == "overview" && images != m.switchGraphics.available()
	if m.screen != "" && (layoutChanged || glyphs != m.switchGlyphs.capsule() || plain != m.plainSwitch()) {
		m.renderLayout()
	}
	return cmd
}

// Bubble Tea preserves cell backgrounds under transparent pixels. When
// semicircles are missing, use a plain track on the row's own background
// so the square ends of a colored pixel track cannot show through.
func (m *Model) plainSwitch() bool {
	return m.lowColor() || !m.switchGlyphs.capsule() && m.switchGraphics.available()
}

func validCellSize(width, height int) bool {
	return width > 0 && width <= 128 && height > 0 && height <= 256
}

// Filter implausible measurements before Bubble Tea resizes an existing
// image. The renderer processes size reports before Model.Update runs.
func filterImageSize(model tea.Model, msg tea.Msg) tea.Msg {
	switch v := msg.(type) {
	case uv.CellSizeEvent:
		if !validCellSize(v.Width, v.Height) {
			return nil
		}
	case uv.PixelSizeEvent:
		if m, ok := model.(Model); ok && !validCellSize(v.Width/max(1, m.width), v.Height/max(1, m.height)) {
			return nil
		}
	}
	return msg
}

func (g switchGraphics) available() bool {
	c := g.caps
	if !g.requested || !validCellSize(c.CellWidth, c.CellHeight) {
		return false
	}
	switch c.Protocol {
	case tea.ImageProtocolKitty:
		return true // Placeholders are replaced together with the text.
	case tea.ImageProtocolITerm2:
		return g.synchronized // Overlay protocols erase before repainting.
	case tea.ImageProtocolSixel:
		return g.synchronized && c.CellHeight%6 == 0 // Only whole six-pixel bands are drawn.
	}
	return false
}

// The same renderer owns both resting and moving thumbs. Switching between
// glyphs and images during a slide can change the rendering of nearby text.
func (m *Model) switchImages(screen string, light bool) []tea.Image {
	if m.lowColor() || !m.switchGraphics.available() {
		return nil
	}
	c := m.switchGraphics.caps
	var rows []string
	var images []tea.Image
	for group, targets := range [][]layout.Region{m.targets, m.switchMotion.locked} {
		for _, hit := range targets {
			if !hit.Switch {
				continue
			}
			y := hit.Y + hit.H - 1
			if y < 0 || y >= m.height || c.Protocol == tea.ImageProtocolSixel && y == m.height-1 {
				continue
			}
			if rows == nil {
				rows = strings.Split(screen, "\n")
			}
			if y >= len(rows) {
				continue
			}
			line := ansi.Strip(ansi.Cut(rows[y], hit.X, hit.X+hit.W))
			x, pos, ok := switchTrack(line, m.switchMotion.position(hit.ID), m.switchGlyphs.capsule())
			if !ok {
				continue
			}
			track := widget.Switch{Disabled: hit.ID == ""}
			hovered := group == 0 && hit.ID != "" && hit.ID == m.hover && m.inputLayer() == layerPage
			img := track.CapsuleImage(pos, image.Pt(c.CellWidth, c.CellHeight), m.colorProfile, light, hovered)
			img.X, img.Y = hit.X+x, y
			images = append(images, img)
		}
	}
	return images
}

// Only replace an intact text track. A dialog may wrap its caption or an
// overlay may cover part of a control after its hit box has been placed.
func switchTrackText(capsule bool, position float64) string {
	face := (widget.Switch{}).View(widget.SwitchOptions{Capsule: capsule, Position: &position})
	return strings.TrimSpace(ansi.Strip(face))
}

var capsuleTracks = func() [widget.SwitchTravel + 1]string {
	var tracks [widget.SwitchTravel + 1]string
	for i := range tracks {
		tracks[i] = switchTrackText(true, float64(i)/widget.SwitchTravel)
	}
	return tracks
}()

var pixelTracks = [2]string{switchTrackText(false, 0), switchTrackText(false, 1)}

func switchTrack(line string, position *float64, capsule bool) (int, float64, bool) {
	if capsule && position != nil {
		text := capsuleTracks[int(math.Round(*position*widget.SwitchTravel))]
		before, _, found := strings.Cut(line, text)
		return ansi.StringWidth(before), *position, found
	}
	tracks := [2]string{capsuleTracks[0], capsuleTracks[widget.SwitchTravel]}
	if !capsule {
		// Plain text stays at the confirmed endpoint during the slide.
		tracks = pixelTracks
	}
	for i, text := range tracks {
		if before, _, ok := strings.Cut(line, text); ok {
			pos := float64(i)
			if position != nil {
				pos = *position
			}
			return ansi.StringWidth(before), pos, true
		}
	}
	return 0, 0, false
}
