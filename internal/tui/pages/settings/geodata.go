package settings

import "github.com/charmbracelet/x/ansi"

const GeoID = "settings.geoMaintenance"

// GeoAction identifies the same operation on the button and in the footer.
func GeoAction(active, pending bool) string {
	switch {
	case active && pending:
		return "geo.action.stopWaiting"
	case pending:
		return "geo.action.cancelPreparation"
	case active:
		return "geo.action.update"
	default:
		return "geo.action.prepare"
	}
}

func geoMaintenanceRow(o Options, width int) settingsRow {
	s := o.Snapshot.Service
	pending := o.PendingOperation == GeoID
	available := s.State == "active" && s.Active || !s.Active && s.PID == 0 && (s.State == "inactive" || s.State == "failed")
	label := o.Locale.T(GeoAction(s.Active, pending))
	enabled := o.Snapshot.Installed && (pending || !o.Busy && available)
	if ansi.StringWidth(label)+8 > width {
		// A link can wrap the full action label without clipping the button.
		return settingsRow{label: label, control: settingsLink,
			actions: []action{{id: GeoID, label: o.Icons.Glyph(settingsDetailChevron), enabled: enabled}}}
	}
	return settingsRow{label: o.Locale.T("settings.geoGroup"), control: settingsTrailing,
		actions: []action{{id: GeoID, label: label, enabled: enabled}}}
}
