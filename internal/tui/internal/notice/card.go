package notice

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type View struct {
	Locale                      i18n.Localizer
	Icons                       widget.Icons
	Focus, Hover, Page, Spinner string
	Busy, PlainButtons          bool
	NotificationStyle           widget.NotificationStyle
	Now                         time.Time
	Notifications               []Item
	Held                        *Overlay
	Bottom                      int
}

func panelButton(id, label string, kind widget.ButtonKind, width int, o View) string {
	return Palette{Background: theme.Raised, foreground: theme.Accent}.button(id, label, kind, width, o)
}

// Wrap at Unicode line breaks (including breaks between CJK characters).
// Only the first row shares its width with the controls.
func Wrap(body string, firstWidth, width int) []string {
	var lines []string
	limit := firstWidth
	for paragraph := range strings.SplitSeq(body, "\n") {
		for {
			cut, cells, lastBreak := len(paragraph), 0, 0
			graphemes := uniseg.NewGraphemes(paragraph)
			for graphemes.Next() {
				start, end := graphemes.Positions()
				cluster := graphemes.Str()
				cells += ansi.StringWidth(cluster)
				if cells > limit {
					cut = start // A word or identifier may need a hard wrap.
					if lastBreak > 0 && cluster != " " {
						cut = lastBreak
					}
					if cut == 0 && limit == width {
						cut = end // Always advance, even at a single-cell width.
					}
					break
				}
				if graphemes.LineBreak() != uniseg.LineDontBreak {
					lastBreak = end
				}
			}
			lines = append(lines, strings.TrimRight(paragraph[:cut], " "))
			paragraph = strings.TrimLeft(paragraph[cut:], " ")
			limit = width
			if paragraph == "" {
				break
			}
		}
	}
	return lines
}

func Card(item Item, o View, maxWidth, maxHeight int, compact bool) Overlay {
	closeID, detailsID := fmt.Sprintf("notification.close.%d", item.ID), fmt.Sprintf("notification.details.%d", item.ID)
	maxWidth = min(MaxWidth, maxWidth)
	paint := Colors(item.Kind)
	if item.GroupTestIssues {
		paint.marker, paint.Signal = widget.IconAlert, theme.NoticeErrorMark
	}
	leading, trailing := 2, 2
	if compact {
		// The close button already includes one cell of trailing padding.
		leading, trailing = 1, 0
	}
	if maxWidth < MinWidth {
		leading, trailing = 0, 0
	}
	prefix := paint.prefix(o.Icons)
	beforeBody := leading + ansi.StringWidth(prefix)
	close := paint.button(closeID, o.Icons.Glyph(widget.IconClose), widget.ButtonIcon, maxWidth, o)
	closeWidth := ansi.StringWidth(close)
	body := Body(item, o.Locale, o.Spinner)
	if extra := Extra(item); extra != "" {
		body += "\n" + extra
	}
	cancelID := fmt.Sprintf("notification.cancel.%d", item.ID)
	cancel := ""
	bodyRows := maxHeight
	if item.Kind == "working" && o.Busy {
		cancel = paint.button(cancelID, o.Locale.T("notification.cancel"), widget.ButtonFlatLabel, maxWidth-leading-trailing, o)
		bodyRows--
	}
	inlineCancel := cancel != "" && maxHeight == 1
	cancelIcon := inlineCancel && ansi.StringWidth(cancel)+closeWidth+beforeBody+trailing+6 > maxWidth
	if inlineCancel {
		if cancelIcon {
			cancel = paint.button(cancelID, o.Icons.Glyph(widget.IconStop), widget.ButtonIcon, maxWidth, o)
		}
		closeWidth += ansi.StringWidth(cancel)
	}
	bodyRows = max(1, bodyRows)
	linesFor := Wrap
	countsStart := -1
	if item.GroupTestIssues {
		title, counts, _ := strings.Cut(body, "\n")
		countsStart = 1
		if bodyRows == 1 {
			body, countsStart = counts, 0
		} else {
			// Reserve the first line for the group. Even a long name leaves
			// the following line available for the counts.
			linesFor = func(_ string, firstWidth, width int) []string {
				return append([]string{layout.Crop(title, firstWidth)}, Wrap(counts, width, width)...)
			}
		}
	}
	first, _, _ := strings.Cut(body, "\n")
	desiredFirst := beforeBody + ansi.StringWidth(first) + closeWidth + trailing
	width := min(maxWidth, max(MinWidth, desiredFirst, beforeBody+lipgloss.Width(body)+trailing, leading+ansi.StringWidth(cancel)+trailing))
	bodyWidth := width - beforeBody - trailing
	firstWidth := bodyWidth - closeWidth
	// Decide whether to fold at the full available width, before reserving
	// cells for Details. A shorter card already fits every explicit line.
	maxBodyWidth := maxWidth - beforeBody - trailing
	preview := linesFor(body, maxBodyWidth-closeWidth, maxBodyWidth)
	truncated := len(preview) > bodyRows
	details := ""
	detailsIcon := false
	if truncated {
		details = paint.button(detailsID, o.Locale.T("notification.details"), widget.ButtonFlatLabel, maxWidth, o)
		detailsIcon = ansi.StringWidth(details) > (maxBodyWidth-closeWidth)/2
		if detailsIcon {
			details = paint.button(detailsID, o.Icons.Glyph(widget.IconMore), widget.ButtonIcon, maxWidth, o)
		}
		width = min(maxWidth, max(width, desiredFirst+ansi.StringWidth(details)))
		bodyWidth = width - beforeBody - trailing
		firstWidth = bodyWidth - closeWidth - ansi.StringWidth(details)
		preview = linesFor(body, firstWidth, bodyWidth)
		truncated = len(preview) > bodyRows
		if truncated {
			preview = preview[:bodyRows]
			lastWidth := bodyWidth
			if bodyRows == 1 {
				lastWidth = firstWidth
			}
			preview[bodyRows-1] = layout.Crop(strings.TrimRight(preview[bodyRows-1], " ")+"…", lastWidth)
		} else {
			details = ""
			firstWidth = bodyWidth - closeWidth
		}
	}
	if countsStart >= 0 {
		for i := countsStart; i < len(preview); i++ {
			preview[i] = theme.Render(preview[i], theme.NoticeErrorMark, paint.Background, false)
		}
	}
	var lines []string
	var targets []layout.Region
	face := widget.Notification{Style: o.NotificationStyle, Foreground: paint.foreground, Background: paint.Background, Signal: paint.Signal}
	fill := func(row string) string {
		return face.Row(row, width, leading)
	}
	padded := !compact && len(preview)+2 <= bodyRows
	if padded {
		lines = append(lines, fill(""))
	}
	row := prefix + layout.Pad(preview[0], firstWidth)
	// Icon buttons start with a focus gutter. It accepts clicks, but hover
	// feedback and tooltip placement belong to the visible face.
	iconGutter := uint8(ansi.StringWidth(widget.ButtonOptions{Kind: widget.ButtonIcon}.FocusGutter()))
	if details != "" {
		hit := layout.Region{ID: detailsID, X: beforeBody + firstWidth, Y: len(lines), W: ansi.StringWidth(details), H: 1}
		if detailsIcon {
			hit = hit.WithTooltip("tooltip.noticeDetails")
			hit.HoverInset = iconGutter
		}
		targets = append(targets, hit)
		row += details
	}
	if inlineCancel {
		hit := layout.Region{ID: cancelID, X: width - trailing - closeWidth, Y: len(lines), W: ansi.StringWidth(cancel), H: 1}
		if cancelIcon {
			hit = hit.WithTooltip("tooltip.cancelTask")
			hit.HoverInset = iconGutter
		}
		targets = append(targets, hit)
		row += cancel
		closeWidth -= ansi.StringWidth(cancel)
		cancel = ""
	}
	closeHit := layout.Region{ID: closeID, X: width - trailing - closeWidth, Y: len(lines), W: closeWidth, H: 1}.WithTooltip("tooltip.close")
	closeHit.HoverInset = iconGutter
	targets = append(targets, closeHit)
	lines = append(lines, fill(row+close))
	for _, line := range preview[1:] {
		lines = append(lines, fill(strings.Repeat(" ", beforeBody-leading)+line))
	}
	if cancel != "" {
		targets = append(targets, layout.Region{ID: cancelID, X: leading, Y: len(lines), W: ansi.StringWidth(cancel), H: 1})
		lines = append(lines, fill(cancel))
	}
	if padded {
		lines = append(lines, fill(""))
	}
	card := Overlay{
		ItemID: item.ID, compact: compact,
		Content: strings.Join(lines, "\n"),
		Bounds:  layout.Region{ID: "notification", W: width, H: len(lines)},
		Targets: targets,
	}
	if !truncated {
		card.IDs = []uint64{item.ID}
	}
	return card
}
