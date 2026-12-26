package settings

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Desktop, shell and host each report their own management capability.
func NetworkCard(o Options, width int) Card {
	tr, s := o.Locale.T, o.Snapshot
	network := networkview.State{Snapshot: s, Locale: o.Locale, PendingOperation: o.PendingOperation, Busy: o.Busy, StateUnavailable: o.StateUnavailable}
	enabled := network.CanConfigure()
	var rows []settingsRow
	for _, detail := range network.Details() {
		var label string
		var control widget.StatusControl
		var toggleID string
		switch detail.Kind {
		case "terminal":
			label, control, toggleID = tr("terminal.title"), network.TerminalStatus(), "terminal.toggle"
		case "system":
			label, control, toggleID = tr("dashboard.field.systemProxy"), network.DesktopStatus(), "system.toggle"
		case "bypass":
			label = tr("network.bypassConfig.title")
			control.Color = theme.Muted
			if o.StateUnavailable {
				control.Message = tr("dashboard.status.unknown")
			} else if count := s.BypassRules.Count(); count > 0 {
				control.Message = tr("bypass.customCount", count)
			} else {
				control.Message = tr("access.rulesDefault")
			}
		case "tun":
			label, control, toggleID = network.TUNLabel(), network.TUNStatus(), "tun.toggle"
		}
		if toggleID != "" {
			control.Toggle.Disabled = control.Toggle.Disabled || !enabled
			note, noteColor := "", ""
			showNote := control.Toggle.Pending || control.Waiting || control.Color == theme.Warning || control.Color == theme.Error
			switch detail.Kind {
			case "terminal":
				issue := network.TerminalIssue()
				showNote = showNote || issue.Reason != "" && issue.Reason != "network.manualConfig.noPort"
			case "tun":
				showNote = showNote || network.TUNRoutingUnknown()
			}
			if control.Message != "" && showNote {
				note, noteColor = control.Label(), control.Color
			}
			rows = append(rows, settingsRow{
				label: label, middle: note, middleColor: noteColor, control: settingsSwitch, switchValue: control.Toggle, rightAlign: true,
				configAction: detail.ID,
				actions: []action{
					{id: detail.ID, label: o.Icons.Glyph(widget.IconAdjust), enabled: enabled},
					{id: toggleID, enabled: control.Toggle.Enabled()},
				},
			})
			continue
		}
		status, ink := control.Summary()
		rows = append(rows, settingsRow{label: label, control: settingsLink, rightAlign: true, color: ink,
			actions: []action{{id: detail.ID, label: status + " " + settingsDetailChevron, enabled: enabled}}})
	}
	if len(rows) == 0 {
		return Card{}
	}
	return settingsSection(o, width, "settings.network", rows)
}

func AccessRulesSummary(s app.RuntimeSettings, locale i18n.Localizer) string {
	if s.LANAllowedIPs == mihomo.DefaultLANAllowedIPs && s.LANDisallowedIPs == "" {
		return locale.T("access.rulesDefault")
	}
	if s.DeniesAllSources() {
		return locale.T("access.rulesDenyAll")
	}
	return locale.T("access.rulesCounts", len(strings.Fields(s.LANAllowedIPs)), len(strings.Fields(s.LANDisallowedIPs)))
}
