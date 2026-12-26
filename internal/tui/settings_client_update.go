package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/selfupdate"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
	"github.com/nelvko/lazyclash/internal/version"
)

const (
	clientUpdateForm = "client-release"
	clientCopyLink   = "client-release.copy"
	clientInstall    = "client-release.install"
	clientClose      = "client-release.close"
)

type clientUpdateState struct {
	check             func(context.Context, string, download.Config) selfupdate.Result
	request           context.Context
	cancel            context.CancelFunc
	latest            selfupdate.Result
	current, focus    string
	scroll, maxScroll int
	copyRequested     bool
	cfg               download.Config
	install           func(context.Context, selfupdate.Result, download.Config, func(download.Progress)) error
	title, detail     string
	upgraded          bool
}

type clientUpdateResult struct {
	request context.Context
	result  selfupdate.Result
	current string
}

func (m *Model) beginClientUpdate() tea.Cmd {
	s := &m.clientUpdate
	if m.about == nil || m.busy || m.quitting || m.feedbackDialogOpen() || s.request != nil {
		return nil
	}
	if s.upgraded {
		m.about.SetUpdateStatus(m.tr("client_update.done"))
		return nil
	}
	m.about.SetUpdateStatus(m.tr("client_update.checking"))
	ctx, cancel := context.WithCancel(m.ctx)
	s.request, s.cancel = ctx, cancel
	current, check, cfg := version.Current, s.check, m.downloads.Saved
	if check == nil {
		check = app.CheckClientUpdate
	}
	s.cfg = cfg
	return func() tea.Msg {
		return clientUpdateResult{request: ctx, result: check(ctx, current, cfg), current: current}
	}
}

func (m *Model) cancelClientUpdate() {
	s := &m.clientUpdate
	if s.cancel != nil {
		s.cancel()
		s.request, s.cancel = nil, nil
	}
}

func (m *Model) acceptClientUpdate(msg clientUpdateResult) {
	s := &m.clientUpdate
	if s.request == nil || s.request != msg.request {
		return
	}
	m.cancelClientUpdate()
	if m.about == nil || m.busy || m.quitting || m.feedbackDialogOpen() ||
		m.menu.IsOpen() || m.notification.Panel.Open {
		return
	}
	key := "failed"
	switch msg.result.Status {
	case selfupdate.Newer:
		m.about.SetUpdateStatus("")
		s.current, s.latest, s.focus = msg.current, msg.result, clientClose
		s.scroll, s.copyRequested = 0, false
		s.title, s.detail = "", ""
		m.form, m.hover = clientUpdateForm, ""
		m.tooltip.dismiss()
		return
	case selfupdate.Current:
		key = "latest"
	case selfupdate.Ahead:
		key = "ahead"
	case selfupdate.NotComparable:
		key = "unknown"
	case selfupdate.NoStableRelease:
		key = "no_stable"
	case selfupdate.RateLimited:
		key = "rate_limit"
	case selfupdate.Malformed:
		key = "bad_response"
	}
	m.about.SetUpdateStatus(m.tr("client_update." + key))
}

type clientInstalled struct {
	id  uint64
	err error
}

func (m *Model) startClientInstall() tea.Cmd {
	s := &m.clientUpdate
	if !s.latest.CanInstall || m.busy || m.quitting || s.title != "" {
		return nil
	}
	ctx := m.newJob("client-install", notificationOperation{Key: "client-install", Inline: true})
	id, review, cfg, install := m.id, s.latest, s.cfg, s.install
	if install == nil {
		install = app.UpgradeClient
	}
	s.title, s.detail = "client_update.working", m.tr("client_update.progress", 0.0)
	s.focus, s.scroll, s.copyRequested = clientClose, 0, false
	m.tooltip.dismiss()
	updates := make(chan progressMsg, 1)
	return tea.Batch(waitProgress(ctx, updates), func() tea.Msg {
		defer close(updates)
		err := install(ctx, review, cfg, func(p download.Progress) {
			select {
			case updates <- progressMsg{id: id, progress: p}:
			case <-ctx.Done():
			}
		})
		return clientInstalled{id, err}
	})
}

func (m *Model) finishClientInstall(v clientInstalled) {
	if m.job != "client-install" || !m.finishJob(v.id) {
		return
	}
	s := &m.clientUpdate
	switch {
	case v.err == nil:
		s.upgraded = true
		s.title, s.detail = "client_update.finished", m.tr("client_update.done")
		m.about.SetUpdateStatus(s.detail)
	case errors.Is(v.err, context.Canceled) && !selfupdate.RecoveryFailed(v.err):
		s.title, s.detail = "core_update.cancelled", m.tr("model.canceled")
	default:
		s.title, s.detail = "client_update.error", m.localizeError(v.err)
	}
}

func (s *clientUpdateState) controls() []string {
	ids := []string{clientClose}
	if s.title == "" {
		ids = append(ids, clientCopyLink)
		if s.latest.CanInstall {
			ids = append(ids, clientInstall)
		}
	}
	return ids
}

func (m *Model) clientUpdateAction(id string) tea.Cmd {
	s := &m.clientUpdate
	if !slices.Contains(s.controls(), id) {
		return nil
	}
	switch id {
	case clientInstall:
		return m.startClientInstall()
	case clientClose:
		if m.job == "client-install" {
			m.cancel()
			s.detail = m.tr("model.canceling")
			return nil
		}
		m.form, m.hover = "", ""
		s.latest = selfupdate.Result{}
	case clientCopyLink:
		s.focus, s.copyRequested = id, true
		if s.latest.Command != "" {
			return tea.SetClipboard(s.latest.Command)
		}
		return tea.SetClipboard(s.latest.URL)
	}
	return nil
}

func (m *Model) clientUpdateKey(key string) tea.Cmd {
	s := &m.clientUpdate
	switch key {
	case "esc":
		return m.clientUpdateAction(clientClose)
	case "tab", "shift+tab", "left", "right":
		ids := s.controls()
		delta := 1
		if key == "shift+tab" || key == "left" {
			delta = -1
		}
		s.focus = ids[(slices.Index(ids, s.focus)+delta+len(ids))%len(ids)]
	case "enter", "space", " ":
		return m.clientUpdateAction(s.focus)
	case "up", "k":
		s.scroll--
	case "down", "j":
		s.scroll++
	case "pgup", "home":
		s.scroll = 0
	case "pgdown", "end":
		s.scroll = s.maxScroll
	}
	return nil
}

func (m *Model) clientUpdateMouse(event tea.MouseMsg) tea.Cmd {
	pos := event.Mouse()
	s := &m.clientUpdate
	m.hover = ""
	switch event.(type) {
	case tea.MouseWheelMsg:
		switch pos.Button {
		case tea.MouseWheelDown:
			s.scroll += 3
		case tea.MouseWheelUp:
			s.scroll -= 3
		}
	case tea.MouseClickMsg, tea.MouseMotionMsg:
		for _, hit := range m.targets {
			if hit.Contains(pos.X, pos.Y) {
				m.hover = hit.ID
				if _, click := event.(tea.MouseClickMsg); click && pos.Button == tea.MouseLeft {
					m.dialogPointer = widget.PointerFocus(hit.ID)
					return m.clientUpdateAction(hit.ID)
				}
				break
			}
		}
	}
	return nil
}

func (m *Model) renderClientUpdate(base string) (string, []layout.Region) {
	s := &m.clientUpdate
	width := min(72, m.width)
	if width < 20 || m.modalHeight() < 7 {
		s.focus = clientClose
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	pad := widget.DialogPadding
	inner := width - 2*pad
	closeLabel := m.tr("profiles.close")
	if m.job == "client-install" {
		closeLabel = m.tr("notification.cancel")
	}
	buttons := []widget.ButtonSpec{m.modalButton(clientClose, closeLabel, widget.ButtonSecondary, s.focus)}
	notes, title := s.latest.Notes, "client_update.title"
	if notes == "" {
		notes = m.tr("client_update.empty_notes")
	}
	heading := s.current + " → " + s.latest.Latest
	if s.title != "" {
		title, notes = s.title, s.detail
	} else {
		if s.latest.Command != "" {
			hint := m.tr("client_update.managed")
			if s.latest.Source == selfupdate.System {
				hint = m.tr("client_update.admin")
			}
			notes = hint + "\n" + s.latest.Command + "\n\n" + notes
			buttons = append(buttons, m.modalButton(clientCopyLink, m.tr("client_update.copy"), widget.ButtonPrimary, s.focus))
		} else {
			if s.latest.CanInstall {
				buttons = append(buttons, m.modalButton(clientCopyLink, m.tr("client_update.link"), widget.ButtonSecondary, s.focus))
				heading += "\n" + m.tr("client_update.impact")
				notes = "\n" + notes
				buttons = append(buttons, m.modalButton(clientInstall, m.tr("client_update.install"), widget.ButtonPrimary, s.focus))
			} else {
				copy := m.modalButton(clientCopyLink, m.icons().Glyph(widget.IconCopy), widget.ButtonIcon, s.focus)
				copy.Options.Compact = true
				buttons = append(buttons, copy)
				if s.cfg.Normalized().Method == download.MethodAccelerated {
					notes = m.tr("client_update.accelerated") + "\n" + notes
				} else if s.latest.Source != "" {
					notes = m.tr("client_update.manual") + "\n" + notes
				}
			}
		}
	}
	footer := widget.FooterButtons(inner, buttons...)
	for i, hit := range footer.Targets {
		if hit.ID == clientCopyLink && s.latest.Command == "" && !s.latest.CanInstall {
			footer.Targets[i] = hit.WithTooltip("tooltip.copy")
		}
	}
	versions := strings.Split(layout.Wrap(heading, inner), "\n")
	if 6+len(versions)+len(footer.Lines) > m.modalHeight() {
		s.focus = clientClose
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	lines := strings.Split(layout.Wrap(notes, inner), "\n")
	height := min(m.modalHeight(), 5+len(versions)+len(lines)+len(footer.Lines))
	surface := m.newModalSurface(width, height)
	put := func(row int, value, ink string) {
		surface.Put(pad, row, theme.Render(layout.Crop(value, inner), ink, modalBackground, false))
	}
	put(1, m.tr(title), theme.Foreground)
	buttonY := height - 1 - len(footer.Lines)
	y := 2
	for _, line := range versions {
		if y >= buttonY {
			break
		}
		put(y, line, theme.Accent)
		y++
	}
	labelY := buttonY - 1
	if labelY >= y {
		if s.copyRequested {
			put(labelY, m.tr("notification.copyRequested"), theme.Muted)
		} else if len(lines) > labelY-y {
			put(labelY, m.tr("client_update.scroll"), theme.Muted)
		}
	}
	s.maxScroll = max(0, len(lines)-max(0, labelY-y))
	s.scroll = min(max(0, s.scroll), s.maxScroll)
	for i, line := range lines[s.scroll:] {
		if y+i >= labelY {
			break
		}
		put(y+i, line, theme.Foreground)
	}
	hits := surface.PutBlock(pad, buttonY, footer)
	return surface.Render(base), hits
}
