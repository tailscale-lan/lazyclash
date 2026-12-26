package tui

import (
	"context"
	"image"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) profileDragAvailable() bool {
	return m.profileMenuAvailable() && !m.menu.IsOpen() && !m.notification.Panel.Open && !m.providersOpen
}

func (m *Model) cancelProfileDrag() {
	m.profilesUI.Drag = profiles.Drag{}
	if strings.HasPrefix(m.hover, "profile.") {
		m.hover = ""
	}
}

func (m *Model) profileDragMouse(event tea.MouseMsg) (bool, tea.Cmd) {
	d := &m.profilesUI.Drag
	if _, wheel := event.(tea.MouseWheelMsg); wheel {
		if d.Active() {
			d.To, d.Moved = -1, true
		}
		return false, nil
	}
	p := event.Mouse()
	_, press := event.(tea.MouseClickMsg)
	_, release := event.(tea.MouseReleaseMsg)
	if d.Active() && (press || p.Button != tea.MouseLeft) {
		// Recover a release missed by the terminal.
		m.cancelProfileDrag()
	}
	if p.Button != tea.MouseLeft || !m.profileDragAvailable() || !press && !d.Active() {
		return false, nil
	}
	hit := m.dragHit(p.X, p.Y)
	point := image.Pt(p.X, p.Y)
	if press {
		if strings.HasPrefix(hit.ID, profiles.DropPrefix) {
			return true, nil
		}
		names := profileview.IDs(m.snapshot.Profiles)
		grip := strings.HasPrefix(hit.ID, profiles.GripPrefix)
		prefix := profiles.DragPrefix
		if grip {
			prefix = profiles.GripPrefix
		}
		from, ok := profiles.ActionIndex(hit.ID, prefix, len(names))
		if !ok || len(names) < 2 {
			return false, nil
		}
		id := "profile." + strconv.Itoa(from)
		if m.revealCardFragment(id) {
			return true, nil
		}
		*d = profiles.Drag{Order: names, From: from, To: from, Press: point,
			Grip: grip, SourceFocused: m.pagePointer.Keyboard(m.focus) == id}
		m.tooltip.dismiss()
		m.profilesUI.Blur()
		m.pagePointer = widget.PointerFocus(id)
		m.focus, m.hover = id, ""
		return true, nil
	}
	d.To = profiles.DropIndex(hit.ID, len(d.Order))
	d.Moved = d.Moved || point != d.Press
	if !release {
		return true, nil
	}
	drag := *d
	m.cancelProfileDrag()
	if drag.To == drag.From && !drag.Moved && !drag.Grip {
		return m.profileCardClick("profile." + strconv.Itoa(drag.From))
	}
	m.hover = hit.ID
	if drag.To < 0 || drag.To == drag.From {
		return true, nil
	}
	m.hover = ""
	source, neighbor := drag.Order[drag.From], drag.Order[drag.To]
	backend := m.backend
	return true, m.begin(m.tr("profiles.reordering"), m.tr("profiles.reordered"), func(ctx context.Context) error {
		return backend.RelocateProfile(ctx, source, neighbor, drag.To > drag.From)
	}, notificationOperation{Key: "profile.reorder", Context: m.tr("profiles.reorder")})
}
