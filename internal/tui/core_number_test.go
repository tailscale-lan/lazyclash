package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func numberEditorModel(t *testing.T) (Model, *fakeBackend) {
	t.Helper()
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.snapshot.CoreSettings.GeoAutoUpdate = "on"
	m := ready(b)
	directionCleanup(t, &m)
	m.page, m.focus, m.settings.Tab, m.width, m.height = "settings", "settings.geoUpdateInterval", settings.Resources, 160, 45
	m.layout()
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	return m, b
}

func TestCoreNumberRequiresVisibleField(t *testing.T) {
	for _, reason := range []string{"short", "narrow", "notice"} {
		t.Run(reason, func(t *testing.T) {
			m, _ := numberEditorModel(t)
			m, _ = update(m, paste("33"))
			id := m.settings.Number.ID
			switch reason {
			case "short":
				m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 6})
			case "narrow":
				m, _ = update(m, tea.WindowSizeMsg{Width: 19, Height: 15})
			case "notice":
				m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
				hit, ok := m.contentTarget(id)
				if !ok {
					t.Fatal("missing number row")
				}
				m.scroll = hit.Y
				m.notification.Items = []notice.Item{{ID: 1, Page: m.page, Kind: "error", Message: "Refresh failed due to network interruption. Check your network connection."}}
				m.layout()
			}
			if m.targetVisible(id) || m.View().Cursor != nil {
				t.Fatal("expected the number field and cursor to be hidden")
			}
			for _, msg := range []tea.Msg{key("8"), tea.PasteMsg{Content: "8"}, special(tea.KeyEnter), special(tea.KeyTab), shiftTab(),
				tea.MouseClickMsg{X: 1, Y: m.height - 1, Button: tea.MouseLeft}} {
				m, _ = update(m, msg)
				if m.busy || m.settings.Number.ID != id || m.settings.Number.Input.Value() != "33" {
					t.Fatalf("%T changed a hidden draft", msg)
				}
			}
			switch reason {
			case "notice":
				m, _ = click(m, findTarget(t, m, notice.Covering(m.notification.Overlays, id)))
			case "narrow":
				m, _ = update(m, special(tea.KeyEscape))
				if m.settings.Number.ID != "" || m.busy {
					t.Fatal("Escape did not discard the hidden edit")
				}
				return
			default:
				m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
			}
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
			if !m.targetVisible(id) || m.settings.Number.Input.Value() != "33" || m.busy {
				t.Fatal("restoring the field lost or submitted the draft")
			}
			m, _ = update(m, special(tea.KeyEnter))
			if !m.busy {
				t.Fatal("fresh Enter did not save the visible draft")
			}
		})
	}
}

func TestCoreNumberSaveKeysInFooter(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		m, _ := numberEditorModel(t)
		m.locale = i18n.New(language)
		for _, width := range []int{32, 40, 60, 80, 120} {
			m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 16})
			lines := strings.Split(ansi.Strip(m.screen), "\n")
			footer := lines[len(lines)-1]
			if !strings.Contains(footer, "Enter/Tab") || !strings.Contains(footer, "Esc") {
				t.Fatalf("%s/%d: missing submit or cancel keys: %q", language, width, footer)
			}
		}
	}
}

func TestCoreNumberTabWaitsForSaveBeforeMoving(t *testing.T) {
	const id = "settings.geoUpdateInterval"
	for _, tc := range []struct {
		press tea.KeyPressMsg
		next  string
	}{
		{special(tea.KeyTab), "settings.geodataLoader"},
		{shiftTab(), "settings.geoAutoUpdate"},
	} {
		for _, draft := range []string{"0", "0024", "0033"} {
			t.Run(tc.press.String()+"/"+draft, func(t *testing.T) {
				m, b := numberEditorModel(t)
				m.settings.PointerFocus = true
				writes := 0
				b.setCoreSetting = func(_ context.Context, key, value string) error {
					writes++
					next, err := b.snapshot.CoreSettings.With(key, value)
					b.snapshot.CoreSettings = next
					return err
				}
				m, _ = update(m, tea.PasteMsg{Content: draft})
				repeat := tc.press
				repeat.IsRepeat = true
				m, _ = update(m, repeat)
				if m.busy || m.settings.Number.ID != id {
					t.Fatal("a repeated key submitted the draft")
				}
				m, cmd := update(m, tc.press)
				switch draft {
				case "0":
					if !m.settings.Number.Invalid || m.settings.Number.Input.Value() != draft || m.focus != id || m.busy {
						t.Fatal("invalid input should keep the editable draft in place")
					}
					return
				case "0024":
					if m.busy || m.numberSave != nil || writes != 0 {
						t.Fatal("unchanged normalized value started a save")
					}
				case "0033":
					m, _ = update(m, repeat)
					if !m.busy || m.focus != id || m.settings.Number.ID != "" {
						t.Fatal("navigation ran before the save completed")
					}
					m = finishProfileJob(t, m, cmd)
					if writes != 1 || m.snapshot.CoreSettings.GeoUpdateInterval != "33" {
						t.Fatalf("expected exactly one normalized write, got %d", writes)
					}
				}
				if m.focus != tc.next || m.settings.PointerFocus || !m.targetVisible(tc.next) || m.numberSave != nil || m.settings.Number.ID != "" {
					t.Fatalf("expected visible keyboard focus on %s, got %s", tc.next, m.focus)
				}
			})
		}
	}
}

func TestCoreNumberSaveRespectsFailureAndLaterNavigation(t *testing.T) {
	for _, outcome := range []string{"write error", "refresh error", "disabled", "left tab", "left page"} {
		t.Run(outcome, func(t *testing.T) {
			m, b := numberEditorModel(t)
			b.setCoreSetting = func(_ context.Context, key, value string) error {
				if outcome == "write error" {
					return errors.New("write failed")
				}
				b.snapshot.CoreSettings.GeoUpdateInterval = value
				if outcome == "refresh error" {
					b.snapshotErr = errors.New("read failed")
				}
				if outcome == "disabled" {
					b.snapshot.CoreSettings.GeoAutoUpdate = "off"
				}
				return nil
			}
			m, _ = update(m, paste("0033"))
			m, cmd := update(m, special(tea.KeyTab))
			switch outcome {
			case "left tab":
				m, _ = click(m, findTarget(t, m, settings.Network.ID()))
			case "left page":
				m.navigate("profiles")
			}
			page, focus := m.page, m.focus
			m = finishProfileJob(t, m, cmd)
			if m.numberSave != nil || m.busy {
				t.Fatal("the save should have finished")
			}
			if outcome == "write error" {
				if m.settings.Number.ID != focus || m.settings.Number.Input.Value() != "0033" || m.failure == "" {
					t.Fatal("a failed write should restore the original draft")
				}
			} else if m.settings.Number.ID != "" {
				t.Fatal("a completed write must not reopen the draft")
			}
			if m.page != page || outcome != "disabled" && outcome != "refresh error" && m.focus != focus {
				t.Fatalf("save took over navigation: %s/%s → %s/%s", page, focus, m.page, m.focus)
			}
		})
	}
}

func TestCoreNumberRetryRequiresFreshUnchangedValue(t *testing.T) {
	for _, observed := range []string{"24", "48"} {
		m, b := numberEditorModel(t)
		id := m.focus
		b.setCoreSetting = func(context.Context, string, string) error { return errors.New("write failed") }
		b.snapshotErr = errors.New("read failed")
		m, _ = update(m, paste("0033"))
		m, cmd := update(m, special(tea.KeyTab))
		m = finishProfileJob(t, m, cmd)
		if !m.snapshotStale || m.settings.Number.ID != "" || m.openCoreNumber(id) != nil {
			t.Fatal("a stale snapshot must not allow editing")
		}
		b.snapshot.CoreSettings.GeoUpdateInterval = observed
		m.adoptSnapshot(b.snapshot)
		m.openCoreNumber(id)
		want := observed
		if observed == "24" {
			want = "0033"
		}
		if got := m.settings.Number.Input.Value(); got != want || m.settings.Number.Retry != nil {
			t.Fatalf("after observing %s, draft = %q, want %q", observed, got, want)
		}
	}
}

func TestCoreNumberEnterRevealsAfterResizeDuringSave(t *testing.T) {
	m, b := numberEditorModel(t)
	b.setCoreSetting = func(_ context.Context, _, value string) error {
		b.snapshot.CoreSettings.GeoUpdateInterval = value
		return nil
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = update(m, paste("0033"))
	m, cmd := update(m, special(tea.KeyEnter))
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	m = finishProfileJob(t, m, cmd)
	if m.focus != "settings.geoUpdateInterval" || !m.targetVisible(m.focus) || m.snapshot.CoreSettings.GeoUpdateInterval != "33" {
		t.Fatal("resizing during Enter should not hide the saved field")
	}
}

func TestCoreNumberValidatesAndSavesInPlace(t *testing.T) {
	m, b := numberEditorModel(t)
	b.setCoreSetting = func(_ context.Context, key, value string) error {
		if key != "geo-update-interval" {
			t.Fatalf("edited %s", key)
		}
		next, err := b.snapshot.CoreSettings.With(key, value)
		b.snapshot.CoreSettings = next
		return err
	}
	hit := findTarget(t, m, "settings.geoUpdateInterval")
	if m.form != "" || hit.InputWidth == 0 || m.settings.Number.ID != m.focus {
		t.Fatal("expected an editable field in the row")
	}
	m, _ = update(m, paste("invalid"), special(tea.KeyEnter))
	if !m.settings.Number.Invalid || m.busy || m.contextHelp() != m.tr("settings.numberInvalid") {
		t.Fatal("invalid draft escaped validation")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.settings.Number.ID != "" || m.focus != "settings.geoUpdateInterval" {
		t.Fatal("cancel lost focus")
	}
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = update(m, paste("0033"))
	m, cmd := update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if got := m.snapshot.CoreSettings.GeoUpdateInterval; got != "33" {
		t.Fatalf("saved %q", got)
	}
	m, _ = update(m, special(tea.KeyEnter))
	if got := m.settings.Number.Input.Value(); got != "33" {
		t.Fatalf("editor opened with %q", got)
	}
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	m, _ = update(m, paste("19"))
	tab := findTarget(t, m, "settings.tab.network")
	m, cmd = update(m, tea.MouseClickMsg{X: tab.X, Y: tab.Y, Button: tea.MouseLeft})
	if m.settings.Tab != settings.Network || m.settings.Number.ID != "" || !m.busy {
		t.Fatal("clicking another tab should save the valid draft and switch tabs")
	}
	m = finishProfileJob(t, m, cmd)
	if m.snapshot.CoreSettings.GeoUpdateInterval != "19" {
		t.Fatal("switching tabs lost the draft")
	}
}
