package settings

import (
	"strconv"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

var coreLogLevelItems = []widget.MenuItem{
	{ID: "debug", Label: "debug"},
	{ID: "info", Label: "info"},
	{ID: "warning", Label: "warning"},
	{ID: "error", Label: "error"},
	{ID: "silent", Label: "silent"},
}

const AllowLANToggleID = "settings.allowLAN.toggle"
const ExternalControlToggleID = "settings.externalControl.toggle"

type Tab int

const (
	Access Tab = iota
	Network
	Resources
)

var coreSettingsTabs = [...]string{"settings.tab.access", "settings.tab.network", "settings.tab.resources"}

// Lay tabs out from the left at their label widths. The underline identifies
// the open pane independently of the pointer and keyboard focus.
func settingsTabs(o Options, width, inset int) layout.Block {
	const minGap, maxGap = 2, 4
	inner := width - 2*inset
	tabs := widget.Tabs{
		Variant: widget.LineTabs, Inset: inset,
		Selected: o.Tab.ID(), Focused: o.Focus, Plain: o.Monochrome, Dim: o.Dim,
	}
	total := 0
	for _, id := range coreSettingsTabs {
		label := o.Locale.T(id)
		total += ansi.StringWidth(label)
		tabs.Items = append(tabs.Items, widget.Tab{ID: id, Label: label})
	}
	gaps := len(tabs.Items) - 1
	gap := minGap
	if total+minGap*gaps <= inner {
		gap = min(maxGap, (inner-total)/gaps)
	} else {
		for i := range tabs.Items {
			tabs.Items[i].Label = o.Locale.T(tabs.Items[i].ID + ".compact")
		}
	}
	tabs.Gap = gap
	return tabs.Layout(width)
}

func Mihomo(o Options, width int) Card {
	const title = "settings.mihomo"
	if !o.Snapshot.Installed {
		return Card{}
	}
	// Match the tallest pane at this width, including any wrapping. Copy hit
	// regions from the selected pane only.
	var selected Card
	var heights [spacingLevels]int
	for tab := range coreSettingsTabs {
		card := settingsSection(o, width, title, coreSettingsRows(o, Tab(tab), width))
		for level, height := range card.heights {
			heights[level] = max(heights[level], height)
		}
		if Tab(tab) == o.Tab {
			selected = card
		}
	}
	selected.heights = heights
	selected.padding = heights[compact] - len(selected.Lines)
	for range selected.padding {
		selected.Lines = append(selected.Lines, selected.Lines[0])
	}
	return selected
}

func proxyPortSummary(runtime app.RuntimeSettings, locale i18n.Localizer) string {
	listeners := runtime.SupportedListeners()
	for _, port := range []int{runtime.MixedPort, listeners.HTTPPort, listeners.SOCKSPort} {
		if port > 0 && port <= 65535 {
			return strconv.Itoa(port)
		}
	}
	// Transparent listeners aren't interchangeable with a regular proxy.
	if port := listeners.RedirPort; port > 0 && port <= 65535 {
		return "Redirect " + strconv.Itoa(port)
	}
	if port := listeners.TProxyPort; port > 0 && port <= 65535 {
		return "TProxy " + strconv.Itoa(port)
	}
	return locale.T("settings.portsDisabled")
}

func coreSettingsRows(o Options, tab Tab, width int) []settingsRow {
	tr, s := o.Locale.T, o.Snapshot
	p := s.CoreSettings
	enabled := s.Installed && !o.Busy && !o.StateUnavailable
	toggle := func(id string) settingsRow {
		return o.switchRow(id, tr(id))
	}
	withTip := func(row settingsRow, hint string) settingsRow {
		row.tip = layout.Tooltip{Owner: row.actions[0].id, Text: tr(hint), HasConfigKey: true}
		return row
	}
	selectRow := func(id string) settingsRow {
		row := settingsSelectRow(o, id, tr(id))
		row.actions[0].enabled = enabled
		return row
	}
	link := func(id, label, value string) settingsRow {
		return settingsRow{label: label, control: settingsLink, actions: []action{{id: id, label: value, enabled: enabled}}}
	}
	detail := func(id, value string) settingsRow {
		return withTip(link(id, tr(id), value+" "+o.Icons.Glyph(settingsDetailChevron)), id+".tooltip")
	}
	rows := []settingsRow{{control: settingsTabStrip}}
	switch tab {
	case Access:
		runtime := s.RuntimeSettings
		summary := proxyPortSummary(runtime, o.Locale)
		allowLAN := settingsRow{
			label:        tr("settings.allowLAN"),
			tip:          layout.Tooltip{Owner: "settings.allowLAN", Text: tr("settings.allowLAN.tooltip"), HasConfigKey: true},
			control:      settingsSwitch,
			switchValue:  widget.Switch{On: runtime.AllowLAN, Disabled: !enabled},
			configAction: "settings.allowLAN",
			actions: []action{
				{id: "settings.allowLAN", label: o.Icons.Glyph(widget.IconAdjust), enabled: enabled},
				{id: AllowLANToggleID, enabled: enabled},
			},
		}
		rows = append(rows, o.group("settings.proxyInbound"),
			link("runtime-settings", tr("settings.proxyPorts"), summary+" "+o.Icons.Glyph(settingsDetailChevron)),
			allowLAN,
			detail("settings.accessRules", AccessRulesSummary(runtime, o.Locale)))
		var users string
		switch runtime.ProxyUserCount {
		case 0:
			users = tr("settings.authNotConfigured")
		case 1:
			users = tr("settings.authOneUser")
		default:
			users = tr("settings.authUserCount", runtime.ProxyUserCount)
		}
		rows = append(rows, detail("settings.proxyAuth", users))
		userinfo := ""
		if runtime.ProxyUserCount > 0 {
			userinfo = tr("settings.proxyUserinfo")
		}
		if address := runtime.ProxyAddress(userinfo); address != "" {
			rows = append(rows, settingsRow{
				label: tr("settings.proxyAddress"), value: o.Locale.ProxyAddress(address), control: settingsAddress,
				actions: []action{{id: "settings.copyProxyAddress", label: o.Icons.Glyph(widget.IconCopy), enabled: enabled}},
			})
		}
		externalControl := settingsRow{
			label:        tr("settings.externalControl"),
			tip:          layout.Tooltip{Owner: "settings.externalControl", Text: tr("settings.externalControl.tooltip"), HasConfigKey: true},
			control:      settingsSwitch,
			switchValue:  widget.Switch{On: runtime.ExternalControlEnabled(), Disabled: !enabled},
			configAction: "settings.externalControl",
			actions: []action{
				{id: "settings.externalControl", label: o.Icons.Glyph(widget.IconAdjust), enabled: enabled},
				{id: ExternalControlToggleID, enabled: enabled},
			},
		}
		rows = append(rows, o.group("settings.controlAPI"), externalControl)
	case Network:
		ipv6 := withTip(toggle("settings.ipv6"), "settings.ipv6.tooltip")
		if s.TUN {
			ipv6 = settingsRow{label: ipv6.label, tip: ipv6.tip, control: settingsReadOnly, value: tr("settings.tunIPv6On")}
		}
		keepAlive := tr("dashboard.control.off")
		if p.KeepAlive().Enabled {
			keepAlive = tr("dashboard.control.on")
		}
		rows = append(rows, o.group("settings.networkGroup"), ipv6,
			withTip(toggle("settings.bypassChina"), "settings.bypassChina.tooltip"),
			withTip(toggle("settings.tcpConcurrent"), "settings.tcpConcurrent.tooltip"),
			detail("settings.tcpKeepAlive", keepAlive),
			withTip(toggle("settings.unifiedDelay"), "settings.unifiedDelay.tooltip"),
			o.group("settings.dnsGroup"),
			detail("settings.dnsOverride", dnsSummary(o)),
			withTip(toggle("settings.storeFakeIP"), "settings.fakeIPHint"))
	case Resources:
		const interval = "settings.geoUpdateInterval"
		_, value, editable := NumberSetting(interval, p)
		label, display := "  "+tr(interval), tr("settings.hours", value)
		timing := settingsRow{label: label, value: display, control: settingsReadOnly}
		if editable {
			timing = link(interval, label, display)
		}
		rows = append(rows, o.group("settings.runtimeGroup"),
			selectRow("settings.logLevel"), withTip(selectRow("settings.findProcessMode"), "settings.processHint"),
			o.group("settings.resourceGroup"), withTip(toggle("settings.etagSupport"), "settings.etagHint"),
			withTip(toggle("settings.geoAutoUpdate"), "settings.geoAutoUpdate.tooltip"), timing,
			withTip(selectRow("settings.geodataLoader"), "settings.geodataLoader.tooltip"), geoMaintenanceRow(o, width))
	}
	for i, row := range rows {
		if (!s.Installed || o.StateUnavailable) && row.control != settingsTabStrip && row.control != settingsGroup {
			rows[i] = settingsRow{label: row.label, tip: row.tip, value: "—", control: settingsReadOnly}
		}
		rows[i].rightAlign = true
	}
	return rows
}

func dnsSummary(o Options) string {
	dns := o.Snapshot.DNSOverride
	if !dns.Enabled {
		return o.Locale.T("settings.dnsInherited")
	}
	switch dns.EnhancedMode {
	case "fake-ip":
		return "Fake-IP"
	case "redir-host":
		return "Redir-Host"
	}
	return o.Locale.T("settings.dnsApplied")
}

func CopyAddressHint(accounts int, plain string) string {
	if accounts > 0 {
		return "settings.copyProxyAddress"
	}
	return plain
}
