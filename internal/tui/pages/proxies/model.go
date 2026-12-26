package proxies

import (
	"charm.land/bubbles/v2/textinput"

	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const LocatePrefix = "proxies.locate."

// The adaptive grouped list uses the shell's scrolling and hit regions rather
// than a second viewport.
type Model struct {
	Search                    textinput.Model
	Editing                   bool
	SearchReturn              *SearchReturn
	SearchCollapsed           map[string]bool
	Expanded                  map[string]bool
	RootOpenScroll            map[string]ScrollPosition
	ActiveGroup               string
	Sorts                     map[string]string
	Order                     map[string][]string
	History                   []Location
	DirectReturn              *DirectReturn
	DirectoryReturn           *Bookmark
	Source                    string
	Mode                      string
	Latency                   Latency
	PendingGroup, PendingNode string
}

type Location struct {
	Group, Focus   string
	RuleLinkReturn bool
	Expanded       map[string]bool
	RootOpenScroll map[string]ScrollPosition
	Identity       Bookmark
	ScrollPosition
	Search          *SearchReturn
	SearchValue     string
	SearchCollapsed map[string]bool
}
type ScrollPosition struct {
	Scroll, FocusRow, TargetHeight, ViewportHeight int
}

type DirectReturn struct {
	Location    Location
	Mode, Scope string
}

func New() Model {
	search := widget.NewSearchInput("", 512, theme.InputBackground)
	return Model{Search: search, Expanded: make(map[string]bool), Sorts: make(map[string]string), Order: make(map[string][]string)}
}

func (m *Model) BlurSearch() {
	m.Editing = false
	m.Search.Blur()
}

func (m *Model) InvalidateDirectory(obsolete bool) {
	m.Latency.Directory = nil
	m.Latency.Obsolete = obsolete
}
