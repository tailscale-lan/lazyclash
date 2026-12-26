package core

import (
	"fmt"
	"runtime"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// View renders the active core-management dialog. Source fields use the
// same model as inline installation. The caller owns the download editor.
type View struct {
	Model                    *Model
	Snapshot                 *app.Snapshot
	Observed                 bool
	Rows                     modal.Rows
	Form                     SourceForm
	Bar                      widget.Progress
	Spinner, Message, Method string
}

func (v View) Document(d modal.Document) (modal.Document, []modal.Action, string) {
	w := v.Model
	title := d.Locale.T("wizard.title")
	if w.Upgrading {
		title = d.Locale.T("core_update.title")
	} else if w.Replacing {
		title = d.Locale.T("wizard.replace_title")
	}
	switch w.Step {
	case Remove:
		return v.removal(d)
	case Manage:
		return v.management(d)
	case Source:
		return v.source(d, title)
	case Confirm:
		if w.Replacing {
			return v.replacementReview(d)
		}
		p := w.Plan
		d.Label(d.Locale.T("wizard.review"))
		d.Blank()
		d.Pair(d.Locale.T("wizard.step.core"), "Mihomo")
		d.Pair(d.Locale.T("wizard.step.version"), p.Release.Version)
		platform := p.Release.Platform
		if platform == "" {
			platform = runtime.GOOS + "/" + runtime.GOARCH
		}
		d.Pair(d.Locale.T("wizard.platform"), platform)
		d.Pair(d.Locale.T("dashboard.setup.manager"), corestatus.ManagerLabel(d.Locale, v.Snapshot.Capabilities))
		d.Pair(d.Locale.T("wizard.asset"), p.Release.Asset)
		d.Pair(d.Locale.T("wizard.install_path"), p.ActualPath)
		current := p.ExistingVersion
		if current == "" {
			current = d.Locale.T("wizard.none")
		}
		d.Pair(d.Locale.T("wizard.existing_version"), current)
		if p.RunningVersion != "" {
			d.Pair(d.Locale.T("wizard.running_current"), p.RunningVersion)
		}
		d.Pair(d.Locale.T("wizard.operation"), operationLabel(d.Locale, p.Operation))
		if p.DiskKnown {
			d.Pair(d.Locale.T("wizard.disk_space"), byteSize(d.Locale, int64(p.FreeBytes)))
		} else {
			d.Pair(d.Locale.T("wizard.disk_space"), d.Locale.T("wizard.disk_unknown"))
		}
		d.Pair(d.Locale.T("wizard.permissions"), d.Locale.T("wizard.permissions_current"))
		d.Pair(d.Locale.T("wizard.download_source"), v.Method)
		if p.Local != "" {
			d.Pair(d.Locale.T("wizard.binary_source"), d.Locale.T("wizard.local.verification"))
		} else {
			d.Pair(d.Locale.T("wizard.verification"), d.Locale.T("wizard.verification.download"))
			d.Line(d.Locale.T("wizard.verification.no_signature"))
		}
		for _, s := range p.Warnings {
			d.Line(theme.Render(layout.Clean(d.Locale.Detail(s)), theme.Warning, theme.ModalBackground, false))
		}
		if p.ExistingVersion != "" && p.ExistingVersion == p.Release.Version {
			v.reinstallRow(&d, d.Locale.T("wizard.reinstall"))
		}
		d.Blank()
		d.Control("network", d.Locale.T("wizard.network.title"), w.Focus, widget.ButtonModalSecondary)
		d.Line(d.Locale.T("wizard.confirm_boundary"))
		if p.BlockedReason != "" {
			d.Blank()
			d.Line(theme.Render(d.Locale.T("wizard.cannot_install", layout.Clean(d.Locale.Diagnostic(p.BlockedReason, p.BlockedDiagnostic))), theme.Error, theme.ModalBackground, false))
		}
		if w.Problem != "" {
			d.Line(theme.Render(layout.Clean(w.Problem), theme.Error, theme.ModalBackground, false))
		}
		install := d.Locale.T("wizard.install")
		if p.Operation == "use existing" {
			install = d.Locale.T("wizard.use_existing")
		}
		buttons := []modal.Action{{ID: "back", Label: d.Locale.T("wizard.back")}}
		if p.BlockedReason == "" {
			buttons = append(buttons, modal.Action{ID: "install", Label: install})
		}
		return d, buttons, title
	case Installing:
		label := StageLabel(d.Locale, w.Progress.Stage)
		if w.Cancelling {
			label = d.Locale.T("wizard.cancelling")
		}
		d.Label(label)
		d.Blank()
		if w.Upgrading {
			d.Pair(d.Locale.T("wizard.step.version"), w.UpgradeCheck.LatestVersion)
		} else {
			d.Pair(d.Locale.T("wizard.step.version"), w.Plan.Release.Version)
			d.Pair(d.Locale.T("wizard.asset"), w.Plan.Release.Asset)
		}
		if w.Progress.Stage == "download" || w.Progress.Stage == "geodata" {
			summary := byteSize(d.Locale, w.Progress.Downloaded)
			if w.Progress.Total > 0 {
				summary += " / " + byteSize(d.Locale, w.Progress.Total) + fmt.Sprintf("  %.1f%%", min(100, float64(w.Progress.Downloaded)*100/float64(w.Progress.Total)))
			} else {
				summary += d.Locale.T("wizard.total_unknown")
			}
			d.Line(summary)
			d.Pair(d.Locale.T("wizard.speed"), byteSize(d.Locale, int64(w.Progress.BytesPerSecond))+"/s")
			if w.Progress.Total > 0 {
				bar := v.Bar
				bar.EmptyColor = theme.Border
				d.Line(bar.ViewAs(float64(w.Progress.Downloaded) / float64(w.Progress.Total)))
			} else {
				d.Line(v.Spinner + d.Locale.T("wizard.download_unknown"))
			}
		}
		d.Blank()
		d.Line(layout.Clean(d.Locale.Detail(w.Progress.Detail)))
		if w.Progress.Stage == "geodata" {
			d.Line(d.Locale.T("geo.install.cancelHint"))
		} else {
			d.Line(d.Locale.T("wizard.cancel_boundary"))
		}
		d.Control("details", map[bool]string{false: d.Locale.T("wizard.details_show"), true: d.Locale.T("wizard.details_hide")}[w.Details], w.Focus, widget.ButtonText)
		if w.Details {
			d.Blank()
			for _, s := range w.Logs {
				d.Line(theme.Render(layout.Clean(s), theme.Muted, theme.ModalBackground, false))
			}
		}
		return d, []modal.Action{{ID: "cancel", Label: d.Locale.T("wizard.cancel")}}, title
	case Result:
		if w.Upgrading {
			return v.upgradeResult(d)
		}
		if w.Problem != "" {
			d.Line(theme.Render(d.Locale.T("wizard.incomplete"), theme.Error, theme.ModalBackground, false))
			d.Pair(d.Locale.T("wizard.failed_stage"), StageLabel(d.Locale, w.FailedStage))
			d.Line(theme.Render(layout.Clean(w.Problem), theme.Error, theme.ModalBackground, false))
			d.Blank()
			d.Line(d.Locale.T("wizard.retry_boundary"))
			d.Control("network", d.Locale.T("wizard.network.title"), w.Focus, widget.ButtonModalSecondary)
			d.Control("details", map[bool]string{false: d.Locale.T("wizard.details_view"), true: d.Locale.T("wizard.details_hide")}[w.Details], w.Focus, widget.ButtonText)
			if w.Details {
				for _, s := range w.Logs {
					d.Line(theme.Render(layout.Clean(s), theme.Muted, theme.ModalBackground, false))
				}
			}
			done := d.Locale.T("wizard.overview")
			if w.Replacing {
				done = d.Locale.T("core_update.done")
			}
			return d, []modal.Action{{ID: "done", Label: done}, {ID: "retry", Label: d.Locale.T("wizard.retry")}}, title
		}
		d.Line(theme.Render(d.Locale.T("wizard.installed"), theme.Success, theme.ModalBackground, false))
		if geo := w.Result.GeoData; geo != nil {
			d.Line(geo.Summary(d.Locale))
		}
		d.Pair(d.Locale.T("wizard.installed_version"), w.Result.InstalledVersion)
		d.Pair(d.Locale.T("wizard.install_path"), w.Result.ActualPath)
		d.Pair(d.Locale.T("wizard.operation"), operationLabel(d.Locale, w.Result.Operation))
		if w.Result.RunningVersion != "" {
			d.Pair(d.Locale.T("wizard.running_current"), w.Result.RunningVersion)
			if w.Result.RestartRequired {
				d.Line(d.Locale.T("wizard.restart_required"))
			}
		} else if v.Snapshot.Service.Active {
			d.Line(d.Locale.T("wizard.running_preserved"))
		} else {
			d.Line(d.Locale.T("wizard.stopped"))
		}
		d.Line(d.Locale.T("wizard.validated"))
		if w.Replacing {
			return d, []modal.Action{{ID: "done", Label: d.Locale.T("core_update.done")}}, title
		}
		d.Blank()
		d.Control("import", d.Locale.T("wizard.import"), w.Focus, widget.ButtonModalSecondary)
		return d, []modal.Action{{ID: "done", Label: d.Locale.T("wizard.done")}}, title
	}
	return d, []modal.Action{{ID: "cancel", Label: d.Locale.T("wizard.back")}}, title
}

func (v View) source(d modal.Document, title string) (modal.Document, []modal.Action, string) {
	w := v.Model
	if d.Busy {
		d.Line(v.Spinner + " " + layout.Clean(v.Message))
		d.Blank()
	}
	if w.Problem != "" {
		d.Line(theme.Render(layout.Clean(w.Problem), theme.Error, theme.ModalBackground, false))
		d.Blank()
	}
	if err := v.Snapshot.ReleaseDownloadDiagnostic; err != nil {
		d.Line(theme.Render(layout.Clean(d.Locale.Error(err)), theme.Warning, theme.ModalBackground, false))
		d.Blank()
	}
	fields := v.Form.render(layout.Block{})
	for _, hit := range fields.Targets {
		hit.Y += len(d.Lines)
		d.Targets = append(d.Targets, hit)
	}
	d.Lines = append(d.Lines, fields.Lines...)
	label := d.Locale.T("wizard.download_install")
	if w.Replacing {
		label = d.Locale.T("wizard.check_continue")
	} else if w.LocalMode {
		label = d.Locale.T("wizard.install")
	}
	return d, []modal.Action{{ID: "back", Label: d.Locale.T("wizard.back")}, {ID: "install", Label: label}}, title
}

func (v View) reinstallRow(d *modal.Document, label string) {
	mark := "[ ] "
	if v.Model.Reinstall {
		mark = "[x] "
	}
	v.Rows.Choice(d, "reinstall", label, v.Model.Focus, mark, "")
}
