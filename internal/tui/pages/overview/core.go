package overview

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func overviewCoreCard(o View, width int) cardBlock {
	tr := o.Locale.T
	s := o.Snapshot
	style := func(value, color string) string { return theme.Render(layout.Clean(value), color, theme.Panel, o.Dim) }
	control, statusCode := o.coreStatus()
	inner := overviewInnerWidth(width)
	var diagnostics []string
	transition := control.Toggle.Pending
	if !o.StateUnavailable && !transition {
		failedResult := s.Service.Result != "" && s.Service.Result != "success"
		if corestatus.StartLimited(s) {
			// The last process exit code does not describe the rejected start.
			diagnostics = append(diagnostics, style(tr("dashboard.core.startLimit"), theme.Warning))
		} else if failedResult {
			diagnostics = append(diagnostics, style(tr("dashboard.core.serviceResult", layout.Clean(s.Service.Result), s.Service.ExitCode), theme.Warning))
		}
		if s.ServiceError != "" {
			diagnostics = append(diagnostics, style(o.Locale.Diagnostic(s.ServiceError, s.ServiceDiagnostic), theme.Warning))
		}
		if failedResult || s.Service.State == "failed" || s.ServiceError != "" {
			diagnostics = append(diagnostics, style(tr("dashboard.core.doctorHint"), theme.Muted))
		}
	}
	if !s.Installed && !o.StateUnavailable {
		state, color := control.StatusFace()
		lines := append([]string{overviewHeading(o, "Mihomo"), style(state, color)}, diagnostics...)
		title := o.Icons.CardTitle(widget.CardCore, tr("dashboard.overview.service"), inner)
		heading := overviewTextBlock([]string{overviewHeading(o, title)}, inner)
		content := overviewTextBlock(lines, inner)
		content.Blank()
		install := overviewControlButton{id: "core.install", label: tr("dashboard.action.install"), enabled: !o.Busy}
		options := o.buttonOptions(install.id, widget.ButtonPrimary, theme.Panel)
		options.Disabled = !install.enabled
		face := layout.Crop(widget.ButtonWithin(inner, install.label, options), inner)
		footer := layout.Block{Lines: []string{face}}
		if install.enabled && strings.TrimSpace(ansi.Strip(face)) != "" {
			footer.Targets = []layout.Region{{ID: install.id, W: ansi.StringWidth(face), H: 1}}
		}
		return overviewPanel(o, width, heading, content, &footer)
	}
	running := !o.StateUnavailable && s.Service.Active && s.ServiceError == ""
	if running && s.RunningVersion != "" && s.Version != "" && s.RunningVersion != s.Version {
		diagnostics = append(diagnostics, style(tr("dashboard.kernel.running", layout.Clean(s.RunningVersion)), theme.Warning),
			style(tr("dashboard.kernel.installed", layout.Clean(s.Version)), theme.Warning), style(tr("dashboard.core.restartVersion"), theme.Warning))
	}
	if !o.StateUnavailable && s.ServiceError == "" && (s.Service.Active || s.Service.PID != 0) && s.Desired.Known && !s.Desired.Running && !transition {
		diagnostics = append(diagnostics, style(tr("dashboard.core.stopRequested"), theme.Warning))
	}
	if s.Service.State == "inactive" && s.Desired.Known && s.Desired.Running && !transition {
		diagnostics = append(diagnostics, style(tr("dashboard.core.exitHint"), theme.Warning))
	}
	monitorUnavailable := s.APIError != ""
	if o.RuntimeReceived && o.Runtime.State == "ready" {
		if o.Runtime.RunningVersion != "" && (o.Runtime.Traffic != nil || o.Runtime.Memory != nil || o.Runtime.Connections != nil) {
			monitorUnavailable = false
		}
		monitorUnavailable = monitorUnavailable || o.Runtime.Error != "" || o.Runtime.TrafficError != "" || o.Runtime.MemoryError != "" || o.Runtime.ConnectionsError != ""
	}
	if running && monitorUnavailable {
		diagnostics = append(diagnostics, style(tr("dashboard.core.monitorUnavailable"), theme.Warning))
	} else if statusCode == "?" && !o.StateUnavailable {
		diagnostics = append(diagnostics, style(tr("dashboard.core.unknownHint"), theme.Muted))
	}
	if issue := corestatus.StopIssue(s, o.Locale); !o.StateUnavailable && issue != "" {
		diagnostics = append(diagnostics, style(issue, theme.Muted))
	}
	// A saved route can still be selected when the live mode read fails.
	if o.compactSummary && control.Toggle.On && s.Mode.Error != "" {
		diagnostics = append(diagnostics, style(tr("dashboard.overview.mode", tr("dashboard.status.unknown")), theme.Warning))
	}
	heading := coreManagementHeading(o, inner)
	content, rates := o.coreReadings(control, inner)
	content.Append(overviewTextBlock(diagnostics, inner))
	if rates != "" {
		content.Lines = append(content.Lines, rates)
	}
	if o.compactSummary {
		return overviewPanel(o, width, heading, content, nil)
	}
	// Keep the state at the top and service identity at the bottom. Diagnostics
	// take the spare lines first, including both versions when they differ.
	if len(content.Lines) == 1 || (o.overviewCardHeight == 0 && len(diagnostics) > 0) {
		content.Blank()
	}
	version, identity := o.coreDetails(inner, o.overviewPairedBodyHeight(heading)-len(content.Lines))
	if version != "" {
		content.Lines = append(content.Lines, style(version, theme.Muted))
	}
	footer := overviewTextBlock([]string{style(identity, theme.Muted)}, inner)
	return overviewPanel(o, width, heading, content, &footer)
}

func (o View) CoreStartLabel() string {
	if o.Snapshot.Service.State == "failed" {
		return "dashboard.core.retry"
	}
	return "dashboard.core.start"
}

func (o View) coreActionButton(running bool, width int) (face, tooltip string) {
	if o.Icons == widget.NerdIcons {
		options := o.buttonOptions("core.toggle", widget.ButtonIcon, theme.Panel)
		options.Compact = true
		icon, tip := widget.IconResume, "dashboard.action.start"
		options.IconHoverColor = theme.Success
		if running {
			icon, tip = widget.IconStop, "dashboard.action.stop"
			options.IconHoverColor = theme.ButtonDangerForeground
		} else if o.Snapshot.Service.State == "failed" {
			tip = o.CoreStartLabel()
		}
		if options.Focused {
			options.TextColor = options.IconHoverColor
		}
		return widget.Button(o.Icons.Glyph(icon), options), tip
	}
	action, kind := o.CoreStartLabel(), widget.ButtonPrimary
	if running {
		action, kind = "dashboard.core.stop", widget.ButtonSecondary
	}
	return widget.ButtonWithin(width, o.Locale.T(action), o.buttonOptions("core.toggle", kind, theme.Panel)), ""
}

// The observation is read-only. Only a confirmed state offers a separate
// action, and its position is independent of the clock and traffic samples.
func (o View) coreReadings(control widget.StatusControl, inner int) (layout.Block, string) {
	state, color := control.StatusFace()
	if o.Icons == widget.NerdIcons && control.Toggle.Pending && (o.CoreAction == "start" || o.CoreAction == "stop") && o.Spinner != "" {
		// The spinner occupies the action slot without a hit target.
		progress := widget.Button(strings.TrimSpace(o.Spinner), widget.ButtonOptions{
			Kind: widget.ButtonIcon, Compact: true, TextColor: theme.Accent, Surface: theme.Panel, Dim: o.Dim,
		})
		return overviewLabelSlot(o, inner, theme.Render(control.Label(), color, theme.Panel, o.Dim), progress, ""), ""
	}
	label := theme.Render(state, color, theme.Panel, o.Dim)
	var button, tooltip string
	room := inner
	if control.Toggle.Enabled() {
		button, tooltip = o.coreActionButton(control.Toggle.On, inner-ansi.StringWidth(label)-2)
		room -= ansi.StringWidth(button) + 2
	}

	clock := corestatus.Uptime(control, o.Snapshot.Service, o.Now)
	var clockLine, rates string
	if control.Toggle.On && !o.SidebarRates {
		rates = o.coreRates(inner)
	}

	// Keep both rates beside the clock when possible.
	free := room - ansi.StringWidth(state) - 2
	inlineRates := o.compactSummary && rates != "" && free >= coreRatesWidth+2+len(clock)
	if inlineRates {
		free -= coreRatesWidth + 2
	}
	if clock != "" {
		switch {
		case len(clock) <= free:
			label += "  " + theme.Render(clock, theme.Muted, theme.Panel, o.Dim)
		case room < ansi.StringWidth(state):
			// The button needs its own line. Keep the two readings together.
			label += "\n" + theme.Render(clock, theme.Muted, theme.Panel, o.Dim)
		default:
			clockLine = theme.Render(clock, theme.Muted, theme.Panel, o.Dim)
		}
	}
	if inlineRates {
		label = layout.Pad(label, room-ansi.StringWidth(rates)) + rates
		rates = ""
	}
	var row layout.Block
	if button == "" {
		row = overviewTextBlock([]string{label}, inner)
	} else {
		row = overviewLabelSlot(o, inner, label, button, "core.toggle")
		if tooltip != "" && len(row.Targets) != 0 {
			row.Targets[0] = row.Targets[0].WithTooltip(tooltip)
		}
	}
	if clockLine != "" {
		row.Lines = append(row.Lines, clockLine)
		if !o.compactSummary {
			rates = "" // The clock used the spare line above the service identity.
		}
	}
	return row, rates
}

// coreDetails returns the optional version row and the bottom service row.
func (o View) coreDetails(inner, room int) (string, string) {
	if room < 2 || o.StateUnavailable {
		return "", o.coreIdentity()
	}
	version := layout.Crop(layout.Clean(o.Snapshot.Version), inner-len("Mihomo")-2)
	kernel := layout.Pair("Mihomo", version, inner)
	scope := o.coreServiceScope()
	if scope == "" {
		return "", kernel
	}
	manager := corestatus.ManagerName(o.Locale, o.Snapshot.Capabilities)
	return kernel, layout.Pair(scope, manager, inner)
}

func (o View) coreServiceScope() string {
	switch o.Snapshot.Capabilities.Scope {
	case "user":
		return o.Locale.T("settings.userService")
	case "system":
		return o.Locale.T("settings.systemService")
	}
	return ""
}

func (o View) coreIdentity() string {
	if c := o.Snapshot.Capabilities; c.Backend == service.BuiltinBackend {
		return "Mihomo · " + corestatus.ManagerLabel(o.Locale, c)
	}
	if scope := o.coreServiceScope(); scope != "" {
		return "Mihomo · " + scope
	}
	return "Mihomo"
}

// Reserve the widest rounded values so samples cannot move click targets.
const coreRatesWidth = 2*(2+len("1024.0 KiB/s")) + 2

func (o View) coreRates(inner int) string {
	if inner < coreRatesWidth {
		return ""
	}
	down, up, ok := o.TrafficRates()
	if !ok {
		down, up = "—", "—"
	}
	return theme.Render("↑ "+up, theme.TrafficUploadColor, theme.Panel, o.Dim) + "  " +
		theme.Render("↓ "+down, theme.TrafficDownloadColor, theme.Panel, o.Dim)
}

func coreManagementHeading(o View, inner int) layout.Block {
	id := "core.manage"
	if !o.Snapshot.Installed || o.StateUnavailable || o.Busy {
		id = ""
	}
	title, detail := o.Locale.T("dashboard.overview.service"), ""
	if o.compactSummary {
		identity := o.coreIdentity()
		room := inner - headingLinkSpace
		if ansi.StringWidth(title)+2+ansi.StringWidth(identity) <= room {
			detail = "  " + theme.Render(identity, theme.Muted, theme.Panel, o.Dim)
		} else {
			if ansi.StringWidth(identity) > room {
				identity = strings.TrimPrefix(identity, "Mihomo · ")
			}
			title = identity
		}
	}
	title = o.Icons.CardTitle(widget.CardCore, title, inner-headingLinkSpace-ansi.StringWidth(detail))
	return overviewLinkHeading(o, inner, title, detail, id)
}
