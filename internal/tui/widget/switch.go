package widget

import (
	"cmp"
	"math"
	"strings"

	bubbleskey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Switch is a controlled input. On is supplied by the owner from its latest
// observation. An input event only requests the opposite value.
type Switch struct {
	On, Disabled, Pending bool
}

func (s Switch) Enabled() bool { return !s.Disabled && !s.Pending }

// Intent is shared by pointer activation, shortcuts and focused keyboard input.
func (s Switch) Intent() (on, ok bool) {
	if !s.Enabled() {
		return false, false
	}
	return !s.On, true
}

var switchActivateKey = bubbleskey.NewBinding(bubbleskey.WithKeys("enter", "space", " "))

func (s Switch) KeyIntent(k tea.KeyPressMsg, focused bool) (on, ok bool) {
	if !focused || k.IsRepeat || !bubbleskey.Matches(k, switchActivateKey) {
		return false, false
	}
	return s.Intent()
}

type SwitchOptions struct {
	Surface                      string
	Focused, Hovered, Plain, Dim bool
	Capsule                      bool     // Terminal can draw both Powerline semicircles.
	Position                     *float64 // Eased visual position from off (0) to on (1). Nil follows On.
	Width                        int      // Exact total cell width when positive.
}

func (s Switch) View(o SwitchOptions) string {
	o.Surface = cmp.Or(o.Surface, theme.Background)
	marker := " "
	if o.Focused && !s.Disabled {
		marker = IconFocus
	}
	face := theme.Render(marker+" ", theme.Focus, o.Surface, o.Dim) + s.sliderFace(o)
	if o.Width > 0 {
		face = layout.Pad(face, o.Width)
	}
	return face
}

const (
	switchTrackWidth = 4
	// SwitchTravel is the distance in cells between the two-cell thumb's endpoints.
	SwitchTravel = switchTrackWidth - 2
)

func (s Switch) colors(capsule bool, position float64, hovered bool) (string, string) {
	if !s.Enabled() {
		return theme.Divider, theme.Disabled
	}
	// Preserve the interpolated colors throughout a slide.
	if hovered && (position == 0 || position == 1) {
		return theme.SwitchHoverColors(capsule, position == 1)
	}
	return theme.SwitchColors(capsule, position)
}

func (s Switch) sliderFace(o SwitchOptions) string {
	position := 0.0
	if s.On {
		position = 1
	}
	if o.Position != nil && s.Enabled() && !o.Plain && !o.Dim && !math.IsNaN(*o.Position) {
		position = min(1, max(0, *o.Position))
	}
	// Without distinct backgrounds the two halves of the thumb disappear
	// into the ends of the rail. Plain rendering keeps the pixel geometry.
	capsule := o.Capsule && !o.Plain
	railColor, thumbColor := s.colors(capsule, position, o.Hovered && !o.Plain && !o.Dim)
	if capsule {
		// Text terminals place glyphs on whole columns. Keep both halves
		// adjacent, even when the graphical frame is between columns.
		x := int(math.Round(position * SwitchTravel))
		return s.capsuleFace(o.Surface, x, railColor, thumbColor)
	}

	step := int(math.Round(position * SwitchTravel * 8))
	x, offset := step/8, step%8
	railBG, thumbBG := railColor, thumbColor
	if o.Plain {
		railBG, thumbBG = o.Surface, o.Surface
	}
	rail := func(width int) string {
		if width == 0 {
			return ""
		}
		return theme.Render(strings.Repeat("░", width), railColor, railBG, o.Dim)
	}
	if offset != 0 {
		// Complementary fills on the outer cells keep the thumb exactly
		// two cells wide, including when either edge touches the track end.
		block := [...]string{"", "▏", "▎", "▍", "▌", "▋", "▊", "▉"}[offset]
		return rail(x) + theme.Render(block, railColor, thumbColor, false) +
			theme.Render("█", thumbColor, thumbColor, false) +
			theme.Render(block, thumbColor, railColor, false) + rail(SwitchTravel-x-1)
	}
	thumb := theme.Render("██", thumbColor, thumbBG, o.Dim)
	if s.Pending {
		// Mark the last observed thumb position in color and monochrome.
		thumb = theme.Render("◌ ", theme.Accent, o.Surface, o.Dim)
	}
	return rail(x) + thumb + rail(SwitchTravel-x)
}

func (s Switch) capsuleFace(surface string, x int, rail, thumb string) string {
	bar := func(width int) string {
		if width == 0 {
			return ""
		}
		return theme.Render(strings.Repeat(" ", width), rail, rail, false)
	}
	if s.Pending {
		marker := theme.Render("◌", theme.Accent, rail, false)
		before, after := marker, bar(SwitchTravel-1)
		if s.On {
			before, after = after, before
		}
		return capsuleLeft(rail, surface) + before + after + capsuleRight(rail, surface)
	}

	// Each half of the thumb sits on the rail, except when that half
	// doubles as the outer edge of the switch.
	left, right := "", ""
	leftBG, rightBG := surface, surface
	if x > 0 {
		left, leftBG = capsuleLeft(rail, surface)+bar(x-1), rail
	}
	if x < SwitchTravel {
		right, rightBG = bar(SwitchTravel-1-x)+capsuleRight(rail, surface), rail
	}
	return left + capsuleLeft(thumb, leftBG) + capsuleRight(thumb, rightBG) + right
}
