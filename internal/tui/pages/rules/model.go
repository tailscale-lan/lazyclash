package rules

import (
	"context"
	"fmt"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Source identifies the applied configuration and its current availability.
type Source struct {
	corestatus.ListSource
	profile, controlSocket         string
	installed, configured, running bool
	serviceUnavailable             bool
}

type Model struct {
	Source                    Source
	Snapshot                  app.RuleSnapshot
	Search                    textinput.Model
	Selected                  string
	SelectedIndex             int
	list                      *List
	compact                   compactRuleRows
	Expanded                  string
	Generation                uint64
	Active, Pending, Received bool
	Editing                   bool
	widget.MatchOptions
	Err    error
	Cancel context.CancelFunc
}

func New(locale i18n.Localizer) Model {
	return Model{Search: widget.NewSearchInput(locale.T("model.rule_search"), 512, theme.InputBackground)}
}

type ReadResult struct {
	Generation uint64
	Snapshot   app.RuleSnapshot
	Err        error
}

// SourceOf identifies the applied profile and process for request validation.
func SourceOf(s app.Snapshot) Source {
	return Source{
		ListSource: corestatus.ListSourceOf(&s), profile: s.Applied, controlSocket: s.ControlSocket,
		installed: s.Installed, configured: s.ConfigReady, running: s.Service.Active,
		serviceUnavailable: s.ServiceError != "",
	}
}
func (m *Model) Stop() {
	if m.Cancel != nil {
		m.Cancel()
		m.Cancel = nil
	}
	if m.Active || m.Pending {
		m.Generation++
	}
	m.Active, m.Pending = false, false
}

// Invalidate retires the old request and its rows while retaining the query.
func (m *Model) Invalidate() {
	m.Stop()
	m.Snapshot, m.Err, m.Received = app.RuleSnapshot{}, nil, false
	m.list, m.compact = nil, compactRuleRows{}
}

func (m *Model) Sync(ctx context.Context, source Source, read func(context.Context) (app.RuleSnapshot, error)) tea.Cmd {
	if m.Source != source {
		m.Invalidate()
		m.Source = source
	}
	if m.Active {
		return nil
	}
	m.Active = true
	return m.read(ctx, read)
}
func (m *Model) read(parent context.Context, read func(context.Context) (app.RuleSnapshot, error)) tea.Cmd {
	if m.Pending {
		return nil
	}
	m.Generation++
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	m.Cancel, m.Pending = cancel, true
	id := m.Generation
	return func() tea.Msg {
		s, err := read(ctx)
		return ReadResult{Generation: id, Snapshot: s, Err: err}
	}
}
func (m *Model) Accept(v ReadResult, source Source) (accepted, sourceChanged bool) {
	if !m.Active || !m.Pending || v.Generation != m.Generation || m.Source != source {
		return false, false
	}
	if v.Err == nil && source.Changed(v.Snapshot.State, v.Snapshot.Source) {
		m.Invalidate()
		return false, true
	}
	if m.Cancel != nil {
		m.Cancel()
		m.Cancel = nil
	}
	m.Pending, m.Received = false, true
	m.Err = v.Err
	m.list, m.compact = nil, compactRuleRows{}
	if v.Err != nil {
		m.Snapshot = app.RuleSnapshot{State: "unavailable", Error: v.Err.Error(), Diagnostic: v.Err}
	} else {
		m.Snapshot = v.Snapshot
	}
	return true, false
}
func (m *Model) ResetRead() {
	m.Stop()
	if m.Snapshot.State != "ready" {
		m.Received = false
	}
}

// Identity excludes counters, so refreshing a rule's observations keeps focus.
// Its index alone is insufficient: applying another profile can reuse indexes.
func Identity(r controller.Rule) string {
	return fmt.Sprintf("%d\x00%s\x00%s\x00%s", r.Index, r.Type, r.Payload, r.Proxy)
}

// Reconcile restores a surviving selection, or selects the closest row.
func (m *Model) Reconcile(idle bool) (id string, moved bool) {
	previous := m.SelectedIndex
	list := m.List(idle)
	if index, found := list.Position(m.Selected); found {
		m.SelectedIndex = index
	} else {
		m.Selected = ""
		if len(list.Rows) > 0 {
			m.SelectedIndex = min(m.SelectedIndex, len(list.Rows)-1)
			m.Selected = Identity(list.Rows[m.SelectedIndex])
		}
	}
	if _, found := list.Position(m.Expanded); !found {
		m.Expanded = ""
	}
	if m.Selected != "" {
		id = ID(list.Rows[m.SelectedIndex])
	}
	return id, previous != m.SelectedIndex
}

func (m *Model) SelectedID(idle bool) string {
	list := m.List(idle)
	if index, found := list.Position(m.Selected); found {
		return ID(list.Rows[index])
	}
	return ""
}

func (m *Model) Select(id string, idle bool) (controller.Rule, bool) {
	list := m.List(idle)
	if index, found := list.Positions[id]; found {
		m.Blur()
		return m.setSelection(list, index), true
	}
	return controller.Rule{}, false
}

func (m *Model) setSelection(list *List, index int) controller.Rule {
	rule := list.Rows[index]
	m.SelectedIndex, m.Selected = index, Identity(rule)
	return rule
}

func (m *Model) Blur() {
	m.Editing = false
	m.Search.Blur()
}

func (m *Model) FocusSearch() tea.Cmd {
	m.Editing = true
	return m.Search.Focus()
}

func (m *Model) UpdateInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	m.Search, cmd = m.Search.Update(msg)
	return cmd
}
