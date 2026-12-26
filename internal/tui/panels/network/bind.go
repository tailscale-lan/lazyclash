package network

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	BindMenuID       = "ports.bindMenu"
	BindAllID        = "ports.bindAll"
	BindOptionPrefix = "ports.bindOption."
)

// The address picker fits wrapped options into the dialog document and shares its viewport.
type bindMenuState struct {
	items            []widget.MenuItem
	Open             bool
	Selected, offset int
	Bounds           layout.Region
}

func (m *bindMenuState) move(delta int) {
	index := m.Selected
	if index < 0 && delta < 0 {
		index = len(m.items) // A manual address may have no matching option.
	}
	m.Selected = min(max(0, index+delta), len(m.items)-1)
}

func (m *bindMenuState) Dismiss() {
	m.Open = false
	m.Bounds = layout.Region{}
}

func (p *Model) bindDialogWidth(icons widget.Icons) int {
	// Leave room for a bracketed IPv6 address in the editor beside its controls.
	width := 60
	for _, item := range p.Access.BindMenu.items {
		width = max(width, ansi.StringWidth(item.Text())+icons.SelectOptionGutter()+2*widget.DialogInset)
	}
	return width
}

func (m Editor) initBindMenu(addresses []app.BindAddressOption) {
	if len(addresses) == 0 {
		return
	}
	menu := &m.Panel.Access.BindMenu
	menu.items = []widget.MenuItem{{ID: "*", Label: m.Locale.T("access.allInterfaces")}}
	for _, addr := range addresses {
		menu.items = append(menu.items, widget.MenuItem{ID: addr.Address, Label: addr.Address + "  " + addr.Interface})
	}
}

func (p *Model) openBindMenu() {
	menu := &p.Access.BindMenu
	value, _ := mihomo.NormalizeBindAddress(p.Field(BindAddressID).Value())
	menu.Open, menu.Selected, menu.offset = len(menu.items) != 0, -1, 0
	for i := range menu.items {
		menu.items[i].Checked = menu.items[i].ID == value
		if menu.items[i].Checked {
			menu.Selected = i
		}
	}
	p.Focus, p.Reveal = BindAddressID, true
}

func (p *Model) pickBindAddress(address string) {
	p.Field(BindAddressID).SetValue(address)
	p.Access.BindMenu.Dismiss()
	p.Focus, p.Reveal, p.Problem = BindAddressID, true, ""
}

func (p *Model) activateBindControl(id string) bool {
	menu := &p.Access.BindMenu
	switch {
	case id == BindMenuID && menu.Open:
		menu.Dismiss()
		p.Focus = BindAddressID
	case id == BindMenuID || id == BindAddressID:
		p.openBindMenu()
	case id == BindAllID:
		p.pickBindAddress("*")
	case strings.HasPrefix(id, BindOptionPrefix):
		p.pickBindAddress(strings.TrimPrefix(id, BindOptionPrefix))
	default:
		return false
	}
	return true
}

func (p *Model) BindKey(key string) bool {
	menu := &p.Access.BindMenu
	if !p.Access.AllowLAN || p.Focus != BindAddressID || len(menu.items) == 0 {
		return false
	}
	switch key {
	case "down", "up":
		if !menu.Open {
			p.openBindMenu()
		} else if key == "down" {
			menu.move(1)
		} else {
			menu.move(-1)
		}
		p.Reveal = true
	case "home", "end":
		if !menu.Open {
			return false
		}
		menu.Selected = 0
		if key == "end" {
			menu.Selected = len(menu.items) - 1
		}
		p.Reveal = true
	case "enter", "esc":
		if !menu.Open {
			return false
		}
		if key == "enter" && menu.Selected >= 0 {
			p.pickBindAddress(menu.items[menu.Selected].ID)
		} else {
			menu.Dismiss()
		}
	default:
		menu.Dismiss()
		return false // Typing and normal focus navigation stay with the editor.
	}
	return true
}

func (m Editor) drawBindChoices(d *modal.Document) {
	p := m.Panel
	menu := &p.Access.BindMenu
	if len(menu.items) == 0 {
		d.Blank()
		d.Control(BindAllID, m.Locale.T("access.allInterfaces"), p.Focus, widget.ButtonModalSecondary)
		return
	}
	if !menu.Open {
		return
	}
	labels := make([][]string, len(menu.items))
	total := 0
	for i, item := range menu.items {
		labels[i] = strings.Split(ansi.Wrap(item.Text(), d.Width-m.Rows.Icons.SelectOptionGutter(), ":"), "\n")
		total += len(labels[i])
	}
	room := max(2, min(5, m.Height-14))
	fullFrame := total <= room
	if !fullFrame {
		room += 2
	}
	end, rows := menu.fitBindChoices(labels, room)
	top := len(d.Lines)
	frame := theme.Border
	if fullFrame {
		d.Lines = append(d.Lines, widget.MenuEdge(d.Width, true, false, frame))
	}
	edge := theme.Render("│", frame, theme.Raised, false)
	firstRow := len(d.Lines)
	rail := widget.SelectScrollbar(rows, menu.offset, end-menu.offset, len(menu.items))
	for i := menu.offset; i < end; i++ {
		item := menu.items[i]
		id := BindOptionPrefix + item.ID
		d.Targets = append(d.Targets, layout.Region{ID: id, X: 1, Y: len(d.Lines), W: d.Width - 2, H: len(labels[i])})
		for line, label := range labels[i] {
			item.Label = label
			row := m.Rows.Icons.SelectOptionRow(item, d.Width-2, i == menu.Selected, m.Rows.Hover == id, line)
			right := edge
			if len(rail) > 0 {
				right = rail[len(d.Lines)-firstRow]
			}
			d.Lines = append(d.Lines, edge+row+right)
		}
		if i == menu.Selected {
			d.FocusedRowEnd = len(d.Lines)
		}
	}
	if fullFrame {
		d.Lines = append(d.Lines, widget.MenuEdge(d.Width, false, false, frame))
	}
	d.OptionList = layout.Region{Y: top, W: d.Width, H: len(d.Lines) - top}
}

// Scroll by whole options, counting wrapped lines against the available height.
func (menu *bindMenuState) fitBindChoices(labels [][]string, height int) (end, used int) {
	first := max(0, min(menu.offset, menu.Selected))
	end = first
	for end < len(labels) {
		if end > first && used+len(labels[end]) > height {
			if end > menu.Selected {
				break
			}
			used -= len(labels[first])
			first++
			continue
		}
		used += len(labels[end])
		end++
	}
	for first > 0 && used+len(labels[first-1]) <= height {
		first--
		used += len(labels[first])
	}
	menu.offset = first
	return end, used
}
