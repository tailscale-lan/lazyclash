package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type websiteEditorState struct {
	address, name textinput.Model
	original      prefs.Website
	err, invalid  string
	canceled      bool
}

type websiteListSavedMsg struct {
	id    uint64
	sites []prefs.Website
	err   error
}

func (m *Model) beginWebsiteEdit(original prefs.Website) tea.Cmd {
	e := websiteEditorState{original: original, address: textinput.New(), name: textinput.New()}
	e.address.Placeholder = "example.com"
	e.address.SetValue(original.URL)
	e.name.SetValue(original.Name)
	m.websiteEditor, m.form, m.hover = e, "website-editor", ""
	return m.focusWebsiteEditor("websiteEditor.address")
}

func (m *Model) closeWebsiteEditor(index int) {
	m.websiteEditor, m.form, m.hover = websiteEditorState{}, "", ""
	if m.websiteList != nil {
		m.form = "website-list"
	}
	m.focusWebsiteAt(index)
}

func (e *websiteEditorState) draft() prefs.Website {
	return prefs.Website{Name: strings.TrimSpace(e.name.Value()), URL: strings.TrimSpace(e.address.Value())}
}

func (m *Model) websiteEditorInput() *textinput.Model {
	if m.form == "website-editor" {
		switch m.focus {
		case "websiteEditor.address":
			return &m.websiteEditor.address
		case "websiteEditor.name":
			return &m.websiteEditor.name
		}
	}
	return nil
}

func (m *Model) focusWebsiteEditor(id string) tea.Cmd {
	if field := m.websiteEditorInput(); field != nil {
		field.Blur()
	}
	m.focus = id
	if field := m.websiteEditorInput(); field != nil {
		return field.Focus()
	}
	return nil
}

func (m *Model) updateWebsiteEditorInput(msg tea.Msg) tea.Cmd {
	input := m.websiteEditorInput()
	if m.busy || m.quitting || input == nil {
		return nil
	}
	before := input.Value()
	var cmd tea.Cmd
	*input, cmd = input.Update(msg)
	if before != input.Value() {
		m.websiteEditor.err, m.websiteEditor.invalid, m.websiteEditor.canceled = "", "", false
	}
	return cmd
}

func (m *Model) websiteEditorKey(key tea.KeyPressMsg) tea.Cmd {
	if m.busy || m.quitting {
		if !m.quitting && key.String() == "esc" && m.job == "website-editor" && m.opCtx.Err() == nil {
			m.cancelTask(false)
		}
		return nil
	}
	if key.String() == "esc" {
		return m.websiteEditorAction("websiteEditor.cancel")
	}
	if len(m.targets) == 0 {
		return nil
	}
	switch key.String() {
	case "tab", "shift+tab":
		controls := []string{"websiteEditor.address", "websiteEditor.name", "websiteEditor.cancel", "websiteEditor.save"}
		return m.focusWebsiteEditor(widget.NextFocus(controls, m.focus, key.String() == "shift+tab"))
	case "enter":
		if m.focus == "websiteEditor.address" {
			if strings.TrimSpace(m.websiteEditor.address.Value()) == "" {
				m.websiteEditor.err, m.websiteEditor.invalid = m.tr("websiteEditor.required"), "websiteEditor.address"
				return nil
			}
			return m.focusWebsiteEditor("websiteEditor.name")
		}
		if m.focus == "websiteEditor.name" {
			return m.websiteEditorAction("websiteEditor.save")
		}
		return m.websiteEditorAction(m.focus)
	}
	return m.updateWebsiteEditorInput(key)
}

func (m *Model) websiteEditorAction(id string) tea.Cmd {
	if m.form != "website-editor" || m.busy || m.quitting {
		return nil
	}
	if field, ok := strings.CutSuffix(id, ".clear"); ok {
		cmd := m.focusWebsiteEditor(field)
		if input := m.websiteEditorInput(); input != nil {
			input.Reset()
			m.websiteEditor.err, m.websiteEditor.invalid, m.websiteEditor.canceled = "", "", false
		}
		return cmd
	}
	e := &m.websiteEditor
	switch id {
	case "websiteEditor.address", "websiteEditor.name":
		return m.focusWebsiteEditor(id)
	case "websiteEditor.cancel":
		m.closeWebsiteEditor(slices.Index(m.overview.Sites(), e.original))
		return nil
	case "websiteEditor.save":
		original := e.original
		site := e.draft()
		if site.URL == "" {
			e.err, e.invalid = m.tr("websiteEditor.required"), "websiteEditor.address"
			return m.focusWebsiteEditor("websiteEditor.address")
		}
		ctx := m.newJob("website-editor")
		list, request := m.websites, m.id
		e.err, e.invalid, e.canceled = "", "", false
		return func() tea.Msg {
			var sites []prefs.Website
			var err error
			if original.URL != "" {
				sites, err = list.Update(ctx, original, site)
			} else {
				sites, err = list.Add(ctx, site)
			}
			return websiteListSavedMsg{id: request, sites: sites, err: err}
		}
	}
	return nil
}

func (m *Model) acceptWebsiteList(msg websiteListSavedMsg) tea.Cmd {
	if m.id != msg.id || m.job != "website-editor" {
		return nil
	}
	m.abortLookup()
	switch {
	case msg.err == nil || msg.sites != nil:
		e := &m.websiteEditor
		index := slices.Index(m.overview.Sites(), e.original)
		if msg.err == nil {
			// Editing a canonical address or moving the site in another session
			// can change both its identity and position while the form is open.
			if saved, err := e.draft().Normalized(); err == nil {
				index = slices.Index(msg.sites, saved)
			}
		} else if current := slices.IndexFunc(msg.sites, func(s prefs.Website) bool { return s.URL == e.original.URL }); current >= 0 {
			index = current
		}
		m.overview.SetSites(msg.sites)
		m.closeWebsiteEditor(index)
		if msg.err != nil {
			m.prepareNotification("website-editor", m.tr("dashboard.website.title"))
			m.message, m.notification.warning = m.localizeError(msg.err), true
		}
	case errors.Is(msg.err, context.Canceled):
		m.websiteEditor.canceled = true
	default:
		m.websiteEditor.err = m.localizeError(msg.err)
		if issue, ok := errors.AsType[*diag.Error](msg.err); ok {
			switch issue.Code {
			case "diagnostic.website.url":
				m.websiteEditor.invalid = "websiteEditor.address"
			case "diagnostic.website.name":
				m.websiteEditor.invalid = "websiteEditor.name"
			}
		}
		if m.websiteEditor.invalid != "" && !m.quitting {
			return m.focusWebsiteEditor(m.websiteEditor.invalid)
		}
	}
	if m.quitting && !m.keyHints.pending {
		return tea.Quit
	}
	return nil
}
