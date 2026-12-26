package network

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const AuthAddID = "ports.auth.add"

const AuthBypassID = "ports.auth.bypassSection"

const SkipAuthPrefixesID = "ports.skipAuthPrefixes"

type authDraft struct {
	Current app.ProxyAuthSettings
	Rows    []authRow
}

type authRow struct {
	original, savedPassword string
	username, password      textinput.Model
}

func (r *authRow) empty() bool {
	return r.original == "" && r.username.Value() == "" && r.password.Value() == ""
}

func (r *authRow) credentials() app.ProxyAuthUser {
	return app.ProxyAuthUser{Username: r.username.Value(), Password: r.password.Value()}
}

func (draft *authDraft) hasValidAccount() bool {
	counts := make(map[string]int, len(draft.Rows))
	for i := range draft.Rows {
		counts[draft.Rows[i].username.Value()]++
	}
	for i := range draft.Rows {
		user := draft.Rows[i].credentials()
		if counts[user.Username] == 1 && user.Validate() == nil {
			return true
		}
	}
	return false
}

func AuthRowID(control string, index int) string {
	return "ports.auth." + control + "." + strconv.Itoa(index)
}

func (draft *authDraft) target(id string) (string, int) {
	tail, ok := strings.CutPrefix(id, "ports.auth.")
	if !ok {
		return "", -1
	}
	control, index, _ := strings.Cut(tail, ".")
	i, err := strconv.Atoi(index)
	if err != nil || i < 0 || i >= len(draft.Rows) {
		return "", -1
	}
	return control, i
}

func (draft *authDraft) field(id string) *textinput.Model {
	control, i := draft.target(id)
	switch control {
	case "username":
		return &draft.Rows[i].username
	case "password":
		return &draft.Rows[i].password
	}
	return nil
}

func (draft *authDraft) firstField() string {
	if len(draft.Rows) > 0 {
		return AuthRowID("username", 0)
	}
	return AuthAddID
}

func (m *Model) appendProxyAuthRow(original, password string) {
	row := authRow{original: original, savedPassword: password, username: textinput.New(), password: textinput.New()}
	row.username.SetValue(layout.Clean(original))
	row.password.SetValue(password)
	draft := &m.Access.Auth
	draft.Rows = append(draft.Rows, row)
}

func (m *Model) InitAuth(saved app.ProxyAuthSettings, passwords map[string]string) {
	draft := &m.Access.Auth
	*draft = authDraft{Current: saved}
	m.Access.Sections = make(map[string]bool)
	m.Access.Areas = map[string]*textarea.Model{SkipAuthPrefixesID: widget.NewTextarea(saved.SkipAuthPrefixes, "192.168.1.0/24", 3)}
	for _, name := range saved.Usernames {
		m.appendProxyAuthRow(name, passwords[name])
	}
	if len(saved.Usernames) == 0 {
		m.appendProxyAuthRow("", "")
	}
	m.Focus = draft.firstField()
}

func (p *Model) activateAuth(id string) bool {
	draft := &p.Access.Auth
	if id == AuthBypassID {
		p.Access.Sections[id] = !p.Access.Sections[id]
		p.Focus, p.Reveal = id, true
		return true
	}
	if id == AuthAddID {
		p.appendProxyAuthRow("", "")
		p.Focus = AuthRowID("username", len(draft.Rows)-1)
	} else if control, i := draft.target(id); control == "remove" {
		draft.Rows = slices.Delete(draft.Rows, i, i+1)
		p.Focus = AuthAddID
		if i < len(draft.Rows) {
			p.Focus = AuthRowID("username", i)
		}
	} else {
		return false
	}
	p.Reveal, p.Problem, p.Plan = true, "", app.RuntimeSettingsPlan{}
	return true
}

func (m Editor) proxyAuthEdit(d *modal.Document) {
	p := m.Panel
	d.Line(theme.Render(m.Locale.T("access.authHint"), theme.Muted, theme.ModalBackground, false))
	d.Blank()
	if len(p.Access.Auth.Rows) == 0 {
		d.Line(m.Locale.T("access.authEmpty"))
		d.Blank()
	}
	for i := range p.Access.Auth.Rows {
		m.proxyAuthAccount(d, i)
		row := &p.Access.Auth.Rows[i]
		if row.original != "" && (row.username.Value() != row.original || row.password.Value() != row.savedPassword) {
			d.Line(theme.Render(m.Locale.T("ports.updateCredentials"), theme.Muted, theme.ModalBackground, false))
		} else {
			d.Blank()
		}
	}
	d.Control(AuthAddID, "+ "+m.Locale.T("access.authAdd"), p.Focus, widget.ButtonModalSecondary)
	d.Blank()
	prefixes, err := m.Panel.AuthPrefixes()
	reviewable := err == nil && m.Panel.AuthChanged(prefixes)
	d.Disabled = func(id string) bool { return id == "ports.save" && !reviewable }
	summary := m.Locale.T("access.authNoBypass")
	if err != nil {
		summary = m.Locale.T("access.authInvalidPrefixes")
	} else if prefixes != "" {
		count := strings.Count(prefixes, "\n") + 1
		summary = m.Locale.T("access.authOnePrefix")
		if count > 1 {
			summary = m.Locale.T("access.authPrefixCount", count)
		}
	}
	expanded := p.Access.Sections[AuthBypassID]
	m.Rows.Disclosure(d, AuthBypassID, m.Locale.T("access.authBypass"), summary, expanded, m.Panel.Focus)
	if expanded {
		d.Line(theme.Render("skip-auth-prefixes", theme.Muted, theme.ModalBackground, false))
		if p.Textarea(SkipAuthPrefixesID) == nil {
			d.Line(theme.Render(m.Locale.T("access.authBypassReadOnly"), theme.Muted, theme.ModalBackground, false))
			if prefixes != "" {
				d.Line(theme.Render(prefixes, theme.Muted, theme.ModalBackground, false))
			}
			return
		}
		d.Line(m.Locale.T("access.authBypassHint"))
		m.Textarea(d, SkipAuthPrefixesID, err != nil)
		if err != nil {
			d.Line(theme.Render(layout.Clean(m.Locale.Error(err)), theme.Error, theme.ModalBackground, false))
		}
	}
}

func (m *Model) AuthPrefixes() (string, error) {
	if area := m.Textarea(SkipAuthPrefixesID); area != nil {
		return mihomo.NormalizePrefixes(area.Value())
	}
	return m.Access.Auth.Current.SkipAuthPrefixes, nil
}

func (m *Model) AuthChanged(prefixes string) bool {
	draft := &m.Access.Auth
	if prefixes != draft.Current.SkipAuthPrefixes {
		return true
	}
	count := 0
	for _, row := range draft.Rows {
		if row.empty() {
			continue
		}
		if row.original == "" || row.username.Value() != row.original || row.password.Value() != row.savedPassword {
			return true
		}
		count++
	}
	return count != len(draft.Current.Usernames)
}

func (m Editor) proxyAuthAccount(d *modal.Document, i int) {
	const gap = 2
	copyButton := m.accessCopyButton(AuthRowID("copy", i))
	removeButton := m.TextAction(AuthRowID("remove", i), m.Locale.T("access.authRemove"), theme.ButtonDangerForeground, !m.Busy)
	actions := widget.Join(1, copyButton, removeButton)
	actionWidth := ansi.StringWidth(actions.Lines[0])
	fieldsWidth := d.Width - actionWidth - 2*gap
	nameWidth, passwordWidth := d.Width, d.Width
	columns := fieldsWidth >= 36
	if columns {
		nameWidth = max(14, fieldsWidth/3)
		passwordWidth = fieldsWidth - nameWidth
	}
	name := m.accessFieldBlock(AuthRowID("username", i), m.Locale.T("access.authUsername"), nameWidth)
	password := m.accessFieldBlock(AuthRowID("password", i), m.Locale.T("access.authPassword"), passwordWidth)
	if columns {
		var aligned layout.Block
		aligned.Blank()
		aligned.Blank()
		aligned.Append(actions)
		AppendAccessFields(d, gap, name, password, aligned)
	} else {
		AppendAccessFields(d, 0, name)
		AppendAccessFields(d, 0, password)
		if actionWidth <= d.Width {
			AppendAccessFields(d, 0, actions)
		} else {
			AppendAccessFields(d, 0, copyButton)
			AppendAccessFields(d, 0, removeButton)
		}
	}
}

func (m Editor) AuthUsers() ([]app.ProxyAuthUser, bool) {
	p := m.Panel
	var users []app.ProxyAuthUser
	seen := make(map[string]bool)
	for i := range p.Access.Auth.Rows {
		row := &p.Access.Auth.Rows[i]
		row.username.Err, row.password.Err = nil, nil
		if row.empty() {
			continue
		}
		user := row.credentials()
		err := user.Validate()
		field, message := "username", ""
		switch {
		case strings.TrimSpace(user.Username) == "":
			message = m.Locale.T("access.authUsernameRequired")
		case user.Password == "":
			field, message = "password", m.Locale.T("access.authPasswordRequired")
		case err != nil:
			message = layout.Clean(m.Locale.Error(err))
			if de, ok := errors.AsType[*diag.Error](err); ok && de.Code == "diagnostic.settings.proxyAuthPassword" {
				field = "password"
			}
		case seen[user.Username]:
			message = m.Locale.T("access.authDuplicate")
		}
		if message != "" {
			p.Focus, p.Problem, p.Reveal = AuthRowID(field, i), message, true
			p.Field(p.Focus).Err = errors.New(p.Problem)
			return nil, false
		}
		seen[user.Username] = true
		user.OriginalUsername = row.original
		if user.Password == row.savedPassword {
			user.Password = "" // Keep the original credential in the reviewed plan.
		}
		users = append(users, user)
	}
	return users, true
}

func (m Editor) proxyAuthReview(d *modal.Document) {
	draft := &m.Panel.Access.Auth
	retained := make(map[string]bool)
	for _, row := range draft.Rows {
		if row.empty() {
			continue
		}
		name := layout.Clean(row.username.Value())
		retained[row.original] = true
		if row.original == "" {
			d.ReviewRow(m.Locale.T("access.authAdded"), name)
			continue
		}
		if name != row.original {
			d.ReviewRow(m.Locale.T("access.authRenamed"), layout.Clean(row.original)+" → "+name)
		}
		if row.password.Value() != row.savedPassword {
			d.ReviewRow(m.Locale.T("access.authPasswordChanged"), name)
		}
	}
	for _, name := range draft.Current.Usernames {
		if !retained[name] {
			d.ReviewRow(m.Locale.T("access.authRemoved"), layout.Clean(name))
		}
	}
	current := strings.Fields(draft.Current.SkipAuthPrefixes)
	next, _ := m.Panel.AuthPrefixes()
	proposed := strings.Fields(next)
	for _, change := range []struct {
		label       string
		from, other []string
	}{
		{"access.authPrefixAdded", proposed, current}, {"access.authPrefixRemoved", current, proposed},
	} {
		var diff []string
		for _, prefix := range change.from {
			if _, present := slices.BinarySearch(change.other, prefix); !present {
				diff = append(diff, prefix)
			}
		}
		if len(diff) != 0 {
			d.ReviewRow(m.Locale.T(change.label), strings.Join(diff, ", "))
		}
	}
	d.Blank()
	d.Line(theme.Render(m.Locale.T("access.authManagedHint"), theme.Muted, theme.ModalBackground, false))
}
