package tui

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

type lingerTestBackend struct {
	*fakeBackend
	prepared, saves int
}

func (b *lingerTestBackend) LingerAuthorization(ctx context.Context) (*exec.Cmd, error) {
	b.prepared++
	return exec.CommandContext(ctx, "loginctl-test"), nil
}

func lingerModel(t *testing.T) (Model, *lingerTestBackend) {
	t.Helper()
	b := &lingerTestBackend{fakeBackend: &fakeBackend{snapshot: settingsTestSnapshot()}}
	b.snapshot.Capabilities.Scope = "user"
	b.snapshot.Service.Linger = false
	b.autostart = func(_ context.Context, on bool) error {
		b.saves++
		if on && !b.snapshot.Service.Linger {
			t.Fatal("requested autostart before authorization")
		}
		b.snapshot.Service.Enabled = on
		return nil
	}
	m := ready(b.fakeBackend)
	directionCleanup(t, &m)
	m.backend = b
	m.page, m.focus, m.width, m.height = "settings", settings.AutostartID, 160, 45
	m.layout()
	return m, b
}

func TestLingerConfirmationCancellation(t *testing.T) {
	m, b := lingerModel(t)
	for _, cancel := range []tea.KeyPressMsg{special(tea.KeyEnter), special(tea.KeyEscape)} {
		m, _ = clickTarget(t, m, settings.AutostartID)
		if m.form != lingerForm || m.lingerFocus != "linger.cancel" || m.busy || !strings.Contains(ansi.Strip(m.screen), "after logout") {
			t.Fatalf("missing account confirmation: %s", ansi.Strip(m.screen))
		}
		m, _ = update(m, cancel)
		if m.form != "" || m.busy || m.focus != settings.AutostartID || m.snapshot.Service.Enabled || b.prepared+b.saves != 0 {
			t.Fatal("cancel did not preserve switch and focus")
		}
	}
	m, _ = update(m, special(tea.KeyEnter))
	m.snapshotStale = true
	m, _ = clickTarget(t, m, "linger.confirm")
	if m.busy || b.prepared+b.saves != 0 {
		t.Fatal("stale switch accepted authorization")
	}
}

func TestLingerConfirmationAuthorization(t *testing.T) {
	for _, denied := range []bool{false, true} {
		m, b := lingerModel(t)
		m, _ = update(m, special(tea.KeySpace))
		m, cmd := clickTarget(t, m, "linger.confirm")
		request := profileJobMessage(t, cmd).(lingerAuthorizationMsg)
		if request.command == nil || b.prepared != 1 || b.saves != 0 || m.form != "" || !m.busy {
			t.Fatal("expected only a command preparation")
		}
		if m.finishLingerAuthorization(lingerAuthorizationMsg{id: request.id - 1}) != nil {
			t.Fatal("stale reply accepted")
		}
		if m.finishLingerAuthorization(request) == nil {
			t.Fatal("missing terminal handoff")
		}
		reply := lingerAuthorizationMsg{id: request.id}
		if denied {
			reply.err = errors.New("private process details")
		} else {
			b.snapshot.Service.Linger = true
		}
		m, cmd = update(m, reply)
		m = finishProfileJob(t, m, cmd)
		if m.busy || b.prepared != 1 || m.snapshot.Service.Enabled == denied || m.focus != settings.AutostartID {
			t.Fatalf("denied=%v state=%+v focus=%s", denied, m.snapshot.Service, m.focus)
		}
		for _, item := range m.notification.Items {
			if item.Kind == "working" {
				t.Errorf("authorization notification outlived its job: %q", item.Message)
			}
		}
		if denied && (b.saves != 0 || m.failure != m.tr("settings.linger.failed")) || !denied && (b.saves != 1 || m.failure != "") {
			t.Fatalf("denied=%v saves=%d failure=%q", denied, b.saves, m.failure)
		}
	}
}

func TestLingerSkippedWhenAlreadyEnabledOrTurningOff(t *testing.T) {
	for _, on := range []bool{true, false} {
		m, b := lingerModel(t)
		b.snapshot.Service.Linger = !on
		b.snapshot.Service.Enabled = on
		if on {
			b.snapshot.Service.EnableState = "enabled"
		}
		m.snapshot = b.snapshot
		m.layout()
		m, cmd := update(m, special(tea.KeyEnter))
		m = finishProfileJob(t, m, cmd)
		if m.form != "" || b.prepared != 0 || b.saves != 1 || m.snapshot.Service.Enabled == on {
			t.Fatal("unexpected linger prompt or missed save")
		}
	}
}
