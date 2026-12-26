package proxies

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
)

func directorySource(snapshot *app.Snapshot) (source, scope string) {
	process := snapshot.Service
	scope = fmt.Sprintf("%s\x00%s\x00%d\x00%d\x00%s", snapshot.Source.Installation, snapshot.Applied, process.PID, process.StartTimestampMonotonic, snapshot.RunningVersion)
	return snapshot.Generation + "\x00" + scope, scope
}

// Remember the list before the error page takes its focus and clamps its scroll.
// Only a full directory read can resolve the remembered names again.
func (m *Frame) ObserveDirectory(snapshot *app.Snapshot) *Bookmark {
	if snapshot.Installed && snapshot.Service.Active && snapshot.ServiceError == "" && snapshot.APIError != "" && snapshot.Proxies == nil {
		if m.Ready() {
			view := m.Bookmark
			if m.Page == "proxies" && (IsGroupFocus(m.Focus) || m.Focus == "proxies.search") {
				view = m.FocusIdentity()
				view.Focus, view.Scroll = m.Focus, m.Scroll
			}
			m.Model.DirectoryReturn = &view
		}
		return nil
	}
	view := m.Model.DirectoryReturn
	m.Model.DirectoryReturn = nil
	if view != nil && snapshot.Service.Active && snapshot.APIError == "" && snapshot.ServiceError == "" && snapshot.Mode.Actual == m.Model.Mode {
		if source, _ := directorySource(snapshot); source == m.Model.Source {
			return view
		}
	}
	return nil
}

func (m *Frame) Sync() tea.Cmd {
	if m.Model.Editing && (m.Page != "proxies" || m.Focus != "proxies.search" || m.Direct() || !m.Ready()) {
		m.Model.Editing = false
		m.Model.Search.Blur()
	}
	if m.Model.DirectoryReturn != nil {
		if m.Snapshot.Installed && m.Snapshot.Service.Active {
			m.StopTests()
			return nil
		}
		m.Model.DirectoryReturn = nil
	}
	source, scope := directorySource(&m.Snapshot)
	modeChanged := m.Snapshot.Mode.Actual != m.Model.Mode
	sourceChanged := source != m.Model.Source
	_, previousScope, _ := strings.Cut(m.Model.Source, "\x00")
	sameScope := m.Model.Source != "" && scope == previousScope
	m.ScopeChanged = !sameScope
	m.ObservedScope = true
	var searchReturn *SearchReturn
	if modeChanged || sourceChanged && m.Model.Source != "" {
		searchReturn = m.CloseSearches()
	}
	preserve := false
	var restore *DirectReturn
	if modeChanged {
		m.StopTests()
		// SetMode writes a new generation. Keep browsing only for a Direct
		// round trip within the same profile and running core.
		switch {
		case m.Direct() && m.Model.Mode != "" && sameScope:
			location := m.Location()
			if searchReturn != nil && !strings.HasPrefix(m.Focus, "nav.") && m.Focus != "menu" {
				location = searchReturn.Location
			} else if m.Page != "proxies" || strings.HasPrefix(m.Focus, "nav.") || m.Focus == "menu" {
				state := m.Bookmark
				location.Focus, location.Scroll, location.Identity = state.Focus, state.Scroll, state
			}
			m.Model.DirectReturn = &DirectReturn{Location: location, Mode: m.Model.Mode, Scope: scope}
			preserve = true
		case m.Model.Mode == "direct" && m.Model.DirectReturn != nil &&
			m.Snapshot.Mode.Actual == m.Model.DirectReturn.Mode && scope == m.Model.DirectReturn.Scope && sameScope:
			restore, preserve = m.Model.DirectReturn, true
			m.Model.DirectReturn = nil
		}
		m.Model.Mode = m.Snapshot.Mode.Actual
		if m.Page == "proxies" && !strings.HasPrefix(m.Focus, "nav.") {
			m.Focus, m.Scroll = "content", 0
		}
	}
	if !preserve && (modeChanged || sourceChanged && m.Model.Source != "") {
		m.Model.DirectReturn = nil
		m.Model.History = nil
		m.Model.ActiveGroup = ""
		m.Model.Expanded = make(map[string]bool)
		m.Model.RootOpenScroll = nil
		m.Model.Sorts = make(map[string]string)
		m.Model.Order = make(map[string][]string)
	}
	m.syncDelaySettings()
	if m.Page != "proxies" || m.Direct() || m.Quitting || !m.Ready() {
		m.StopTests()
	}
	if sourceChanged {
		m.StopTests()
		m.Model.Latency.Directory = nil
		m.Model.Latency.Samples = nil
		m.Model.Source = source
	}
	m.pruneGroups()
	if restore != nil {
		if m.Page == "proxies" && !strings.HasPrefix(m.Focus, "nav.") {
			m.restoreLocation(restore.Location)
		} else {
			state := restore.Location.Identity
			state.Focus, state.Scroll = restore.Location.Focus, restore.Location.Scroll
			m.Bookmark, m.BookmarkChanged = state, true
			if m.Page == "proxies" {
				m.Scroll = state.Scroll
			}
		}
	}
	return m.SyncDelayDirectory()
}
func (m *Frame) pruneGroups() {
	m.pruneExpansion()
	if m.Model.ActiveGroup != "" {
		if _, _, ok := m.Group(m.Model.ActiveGroup); !ok {
			if m.Page != "proxies" || m.SidebarOpen || strings.HasPrefix(m.Focus, "nav.") || len(m.Model.History) == 0 || !m.Back() {
				if m.SearchGroup() == m.Model.ActiveGroup {
					m.CloseSearch()
				}
				m.Model.ActiveGroup = ""
				m.Model.History = nil
			}
		}
	}
	for name := range m.Model.Sorts {
		if _, _, ok := m.Group(name); !ok {
			delete(m.Model.Sorts, name)
			delete(m.Model.Order, name)
		}
	}
}

func (m *Frame) pruneExpansion() {
	for name := range m.Model.Expanded {
		if _, _, ok := m.Group(name); !ok {
			delete(m.Model.Expanded, name)
		}
	}
	for name := range m.Model.RootOpenScroll {
		if _, _, ok := m.Group(name); !ok {
			delete(m.Model.RootOpenScroll, name)
		}
	}
}
