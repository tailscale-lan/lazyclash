package providers

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Frame) filtered() []row {
	p := m.Model
	if !p.received || p.snapshot.State != "ready" {
		return nil
	}
	query := strings.ToLower(strings.TrimSpace(p.search.Value()))
	if query == "" {
		return p.snapshot.Providers
	}
	var filtered []row
	for _, provider := range p.snapshot.Providers {
		value := strings.Join([]string{provider.Name, provider.Type, provider.VehicleType, provider.Behavior, provider.Format}, " ")
		if strings.Contains(strings.ToLower(value), query) {
			filtered = append(filtered, provider)
		}
	}
	return filtered
}

// The two scopes have distinct IDs so a stale filtered button can never
// turn into an update of the entire directory after the query is cleared.
type batchAction struct {
	id, label string
	names     []string
	total     int
	enabled   bool
}

func (m *Frame) batch(list []row) batchAction {
	b := batchAction{id: "providers.all", label: m.tr("providers.update_all")}
	for _, provider := range list {
		if provider.updateable {
			b.names = append(b.names, provider.Name)
		}
	}
	if strings.TrimSpace(m.search.Value()) != "" {
		b.id, b.label = "providers.matches", m.tr("providers.update_matches")
		for _, provider := range m.snapshot.Providers {
			if provider.updateable {
				b.total++
			}
		}
	} else {
		b.total = len(b.names)
	}
	b.enabled = len(b.names) > 0 && m.active && m.Visible && !m.Disabled && m.source == m.Source &&
		m.Access.Available() && m.running() == 0 && len(m.queue) == 0
	return b
}

func (m *Frame) findRow(name string) (row, bool) {
	if m.received && m.snapshot.State == "ready" {
		for _, provider := range m.snapshot.Providers {
			if provider.Name == name {
				return provider, true
			}
		}
	}
	return row{}, false
}

func (m *Frame) reconcileSelection() {
	p := m.Model
	list := m.filtered()
	for index, provider := range list {
		if provider.Name == p.selected {
			previous := p.selectedIndex
			p.selectedIndex = index
			if previous != index && m.rowFocused() {
				// The viewport still contains the previous observation's rows.
				p.revealAfterLayout = true
			}
			return
		}
	}
	p.selected = ""
	if len(list) > 0 {
		p.selectedIndex = max(0, min(p.selectedIndex, len(list)-1))
		p.selected = list[p.selectedIndex].Name
	}
	if m.rowFocused() {
		m.Focus = "providers.search"
		if p.selected != "" {
			m.Focus = "provider.row." + p.selected
			p.revealAfterLayout = true
		}
	}
}

func (m *Frame) focusSearch() tea.Cmd {
	m.editing = true
	m.Focus = "providers.search"
	m.viewport.GotoTop()
	return m.search.Focus()
}

func (m *Frame) searchKey(key tea.KeyPressMsg) tea.Cmd {
	p := m.Model
	if step, done := widget.InputExit(key); done {
		p.editing = false
		p.search.Blur()
		if step != 0 {
			m.CycleFocus(step)
			return nil
		}
		m.reconcileSelection()
		m.Focus = "providers.search"
		if p.selected != "" {
			m.Focus = "provider.row." + p.selected
			m.revealSelection()
		}
		return nil
	}
	var command tea.Cmd
	p.search, command = p.search.Update(key)
	p.viewport.GotoTop()
	m.reconcileSelection()
	return command
}

func (m *Frame) Key(key tea.KeyPressMsg) tea.Cmd {
	if m.editing {
		return m.searchKey(key)
	}
	if shortcuts.Refresh.Matches(key) {
		if key.IsRepeat {
			return nil
		}
		return m.reload()
	}
	switch key.String() {
	case "/":
		if m.hasControl("providers.search") {
			return m.focusSearch()
		}
		return nil
	case "esc", "q":
		m.CloseRequested = true
		return nil
	case "tab", "shift+tab":
		step, _ := widget.InputExit(key)
		m.CycleFocus(step)
		return nil
	case "enter", "space", " ":
		if key.IsRepeat {
			return nil
		}
		if (m.Focus == "providers.all" || m.Focus == "providers.matches") && !m.hasControl(m.Focus) {
			return nil
		}
		if m.rowFocused() && !m.rowVisible(m.Focus) {
			m.revealSelection()
			return nil
		}
		return m.activate(m.Focus)
	case "u":
		if key.IsRepeat || m.bodyBounds.H <= 0 || m.selected == "" {
			return nil
		}
		if id := "provider.row." + m.selected; !m.rowVisible(id) {
			m.Focus = id
			m.revealSelection()
			return nil
		}
		return m.enqueue([]string{m.selected})
	case "up", "k", "down", "j", "home", "end", "pgup", "pgdown":
		list := m.filtered()
		if len(list) == 0 || m.bodyBounds.H <= 0 {
			return nil
		}
		index := m.selectedIndex
		switch key.String() {
		case "up", "k":
			index--
		case "down", "j":
			index++
		case "home":
			index = 0
		case "end":
			index = len(list) - 1
		case "pgup":
			index -= max(1, m.viewport.Height()/3)
		case "pgdown":
			index += max(1, m.viewport.Height()/3)
		}
		index = max(0, min(index, len(list)-1))
		m.selectedIndex, m.selected = index, list[index].Name
		m.Focus = "provider.row." + list[index].Name
		m.revealSelection()
		return nil
	}
	return nil
}

func (m *Frame) rowFocused() bool {
	return strings.HasPrefix(m.Focus, "provider.row.") || strings.HasPrefix(m.Focus, "provider.update.")
}

func (m *Frame) rowVisible(id string) bool {
	top := m.viewport.YOffset()
	for _, target := range m.rowTargets {
		if target.ID == id {
			// Only the first line identifies the provider and its update action.
			return target.Y >= top && target.Y < top+m.viewport.Height()
		}
	}
	return false
}

func (m *Frame) revealSelection() {
	p := m.Model
	for _, target := range p.rowTargets {
		if target.ID != m.Focus && target.ID != "provider.row."+p.selected {
			continue
		}
		if target.H > p.viewport.Height() || target.Y < p.viewport.YOffset() {
			p.viewport.SetYOffset(target.Y)
		} else if target.Y+target.H > p.viewport.YOffset()+p.viewport.Height() {
			p.viewport.SetYOffset(target.Y + target.H - p.viewport.Height())
		}
		return
	}
}

func (m *Frame) CycleFocus(delta int) {
	p := m.Model
	if len(p.controls) == 0 {
		return
	}
	index := slices.IndexFunc(p.controls, func(target layout.Region) bool { return target.ID == m.Focus })
	m.Focus = p.controls[widget.NextFocusIndex(index, len(p.controls), delta < 0)].ID
	p.editing = false
	p.search.Blur()
	if strings.HasPrefix(m.Focus, "provider.row.") {
		m.activate(m.Focus)
	} else if strings.HasPrefix(m.Focus, "provider.update.") {
		name := strings.TrimPrefix(m.Focus, "provider.update.")
		for i, provider := range m.filtered() {
			if provider.Name == name {
				p.selectedIndex, p.selected = i, name
				break
			}
		}
	}
	if m.rowFocused() {
		m.revealSelection()
	}
}

func (m *Frame) Mouse(event tea.MouseMsg, targets []layout.Region) tea.Cmd {
	p, point := m.Model, event.Mouse()
	if !p.bounds.Contains(point.X, point.Y) {
		m.Hover = ""
		return nil
	}
	if _, wheel := event.(tea.MouseWheelMsg); wheel {
		if p.bodyBounds.Contains(point.X, point.Y) {
			// The stable leading gap is part of the viewport document. Advance
			// by one record pitch so a two-line record and its separator
			// leave the viewport in a single gesture.
			p.viewport.MouseWheelDelta = max(3, p.viewport.MouseWheelDelta)
			p.viewport, _ = p.viewport.Update(event)
		}
		m.Hover = ""
		return nil
	}
	m.Hover = ""
	for _, hit := range targets {
		if !hit.Contains(point.X, point.Y) {
			continue
		}
		m.Hover = hit.ID
		if _, click := event.(tea.MouseClickMsg); click && point.Button == tea.MouseLeft {
			m.Focus = hit.ID
			return m.activate(hit.ID)
		}
		break
	}
	return nil
}

func (m *Frame) activate(id string) tea.Cmd {
	if id != "providers.search" {
		m.editing = false
		m.search.Blur()
	}
	switch {
	case id == "providers.search":
		return m.focusSearch()
	case id == "providers.clear":
		m.search.Reset()
		m.reconcileSelection()
		return m.focusSearch()
	case id == "providers.back":
		m.CloseRequested = true
	case id == "providers.reload":
		return m.reload()
	case id == "providers.all" || id == "providers.matches":
		action := m.batch(m.filtered())
		if action.id == id && action.enabled {
			return m.enqueue(action.names)
		}
	case strings.HasPrefix(id, "provider.update."):
		name := strings.TrimPrefix(id, "provider.update.")
		for index, provider := range m.filtered() {
			if provider.Name == name {
				m.selectedIndex, m.selected = index, name
				return m.enqueue([]string{name})
			}
		}
	case strings.HasPrefix(id, "provider.row."):
		name := strings.TrimPrefix(id, "provider.row.")
		for index, provider := range m.filtered() {
			if provider.Name == name {
				m.selectedIndex, m.selected = index, name
				m.Focus = id
				break
			}
		}
	}
	return nil
}

func (m *Frame) UpdateInput(msg tea.Msg) tea.Cmd {
	if !m.editing {
		return nil
	}
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(msg)
	if _, pasted := msg.(tea.PasteMsg); pasted {
		m.viewport.GotoTop()
		m.reconcileSelection()
	}
	return cmd
}
