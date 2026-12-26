package proxies

import (
	"context"
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Frame holds the shell inputs for one page render or interaction. Model owns
// the directory, search, sort and latency state across frames.
type Frame struct {
	Icons        widget.Icons
	Shape        widget.Shape
	PointerFocus widget.PointerFocus
	*Model
	Context                                              context.Context
	Snapshot                                             app.Snapshot
	Locale                                               i18n.Localizer
	DelayBackend                                         DelayBackend
	CoreEmpty                                            widget.EmptyStateOptions
	Visible                                              []layout.Region
	CoreState                                            string
	Page                                                 string
	Focus, Hover                                         string
	Theme                                                string
	Spinner                                              string
	OpenSelect                                           string
	Width, Height                                        int
	WideWidth                                            int
	BodyWidth                                            int
	BodyTop                                              int
	BodyHeight                                           int
	Scroll                                               int
	SnapshotReady, SnapshotStale, CoreIdle, HasCoreEmpty bool
	Busy, Quitting, Dim, Plain, Monochrome               bool
	SidebarOpen, MenuOpen, RevealBlocked                 bool

	Bookmark        Bookmark
	BookmarkChanged bool
	Selection       Selection
	Reports         []LatencyReport
	RefreshNeeded   bool
	ScopeChanged    bool
	ObservedScope   bool
}

type Bookmark struct {
	Group, Node, Focus string
	Scroll             int
}

type Selection struct {
	Group controller.Group
	Node  string
}

type LatencyReport struct {
	Group                     string
	Total, Failures, Timeouts int
	Err                       error
}

func (m *Frame) tr(key string, args ...any) string { return m.Locale.T(key, args...) }

func (m *Frame) localizeError(err error) string { return layout.Clean(m.Locale.Error(err)) }

func (m *Frame) actionHelp(label string) string { return m.tr("navigation.controls.activate", label) }

func (m *Frame) buttonOptions(id, surface string) widget.ButtonOptions {
	return widget.ButtonOptions{Kind: widget.ButtonSecondary, Surface: surface, Focused: m.PointerFocus.Keyboard(m.Focus) == id,
		Hovered: m.Hover == id, Plain: m.Plain, Dim: m.Dim}
}

func (m *Frame) empty(width, height int, state widget.EmptyStateOptions) layout.Block {
	state.Disabled = state.Disabled || m.Quitting
	options := m.buttonOptions(state.ActionID, state.Surface)
	options.Disabled = m.Busy
	return widget.EmptyState(width, height, state, options)
}

func (m *Frame) ShowRange() bool {
	return m.Page == "proxies" && m.Ready() && !m.Direct() && m.HasExpandedGroups()
}

func (m *Frame) availableHeight(toolbarRows int) int {
	height := max(0, m.BodyHeight-toolbarRows)
	if m.ShowRange() && height > 1 {
		height--
	}
	return height
}

func (m *Frame) viewport() (height, top int) {
	rows := m.FixedRows()
	return m.availableHeight(rows), m.BodyTop + rows
}

func (m *Frame) remember() {
	if m.Model.SearchReturn != nil {
		return
	}
	state := m.Bookmark
	state.Scroll = m.Scroll
	if m.Focus != "menu" && !strings.HasPrefix(m.Focus, "nav.") && !strings.HasPrefix(m.Focus, "notification.") {
		state.Focus = m.Focus
		state.Group, state.Node = "", ""
		if !m.Direct() {
			identity := m.FocusIdentity()
			state.Group, state.Node = identity.Group, identity.Node
		}
	}
	m.Bookmark, m.BookmarkChanged = state, true
}

func (m *Frame) revealFocus() {
	if m.RevealBlocked {
		return
	}
	if hit, ok := m.FocusTarget(); ok {
		m.Reveal(hit)
	}
}

func (m *Frame) Reveal(hit layout.Region) {
	if GroupActionPrefix(hit.ID) != "" {
		hit = hit.Anchor()
	}
	height, _ := m.viewport()
	height = max(1, height)
	inset := 0
	if m.Scroll > 0 && (!m.Narrow() || m.compactMemberHeader(m.BodyWidth)) {
		// In compact mode only the title sticks, so its second-row actions
		// need the same clearance as nodes. Wide headers pin their actions.
		if m.Narrow() || strings.HasPrefix(CardFocus(hit.ID), "node.") {
			inset = min(1, max(0, height-hit.H))
		} else if hit.Y < m.Scroll {
			body := m.LayoutBody(m.BodyWidth)
			start := min(m.Scroll, max(0, body.Total-height))
			for _, action := range body.PinnedHeader(start, height).Targets {
				if action.ID == hit.ID && action.H == hit.H {
					return
				}
			}
		}
	}
	m.Scroll = layout.RevealScroll(m.Scroll, height, inset, hit)
}
