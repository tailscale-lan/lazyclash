// Package network edits instance network settings and reviews changes before applying them.
package network

import (
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/proxy"
)

// A prepared plan is valid for the draft that produced it. Returning to
// editing drops both the plan and any approval tied to its contents.
func (p *Model) clearReview() {
	p.Plan, p.SaveWarnings = app.RuntimeSettingsPlan{}, nil
	if p.Core != nil {
		p.Core.Edit, p.Core.Confirmation = app.CoreSettingsEdit{}, nil
	}
}

func (p *Model) ResumeEditing() {
	p.clearReview()
	p.Step, p.Focus, p.Reveal = "edit", p.FirstField(), true
	p.Viewport.GotoTop()
}

func (p *Model) BeginCheck() {
	p.Problem, p.Cancelling = "", false
	p.clearReview()
	p.Step, p.Focus = "preparing", "ports.cancel"
	p.Viewport.GotoTop()
}

func (p *Model) Review(warnings []string) {
	p.SaveWarnings = warnings
	p.Step, p.Focus, p.Reveal = "review", "ports.back", true
	p.Viewport.GotoTop()
}

// Only the root schedules work or closes a dialog. The draft decides
// whether the prepared change needs either action or another user choice.
type PlanAction uint8

const (
	WaitForEditor PlanAction = iota
	CloseEditor
	ApplyPlan
)

func (p *Model) Prepared(plan app.RuntimeSettingsPlan, locale i18n.Localizer) PlanAction {
	if p.Kind == "terminal" && (plan.Current != p.Current || plan.Proposed != p.TerminalProposal()) {
		// A terminal preference must never apply a hidden listener change.
		p.ResumeEditing()
		p.Problem = locale.T("diagnostic.settings.editChanged")
		return WaitForEditor
	}
	if !plan.Changed && (p.Kind != "terminal" || !p.Terminal.Changed(p.Current.MixedPort)) {
		return CloseEditor
	}
	p.Plan = plan
	if warnings := warningLabels(plan); len(warnings) > 0 {
		p.Review(warnings)
		return WaitForEditor
	}
	return ApplyPlan
}

func (p *Model) BeginApply() {
	p.Step, p.Focus, p.Problem = "applying", "ports.cancel", ""
	p.Cancelling, p.RefreshError, p.Applied = false, "", false
	p.Viewport.GotoTop()
}

func (p *Model) RecordApply(result app.RuntimeSettingsResult, committed bool) {
	p.Result, p.Applied = result, committed
	p.Step, p.Focus = "result", "ports.done"
	if committed {
		p.Current = result.Settings
		if p.EditingAccess() {
			p.Access = accessDraft{}
		}
	}
	p.clearReview()
}

// A failed save still owns its draft while offering Retry. A committed
// result can legitimately refer to the generation the write just replaced.
func (p *Model) HasPendingDraft() bool {
	return p.Step == "edit" || p.Step == "review" || p.Step == "result" && !p.Applied
}

func (p *Model) InvalidateStaleDraft(installed bool, generation string, locale i18n.Localizer) bool {
	if p.Core != nil && (!installed || p.Core.generation != generation) {
		// Drop private upstream addresses and any approval tied to the old generation.
		p.Core, p.Access = &CoreDraft{}, accessDraft{}
		p.clearReview()
		p.Step, p.Focus, p.Problem = "stale", "ports.done", ""
		p.Viewport.GotoTop()
		return true
	}
	if (p.Kind == "auth" || p.Kind == "control") &&
		(!installed || p.Access.Generation != generation) {
		p.Access = accessDraft{}
		p.clearReview()
		p.Step, p.Focus, p.Problem = "load-error", "ports.retry", locale.T("diagnostic.settings.editChanged")
		return true
	}
	return false
}

func (p *Model) DiscardDraft() {
	p.Open = false
	p.Viewport.SetContent("")
	p.StartConflict = nil
	p.Core = nil
	p.Access = accessDraft{}
	p.Terminal, p.BypassOriginal, p.TUN = TerminalDraft{}, proxy.BypassRules{}, TUNDraft{}
	p.clearReview()
}

// A delayed click can still refer to the previous screen. Only an
// uncommitted result can offer another attempt to write.
func (p *Model) AcceptsAction(id string) bool {
	if !p.Open {
		return false
	}
	if p.StartConflict != nil || id == "ports.cancel" {
		return true
	}
	switch p.Step {
	case "review":
		return id == "ports.back" || id == "ports.apply"
	case "result":
		if p.Kind == "bypass" {
			return id == "bypass.refresh"
		}
		return id == "ports.done" || id == "ports.retry" && !p.Applied
	case "load-error":
		return id == "ports.retry"
	case "stale":
		return id == "ports.done"
	}
	return id != "ports.back" && id != "ports.apply" && id != "ports.retry"
}

var warningKeys = [...]string{
	app.WarnRestart:        "ports.restart_warning",
	app.WarnRotateSecret:   "ports.replaceKey",
	app.WarnOpenLAN:        "ports.openLAN",
	app.WarnLastListener:   "ports.lastListener",
	app.WarnDenyAllSources: "ports.denyAllSources",
	app.WarnRequireAuth:    "ports.requireAuth",
	app.WarnLastUser:       "ports.lastUser",
	app.WarnBypassAuth:     "ports.bypassAuth",
}

// warningLabels translates the prepared plan into localizable warning keys.
func warningLabels(plan app.RuntimeSettingsPlan) []string {
	var keys []string
	for _, warning := range plan.Warnings() {
		keys = append(keys, warningKeys[warning])
	}
	return keys
}
