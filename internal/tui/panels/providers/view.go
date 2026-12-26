package providers

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Frame) searchWidth(width int) int {
	if m.received && m.snapshot.State == "ready" {
		return widget.SearchCountFieldWidth(width, len(m.snapshot.Providers))
	}
	return min(widget.MaxInputWidth, max(1, width))
}

func (m *Frame) countLabel(matches int) string {
	p := m.Model
	if !p.received || p.snapshot.State != "ready" {
		return ""
	}
	total := len(p.snapshot.Providers)
	if strings.TrimSpace(p.search.Value()) == "" {
		return m.tr("providers.count", total)
	}
	return m.tr("providers.filtered_count", matches, total)
}

func (m *Frame) toolbar(width, rows, matches int) layout.Block {
	fieldWidth := m.searchWidth(width)
	input := m.search
	input.Placeholder = m.searchPlaceholder()
	b := widget.Input(input, widget.InputOptions{
		ID: "providers.search", Icons: m.Icons, ClearID: "providers.clear", Surface: theme.ModalBackground, Width: fieldWidth,
		Focused: m.Focus == "providers.search", Hovered: m.Hover == "providers.search",
		Disabled: m.Disabled, ClearFocused: m.Focus == "providers.clear", ClearHovered: m.Hover == "providers.clear",
	})
	count := m.countLabel(matches)
	if count != "" && !widget.AppendSearchCount(&b, width, fieldWidth, count, theme.ModalBackground) {
		b.Lines = append(b.Lines, theme.Render(layout.Crop(count, width), theme.Muted, theme.ModalBackground, false))
	}
	b.ClipRows(width, 0, rows)
	return b
}

// The provider viewport is separate from the effective-rule list underneath it.
func (m *Frame) Render(base string, surface func() widget.Surface) (string, []layout.Region) {
	view, hits := m.render(base, surface())
	p := m.Model
	if len(p.controls) > 0 && !p.hasControl(m.Focus) {
		// A resize or fresh observation can remove the focused editor or retry.
		p.search.Blur()
		p.editing = false
		m.Focus = "providers.back"
		switch {
		case p.hasControl("providers.reload"):
			m.Focus = "providers.reload"
		case p.hasControl("providers.search"):
			m.Focus = "providers.search"
		}
		return m.render(base, surface())
	}
	return view, hits
}

func (m *Frame) render(base string, surface widget.Surface) (string, []layout.Region) {
	p := m.Model
	w, h := surface.Bounds.W, surface.Bounds.H
	p.bounds = surface.Bounds
	p.controls, p.rowTargets = nil, nil
	p.bodyBounds = layout.Region{}
	if w <= 0 || h <= 0 {
		return surface.Render(base), nil
	}
	inner, inset := w-2*widget.DialogInset, widget.DialogInset
	var bodyY, bodyH int
	// The last row is reserved for the outline or a margin in a full dialog.
	closeY := h - 2
	title := m.title()
	var hits []layout.Region
	list := m.filtered()
	compact := w < 24 || h < 12 || h < 15 && (p.snapshot.State != "ready" || p.err != nil || p.snapshot.Error != "")
	if compact {
		// Keep the body available for the status and diagnosis near the minimum size.
		inset = min(1, (w-1)/2)
		inner = w - 2*inset
		bodyY, closeY = 1, h-1
		surface.Put(inset, 0, layout.Crop(title, inner))
		if h >= 5 && inner >= 10 && p.snapshot.State == "ready" && len(p.snapshot.Providers) > 0 {
			widget.ResizeInput(&p.search, widget.SearchInputWidth(inner))
			input := p.search
			input.Placeholder = m.searchPlaceholder()
			search := widget.Input(input, widget.InputOptions{
				ID: "providers.search", Icons: m.Icons, ClearID: "providers.clear", Width: inner, Surface: theme.ModalBackground,
				Compact: true, Focused: m.Focus == "providers.search", Hovered: m.Hover == "providers.search",
				ClearFocused: m.Focus == "providers.clear", ClearHovered: m.Hover == "providers.clear",
			})
			surface.Put(inset, bodyY, layout.Crop(search.Lines[0], inner))
			for _, target := range search.Targets {
				target.X += inset
				target.Y += bodyY
				hits = append(hits, surface.Screen(target))
			}
			bodyY++
		}
		bodyH = max(0, closeY-bodyY)
	} else {
		action := m.batch(list)
		options := m.buttonOptions(action.id, widget.ButtonInlineIcon)
		options.TextColor = theme.Muted
		options.Disabled = !action.enabled
		batchFace := m.batchFace()
		button := widget.ButtonWithin(inner-ansi.StringWidth(title)-1, batchFace, options)
		buttonWidth := min(inner, ansi.StringWidth(button))
		titleY := 1
		if ansi.StringWidth(title)+buttonWidth+1 > inner {
			titleY = 0
		}
		surface.Put(inset, titleY, layout.Crop(title, inner))
		surface.Put(w-inset-buttonWidth, 1, layout.Crop(button, buttonWidth))
		if action.enabled {
			// The batch action is icon-only. Its tooltip names the scope.
			hits = append(hits, surface.Screen(layout.Region{ID: action.id, X: w - inset - buttonWidth, Y: 1, W: buttonWidth, H: 1,
				Tooltip: layout.Tooltip{Owner: action.id, Text: action.label, OnFocus: true}}))
		}
		widget.ResizeInput(&p.search, widget.SearchInputWidth(m.searchWidth(inner)))
		search := m.toolbar(inner, 4, len(list))
		for i, line := range search.Lines {
			surface.Put(inset, 3+i, layout.Pad(line, inner))
		}
		for _, target := range search.Targets {
			target.X += inset
			target.Y += 3
			hits = append(hits, surface.Screen(target))
		}
		bodyY = 3 + len(search.Lines) + 1
		bodyH = max(0, closeY-bodyY-1)
		surface.Divider(bodyY - 1)
		surface.Divider(closeY - 1)
	}
	// Mouse hits put the nested clear button first. Keyboard visits the editor first.
	for _, hit := range hits {
		if hit.ID != "providers.clear" {
			p.controls = append(p.controls, hit)
		}
	}
	for _, hit := range hits {
		if hit.ID == "providers.clear" {
			p.controls = append(p.controls, hit)
		}
	}
	// Record highlights reach one cell into the dialog inset on either side,
	// so the marker and name line up with the title icon and title text.
	bodyX, bodyW := inset, inner
	if inset >= recordPad && recordPadding(inner+2*recordPad) == recordPad {
		bodyX, bodyW = inset-recordPad, inner+2*recordPad
	}
	p.bodyBounds = surface.Screen(layout.Region{X: bodyX, Y: bodyY, W: bodyW, H: bodyH})
	resized := p.viewport.Width() != bodyW || p.viewport.Height() != bodyH
	p.viewport.SetWidth(bodyW)
	p.viewport.SetHeight(bodyH)
	var doc layout.Block
	if bodyH > 0 {
		doc = m.body(bodyW, bodyH, list)
	}
	p.rowTargets = doc.Targets
	p.viewport.SetContent(strings.Join(doc.Lines, "\n"))
	if len(list) == 0 {
		p.viewport.GotoTop()
	}
	if (resized || p.revealAfterLayout) && m.rowFocused() {
		m.revealSelection()
	}
	p.revealAfterLayout = false
	for i, line := range strings.Split(p.viewport.View(), "\n") {
		if i >= bodyH {
			break
		}
		surface.Put(bodyX, bodyY+i, layout.Pad(line, bodyW))
	}
	for _, target := range doc.Targets {
		target.X += p.bodyBounds.X
		target.Y += p.bodyBounds.Y - p.viewport.YOffset()
		p.controls = append(p.controls, target)
		if clipped, ok := layout.Clip(target, p.bodyBounds.X, p.bodyBounds.Y, bodyW, bodyH); ok {
			hits = append(hits, clipped)
		}
	}
	back := widget.ButtonSpec{ID: "providers.back", Label: m.tr("providers.close"),
		Options: m.buttonOptions("providers.back", widget.ButtonModalSecondary)}
	closeHits := surface.PutBlock(inset, closeY, widget.FooterButtons(inner, back))
	hits, p.controls = append(hits, closeHits...), append(p.controls, closeHits...)
	if bodyH > 0 && p.viewport.TotalLineCount() > bodyH {
		surface.Put(w-widget.DialogPadding, bodyY+bodyH-1, theme.Render(m.Icons.Glyph(widget.IconScrollBoth), theme.Info, theme.ModalBackground, false))
	}
	return surface.Render(base), hits
}

// batchFace keeps batch update actions compact and consistent with row actions.
func (m *Frame) batchFace() string {
	if m.HasActiveUpdates() && m.indicator != nil {
		return m.indicator.View()
	}
	return m.Icons.Glyph(widget.IconRefresh)
}

func (m *Frame) buttonOptions(id string, kind widget.ButtonKind) widget.ButtonOptions {
	return widget.ButtonOptions{Kind: kind, Surface: theme.ModalBackground, Focused: m.PointerFocus.Keyboard(m.Focus) == id, Hovered: m.Hover == id, Plain: m.Plain}
}
