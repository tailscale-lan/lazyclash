package widget

import (
	"cmp"
	"math"
	"strings"

	"charm.land/bubbles/v2/progress"
	"charm.land/lipgloss/v2"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type ProgressStyle uint8

const (
	ProgressThin ProgressStyle = iota
	ProgressRounded
	ProgressSegmented
	ProgressStrip // Color-only, low horizontal track.
)

type Progress struct {
	Style                          ProgressStyle
	Width                          int
	FullColor, EmptyColor, Surface string
	GradientEnd                    string // Optional second fill color for a strip.
}

func (p Progress) ViewAs(fraction float64) string {
	if p.Width <= 0 {
		return ""
	}
	if math.IsNaN(fraction) {
		fraction = 0
	}
	p.FullColor = cmp.Or(p.FullColor, theme.Info)
	p.EmptyColor = cmp.Or(p.EmptyColor, theme.Divider)
	p.Surface = cmp.Or(p.Surface, theme.Background)
	fraction = min(1, max(0, fraction))
	full, empty := '━', '─'
	switch p.Style {
	case ProgressRounded:
		if p.Width >= 4 {
			return p.rounded(fraction)
		}
	case ProgressSegmented:
		full, empty = '▍', '·'
	case ProgressStrip:
		full, empty = '▂', '▂'
	}
	bar := progress.New(progress.WithWidth(p.Width), progress.WithoutPercentage(), progress.WithFillCharacters(full, empty))
	if p.Style == ProgressStrip && p.GradientEnd != "" {
		progress.WithColors(lipgloss.Color(p.FullColor), lipgloss.Color(p.GradientEnd))(&bar)
	}
	bar.FullColor, bar.EmptyColor = lipgloss.Color(p.FullColor), lipgloss.Color(p.EmptyColor)
	return bar.ViewAs(fraction)
}

func (p Progress) rounded(fraction float64) string {
	fill := func(n int, color string) string {
		return theme.Render(strings.Repeat(" ", n), color, color, false)
	}
	full, track := p.FullColor, p.EmptyColor
	if fraction == 0 || fraction == 1 {
		if fraction == 1 {
			track = full
		}
		return capsuleLeft(track, p.Surface) + fill(p.Width-2, track) + capsuleRight(track, p.Surface)
	}
	// Preserve both endpoints even when the first or last byte rounds to a
	// whole cell. A fully colored track is reserved for completed transfers.
	n := min(p.Width-1, max(2, int(math.Round(fraction*float64(p.Width)))))
	return capsuleLeft(full, p.Surface) + fill(n-2, full) + capsuleRight(full, track) +
		fill(p.Width-n-1, track) + capsuleRight(track, p.Surface)
}
