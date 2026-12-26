package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type runtimeConfigLoadedMsg struct {
	request uint64
	view    document.Viewer
	err     error
}

func (m *Model) openRuntimeConfig() tea.Cmd {
	m.form = "runtime-config"
	m.message = m.tr("profiles.runtime_loading")
	m.profileDialogs.runtimeConfig = document.Viewer{Viewport: viewport.New()}
	m.profileDialogs.runtimeConfig.Viewport.SetContent(m.message)
	ctx := m.newJob("profiles.runtime", notificationOperation{Key: "profiles.runtime", Context: m.tr("profiles.runtime_read_failed")})
	request, backend := m.id, m.backend
	return func() tea.Msg {
		raw, err := backend.ReadRuntimeConfig(ctx)
		var view document.Viewer
		if err == nil {
			if ctx.Err() == nil {
				source := strings.TrimSuffix(layout.CleanMultiline(string(raw)), "\n")
				view = document.NewViewer(source)
			}
			err = ctx.Err()
		}
		return runtimeConfigLoadedMsg{request, view, err}
	}
}

func (m *Model) acceptRuntimeConfig(msg runtimeConfigLoadedMsg) tea.Cmd {
	if m.form != "runtime-config" || msg.request != m.id {
		return nil
	}
	m.cancel()
	m.busy, m.job, m.message = false, "", ""
	if m.quitting {
		m.closeRuntimeConfig()
		return tea.Quit
	}
	if msg.err != nil {
		m.closeRuntimeConfig()
		m.notification.operation.Dialog = false
		m.failure = m.localizeError(msg.err)
		return nil
	}
	m.resolveNotificationIssue(m.notification.operation.Key)
	m.profileDialogs.runtimeConfig = msg.view
	return nil
}

func (m *Model) closeRuntimeConfig() {
	if m.busy {
		m.abortLookup()
	}
	m.profileDialogs.runtimeConfig = document.Viewer{}
	if m.customizationBackFromPreview() {
		return
	}
	m.form, m.focus = "", "profiles.runtime"
}

func (m *Model) runtimeConfigKey(k tea.KeyPressMsg) tea.Cmd {
	v := &m.profileDialogs.runtimeConfig
	if v.Diff != nil && (k.String() == "tab" || k.String() == "shift+tab") {
		return m.cycleRuntimeDiffFocus(k.String() == "shift+tab")
	}
	if v.Input.Focused() {
		switch k.String() {
		case "enter":
			v.Search()
		case "esc", "tab", "shift+tab":
			v.Input.SetValue(v.Query)
			v.Input.Blur()
		default:
			return v.UpdateInput(k)
		}
		if v.Diff != nil {
			v.Diff.Focus = document.CloseID
		}
		return nil
	}
	switch k.String() {
	case "esc", "q":
		m.closeRuntimeConfig()
	case "enter", "space", " ":
		if v.Diff != nil && runtimeDiffModeID(v.Diff.Focus) {
			if m.targetVisible(v.Diff.Focus) {
				return m.runtimeConfigClick(v.Diff.Focus)
			}
			return nil
		}
		m.closeRuntimeConfig()
	case "/", "tab", "shift+tab":
		if v.Lines != nil && (v.Diff == nil || m.targetVisible(document.SearchID)) {
			if k.String() == "/" {
				v.Input.Reset()
			}
			return m.runtimeConfigClick(document.SearchID)
		}
	case "n":
		v.Jump(1)
	case "N", "shift+n":
		v.Jump(-1)
	case "home":
		v.Viewport.SetYOffset(0)
	case "end":
		v.Viewport.SetYOffset(v.Viewport.TotalLineCount())
	case "left", "right":
		if v.Diff != nil && runtimeDiffModeID(v.Diff.Focus) {
			step := 1
			if k.String() == "left" {
				step = -1
			}
			if id := m.runtimeDiffModeTabs().NextFocus(step); m.targetVisible(id) {
				v.Diff.Focus = id
			}
		} else {
			return v.Scroll(k)
		}
	default:
		return v.Scroll(k)
	}
	return nil
}

func (m *Model) runtimeConfigClick(id string) tea.Cmd {
	v := &m.profileDialogs.runtimeConfig
	switch id {
	case document.SearchID:
		if v.Diff != nil {
			v.Diff.Focus = document.SearchID
		}
		return v.Input.Focus()
	case document.CompactID, document.RawDiffID:
		v.SelectDiffMode(id == document.RawDiffID)
	case document.CloseID:
		m.closeRuntimeConfig()
	}
	return nil
}

func (m *Model) cycleRuntimeDiffFocus(reverse bool) tea.Cmd {
	v := &m.profileDialogs.runtimeConfig
	order := []string{document.SearchID, document.CompactID, document.RawDiffID, document.CloseID}
	order = slices.DeleteFunc(order, func(id string) bool { return !m.targetVisible(id) })
	if len(order) == 0 {
		return nil
	}
	v.Diff.Focus = widget.NextFocus(order, v.Diff.Focus, reverse)
	if v.Diff.Focus == document.SearchID {
		return v.Input.Focus()
	}
	if v.Input.Focused() {
		v.Input.SetValue(v.Query)
		v.Input.Blur()
	}
	return nil
}

func runtimeDiffModeID(id string) bool {
	return id == document.CompactID || id == document.RawDiffID
}

func (m *Model) runtimeDiffModeTabs() widget.Segmented {
	v := &m.profileDialogs.runtimeConfig
	selected := document.CompactID
	if v.Diff.Raw {
		selected = document.RawDiffID
	}
	return widget.Segmented{Shape: m.controlShape(), Surface: modalBackground,
		Items: []widget.Segment{
			{ID: document.CompactID, Label: m.tr("customization.workspace.compact_diff")},
			{ID: document.RawDiffID, Label: m.tr("customization.workspace.raw_diff")},
		},
		Selected: selected, PointerFocus: m.dialogPointer, Focused: v.Diff.Focus, Hovered: m.hover, Plain: m.lowColor(),
	}
}

func (m *Model) renderRuntimeConfig(base string) (string, []layout.Region) {
	w, h := m.width, m.modalHeight()
	v := &m.profileDialogs.runtimeConfig
	if m.canFloatDocument() && !v.Expanded {
		w, h = min(112, w-12), min(36, h-4)
	}
	if w < 16 || h < 6 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := w - 2*widget.DialogPadding
	focusID := document.CloseID
	if v.Diff != nil {
		focusID = v.Diff.Focus
	}
	if v.Input.Focused() {
		focusID = document.SearchID
	}
	close := m.modalButton(document.CloseID, m.tr("profiles.close"), widget.ButtonSecondary, focusID)
	var modes widget.Segmented
	if v.Diff != nil {
		modes = m.runtimeDiffModeTabs()
	}
	footer := segmentedWorkspaceFooter(inner, modes, close)
	footerY := h - 1 - len(footer.Lines)
	if footerY <= 3 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	v.SetSize(inner, footerY-3)
	surface := m.newModalSurface(w, h)
	title := m.tr("profiles.runtime_title")
	if previewTitle := m.profileDialogs.customization.viewerTitle; previewTitle != "" {
		title = previewTitle
	}
	surface.Put(widget.DialogPadding, 1, layout.Crop(title, inner))
	var hits []layout.Region
	if v.Lines != nil {
		status := ""
		if !v.Input.Focused() && len(v.Matches) > 0 {
			hit := v.Matches[v.Current]
			status = m.tr("profiles.runtime_match", v.Current+1, len(v.Matches), hit.Line+1, hit.Start+1)
		} else if !v.Input.Focused() && v.Query != "" {
			status = m.tr("profiles.runtime_no_matches")
		}
		status = layout.Crop(status, inner-7)
		fieldWidth := min(inner, widget.MaxInputWidth)
		if status != "" {
			fieldWidth = min(fieldWidth, inner-2-ansi.StringWidth(status))
			surface.Put(widget.DialogPadding+fieldWidth+2, 2, status)
		}
		v.Input.Placeholder = m.tr("profiles.runtime_search")
		field := widget.Input(v.Input, widget.InputOptions{ID: document.SearchID, Width: fieldWidth,
			Surface: modalBackground, Compact: true, Focused: v.Input.Focused(), Hovered: m.hover == document.SearchID})
		hits = surface.PutBlock(widget.DialogPadding, 2, field)
	}
	for i, line := range strings.Split(v.View(), "\n") {
		surface.Put(widget.DialogPadding, 3+i, line)
	}
	hits = append(hits, surface.PutBlock(widget.DialogPadding, footerY, footer)...)
	return surface.Render(base), hits
}
