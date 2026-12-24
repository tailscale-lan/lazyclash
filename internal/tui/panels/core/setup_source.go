package core

import (
	"runtime"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (d *builder) installOptions(title string) {
	w := d.Model
	heading := theme.Render(lipgloss.NewStyle().Bold(true).Render(title), theme.PageTitleForeground, theme.Panel, d.Controls.Dim)
	status := theme.Render(d.Status, d.StatusColor, theme.Panel, d.Controls.Dim)
	if reason := d.Issue; reason != "" {
		d.Lines = append(d.Lines, layout.Pair(heading, status, d.width))
		d.Blank()
		d.line(reason, theme.Warning)
		return
	}
	d.installIntro(heading, status)
	if !d.tight && d.wideRows == 0 {
		platform := platformName() + " · " + corestatus.ManagerLabel(d.Locale, d.Snapshot.Capabilities)
		if d.Guided && ansi.StringWidth(platform) > d.width {
			platform = strings.Replace(platform, " / ", "/", 1)
		}
		// Reuse the platform row during preflight to keep the action in place.
		if d.Guided && d.Preparing != "" {
			platform = d.Preparing
		}
		if d.Guided && ansi.StringWidth(platform) <= d.width {
			d.Blank()
		}
		d.line(platform, theme.Muted)
		if d.roomy || !d.Guided && d.width >= 42 {
			d.Blank()
		}
		d.line(strings.Repeat("─", d.width), theme.Divider)
	}
	if err := d.Snapshot.ReleaseDownloadDiagnostic; err != nil {
		d.line(layout.Clean(d.Locale.Error(err)), theme.Warning)
		d.Blank()
	}
	stable := !w.LocalMode && !w.Specific
	failed := stable && w.FailedKind == "install-check" && w.Problem != ""
	d.installFields(failed)
	if stable {
		if failed {
			actions := []modal.Action{
				{ID: "change-route", Label: d.Locale.T("dashboard.setup.changeRoute")},
				{ID: "choose-file", Label: d.Locale.T("dashboard.setup.chooseFile")},
				{ID: "resolve", Label: d.Locale.T("wizard.retry")},
			}
			if d.wideRows != 0 {
				d.Blank()
				d.line(d.Locale.T("dashboard.setup.versionCheckFailed"), theme.Warning)
				d.wideFooter(d.buttonGroup(actions, true))
				return
			}
			notice := builder{SetupView: d.SetupView, width: d.width - 1}
			// Start the message at the first button face, after its focus gutter.
			notice.line(" "+d.Locale.T("dashboard.setup.versionCheckFailed"), theme.Warning)
			notice.Blank()
			notice.buttons(actions...)
			marker := layout.Block{Lines: make([]string, len(notice.Lines))}
			for i := range marker.Lines {
				marker.Lines[i] = theme.Render("▌", theme.Warning, theme.Panel, false)
			}
			d.Blank()
			d.Append(widget.Join(0, marker, notice.Block))
		} else if !d.Busy && !d.RouteChanged && !d.Form.Checking && w.UpdateCheck.LatestVersion == "" && w.Problem == "" {
			d.control("resolve", d.Locale.T("wizard.version.check_again"))
		}
	}
	if d.Preparing != "" && !d.Guided {
		d.line(d.Preparing, theme.Muted)
	}
	if w.Problem != "" && w.FailedKind != "install-check" {
		d.line(layout.Clean(w.Problem), theme.Error)
		if w.FailedKind != "save-network" {
			var actions []modal.Action
			if !w.LocalMode {
				actions = append(actions, modal.Action{ID: "network", Label: d.Locale.T("dashboard.setup.changeRoute")})
			}
			d.buttons(append(actions, modal.Action{ID: "resolve", Label: d.Locale.T("wizard.retry")})...)
		}
	}
	if w.InstallCancelled {
		d.Blank()
		d.line(d.Locale.T("dashboard.setup.installCancelled"), theme.Muted)
	}
	if d.wideRows != 0 {
		if d.Preparing != "" {
			d.Blank()
			d.line(d.Preparing, theme.Accent)
		}
		d.wideFooter(d.buttonGroup([]modal.Action{d.installButton()}, true))
	}
}

func platformName() string {
	osName := runtime.GOOS
	if osName == "linux" {
		osName = "Linux"
	}
	return osName + " / " + release.RecommendedVariant()
}

func (d *builder) installIntro(heading, status string) {
	if ansi.StringWidth(heading+status) < d.width {
		d.Lines = append(d.Lines, layout.Pair(heading, status, d.width))
	} else {
		d.Lines = append(d.Lines, heading, status)
	}
	if d.wideRows != 0 {
		return
	}
	if d.roomy {
		d.Blank()
	}
	d.sourceHint()
	if d.tight {
		d.line(d.Locale.T("dashboard.setup.manualStart"), theme.Muted)
	}
}

func (d *builder) sourceHint() {
	hint := "dashboard.setup.sourceHelp"
	switch {
	case d.Model.LocalMode:
		hint = "dashboard.setup.localHelp"
	case d.Model.Specific:
		hint = "dashboard.setup.pinnedHelp"
	}
	d.line(d.Locale.T(hint), theme.Muted)
}

func (d *builder) installButton() modal.Action {
	label := d.Locale.T("wizard.download_install")
	if d.Model.LocalMode {
		label = d.Locale.T("dashboard.setup.installLocal")
	}
	if d.Model.UsesBundle() {
		label = d.Locale.T("dashboard.setup.installBundled")
	}
	return modal.Action{ID: "install", Label: label}
}

func (d *builder) installFields(failed bool) {
	action := builder{SetupView: d.SetupView, width: d.width}
	// A failed lookup gives its footer to the recovery actions.
	if d.wideRows == 0 || failed {
		action.buttons(d.installButton())
	}
	form := d.Form
	form.Width = d.width
	form.Controls.Dim, form.Compact = d.Controls.Dim, d.Guided
	showHint := d.wideRows != 0 && !failed && d.Preparing == "" && d.Model.Problem == "" && !d.Model.InstallCancelled
	if showHint && !d.Model.LocalMode && !d.Model.Specific {
		form.SourceHint = d.Locale.T("dashboard.setup.sourceHelp")
	}
	d.Append(form.render(action.Block))
	if showHint && form.SourceHint == "" {
		d.Blank()
		d.sourceHint()
	}
	if !d.tight && len(action.Lines) > 0 {
		d.line(d.Locale.T("dashboard.setup.manualStart"), theme.Muted)
	}
}
