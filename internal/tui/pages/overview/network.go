package overview

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func overviewNetworkCard(o View, width int) cardBlock {
	inner := overviewInnerWidth(width)
	tr, network := o.Locale.T, o.network()
	title, detail := tr("dashboard.overview.network"), ""
	id := "network.configure"
	if !network.CanConfigure() {
		id = ""
	}
	if _, status := o.coreStatus(); status == "OFF" {
		hint := "  " + tr("runtime.status.stopped")
		if ansi.StringWidth(title+hint)+headingLinkSpace <= inner {
			detail = theme.Render(hint, theme.Muted, theme.Panel, o.Dim)
		}
	}
	title = o.Icons.CardTitle(widget.CardNetwork, title, inner-headingLinkSpace-ansi.StringWidth(detail))
	heading := overviewLinkHeading(o, inner, title, detail, id)
	terminal := network.TerminalStatus()
	rows := []networkRow{
		o.networkRow("terminal.toggle", networkview.TerminalDetails, tr("terminal.title"), terminal),
		o.networkRow("system.toggle", networkview.SystemDetails, tr("dashboard.field.systemProxy"), network.DesktopStatus()),
		o.networkRow("tun.toggle", networkview.TUNDetails, network.TUNLabel(), network.TUNStatus()),
	}
	for i, key := range []string{"dashboard.network.terminalShort", "dashboard.network.desktopShort"} {
		if !rows[i].fits(inner) {
			rows[i].name = tr(key)
		}
	}
	if !rows[0].fits(inner) && terminal.Waiting && !terminal.Toggle.Pending && o.Snapshot.TerminalProxy.State == "pending" {
		terminal.Message = tr("dashboard.network.pendingShort")
		rows[0] = o.networkRow("terminal.toggle", networkview.TerminalDetails, rows[0].name, terminal)
	}
	body, areas := overviewNetworkBody(o, rows, inner, o.overviewPairedBodyHeight(heading))
	return overviewPanel(o, width, heading, body, nil, areas...)
}

// An unavailable switch reserves exactly the same cells as a live one,
// without adding a focus stop or a pointer target.
type networkRow struct {
	name, state, slider string
	hideState           bool
	detail              string
	detailWidth         int
	id, hint            string
	surface             string
}

func (o View) networkRow(id, detail, name string, c widget.StatusControl) networkRow {
	o.Focus = o.PointerFocus.Keyboard(o.Focus)
	text, color := c.Summary()
	switching := c.Toggle.Pending || c.Waiting
	if o.Icons == widget.BasicIcons {
		// Basic mode keeps settled on/off labels out of the compact row. A
		// transition remains useful feedback and belongs in the shared state
		// column just like it does on the settings page.
		if switching {
			text = c.Label()
		} else {
			text = ""
		}
	}
	// Keep the last observed position while a write uses its own pending
	// marker.
	track := widget.Switch{On: c.Toggle.On, Disabled: !c.Toggle.Enabled(), Pending: c.Toggle.Pending}
	row := networkRow{name: name, surface: theme.Panel, hideState: text == ""}
	// Keep the detail icon and its column while an operation is running. The
	// action is removed separately below so the card does not reflow when the
	// page enters its busy state.
	if o.networkDetailVisible(detail) {
		row.detail = detail
		row.detailWidth = o.Icons.SlotWidth(widget.IconAdjust)
	}
	if track.Enabled() {
		row.id = id
		if id == "system.toggle" && c.Toggle.On {
			row.hint = "system.disable"
		}
	}
	focused := o.Focus != "" && (o.Focus == row.id || o.Focus == row.detail)
	if focused && !o.Dim && !o.PlainButtons && !o.Monochrome && o.OpenSelect == "" {
		row.surface = theme.SettingsRowHighlight
	}
	row.state = theme.Render(text, color, row.surface, o.Dim)
	row.slider = track.View(o.switchOptions(id, row.surface))
	return row
}

func (o View) NetworkFocus() string {
	switch o.Focus {
	case "terminal.toggle", "system.toggle", "tun.toggle":
		if control, ok := o.Switch(o.Focus); ok && control.Enabled() {
			return o.Focus
		}
	case networkview.TerminalDetails, networkview.SystemDetails, networkview.TUNDetails:
		if o.networkDetailAvailable(o.Focus) {
			return o.Focus
		}
	case "network.configure":
	default:
		return o.Focus
	}
	if o.network().CanConfigure() {
		return "network.configure"
	}
	return "overview.card.dashboard.overview.network"
}

func (o View) HasNetworkDetails() bool {
	return !o.StateUnavailable && o.network().CanOpenSettings()
}

// networkDetailVisible describes the read-only presentation of a settings
// entry. A foreground operation must not remove its icon or reserved column.
func (o View) networkDetailVisible(id string) bool {
	if !o.HasNetworkDetails() {
		return false
	}
	for _, detail := range o.network().Details() {
		if detail.ID == id {
			return true
		}
	}
	return false
}

// networkDetailAvailable is the input-facing form of visibility. Busy pages
// keep the detail affordance painted, but do not expose a clickable target.
func (o View) networkDetailAvailable(id string) bool {
	return !o.Busy && o.networkDetailVisible(id)
}
