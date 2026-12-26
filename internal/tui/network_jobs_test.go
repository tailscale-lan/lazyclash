package tui

import (
	"testing"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func TestPortsReviewInvalidatesApprovalWhenReturningToEdit(t *testing.T) {
	p := network.New()
	p.Open, p.Kind = true, "proxy"
	p.Mixed.SetValue("7899")
	p.BeginCheck()
	plan := app.RuntimeSettingsPlan{Changed: true, RestartRequired: true}
	if p.Prepared(plan, i18n.New(i18n.English)) != network.WaitForEditor || !p.AcceptsAction("ports.apply") || p.Focus != "ports.back" {
		t.Fatal("restart plan skipped review or focused confirmation")
	}
	p.ResumeEditing()
	if p.Plan.Changed || len(p.SaveWarnings) > 0 || p.AcceptsAction("ports.apply") || p.Mixed.Value() != "7899" {
		t.Fatal("back retained approval or discarded the editable draft")
	}
	p.Kind = network.KeepAliveID
	p.Core = &network.CoreDraft{Enabled: true, Edit: app.CoreSettingsEdit{Generation: "old"}, Confirmation: &app.CoreRestartConfirmation{}}
	p.Review([]string{"ports.restart_warning"})
	p.ResumeEditing()
	if p.Core.Confirmation != nil || p.Core.Edit.Generation != "" || !p.Core.Enabled || p.Focus != network.CoreEnabledID {
		t.Fatal("back did not separate the core draft from restart approval")
	}
}

func TestPortsApplyCommandFreezesTerminalDraftAndPlan(t *testing.T) {
	p := network.New()
	p.Open, p.Kind = true, "terminal"
	p.Current.MixedPort = 7897
	p.Terminal.MixedPort, p.Terminal.DefaultEnabled = 7899, true
	p.BeginCheck()
	plan := app.RuntimeSettingsPlan{Current: p.Current, Proposed: p.TerminalProposal(), Changed: true}
	if p.Prepared(plan, i18n.New(i18n.English)) != network.ApplyPlan {
		t.Fatal("ordinary change did not proceed")
	}
	cmd := applyNetworkCommand(&p, t.Context(), 7, &fakeBackend{})
	p.Terminal.DefaultEnabled = false
	p.Plan.Proposed.MixedPort = 8099
	msg := cmd().(networkMsg)
	if msg.id != 7 || !msg.committed || msg.snapshot == nil || !msg.snapshot.TerminalDefault || msg.result.Settings.MixedPort != 7899 {
		t.Fatal("write used values modified after scheduling")
	}
}

func TestPortsReviewRejectsHiddenTerminalListenerChange(t *testing.T) {
	p := network.New()
	p.Open, p.Kind = true, "terminal"
	p.Terminal.DefaultEnabled = true
	p.BeginCheck()
	plan := app.RuntimeSettingsPlan{Current: p.Current, Proposed: p.TerminalProposal(), Changed: true}
	plan.Proposed.HTTPPort = 9099
	if p.Prepared(plan, i18n.New(i18n.English)) != network.WaitForEditor || p.Step != "edit" || p.Problem == "" || p.Plan.Changed || p.AcceptsAction("ports.apply") {
		t.Fatal("terminal preferences accepted an unrelated listener change")
	}
}
