package routemode

import (
	"cmp"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func Observed(s app.Snapshot) string {
	if s.Service.Active && s.ServiceError == "" && s.APIError == "" && s.Mode.Error == "" && mihomo.ValidMode(s.Mode.Actual) {
		return s.Mode.Actual
	}
	return ""
}

func Control(s app.Snapshot, locale i18n.Localizer) widget.Segmented {
	control := widget.Segmented{Size: widget.SegmentedComfortable, Selected: "mode." + cmp.Or(Observed(s), s.Mode.Desired)}
	for _, mode := range []string{"rule", "global", "direct"} {
		control.Items = append(control.Items, widget.Segment{ID: "mode." + mode, Label: locale.T("dashboard.mode." + mode)})
	}
	return control
}

func Labels(s app.Snapshot, locale i18n.Localizer) (saved, running string) {
	label := func(mode string) string {
		if !mihomo.ValidMode(mode) {
			return locale.T("dashboard.status.unknown")
		}
		return Label(mode, locale)
	}
	return locale.T("dashboard.control.savedMode", label(s.Mode.Desired)),
		locale.T("dashboard.control.runningMode", label(Observed(s)))
}

func Label(mode string, locale i18n.Localizer) string {
	switch mode {
	case "rule", "global", "direct":
		return locale.T("dashboard.mode." + mode)
	default:
		return layout.Clean(mode)
	}
}
