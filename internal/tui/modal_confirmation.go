package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) paintConfirmation(base string, width int, b layout.Block) (string, []layout.Region) {
	surface := m.newModalSurface(width, len(b.Lines)+2)
	hits := surface.PutBlock(widget.DialogPadding, 1, b)
	return surface.Render(base), hits
}

func (m *Model) confirmationKey(key tea.KeyPressMsg, focus *string, prefix string, activate func(string) tea.Cmd) tea.Cmd {
	cancel, confirm := prefix+".cancel", prefix+".confirm"
	if key.IsRepeat {
		return nil
	}
	switch key.String() {
	case "esc":
		return activate(cancel)
	case "tab", "shift+tab", "left", "right", "h", "l":
		*focus = modal.NextConfirmationFocus(*focus, cancel, confirm, len(m.targets) > 0)
	case "enter":
		if *focus == cancel || m.targetVisible(*focus) {
			return activate(*focus)
		}
	}
	return nil
}
