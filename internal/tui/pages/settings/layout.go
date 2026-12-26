package settings

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	settingsColumnGap = 2
	ColumnsMinWidth   = 80
)

type Page struct {
	layout.Block
	Sections []layout.Region
	// Switches still need viewport clipping while input is locked.
	Sliding []layout.Region
}

// Layout places cards in reading order. Each row shares the height of its
// tallest card, so switching tabs does not move either card below it.
func (o Options) Layout(width int) Page {
	saving := o.Busy && IsSwitchSave(o.PendingOperation)
	savingHints := o.KeyHintsPending
	if !saving && !savingHints {
		return o.layout(width)
	}
	// Keep the thumb visible until readback. Foreground jobs already have
	// delayed progress notifications. Key hints save independently.
	if saving {
		if o.Hover != "key-hints.toggle" {
			o.Hover = ""
		}
		o.Busy, o.PendingOperation = false, ""
	}
	o.KeyHintsPending = savingHints && o.ShowKeyHintsPending
	page := o.layout(width)
	page.Targets = slices.DeleteFunc(page.Targets, func(hit layout.Region) bool {
		locked := saving && !hit.TooltipOnly() && !IsTabID(hit.ID)
		if hit.ID == "key-hints.toggle" {
			locked = savingHints
		}
		if locked && hit.Switch && o.SwitchPosition != nil {
			page.Sliding = append(page.Sliding, hit)
		}
		return locked
	})
	return page
}

func (o Options) layout(width int) Page {
	var page Page
	if width < 1 {
		return page
	}
	blank := func(cells int) string {
		return theme.Render(strings.Repeat(" ", cells), theme.Foreground, theme.Background, o.Dim)
	}
	leftWidth, rightWidth := width, 0
	var rows []cardRow
	if width < ColumnsMinWidth {
		for _, render := range []func(Options, int) Card{Interface, Mihomo, NetworkCard, Core} {
			if card := render(o, width); len(card.Lines) > 0 {
				rows = append(rows, cardRow{left: card})
			}
		}
	} else {
		leftWidth = (width - settingsColumnGap) / 2
		rightWidth = width - leftWidth - settingsColumnGap
		if o.Snapshot.Installed {
			rows = []cardRow{
				{left: Interface(o, leftWidth), right: Mihomo(o, rightWidth)},
				{left: NetworkCard(o, leftWidth), right: Core(o, rightWidth)},
			}
		} else {
			rows = []cardRow{{left: Interface(o, leftWidth), right: Core(o, rightWidth)}}
			// A desktop proxy may still need releasing after core removal.
			if network := NetworkCard(o, leftWidth); len(network.Lines) != 0 {
				rows = append(rows, cardRow{left: network})
			}
		}
	}

	spaced := sizeRows(rows, o.BodyHeight)
	gutter := blank(settingsColumnGap)
	for i, row := range rows {
		if i > 0 {
			page.Lines = append(page.Lines, blank(width))
		}
		left := row.left.fit(row.height, spaced)
		page.place(left, 0, leftWidth, row.height)
		if rightWidth == 0 {
			page.Lines = append(page.Lines, left.Lines...)
			continue
		}
		right := row.right.fit(row.height, spaced)
		page.place(right, leftWidth+settingsColumnGap, rightWidth, row.height)
		for y, line := range left.Lines {
			var other string
			if len(right.Lines) == 0 {
				other = blank(rightWidth)
			} else {
				other = right.Lines[y]
			}
			page.Lines = append(page.Lines, line+gutter+other)
		}
	}
	return page
}

func (page *Page) place(card Card, x, width, height int) {
	if len(card.Lines) == 0 {
		return
	}
	page.Sections = append(page.Sections, layout.Region{ID: card.id, X: x, Y: len(page.Lines), W: width, H: height})
	widget.ExtendHighlights(card.Lines, card.rows, theme.Panel)
	for _, hit := range card.Targets {
		hit.X += x
		hit.Y += len(page.Lines)
		page.Targets = append(page.Targets, hit)
	}
}
