package overview

import (
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func (m View) WebsiteHelp() string {
	if d := m.websiteDrag; d.active() {
		if d.neighbor.URL != "" && d.neighbor != d.source {
			key := "dashboard.website.dropBefore"
			if d.after {
				key = "dashboard.website.dropAfter"
			}
			return m.Locale.T(key, layout.Clean(d.neighbor.Name))
		}
		return m.Locale.T("dashboard.website.dragging")
	}
	for _, id := range []string{m.Hover, m.Focus} {
		switch id {
		case "website.add", "website.viewAll":
			return m.Locale.T("navigation.controls.activate", m.Locale.T("dashboard."+id))
		case "website.all":
			if m.WebsiteTestsAvailable() && m.websiteTests.canTestAll(m.websites) {
				return m.Locale.T("navigation.default")
			}
			return m.Locale.T("navigation.controls.browse")
		}
		if i := m.WebsiteIndex(id); i >= 0 {
			site := m.websites[i]
			if id == WebsiteDragID(site) {
				if len(m.websites) > 1 {
					return m.Locale.T("dashboard.website.dragName") + " · " + m.Locale.T("dashboard.website.contextMenu")
				}
				return m.Locale.T("dashboard.website.contextMenu")
			}
			menu := m.Locale.T("dashboard.website.menuKey")
			if !m.WebsiteProxyAvailable() {
				return m.Locale.T("navigation.controls.activate", m.Locale.T("navigation.controls.menu"))
			}
			if m.WebsiteTestsAvailable() && !m.websiteTests.rows[site.URL].pending() {
				action := "Enter " + m.Locale.T("dashboard.website.testSite", layout.Clean(site.Name))
				if id == m.Hover {
					action = m.Locale.T("dashboard.website.clickTest", layout.Clean(site.Name))
				}
				return action + " · " + menu
			}
			return menu
		}
	}
	return ""
}
