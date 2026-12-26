package notice

import (
	"fmt"
	"image"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// A single notification keeps its own scroll position until the reader returns.
type Panel struct {
	Open     bool
	DetailID uint64
	Viewport viewport.Model
	pointer  *image.Point
	Targets  []layout.Region
	Bounds   layout.Region
	contentY int
}

func (p *Panel) Show(id uint64) {
	p.pointer = nil
	p.Open, p.DetailID = true, id
	p.Viewport = viewport.New()
}
func (p *Panel) Dismiss() { *p = Panel{} }

func (p *Panel) Key(msg tea.KeyPressMsg) string {
	switch msg.String() {
	case "ctrl+n": // The viewport otherwise interprets Ctrl+N as scroll down.
		return ""
	case "esc", "q":
		return "notification.panel.close"
	case "x", "delete", "backspace":
		if p.Bounds.H == 1 {
			return ""
		}
		fallthrough
	case "enter", "space", " ":
		if len(p.Targets) == 1 {
			return p.Targets[0].ID
		}
	case "home":
		p.Viewport.GotoTop()
	case "end":
		p.Viewport.GotoBottom()
	default:
		p.Viewport, _ = p.Viewport.Update(msg)
	}
	return ""
}

func (p *Panel) Mouse(msg tea.MouseMsg) string {
	point := msg.Mouse()
	position := image.Pt(point.X, point.Y)
	p.pointer = &position
	inside := point.X >= p.Bounds.X && point.X < p.Bounds.X+p.Bounds.W && point.Y >= p.Bounds.Y && point.Y < p.Bounds.Y+p.Bounds.H
	_, click := msg.(tea.MouseClickMsg)
	if !inside {
		if click && point.Button == tea.MouseLeft {
			return "notification.panel.close"
		}
		return ""
	}
	if _, wheel := msg.(tea.MouseWheelMsg); wheel {
		p.Viewport, _ = p.Viewport.Update(msg)
		return ""
	}
	if !click || point.Button != tea.MouseLeft {
		return ""
	}
	return p.ActionAtPointer()
}

func (p *Panel) ActionAtPointer() string {
	if p.pointer != nil {
		for _, target := range p.Targets {
			if p.pointer.In(image.Rect(target.X, target.Y, target.X+target.W, target.Y+target.H)) {
				return target.ID
			}
		}
	}
	return ""
}

func (p *Panel) Render(items []Item, width, height int, options View) (string, []layout.Region) {
	options.Hover = p.ActionAtPointer()
	view, targets := p.renderContents(items, width, height, options)
	// A scroll, resize or replacement can move another card under a stationary pointer.
	if hovered := p.ActionAtPointer(); hovered != options.Hover {
		options.Hover = hovered
		return p.renderContents(items, width, height, options)
	}
	return view, targets
}

func (p *Panel) renderContents(items []Item, width, height int, options View) (string, []layout.Region) {
	p.Targets = nil
	if !p.Open || len(items) == 0 || width <= 0 || height <= 0 {
		p.Bounds = layout.Region{}
		p.Viewport.GotoTop()
		return "", nil
	}

	// Match the Toast right edge. Compact layouts expand below the page
	// title, keeping the menu and footer available as points of reference.
	right := 2
	if frame.SidebarVisible(width, height) {
		right = 3
	}
	if width < 24 {
		right = 0
	}
	w := min(MaxWidth, width-2*right)
	x, y := width-right-w, 1
	if width < 100 || height < 24 {
		y = min(2, max(1, height-6), height-1)
	}
	maxHeight := max(8, height/2)
	maxHeight = min(maxHeight, height-y-1)
	p.Bounds = layout.Region{X: x, Y: y, W: w, H: maxHeight}
	if w < 20 || maxHeight < 5 {
		options.Focus = "notification.panel.close"
		button := panelButton(options.Focus, options.Icons.Glyph(widget.IconReturn), widget.ButtonIcon, w, options)
		if w < 5 {
			ink := theme.Accent
			if options.Hover == options.Focus {
				ink = theme.ButtonAccentHoverForeground
			}
			button = theme.Render(ansi.Truncate(options.Icons.Slot(widget.IconReturn), w, ""), ink, theme.Raised, false)
		}
		buttonWidth := ansi.StringWidth(button)
		p.Bounds = layout.Region{X: width - right - buttonWidth, Y: y, W: buttonWidth, H: 1}
		p.Targets = []layout.Region{layout.Region{ID: options.Focus, X: p.Bounds.X, Y: y, W: buttonWidth, H: 1}.WithTooltip("tooltip.close")}
		return button, p.Targets
	}
	for _, item := range items {
		if item.ID == p.DetailID {
			return p.renderDetail(item, options.Locale, options)
		}
	}
	return "", nil
}

func (p *Panel) renderDetail(item Item, locale i18n.Localizer, options View) (string, []layout.Region) {
	paint := Colors(item.Kind)
	body, extra := Body(item, locale, ""), Extra(item)
	prefix := paint.prefix(options.Icons)
	prefixWidth := ansi.StringWidth(prefix)
	id := fmt.Sprintf("notification.panel.dismiss.%d", item.ID)
	close := paint.button(id, options.Icons.Glyph(widget.IconClose), widget.ButtonIcon, p.Bounds.W, options)
	closeWidth := ansi.StringWidth(close)
	w := min(p.Bounds.W, max(MinWidth, 4+prefixWidth+max(lipgloss.Width(body), lipgloss.Width(extra))+closeWidth))
	p.Bounds.X += p.Bounds.W - w
	p.Bounds.W = w
	inner := w - 4
	readingWidth := inner - closeWidth - prefixWidth
	if extra != "" {
		body += "\n\n" + extra
	}
	lines := Wrap(body, readingWidth, readingWidth)
	for i := range lines {
		if i == 0 {
			lines[i] = prefix + lines[i]
		} else {
			lines[i] = strings.Repeat(" ", prefixWidth) + lines[i]
		}
	}
	p.Bounds.H = min(p.Bounds.H, 2+len(lines))
	p.contentY = p.Bounds.Y + 1
	p.Viewport.SetWidth(inner - closeWidth)
	p.Viewport.SetHeight(p.Bounds.H - 2)
	p.Viewport.SetContentLines(lines)

	rows := strings.Split(p.Viewport.View(), "\n")
	rows[0] = layout.Pad(rows[0], p.Viewport.Width()) + close
	p.Targets = append(p.Targets, layout.Region{ID: id, X: p.Bounds.X + 2 + p.Viewport.Width(), Y: p.contentY, W: closeWidth, H: 1}.WithTooltip("tooltip.close"))
	blank := theme.Render(strings.Repeat(" ", w), paint.foreground, paint.Background, false)
	for i, row := range rows {
		rows[i] = theme.Render("  "+layout.Pad(row, inner)+"  ", paint.foreground, paint.Background, false)
	}
	arrow := options.Icons.Glyph(p.scrollIndicator())
	bottom := theme.Render(strings.Repeat(" ", w-ansi.StringWidth(arrow)-2)+arrow+"  ", paint.foreground, paint.Background, false)
	return blank + "\n" + strings.Join(rows, "\n") + "\n" + bottom, p.Targets
}

func (p *Panel) scrollIndicator() string {
	switch {
	case !p.Viewport.AtTop() && !p.Viewport.AtBottom():
		return widget.IconScrollBoth
	case !p.Viewport.AtBottom():
		return widget.IconScrollDown
	case !p.Viewport.AtTop():
		return widget.IconScrollUp
	}
	return ""
}
