package overview

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type websiteDrag struct {
	source, neighbor prefs.Website
	after            bool
	direction        string
}

func (d websiteDrag) active() bool { return d.source.URL != "" }

func (m *Model) WebsiteIndex(id string) int {
	for _, prefix := range []string{WebsiteDragPrefix, websiteDropPrefix, "website.site."} {
		if url, ok := strings.CutPrefix(id, prefix); ok {
			return slices.IndexFunc(m.websites, func(site prefs.Website) bool { return site.URL == url })
		}
	}
	return -1
}

type DragUpdate struct {
	Handled, Release, After bool
	Focus, Hover            string
	From, To                prefs.Website
}

func (m *Model) Dragging() bool { return m.websiteDrag.active() }

func (m *Model) CancelDrag() { m.websiteDrag = websiteDrag{} }

func (m *Model) ClearDrop() {
	m.websiteDrag.neighbor, m.websiteDrag.direction = prefs.Website{}, ""
}

func (m *Model) DragMouse(event tea.MouseMsg, hit string, columns int, available bool) DragUpdate {
	d := &m.websiteDrag
	p := event.Mouse()
	_, press := event.(tea.MouseClickMsg)
	if press || p.Button != tea.MouseLeft {
		// A new press or a free-moving pointer recovers a lost release.
		m.CancelDrag()
	}
	if p.Button != tea.MouseLeft || !press && !d.active() {
		return DragUpdate{}
	}
	if !available {
		m.CancelDrag()
		return DragUpdate{}
	}
	index := m.WebsiteIndex(hit)
	_, release := event.(tea.MouseReleaseMsg)
	result := DragUpdate{Handled: true, Release: release, Hover: hit}
	if press {
		if strings.HasPrefix(hit, websiteDropPrefix) {
			return result
		}
		if !strings.HasPrefix(hit, WebsiteDragPrefix) || index < 0 {
			return DragUpdate{}
		}
		site := m.websites[index]
		result.Focus = WebsiteActionID(site)
		if len(m.websites) > 1 {
			d.source, d.neighbor = site, site
		}
		return result
	}
	if release {
		defer m.CancelDrag()
	}
	m.ClearDrop()
	d.after = false
	if index < 0 {
		return result
	}
	d.neighbor = m.websites[index]
	from := slices.Index(m.websites, d.source)
	if from < 0 {
		m.CancelDrag()
		return result
	}
	d.after = index > from
	d.direction = widget.GridDragDirection(from, index, columns)
	if release && index != from {
		result.From, result.To, result.After = d.source, d.neighbor, d.after
		result.Hover = ""
	}
	return result
}
