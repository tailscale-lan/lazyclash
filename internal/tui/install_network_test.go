package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
)

func TestNetworkDraftIsPersistedOnlyOnSave(t *testing.T) {
	var saves []download.Config
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}, save: func(_ context.Context, cfg download.Config) error {
		saves = append(saves, cfg)
		return nil
	}})
	original := m.downloads.Saved
	draft := download.Config{Method: download.MethodAccelerated, Prefix: "https://accelerator.example.invalid/"}
	m, _ = update(m, key("n"))
	m.downloads.Draft = draft
	m, _ = activateWizard(m, "back")
	if m.downloads.Open || m.downloads.Saved != original || len(saves) != 0 {
		t.Fatal("Cancel committed the draft")
	}
	m, _ = update(m, key("n"))
	if m.downloads.Draft != original {
		t.Fatal("reopening restored a canceled edit")
	}
	m.downloads.Draft = draft
	m, cmd := activateWizard(m, "save-network")
	if !m.busy || len(saves) != 0 || m.downloads.Saved != original {
		t.Fatal("Save must wait for preference storage before adopting the draft")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if m.downloads.Open || m.downloads.Saved != draft || len(saves) != 1 || saves[0] != draft {
		t.Fatalf("Save did not commit the selected route exactly once: %+v", saves)
	}
}

func TestNetworkEditInvalidatesChecksAndLateRequests(t *testing.T) {
	m := ready(&fakeBackend{})
	m, _ = update(m, key("n"))
	m.downloads.Draft.Method = "accelerated"
	m.downloads.Draft.Prefix = "https://example.invalid/"
	m.downloads.Prefix.SetValue(m.downloads.Draft.Prefix)
	m.wizard.Focus = "prefix"
	ctx := m.newJob("network")
	id := m.id
	m.downloads.Version = downloads.Check{Status: "Passed"}
	m.downloads.File = downloads.Check{Status: "Passed"}
	m.downloads.Pending = 2
	m, _ = update(m, key("x"))
	if ctx.Err() == nil || m.busy || m.id == id || m.downloads.Version.Status != "Not tested" || m.downloads.File.Status != "Not tested" {
		t.Fatal("changed draft retained test results or in-flight requests")
	}
	m, _ = update(m, downloads.Result{ID: id, Kind: "file", Err: nil})
	if m.downloads.File.Status != "Not tested" {
		t.Fatal("old test result repopulated changed draft")
	}
}

func TestMetadataFailureKeepsNetworkReachableAndWaitsForExplicitRetry(t *testing.T) {
	calls := 0
	var used download.Config
	b := &fakeBackend{resolve: func(_ context.Context, _ string, cfg download.Config) (release.Info, error) {
		calls++
		used = cfg
		if calls == 1 {
			return release.Info{}, errors.New("metadata unavailable")
		}
		return testRelease(), nil
	}}
	m := ready(b)
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	initial := m.openManagementWizard(false)
	m.layout()
	m, _ = update(m, actionCmd(t, initial)())
	m.wizard.Specific = true
	m.wizard.Version.SetValue("v1.19.33")
	m, cmd := activateWizard(m, "resolve")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.wizard.FailedKind != "resolve" || m.wizard.Step != core.Source || m.busy {
		t.Fatal("metadata failure lost recoverable Version state")
	}
	m, cmd = clickTarget(t, m, "network")
	if cmd != nil || !m.downloads.Open {
		t.Fatal("network settings inaccessible after metadata failure")
	}
	m.downloads.Draft = download.Config{Method: "environment"}
	m, cmd = activateWizard(m, "save-network")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.busy || m.downloads.Open || calls != 1 {
		t.Fatal("saving the network settings retried the failed request")
	}
	m, cmd = activateWizard(m, "resolve")
	m, _ = update(m, actionCmd(t, cmd)())
	if calls != 2 || used.Method != "environment" || m.wizard.Release.Version == "" || m.wizard.Problem != "" {
		t.Fatal("retry did not use selected connection")
	}
}

func TestVersionAndFileTestsRemainIndependent(t *testing.T) {
	for _, versionFails := range []bool{false, true} {
		t.Run(fmt.Sprint(versionFails), func(t *testing.T) {
			b := &fakeBackend{resolve: func(context.Context, string, download.Config) (release.Info, error) {
				if versionFails {
					return release.Info{}, errors.New("API blocked")
				}
				return testRelease(), nil
			}, testFile: func(context.Context, release.Info, download.Config) error {
				if versionFails {
					return nil
				}
				return errors.New("mirror unavailable")
			}}
			m := ready(b)
			m.wizard.Release = testRelease()
			m, _ = update(m, key("n"))
			m, cmd := activateWizard(m, "test")
			commands := commandBatch(t, cmd)
			if len(commands) != 3 || m.downloads.Pending != 2 {
				t.Fatal("version/file tests were not launched independently")
			}
			m, _ = update(m, commands[0]())
			expected := "Passed"
			if versionFails {
				expected = "Failed"
			}
			if m.downloads.Version.Status != expected || m.downloads.File.Status != "Testing" || !m.busy {
				t.Fatal("version result incorrectly completed file test")
			}
			m, _ = update(m, commands[2]())
			fileExpected := "Failed"
			if versionFails {
				fileExpected = "Passed"
			}
			if m.downloads.Version.Status != expected || m.downloads.File.Status != fileExpected || m.busy {
				t.Fatal("file result replaced version status")
			}
		})
	}
	// Without an asset URL, a metadata failure must say Not applicable rather than
	// claim the independent file request succeeded.
	m := ready(&fakeBackend{resolve: func(context.Context, string, download.Config) (release.Info, error) {
		return release.Info{}, errors.New("API blocked")
	}})
	m, _ = update(m, key("n"))
	m, cmd := activateWizard(m, "test")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.downloads.File.Status != "Not applicable" || m.busy {
		t.Fatal("missing file URL was reported as tested")
	}
}

func TestNetworkCancellationQuitsOnlyAfterBothResults(t *testing.T) {
	for _, parent := range []bool{false, true} {
		for _, order := range [][]string{{"version", "file"}, {"file", "version"}} {
			t.Run(fmt.Sprintf("parent=%t/%s-first", parent, order[0]), func(t *testing.T) {
				m := ready(&fakeBackend{})
				m.wizard.Release = testRelease()
				m, _ = update(m, key("n"))
				m, _ = activateWizard(m, "test")
				id := m.id
				var cmd tea.Cmd
				if parent {
					m, cmd = update(m, parentCanceledMsg{})
				} else {
					m, cmd = confirmCtrlCForTest(m)
				}
				if cmd != nil || !m.quitting || !m.busy {
					t.Fatal("network quit did not await both requests")
				}
				m, cmd = update(m, downloads.Result{ID: id, Kind: order[0], Err: context.Canceled})
				if cmd != nil || !m.busy {
					t.Fatal("quit before second request completed")
				}
				m, cmd = update(m, downloads.Result{ID: id, Kind: order[1], Err: context.Canceled})
				if m.busy {
					t.Fatal("network remained busy after both results")
				}
				expectQuit(t, cmd)
			})
		}
	}
}

func TestFailedInstallSurvivesNetworkBackAndDraftEdits(t *testing.T) {
	for _, edit := range []bool{false, true} {
		t.Run(fmt.Sprint(edit), func(t *testing.T) {
			m := ready(&fakeBackend{})
			m.openManagementWizard(false)
			m.wizard.Step = core.Result
			m.wizard.Problem = "gzip integrity check failed"
			m.wizard.FailedKind = "install"
			m.wizard.FailedStage = "extract"
			m.layout()
			m, _ = activateWizard(m, "network")
			if edit {
				m.wizard.Focus = "method-direct"
				m, _ = update(m, special(tea.KeyRight))
			}
			m, _ = activateWizard(m, "back")
			if m.wizard.Problem == "" || m.wizard.FailedKind != "install" || strings.Contains(ansi.Strip(m.View().Content), "Mihomo installed and verified") {
				t.Fatal("network Back converted failed installation into success")
			}
		})
	}
}

func TestNetworkSaveFailureKeepsDraftAndOriginalInstallFailure(t *testing.T) {
	b := &fakeBackend{save: func(context.Context, download.Config) error {
		return errors.New("credentials must remain session-only")
	}}
	m := ready(b)
	m.openManagementWizard(false)
	m.wizard.Step = core.Result
	m.wizard.Problem = "gzip integrity check failed"
	m.wizard.FailedKind = "install"
	m.layout()
	m, _ = activateWizard(m, "network")
	original := m.downloads.Saved
	m.downloads.Draft = download.Config{Method: "environment"}
	m, cmd := activateWizard(m, "save-network")
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.downloads.Open || m.downloads.Saved != original || !strings.Contains(m.wizard.Problem, "session-only") {
		t.Fatal("failed preference save applied settings or lost editable draft")
	}
	m, _ = activateWizard(m, "back")
	if m.wizard.Problem != "gzip integrity check failed" || m.wizard.FailedKind != "install" {
		t.Fatal("preference failure overwrote original installation failure")
	}
}

func TestNetworkVersionSuccessStartsFileTestForResolvedAsset(t *testing.T) {
	files := 0
	b := &fakeBackend{testFile: func(_ context.Context, r release.Info, _ download.Config) error {
		files++
		if r.URL != testRelease().URL {
			t.Fatal("file test did not use the resolved release")
		}
		return nil
	}}
	m := ready(b)
	m, _ = update(m, key("n"))
	m, cmd := activateWizard(m, "test")
	if m.downloads.File.Status != "Not applicable" {
		t.Fatal("file request started without an asset")
	}
	m, cmd = update(m, actionCmd(t, cmd)())
	if !m.busy || m.downloads.Version.Status != "Passed" || m.downloads.File.Status != "Testing" || cmd == nil {
		t.Fatal("metadata success did not schedule asset test")
	}
	m, _ = update(m, cmd())
	if m.busy || m.downloads.File.Status != "Passed" || files != 1 {
		t.Fatal("scheduled file test did not complete independently")
	}
}
