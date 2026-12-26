package core

import (
	"cmp"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (v View) management(d modal.Document) (modal.Document, []modal.Action, string) {
	w := v.Model
	title := d.Locale.T("wizard.manage.title")
	buttons := []modal.Action{{ID: "back", Label: d.Locale.T("wizard.back")}}
	check, s := w.UpgradeCheck, *v.Snapshot
	checked := !check.CheckedAt.IsZero()
	installed := cmp.Or(layout.Clean(s.Version), d.Locale.T("wizard.unknown"))
	if checked {
		installed = cmp.Or(layout.Clean(check.InstalledVersion), d.Locale.T("wizard.unknown"))
		if check.Status == mihomo.UpdateNotInstalled {
			installed = d.Locale.T("wizard.not_installed")
		}
	}
	serviceKnown := v.Observed && s.ServiceError == "" && s.Service.State != ""
	canUpgrade := v.Model.UpgradeAvailable()
	if canUpgrade {
		latest := theme.Render(layout.Clean(check.LatestVersion), theme.Accent, theme.ModalBackground, false)
		d.Line(installed + " → " + latest + "  " + d.Locale.T("core_update.stable"))
	} else {
		d.Pair(d.Locale.T("wizard.installed_version"), installed)
	}
	serviceStatus := d.Locale.T("dashboard.status.unknown")
	if serviceKnown || s.ServiceError != "" {
		serviceStatus, _ = corestatus.Summary(s, d.Locale)
	}
	d.Pair(d.Locale.T("core_update.service_status"), serviceStatus)
	if serviceKnown && s.Service.Active && s.RunningVersion != installed {
		d.Pair(d.Locale.T("wizard.running_version"), cmp.Or(s.RunningVersion, d.Locale.T("wizard.unknown")))
	}
	if canUpgrade {
		impact := "core_update.impact_unknown"
		if serviceKnown {
			switch {
			case s.Service.State == "active" && s.Service.Active:
				impact = "core_update.impact_running"
			case (s.Service.State == "inactive" || s.Service.State == "failed") && !s.Service.Active:
				impact = "core_update.impact_stopped"
			}
		}
		d.Line(theme.Render(d.Locale.T(impact), theme.Warning, theme.ModalBackground, false))
	} else if checked {
		if check.LatestVersion != "" && check.Status != mihomo.UpdateCurrent {
			d.Pair(d.Locale.T("core_update.latest"), check.LatestVersion)
		}
		if status := updateStatusLabel(d.Locale, check.Status); status != "" {
			d.Line(status)
		}
		if check.InstalledError != "" {
			d.Line(theme.Render(layout.Clean(d.Locale.Diagnostic(check.InstalledError, check.InstalledDiagnostic)), theme.Error, theme.ModalBackground, false))
		}
	}
	if d.Busy {
		d.Blank()
		d.Line(v.Spinner + " " + d.Locale.T("core_update.checking"))
		return d, []modal.Action{{ID: "cancel", Label: d.Locale.T("wizard.cancel")}}, title
	}
	checkLabel := "core_update.check"
	if w.Problem != "" {
		d.Blank()
		d.Line(theme.Render(layout.Clean(w.Problem), theme.Error, theme.ModalBackground, false))
		buttons = append(buttons, modal.Action{ID: "network", Label: d.Locale.T("wizard.network.title")})
		checkLabel = "wizard.retry"
	} else if checked {
		checkLabel = "core_update.recheck"
	}
	buttons = append(buttons, modal.Action{ID: "check-update", Label: d.Locale.T(checkLabel)})
	if canUpgrade {
		buttons = append(buttons, modal.Action{ID: "upgrade", Label: d.Locale.T("core_update.upgrade")})
	}
	v.maintenanceActions(&d)
	return d, buttons, title
}

func (v View) maintenanceActions(d *modal.Document) {
	d.Blank()
	issue := v.Model.RemovalIssue(*v.Snapshot, v.Observed, d.Locale)
	if issue != "" && v.Model.Focus == "remove-core" {
		v.Model.Focus = "back"
	}
	buttonSpec := func(id, label string, kind widget.ButtonKind, focus string) widget.ButtonSpec {
		return widget.ModalFooterButton(id, label, widget.ButtonOptions{Kind: kind,
			Focused: d.Pointer.Keyboard(focus) == id, Hovered: d.Hover == id, Plain: d.Plain})
	}
	manual := buttonSpec("manual-install", d.Locale.T("wizard.manual_install"), widget.ButtonSecondary, v.Model.Focus)
	uninstall := buttonSpec("remove-core", d.Locale.T("settings.remove")+"…", widget.ButtonDanger, v.Model.Focus)
	uninstall.Options.Disabled = issue != ""
	row := widget.FitButtons(d.Width-1, manual, uninstall)
	button := func(b widget.ButtonSpec) layout.Block {
		face := layout.Crop(widget.Button(b.Label, b.Options), d.Width)
		block := layout.Block{Lines: []string{face}}
		if !b.Options.Disabled {
			block.Targets = []layout.Region{{ID: b.ID, W: ansi.StringWidth(face), H: 1}}
		}
		return block
	}
	change, remove := button(row[0]), button(row[1])
	actions := widget.Join(1, change, remove)
	if ansi.StringWidth(actions.Lines[0]) > d.Width {
		actions = change
		actions.Append(remove)
	}
	body := layout.Block{Lines: d.Lines, Targets: d.Targets}
	body.Append(actions)
	d.Lines, d.Targets = body.Lines, body.Targets
	if issue != "" {
		d.Line(theme.Render(issue, theme.Muted, theme.ModalBackground, false))
	}
}

func (v View) upgradeResult(d modal.Document) (modal.Document, []modal.Action, string) {
	w := v.Model
	buttons := []modal.Action{{ID: "done", Label: d.Locale.T("core_update.done")}}
	if w.UpgradeCancelled {
		d.Line(d.Locale.T("core_update.cancelled"))
	} else if w.Problem != "" {
		d.Line(theme.Render(d.Locale.T("core_update.failed"), theme.Error, theme.ModalBackground, false))
		d.Pair(d.Locale.T("wizard.failed_stage"), StageLabel(d.Locale, w.FailedStage))
		d.Line(theme.Render(layout.Clean(w.Problem), theme.Error, theme.ModalBackground, false))
		d.Line(d.Locale.T("core_update.retry"))
		buttons = append(buttons, modal.Action{ID: "check-update", Label: d.Locale.T("core_update.recheck")})
	} else {
		d.Line(theme.Render(d.Locale.T("core_update.succeeded"), theme.Success, theme.ModalBackground, false))
		d.Pair(d.Locale.T("wizard.existing_version"), w.UpgradeResult.PreviousVersion)
		d.Pair(d.Locale.T("wizard.installed_version"), w.UpgradeResult.InstalledVersion)
		if w.UpgradeResult.Restarted {
			d.Line(d.Locale.T("core_update.restarted"))
		} else {
			d.Line(d.Locale.T("core_update.stopped"))
		}
	}
	if w.RefreshError != "" {
		d.Blank()
		d.Line(theme.Render(w.RefreshError, theme.Warning, theme.ModalBackground, false))
	}
	if w.Details && len(w.Logs) > 0 {
		d.Blank()
		d.Line(strings.Join(w.Logs, "\n"))
	}
	return d, buttons, d.Locale.T("core_update.title")
}

func (v View) replacementReview(d modal.Document) (modal.Document, []modal.Action, string) {
	p := v.Model.Plan
	title := d.Locale.T("wizard.replace_title")
	buttons := []modal.Action{{ID: "back", Label: d.Locale.T("wizard.back")}}
	if p.ExistingVersion != "" && p.Release.Version != "" {
		target := theme.Render(layout.Clean(p.Release.Version), theme.Accent, theme.ModalBackground, false)
		d.Line(layout.Clean(p.ExistingVersion) + " → " + target)
	}
	switch {
	case p.BlockedReason != "":
		message := d.Locale.Diagnostic(p.BlockedReason, p.BlockedDiagnostic)
		d.Line(theme.Render(layout.Clean(message), theme.Error, theme.ModalBackground, false))
	case p.ExistingVersion == "":
		d.Line(d.Locale.T("core_update.not_installed"))
	case p.Operation == "use existing":
		d.Line(d.Locale.T("wizard.replace_same_version"))
	case p.ServiceActive:
		d.Line(theme.Render(d.Locale.T("wizard.replace_after_restart"), theme.Warning, theme.ModalBackground, false))
	default:
		d.Line(d.Locale.T("wizard.replace_on_start"))
	}
	if p.ExistingVersion != "" && p.ExistingVersion == p.Release.Version {
		d.Blank()
		v.reinstallRow(&d, d.Locale.T("wizard.reinstall_same_version"))
	}
	if d.Busy {
		d.Line(v.Spinner + " " + d.Locale.T("wizard.preflight.checking"))
		return d, buttons, title
	}
	if d.Disabled == nil || !d.Disabled("install") {
		buttons = append(buttons, modal.Action{ID: "install", Label: d.Locale.T("wizard.confirm_replace")})
	}
	return d, buttons, title
}

// Offer removal only for a stable, observed instance.
// The backend checks the reviewed installation and service again under its lock.
func (w *Model) RemovalIssue(s app.Snapshot, observed bool, locale i18n.Localizer) string {
	switch {
	case w.Step == Remove && (s.ServiceName != w.RemovalTarget.ServiceName || s.Capabilities.Scope != w.RemovalTarget.Scope):
		return locale.T("diagnostic.removal.installationChanged")
	case !observed || s.ServiceError != "":
		return locale.T("settings.removeUnknown")
	case !s.Installed:
		return locale.T("runtime.not_installed")
	case !s.Capabilities.Runtime.Supported || (s.Capabilities.Scope != "system" && s.Capabilities.Scope != "user"):
		return locale.T("runtime.management_unavailable")
	case !Running(s) && (s.Service.Active || s.Service.PID != 0 || s.Service.SupervisorPID != 0 ||
		s.Service.State != "inactive" && s.Service.State != "failed"):
		return locale.T("settings.removeUnknown")
	case s.Capabilities.Autostart.Supported && !corestatus.AutostartKnown(s) && s.Service.EnableState != "enabled-runtime":
		return locale.T("settings.removeUnknown")
	}
	return ""
}

func (v View) removal(d modal.Document) (modal.Document, []modal.Action, string) {
	scope := "settings.userService"
	if v.Model.RemovalTarget.Scope == "system" {
		scope = "settings.systemService"
	}
	d.Pair(d.Locale.T(scope), v.Model.RemovalTarget.ServiceName)
	d.Blank()
	d.Line(d.Locale.T("settings.removeEffect"))
	d.Line(d.Locale.T("settings.removeKeep"))
	buttons := []modal.Action{{ID: "cancel", Label: d.Locale.T("wizard.cancel")}}
	if issue := v.Model.RemovalIssue(*v.Snapshot, v.Observed, d.Locale); issue != "" {
		d.Line(theme.Render(issue, theme.Warning, theme.ModalBackground, false))
		v.Model.Focus = "cancel"
	} else {
		buttons = append(buttons, modal.Action{ID: "confirm-removal", Label: d.Locale.T("settings.removeConfirm")})
	}
	return d, buttons, d.Locale.T("settings.remove")
}
