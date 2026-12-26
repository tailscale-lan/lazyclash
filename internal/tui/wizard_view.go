package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) wizardSourceName(cfg download.Config) string {
	return m.tr("wizard.method." + cfg.Normalized().Method)
}

func (m *Model) wizardControlDisabled(id string) bool {
	if m.job == "save-network" {
		return true
	}
	if id == "test" && m.job == "network" {
		return false
	}
	if m.busy {
		if m.wizard.Replacing && id == "network" && m.wizard.Step == core.Source {
			return true
		}
		switch id {
		case "test", "resolve", "retry", "continue", "install", "reinstall", "check-update", "upgrade":
			return true
		}
	}
	if m.wizard.Replacing && id == "install" {
		switch m.wizard.Step {
		case core.Source:
			return !m.wizard.SourceReady(m.snapshot.ReleaseDownloadDiagnostic != nil)
		case core.Confirm:
			p := m.wizard.Plan
			return p.BlockedReason != "" || p.ExistingVersion == "" || p.Release.Version == "" || p.Operation == "use existing"
		}
	}
	return m.wizard.Cancelling && id == "cancel"
}

func (m *Model) wizardDocument(width int) (modal.Document, []modal.Action, string) {
	w := &m.wizard
	d := modal.Document{Icons: m.icons(), Pointer: m.dialogPointer, Locale: m.locale, Width: max(1, width), Hover: m.hover, Plain: m.lowColor(), Busy: m.busy, Disabled: m.wizardControlDisabled}
	if m.downloads.Open {
		return (downloads.View{
			Model: &m.downloads, Focus: w.Focus, Error: w.Problem, ReleaseURL: w.Release.URL, Job: m.job,
			Spinner: m.spinner.View(), Floating: m.canFloatDocument(), Monochrome: m.monochrome(),
		}).Document(d)
	}
	view := core.View{
		Model: w, Snapshot: &m.snapshot, Observed: m.snapshotReady && !m.snapshotStale,
		Rows: m.modalRows(), Spinner: m.spinner.View(), Message: m.message,
		Method: m.wizardSourceName(m.downloads.Saved),
		Bar:    m.downloadBar(min(36, max(1, width-4)), modalBackground, widget.ProgressThin),
	}
	if w.Step == core.Source {
		view.Form = m.installSourceForm(d.Width, false)
	}
	return view.Document(d)
}

func (m *Model) renderWizard(base string) (string, []layout.Region) {
	w := &m.wizard
	coreManagement := w.Step == core.Manage && !m.downloads.Open
	replacementForm := w.Replacing && !m.downloads.Open && (w.Step == core.Source || w.Step == core.Confirm)
	singleTitle := coreManagement || replacementForm
	// The shorter replacement form and review can float at a smaller size.
	floating := m.canFloatDocument() || replacementForm && m.width >= 66 && m.height >= 20
	boxW, boxH := m.width, m.modalHeight()
	if floating {
		boxW = min(86, m.width-12)
		boxH = min(33, m.height-4)
		if coreManagement {
			boxW = min(boxW, 60)
		} else if replacementForm {
			boxW = min(boxW, 66)
		}
	}
	if boxW < 24 || boxH < 10 {
		w.Controls = nil
		w.ResizeNotice = true
		if m.menu.SelectOpen(core.SourceID) {
			m.menu.Dismiss()
		}
		title := core.StepLabel(m.locale, w.Step)
		if m.downloads.Open {
			title = m.tr("wizard.network.title")
		} else if replacementForm {
			title = m.tr("wizard.replace_title")
		}
		lines := []string{logo + " · " + title, m.resizeDialogMessage()}
		if w.Cancelling {
			lines = append(lines, m.tr("wizard.cancelling_progress"))
		}
		if w.Progress.Stage != "" {
			lines = append(lines, core.StageLabel(m.locale, w.Progress.Stage))
		}
		surface := m.newModalSurface(boxW, boxH)
		for y, line := range lines {
			surface.Put(0, y, layout.Crop(line, boxW))
		}
		return surface.Render(base), nil
	}
	if w.ResizeNotice {
		// Resume a destructive review at its safe exit after the notice.
		w.ResizeNotice = false
		switch w.Focus {
		case "confirm-removal":
			w.Focus = "cancel"
		case "upgrade", "install":
			w.Focus = "back"
		}
	}
	innerW := boxW - 2*widget.DialogInset
	doc, buttons, title := m.wizardDocument(innerW)
	footer := m.wizardFooter(buttons, innerW)
	footerH := len(footer.Lines)
	maxHeight := boxH
	if floating {
		padding := 7
		if singleTitle {
			padding--
		}
		boxH = min(boxH, len(doc.Lines)+footerH+padding)
	}
	bodyY := 5
	if boxH < 16 {
		bodyY = 2
		if singleTitle {
			bodyY = 3
		}
	} else if singleTitle {
		bodyY = 4
	}
	// The compact review already has room above the footer. Use that
	// space first and grow the dialog only if the full review still fits.
	if w.Step == core.Confirm && !m.downloads.Open {
		fixed := bodyY + footerH + 2
		doc.SpaceControls(maxHeight-fixed-len(doc.Lines), false)
		boxH = min(maxHeight, max(boxH, fixed+len(doc.Lines)))
	}
	bodyH := max(1, boxH-bodyY-footerH-2)
	w.Controls = nil
	for _, r := range doc.Targets {
		if m.downloads.Open && strings.HasPrefix(r.ID, "method-") && r.ID != "method-"+m.downloads.Draft.Normalized().Method {
			continue // The arrow keys navigate the tab strip as one focus stop.
		}
		// The clear button wins overlapping mouse hits, but follows the
		// text field in the keyboard reading order.
		last := len(w.Controls) - 1
		if last >= 0 && w.Controls[last] == r.ID+".clear" {
			w.Controls[last], r.ID = r.ID, w.Controls[last]
		}
		w.Controls = append(w.Controls, r.ID)
	}
	for _, hit := range footer.Targets {
		w.Controls = append(w.Controls, hit.ID)
	}
	if w.Reveal {
		for _, r := range doc.Targets {
			if r.ID == w.Focus {
				if r.Y < w.Scroll {
					w.Scroll = r.Y
				}
				if r.Y+r.H > w.Scroll+bodyH {
					w.Scroll = r.Y + r.H - bodyH
				}
			}
		}
		w.Reveal = false
	}
	w.Scroll = max(0, min(w.Scroll, max(0, len(doc.Lines)-bodyH)))
	surface := m.newModalSurface(boxW, boxH)
	surface.Put(widget.DialogInset, 1, lipgloss.NewStyle().Bold(true).Render(layout.Crop(title, innerW)))
	step := core.StepLabel(m.locale, w.Step)
	if m.downloads.Open {
		step = m.tr("wizard.network.subtitle")
		if ansi.StringWidth(step) > innerW {
			step = m.tr("wizard.network.subtitle_short")
		}
	}
	switch bodyY {
	case 3, 4:
		surface.Divider(2)
	case 5:
		surface.Put(widget.DialogInset, 2, theme.Render(layout.Crop(step, innerW), theme.Muted, modalBackground, false))
		surface.Divider(3)
	}
	bounds := layout.Region{X: widget.DialogInset, Y: bodyY, W: innerW, H: bodyH}
	lines := doc.Lines[w.Scroll:min(len(doc.Lines), w.Scroll+bodyH)]
	m.modalRows().PutBody(surface, bounds, lines, doc.Targets, doc.Pointer.Keyboard(w.Focus), w.Scroll)
	var hits []layout.Region
	for _, r := range doc.Targets {
		r.X += widget.DialogInset
		r.Y += bodyY - w.Scroll
		if clipped, ok := layout.Clip(r, widget.DialogInset, bodyY, innerW, bodyH); ok {
			hits = append(hits, surface.Screen(clipped))
		}
	}
	footerY := boxH - footerH - 1
	surface.Divider(footerY - 1)
	hits = append(hits, surface.PutBlock(widget.DialogInset, footerY, footer)...)
	if len(doc.Lines) > bodyH {
		surface.Put(boxW-widget.DialogInset, bodyY+bodyH-1, theme.Render(m.icons().Glyph(widget.IconScrollBoth), theme.Info, modalBackground, false))
	}
	screen := surface.Render(base)
	if m.menu.SelectOpen(core.SourceID) {
		m.reanchorMenu(hits)
		screen = m.renderMenu(screen, surface.Bounds.Y+footerY-1)
	}
	return screen, hits
}

func (m *Model) wizardFooter(buttons []modal.Action, width int) layout.Block {
	w := &m.wizard
	var actions []widget.ButtonSpec
	for _, b := range buttons {
		kind := widget.ButtonSecondary
		switch b.ID {
		case "confirm-removal":
			kind = widget.ButtonDangerConfirm
		case "continue", "install", "upgrade", "save-network", "retry":
			kind = widget.ButtonPrimary
		case "check-update":
			kind = widget.ButtonPrimary
			for _, other := range buttons {
				if other.ID == "upgrade" {
					kind = widget.ButtonSecondary
				}
			}
		case "done":
			if w.Problem == "" {
				kind = widget.ButtonPrimary
			}
		}
		blocked := m.wizardControlDisabled(b.ID)
		action := m.modalButton(b.ID, b.Label, kind, w.Focus)
		action.Options.Disabled, action.Options.Busy = blocked && !m.busy, blocked && m.busy
		actions = append(actions, action)
	}
	return widget.FooterButtons(width, actions...)
}

// A task has a prominent rounded track when the terminal can draw it.
// Existing inline and dialog layouts choose their own fallback.
func (m *Model) downloadBar(width int, surface string, fallback widget.ProgressStyle) widget.Progress {
	style := fallback
	if m.lowColor() {
		style = widget.ProgressThin
	} else if m.switchGlyphs.capsule() {
		style = widget.ProgressRounded
	}
	return widget.Progress{Style: style, Width: width, Surface: surface, FullColor: theme.Info, EmptyColor: theme.Divider}
}
