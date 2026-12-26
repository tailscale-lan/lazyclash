package connections

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/viewport"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Inspector displays a live or archived connection. The root supplies an
// error only when the failed operation belongs to the inspected connection.
type Inspector struct {
	widget.ControlState
	State            *Model
	Locale           i18n.Localizer
	ObservedAt       time.Time
	Active, CanClose bool
	Failure          string
}

func (m Inspector) Lines(width int) []string {
	c := *m.State.Detail
	tr := m.Locale.T
	status, statusColor := tr("connections.inactive_detail"), theme.Muted
	rate := Rate{Upload: -1, Download: -1}
	now := m.ObservedAt
	if m.State.DetailHistorical {
		status = tr("connections.archived")
		now = m.State.DetailClosedAt
	} else if m.Active {
		status, statusColor = tr("connections.live")+" · "+tr("connections.active"), theme.Success
		rate = m.State.Capture.LiveRate(c.ID)
		if m.State.Closing(c) {
			status, statusColor = tr("connections.close_requested"), theme.Muted
		}
	}
	lines := strings.Split(layout.Wrap(Destination(c), width), "\n")
	line := func(value, color string) {
		lines = append(lines, strings.Split(layout.Wrap(theme.Render(value, color, theme.Panel, false), width), "\n")...)
	}
	line(status, statusColor)
	if m.Failure != "" {
		line(layout.Clean(m.Failure), theme.Error)
	}
	lines = append(lines, "")
	labelWidth := max(ansi.StringWidth(tr("connections.network_inbound")), ansi.StringWidth(tr("connections.closed_observed")))
	field := func(key, value string) {
		label := tr(key)
		if width-labelWidth < 10 {
			line(label, theme.Muted)
			lines = append(lines, strings.Split(layout.Wrap(Text(value), width), "\n")...)
			return
		}
		label = layout.Pad(label, labelWidth)
		for i, part := range strings.Split(layout.Wrap(Text(value), width-labelWidth-2), "\n") {
			if i != 0 {
				label = strings.Repeat(" ", labelWidth)
			}
			lines = append(lines, theme.Render(label, theme.Muted, theme.Panel, false)+"  "+part)
		}
	}
	md := c.Metadata
	field("connections.chain", Chain(c))
	field("connections.rule", Rule(c))
	field("connections.network_inbound", md.Network+" / "+md.Type)
	field("connections.process", md.Process)
	field("connections.source", Address(md.SourceIP, md.SourcePort))
	field("connections.resolved_ip", md.DestinationIP)
	lines = append(lines, "")
	field("connections.download_speed", termtext.Rate(rate.Download))
	field("connections.upload_speed", termtext.Rate(rate.Upload))
	field("connections.download_total", termtext.Bytes(c.Download))
	field("connections.upload_total", termtext.Bytes(c.Upload))
	if m.State.DetailHistorical {
		line(tr("connections.archived_hint"), theme.Muted)
	}
	lines = append(lines, "")
	field("connections.duration", Duration(c, now))
	started := ""
	if !c.Start.IsZero() {
		started = c.Start.Local().Format(time.RFC3339)
	}
	field("connections.started", started)
	if !m.State.DetailClosedAt.IsZero() {
		field("connections.closed_observed", m.State.DetailClosedAt.Local().Format(time.RFC3339))
	}
	field("connections.process_path", md.ProcessPath)
	field("connections.id", c.ID)
	return lines
}

// The inspector needs a one-cell margin on both sides of its 18-column
// minimum. Below that size only its dismiss action fits.
func DismissOnly(width, height int) bool {
	return width < 20 || height < 9
}

func (m Inspector) Render(base string, width, height int) (string, []layout.Region) {
	if m.State.DetailViewport == nil {
		v := viewport.New()
		m.State.DetailViewport = &v
	}
	v := m.State.DetailViewport
	// The inspector floats over the undimmed list and needs a visible edge.
	surfaceAt := func(bounds layout.Region) widget.Surface {
		m.State.DetailBounds = bounds
		return widget.NewSurface(bounds, width, height, theme.Panel, true)
	}
	w := min(66, max(1, width-2))
	x := (width - w) / 2
	wide := width >= 100
	if wide {
		w = min(w, width/2)
		x = width - w - 2
	}
	if DismissOnly(width, height) {
		surface := surfaceAt(layout.Region{X: x, Y: height / 2, W: w, H: 1})
		ink := theme.Muted
		if m.Hover == "conn.back" {
			ink = theme.Accent
		}
		surface.Put(0, 0, theme.Render(layout.Pad(m.Icons.Glyph(widget.IconClose), w), ink, theme.Panel, false))
		return surface.Render(base), []layout.Region{surface.Screen(layout.Region{ID: "conn.back", W: w, H: 1}.WithTooltip("tooltip.close"))}
	}
	inner := w - 2*widget.DialogPadding
	document := m.Lines(inner)
	// Six rows frame the scrolling fields: borders, title, separator,
	// and a fixed action row with one row of breathing room.
	h := min(len(document)+6, height-2)
	y := (height - h) / 2
	if wide {
		y = height - h - 2
	}
	surface := surfaceAt(layout.Region{X: x, Y: y, W: w, H: h})
	v.SetWidth(inner)
	v.SetHeight(h - 6)
	v.SetContentLines(document)
	button := func(id, label string, kind widget.ButtonKind) widget.ButtonSpec {
		return widget.ButtonSpec{ID: id, Label: label, Options: widget.ButtonOptions{Kind: kind, Surface: theme.Panel, Compact: true,
			Focused: m.KeyboardFocus() == id, Hovered: m.Hover == id, Plain: m.Plain}}
	}
	back := button("conn.back", m.Icons.Glyph(widget.IconClose), widget.ButtonIcon)
	closeButton := widget.Button(back.Label, back.Options)
	closeWidth := ansi.StringWidth(closeButton)
	heading := layout.Pad(m.Locale.T("connections.details"), inner-closeWidth) + closeButton
	surface.Put(widget.DialogPadding, 1, heading)
	surface.Divider(2)
	for i, line := range strings.Split(v.View(), "\n") {
		surface.Put(widget.DialogPadding, 3+i, layout.Crop(line, inner))
	}
	hits := []layout.Region{surface.Screen(layout.Region{ID: "conn.back", X: w - widget.DialogPadding - closeWidth, Y: 1, W: closeWidth, H: 1}.WithTooltip("tooltip.close"))}
	arrow := ""
	if !v.AtTop() || !v.AtBottom() {
		arrow = m.Icons.Glyph(widget.IconScrollDown)
		if v.AtBottom() {
			arrow = m.Icons.Glyph(widget.IconScrollUp)
		} else if !v.AtTop() {
			arrow = m.Icons.Glyph(widget.IconScrollBoth)
		}
	}
	if m.CanClose {
		if m.Focus == "conn.close" || m.Hover == "conn.close" {
			target := m.Locale.T("connections.live") + " · " + Destination(*m.State.Detail)
			surface.Put(widget.DialogPadding, h-3, theme.Render(layout.Crop(target, inner-2), theme.Warning, theme.Panel, false))
		}
		footer := widget.FooterButtons(inner, button("conn.close", m.Locale.T("connections.close"), widget.ButtonDanger))
		hits = append(hits, surface.PutBlock(widget.DialogPadding, h-2, footer)...)
	}
	if arrow != "" {
		surface.Put(w-widget.DialogPadding-1, h-3, theme.Render(arrow, theme.Muted, theme.Panel, false))
	}
	return surface.Render(base), hits
}
