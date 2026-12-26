package tui

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
)

func hostTUNBackend() *fakeBackend {
	return &fakeBackend{snapshot: app.Snapshot{Installed: true, ConfigReady: true, HasRun: true,
		Service:      service.Status{Scope: service.System, State: "inactive"},
		Capabilities: app.Capabilities{Scope: "system", Runtime: app.Capability{Supported: true}, TUN: app.Capability{Supported: true}},
	}}
}

func TestHostTUNRequiresExplicitConfirmationAndRefreshesObservedState(t *testing.T) {
	b := hostTUNBackend()
	calls := 0
	b.tun = func(_ context.Context, enabled bool) error {
		calls++
		b.snapshot.TUN = enabled
		return nil
	}
	m := ready(b)
	defer m.stopRuntime()
	m.width, m.height = 120, 32
	if cmd := m.activate("tun.toggle"); cmd != nil || m.form != "tun-confirm" || m.tunFocus != "tun.cancel" || calls != 0 || m.busy {
		t.Fatal("opening host TUN did not wait at the default cancellation")
	}
	m, _ = update(m, key("enter"))
	if m.form != "" || calls != 0 {
		t.Fatal("default confirmation accepted host TUN")
	}
	m.activate("tun.toggle")
	m.layout()
	plain := ansi.Strip(m.screen)
	if !strings.Contains(plain, "entire host") || !strings.Contains(plain, "other users and services") {
		t.Fatal("host traffic scope was omitted from confirmation")
	}
	if strings.Contains(plain, "restart") || !strings.Contains(plain, m.tr("network.tunConfig.nextStart")) {
		t.Fatal("a stopped core should show the next start, not a restart")
	}
	m, _ = update(m, key("q"))
	if m.form != "tun-confirm" || m.quitting || calls != 0 {
		t.Fatal("printable key escaped the confirmation")
	}
	m, _ = update(m, key("tab"))
	m, cmd := update(m, key("enter"))
	if m.form != "" || !m.busy || calls != 0 || m.snapshot.TUN {
		t.Fatal("confirmed TUN executed inline or changed observed state optimistically")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if calls != 1 || m.busy || !m.snapshot.TUN {
		t.Fatal("host TUN did not use the shared operation and refreshed snapshot")
	}
	cmd = m.activate("tun.toggle")
	if !m.busy || calls != 1 || !m.snapshot.TUN {
		t.Fatal("TUN disable did not remain asynchronous")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if calls != 2 || m.busy || m.snapshot.TUN {
		t.Fatal("TUN disable did not observe its saved state")
	}
	m.syncNotification()
	if item := m.notification.Items[len(m.notification.Items)-1]; item.Silent || item.Message != m.tr("tun.savedForStart") {
		t.Fatalf("next-start feedback was missing: %+v", item)
	}
}

func TestHostTUNConfirmationOwnsMouseAndFitsBothLanguages(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{160, 45}, {80, 24}, {60, 20}, {120, 18}, {20, 7}} {
			t.Run(fmt.Sprintf("%s/%dx%d", language, size[0], size[1]), func(t *testing.T) {
				b := hostTUNBackend()
				calls := 0
				b.tun = func(context.Context, bool) error { calls++; return nil }
				m := ready(b)
				defer m.stopRuntime()
				m.locale = i18n.New(language)
				m.width, m.height = size[0], size[1]
				m.activate("tun.toggle")
				m.layout()
				assertScreen(t, m, size[0], size[1])
				if language == i18n.Chinese && size[0] >= 60 {
					plain := ansi.Strip(m.screen)
					if !strings.Contains(plain, "为整台主机启用虚拟网卡？") || !strings.Contains(plain, "其他用户和服务") {
						t.Fatalf("host-wide impact missing from confirmation:\n%s", plain)
					}
				}
				for _, target := range m.targets {
					if target.ID != "tun.cancel" && target.ID != "tun.confirm" {
						t.Fatalf("background target %q survived host confirmation", target.ID)
					}
				}
				m, _ = update(m, tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
				if m.form != "tun-confirm" || calls != 0 {
					t.Fatal("background click escaped host confirmation")
				}
				if size[0] < 24 {
					m, _ = update(m, key("tab"), key("enter"))
					if calls != 0 || m.busy || m.form != "tun-confirm" {
						t.Fatal("unreadable confirmation accepted host TUN")
					}
				}
				m, _ = update(m, key("esc"))
				if m.form != "" || calls != 0 {
					t.Fatal("Escape did not cancel host TUN")
				}
			})
		}
	}
}

func TestOverviewShowsHostTUNAndRestrictsUnsupportedManagers(t *testing.T) {
	b := hostTUNBackend()
	o := dashboardOptions{Snapshot: b.snapshot}
	block := overviewFrame(o).Card("overview.card.dashboard.overview.network", 64)
	plain := ansi.Strip(strings.Join(block.Lines, "\n"))
	if !strings.Contains(plain, "Host TUN") || !hasAction(block.Targets, "tun.toggle") {
		t.Fatal("access card omitted host TUN scope or control")
	}
	b.snapshot.Capabilities = app.Capabilities{Scope: "user", Runtime: app.Capability{Supported: true}}
	m := ready(b)
	if cmd := m.activate("tun.toggle"); cmd != nil || m.form != "" || m.busy {
		t.Fatal("unsupported manager opened TUN controls")
	}
}

func TestHostTUNRechecksAvailabilityAtConfirmation(t *testing.T) {
	for _, changed := range []string{"scope", "service", "started"} {
		t.Run(changed, func(t *testing.T) {
			b := hostTUNBackend()
			calls := 0
			b.tun = func(context.Context, bool) error { calls++; return nil }
			m := ready(b)
			defer m.stopRuntime()
			m.width, m.height = 120, 32
			m.activate("tun.toggle")
			switch changed {
			case "scope":
				m.snapshot.Capabilities.TUN.Supported = false
			case "service":
				m.snapshot.Service.State = "activating"
			case "started":
				m.snapshot.Service.Active, m.snapshot.Service.State = true, "active"
			}
			m, _ = update(m, key("tab"), key("enter"))
			if calls != 0 || m.busy || m.failure == "" || m.form != "" {
				t.Fatal("stale host confirmation bypassed the current service boundary")
			}
		})
	}
}

func TestTUNConfirmationUsesObservedConfigs(t *testing.T) {
	on, off := true, false
	for _, tc := range []struct {
		name    string
		policy  bool
		actual  *bool
		label   string
		warning bool
	}{
		{"version unavailable", true, &on, "tun.enabled", false},
		{"proxies unavailable", false, &off, "tun.disabled", false},
		{"unobserved", false, nil, "tun.savedUnconfirmed", true},
		{"not applied", true, &off, "tun.savedUnconfirmed", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := ready(hostTUNBackend())
			defer m.stopRuntime()
			m.notification.operation.Key = "tun"
			s := m.snapshot
			s.Service.Active, s.Service.State = true, "active"
			s.APIError, s.TUN, s.TUNActual = tc.name, tc.policy, tc.actual
			if msg, warn := m.controlCompletion(resultMsg{snapshot: s}); msg != m.tr(tc.label) || warn != tc.warning {
				t.Fatalf("got %q warning=%v", msg, warn)
			}
		})
	}
}

func TestHostTUNRunningDisableConfirmsImpactFromBothEntrypoints(t *testing.T) {
	for _, locale := range []string{i18n.English, i18n.Chinese} {
		for _, page := range []string{"overview", "settings"} {
			t.Run(locale+"/"+page, func(t *testing.T) {
				b := hostTUNBackend()
				b.snapshot.Service.Active, b.snapshot.Service.State = true, "active"
				on := true
				b.snapshot.TUN, b.snapshot.TUNActual = true, &on
				calls := 0
				b.tun = func(_ context.Context, enabled bool) error {
					calls++
					b.snapshot.TUN, b.snapshot.TUNActual = enabled, &enabled
					return nil
				}
				m := ready(b)
				defer m.stopRuntime()
				m.locale, m.width, m.height, m.page = i18n.New(locale), 80, 24, page
				open := func() {
					t.Helper()
					if page == "settings" {
						m.focus = "tun.toggle"
						m.activate(m.focus)
					} else {
						m.focus = "tun.toggle"
						m, _ = update(m, key("enter"))
					}
					m.layout()
					if m.form != "tun-confirm" || m.busy || calls != 0 || !m.snapshot.TUN || m.tunFocus != "tun.cancel" {
						t.Fatal("disabling a running TUN did not wait at Cancel")
					}
					text := ansi.Strip(m.screen)
					if !strings.Contains(text, m.tr("tun.disable")) || !strings.Contains(text, m.tr("network.tunConfig.live")) || strings.Contains(text, m.tr("tun.enable")) {
						t.Fatalf("wrong disable confirmation: %s", text)
					}
				}
				open()
				m, _ = update(m, key("enter"))
				if m.form != "" || calls != 0 {
					t.Fatal("Enter accepted default cancel")
				}
				open()
				m, _ = update(m, key("tab"))
				if !strings.Contains(m.contextHelp(), m.tr("tun.disable")) {
					t.Fatal("wrong key hint for disable confirmation")
				}
				m, _ = update(m, key("esc"))
				if m.form != "" || calls != 0 {
					t.Fatal("Escape did not cancel")
				}
				open()
				m, cmd := clickTarget(t, m, "tun.confirm")
				if !m.busy || calls != 0 || !m.snapshot.TUN {
					t.Fatal("disable must run asynchronously")
				}
				m.notification.Items[0].ShowAfter = time.Time{}
				m.layout()
				m, _ = update(m, inlineOperationMsg(t, cmd))
				if calls != 1 || m.busy || m.snapshot.TUN {
					t.Fatalf("expected one disable, got %d writes, saved=%v", calls, m.snapshot.TUN)
				}
				item := m.notification.Items[0]
				if item.Silent || item.Message != m.tr("tun.disabled") || item.Remaining != 3*time.Second {
					t.Fatalf("slow disable lost its result: %+v", item)
				}
			})
		}
	}
}

func TestHostTUNMismatchOpensDetailsInsteadOfReversingPolicy(t *testing.T) {
	for _, saved := range []bool{false, true} {
		b := hostTUNBackend()
		b.snapshot.Service.Active, b.snapshot.Service.State = true, "active"
		actual := !saved
		b.snapshot.TUN, b.snapshot.TUNActual, b.snapshot.APIError = saved, &actual, "version unavailable"
		m := ready(b)
		defer m.stopRuntime()
		m.width, m.height, m.focus = 148, 38, "network.configure"
		m.layout()
		if hasAction(m.targets, "tun.toggle") || hasAction(m.targets, "tun.details") || !hasAction(m.targets, "network.configure") {
			t.Fatal("mismatched observation advertised a policy change")
		}
		if cmd := m.activate("tun.toggle"); cmd != nil || m.busy || m.form != "" {
			t.Fatal("obsolete toggle action was still available")
		}
		m, _ = clickTarget(t, m, "network.configure")
		m.focus = "network.tunDetails"
		m.layout()
		for _, viaMouse := range []bool{false, true} {
			if viaMouse {
				m, _ = clickTarget(t, m, "network.tunDetails")
			} else {
				m, _ = update(m, key("enter"))
			}
			doc, _, _ := m.networkTUNDocument(90)
			if !m.network.Open || m.network.Kind != "tun" || m.network.TUN.Enabled != saved || m.busy || m.form != "" ||
				!strings.Contains(ansi.Strip(strings.Join(doc.Lines, " ")), m.tr("diagnostic.snapshot.tunMismatch")) {
				t.Fatalf("mismatch did not open TUN details for saved=%v mouse=%v:\n%s", saved, viaMouse, ansi.Strip(m.screen))
			}
			m, _ = update(m, key("esc"))
			if m.network.Open || m.focus != "network.tunDetails" || m.snapshot.TUN != saved {
				t.Fatal("closing details changed saved policy or lost focus")
			}
		}
		m, _ = update(m, key("esc"))
		m.snapshot.TUNActual = nil
		m.syncNetworkActionFocus()
		if m.focus != "network.configure" || m.activate("tun.details") != nil || m.network.Open {
			t.Fatal("stale mismatch action remained after observation was lost")
		}
	}
}

func TestHostTUNRechecksObservedMismatchDuringDisable(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.Service.Active, b.snapshot.Service.State = true, "active"
	b.snapshot.TUN, b.snapshot.TUNActual = true, new(true)
	m := ready(b)
	defer m.stopRuntime()
	m.width, m.height, m.focus = 120, 32, "tun.toggle"
	m.activate("tun.toggle")
	m.snapshot.TUNActual = new(false)
	if cmd := m.tunConfirmationAction("tun.confirm"); cmd != nil || !m.network.Open || m.network.Kind != "tun" || m.busy {
		t.Fatal("a new mismatch should open details instead of accepting an old toggle")
	}
}

type tunPermissionBackend struct {
	*fakeBackend
	request func(bool, app.TUNReview) error
}

func (b *tunPermissionBackend) TUNAuthorization(_ context.Context, revoke bool, review app.TUNReview) (*exec.Cmd, error) {
	return nil, b.request(revoke, review)
}

func TestUserTUNGrantCannotExpandIntoInstallation(t *testing.T) {
	base := hostTUNBackend()
	base.snapshot.Service.Scope = service.User
	base.snapshot.Capabilities.Scope = "user"
	base.snapshot.Capabilities.TUNScope = "uid"
	m := ready(base)
	defer m.stopRuntime()
	m.width, m.height = 80, 24
	m.tunAction(true)
	m.layout()
	if !m.tunConfirm.authorize || m.tunConfirm.review.InstallHelper {
		t.Fatal("expected the existing protected authorization entry")
	}
	m.snapshot.Capabilities.TUNNeedsInstall = true
	if cmd := m.tunConfirmationAction("tun.confirm"); cmd != nil || m.busy || m.failure != m.tr("tun.changed") {
		t.Fatal("loss of an existing entry did not require a fresh installation review")
	}
}

func TestUserTUNGrantCancellationAndRevalidation(t *testing.T) {
	for _, outcome := range []string{"denied", "cancelled", "missing", "generation", "process", "scope", "installed", "granted", "already authorized", "revoked"} {
		t.Run(outcome, func(t *testing.T) {
			base := hostTUNBackend()
			s := &base.snapshot
			s.Service = service.Status{Scope: service.User, State: "active", Active: true, PID: 74}
			s.Source = app.ConfigSource{Installation: "current", Generation: "g", PID: 74, Started: 123}
			s.Generation = "g"
			s.Capabilities.Scope, s.Capabilities.TUNScope = "user", "uid"
			s.Capabilities.TUNAuthorized = outcome == "already authorized" || outcome == "revoked"
			s.Capabilities.TUNNeedsInstall = outcome == "installed" || outcome == "process" || outcome == "denied"
			s.TUNActual = new(false)
			calls, requests := 0, 0
			base.tun = func(ctx context.Context, enabled bool) error {
				calls++
				s.TUN, s.TUNActual = enabled, &enabled
				return ctx.Err()
			}
			m := ready(base)
			defer m.stopRuntime()
			m.width, m.height = 80, 24
			m.backend = &tunPermissionBackend{base, func(revoke bool, review app.TUNReview) error {
				requests++
				if review != s.TUNReview() || revoke != (outcome == "revoked") {
					t.Fatal("wrong authorization target")
				}
				switch outcome {
				case "denied":
					return &exec.ExitError{}
				case "cancelled":
					return context.Canceled
				case "missing":
					return nil
				case "generation":
					s.Generation = "different"
				case "process":
					s.Source.Started++
				case "scope":
					s.Capabilities.TUNScope = "host"
				}
				s.Capabilities.TUNAuthorized = !revoke
				s.Capabilities.TUNNeedsInstall = false
				return nil
			}}
			open := func() {
				if outcome == "revoked" {
					m.openNetwork("tun")
					m.networkTUNActivate("tun.revoke")
				} else {
					m.tunAction(true)
				}
				m.layout()
			}
			open()
			if m.tunFocus != "tun.cancel" || !m.tunConfirm.user || strings.Contains(ansi.Strip(m.screen), "entire host") {
				t.Fatal("unsafe user confirmation")
			}
			m, _ = update(m, key("enter"))
			if requests != 0 || calls != 0 || m.busy || m.form != "" {
				t.Fatal("cancel changed authorization")
			}
			open()
			if !s.Capabilities.TUNAuthorized && !strings.Contains(ansi.Strip(m.screen), "sudo") {
				t.Fatal("missing first-use notice")
			}
			screen := ansi.Strip(m.screen)
			for _, k := range []string{"tun.install_grant", "tun.trust_build"} {
				if strings.Contains(screen, m.tr(k)) != s.Capabilities.TUNNeedsInstall {
					t.Fatalf("wrong bootstrap disclosure for %s: %s", k, screen)
				}
			}
			m, _ = update(m, key("tab"))
			m, cmd := update(m, key("enter"))
			if !m.busy || requests != 0 || calls != 0 {
				t.Fatal("authorization ran inline")
			}
			progress := m.notification.Items[0]
			m.notification.Items[0].ShowAfter = time.Time{}
			m.layout()
			defer func() {
				if len(m.notification.Items) != 1 {
					t.Fatalf("expected one TUN notification, got %+v", m.notification.Items)
				}
				item := noticeByID(t, m, progress.ID)
				if item.Kind == "working" || item.Message == m.tr("tun.authorizing") || item.Operation != progress.Operation {
					t.Fatalf("authorization outlived its job: %+v", item)
				}
			}()
			if outcome != "already authorized" {
				m, cmd = update(m, actionCmd(t, cmd)())
				if outcome == "denied" || outcome == "cancelled" {
					m, _ = update(m, cmd())
					if m.busy || calls != 0 || requests != 1 || (m.failure != "") != (outcome == "denied") {
						t.Fatal("denied grant changed the core or left the UI busy")
					}
					return
				}
				if len(m.notification.Items) != 1 || noticeByID(t, m, progress.ID).Message != m.tr("tun.applying") {
					t.Fatal("applying TUN did not replace the authorization prompt")
				}
			}
			m, _ = update(m, actionCmd(t, cmd)())
			want := outcome == "granted" || outcome == "installed" || outcome == "already authorized"
			if m.busy || calls > 1 || (calls == 1) != want || m.snapshot.TUN != want || (requests == 0) != (outcome == "already authorized") {
				t.Fatalf("unexpected TUN transition: calls=%d requests=%d busy=%v failure=%q", calls, requests, m.busy, m.failure)
			}
			if item := noticeByID(t, m, progress.ID); want && (item.Silent || item.Message != m.tr("tun.enabled") || item.Remaining != 3*time.Second) {
				t.Fatalf("slow enable lost its result: %+v", item)
			}
			if outcome == "revoked" {
				if m.snapshot.Capabilities.TUNAuthorized || len(m.notification.Items) == 0 {
					t.Fatal("revocation was not refreshed")
				}
				if item := m.notification.Items[len(m.notification.Items)-1]; item.Silent || item.Message != m.tr("tun.revoked") {
					t.Fatal("revocation did not provide visible feedback after returning from sudo")
				}
			}
		})
	}
}
