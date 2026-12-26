package profiles

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type Model struct {
	URL              textinput.Model
	Drag             Drag
	URLError         string
	URLErrorValue    string
	PasteDeadline    time.Time
	PasteUnavailable bool
	Editing          bool
	Importing        bool
}

func New(locales ...i18n.Localizer) Model {
	var locale i18n.Localizer
	if len(locales) > 0 {
		locale = locales[0]
	}
	input := widget.NewSearchInput(locale.T("profiles.url_placeholder"), 8192, theme.InputBackground)
	return Model{URL: input}
}

func (p *Model) Source() string {
	return strings.TrimSpace(p.URL.Value())
}

type View struct {
	Icons widget.Icons
	*Model
	Snapshot                                                                  app.Snapshot
	Locale                                                                    i18n.Localizer
	Focus, Hover, Spinner                                                     string
	Height, ViewportHeight, BodyWidth                                         int
	Ready, NeedsCore, Busy, Quitting, Plain, Dim, DragAvailable, ImportActive bool
	Initial                                                                   widget.EmptyStateOptions
	Checking                                                                  func(string) bool
}

const InputMaxWidth = 72

func (m View) empty(width, height int, state widget.EmptyStateOptions) layout.Block {
	state.Disabled = state.Disabled || m.Quitting
	opts := widget.ButtonOptions{Kind: widget.ButtonSecondary, Surface: state.Surface,
		Focused: m.Focus == state.ActionID, Hovered: m.Hover == state.ActionID, Plain: m.Plain, Dim: m.Dim, Disabled: m.Busy}
	return widget.EmptyState(width, height, state, opts)
}
