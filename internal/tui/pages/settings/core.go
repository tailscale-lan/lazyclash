package settings

import (
	"cmp"
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func Core(o Options, width int) Card {
	tr, s := o.Locale.T, o.Snapshot
	rows := []settingsRow{coreVersionRow(o)}
	if o.StateUnavailable || !s.Installed {
		return settingsSection(o, width, "settings.core", rows)
	}

	rows = append(rows, settingsRow{
		label: tr("settings.coreManager"), value: corestatus.ManagerLabel(o.Locale, s.Capabilities),
		control: settingsReadOnly, rightAlign: true,
	})
	if corestatus.StopIssue(s, o.Locale) == "" {
		rows = append(rows, settingsAutostart(o))
	}
	rows = append(rows, coreStatusRow(o))
	return settingsSection(o, width, "settings.core", rows)
}

func coreStatusRow(o Options) settingsRow {
	tr, s := o.Locale.T, o.Snapshot
	// Resolve the observed action independently of the settings page's busy lock.
	status, _ := corestatus.Control(s, o.Locale, o.CoreAction, false, o.StateUnavailable)
	status.Icons = o.Icons
	value, color := status.StatusFace()
	row := settingsRow{label: tr("settings.coreStatus"), value: value, color: color,
		control: settingsReadOnly, rightAlign: true}
	if s.GeoRestartPending {
		row.note, row.noteColor = tr("settings.geoRestart"), theme.Warning
	}
	if s.Service.Active && s.ServiceError == "" && NeedsLinger(s) {
		row.note = strings.TrimSpace(row.note + "\n" + tr("settings.sessionLifetime"))
		row.noteColor = cmp.Or(row.noteColor, theme.Muted)
	}
	if !status.Toggle.Enabled() {
		return row
	}
	button := action{id: "start", label: tr("dashboard.settings.start"), enabled: !o.Busy}
	if status.Toggle.On {
		button.id, button.label = "restart", tr("dashboard.action.restart")
		button.primary = button.enabled && s.GeoRestartPending
	}
	row.control, row.actions = settingsTrailing, []action{button}
	return row
}

func coreVersionRow(o Options) settingsRow {
	tr, s := o.Locale.T, o.Snapshot
	coreName := tr("settings.coreVersion")
	if o.StateUnavailable {
		if state := o.InitialSnapshot; state.Title != "" {
			row := settingsRow{label: state.Title, note: state.Detail, control: settingsTrailing, rightAlign: true}
			if state.Error {
				row.actions = []action{{id: state.ActionID, label: state.ActionLabel, enabled: !o.Busy && !state.Disabled, primary: true}}
			}
			return row
		}
		return settingsRow{label: coreName, value: tr("dashboard.status.unknown"), control: settingsReadOnly}
	}
	if !s.Installed {
		if reason := corestatus.InstallIssue(s, o.Locale); reason != "" {
			return settingsRow{label: coreName, value: tr("dashboard.status.notInstalled"), note: reason, control: settingsReadOnly}
		}
		return settingsRow{label: coreName, value: tr("dashboard.status.notInstalled"), note: tr("settings.afterInstall"),
			control: settingsTrailing, rightAlign: true,
			actions: []action{{id: "install", label: tr("dashboard.action.install"), enabled: !o.Busy, primary: true}}}
	}

	version := cmp.Or(layout.Clean(s.Version), tr("dashboard.status.unknown"))
	return settingsRow{label: coreName, control: settingsLink, rightAlign: true,
		actions: []action{{id: "install", label: "Mihomo " + version + " " + o.Icons.Glyph(settingsDetailChevron), enabled: !o.Busy}}}
}

const AutostartID = "autostart.toggle"

func AutostartHint(enabled bool) string {
	if enabled {
		return "dashboard.settings.disableAutostart"
	}
	return "dashboard.settings.enableAutostart"
}

func userSystemd(s app.Snapshot) bool {
	return s.Capabilities.Backend == service.SystemdBackend && s.Capabilities.Scope == "user"
}

func NeedsLinger(s app.Snapshot) bool {
	return userSystemd(s) && s.Service.LingerKnown && !s.Service.Linger
}

func settingsAutostart(o Options) settingsRow {
	tr, s := o.Locale.T, o.Snapshot
	label := tr("settings.autostart")
	if !s.Capabilities.Autostart.Supported {
		return settingsRow{label: label, value: tr("dashboard.status.unsupported"), control: settingsReadOnly, rightAlign: true}
	}
	known := corestatus.AutostartKnown(s)
	row := settingsRow{label: label, value: tr("dashboard.status.unknown"), control: settingsReadOnly, rightAlign: true}
	if known {
		row = o.switchRow(AutostartID, label)
	}
	if userSystemd(s) {
		switch {
		case s.ServiceError != "" || !s.Service.LingerKnown:
			row.label, row.note = tr("settings.automaticStart"), tr("dashboard.settings.lingerUnknown")
		case !s.Service.Linger && known && s.Service.Enabled:
			row.label = tr("settings.automaticStart")
			row.note, row.noteColor = tr("dashboard.settings.lingerLogin"), theme.Warning
		}
	}
	if known && s.Desired.Known && s.Desired.Autostart != s.Service.Enabled {
		row.note = strings.TrimSpace(row.note + "\n" + tr("diagnostic.snapshot.autostartDrift"))
		row.noteColor = theme.Warning
	}
	return row
}
