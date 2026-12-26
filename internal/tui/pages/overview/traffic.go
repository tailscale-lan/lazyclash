package overview

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/internal/traffic"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// TrafficRates supplies the overview with the same current sample as
// the sidebar. A missing rate must not be presented as measured idle traffic.
func (o View) TrafficRates() (down, up string, ok bool) {
	last, current := traffic.Latest(&o.Snapshot, &o.Runtime, o.TrafficHistory, o.TrafficNow)
	if !o.RuntimeReceived || o.StateUnavailable || !current {
		return "", "", false
	}
	return termtext.Rate(last.Down), termtext.Rate(last.Up), true
}

func overviewTrafficCard(o View, width int) cardBlock {
	tr := o.Locale.T
	// A foreground start can precede the first heartbeat of the new process.
	// Keep the history plot, but discard all old live metrics and diagnostics.
	awaiting := o.RuntimeReceived && o.Snapshot.Service.Active && o.Snapshot.ServiceError == "" &&
		(o.Runtime.State == "stopped" || o.Runtime.State == "uninstalled" ||
			o.Runtime.State == "ready" && !traffic.SameProcess(&o.Snapshot, &o.Runtime))
	if awaiting {
		o.Runtime, o.RuntimeReceived, o.RuntimePending = app.RuntimeSnapshot{}, false, true
	}
	s := o.Runtime
	_, coreState := o.coreStatus()
	stopped := coreState == "OFF"
	available := !o.StateUnavailable && o.Snapshot.ServiceError == ""
	ready := available && o.RuntimeReceived && s.State == "ready" && s.Error == ""
	showMetrics := !stopped && (ready || o.Snapshot.Installed && o.Snapshot.Service.Active && s.State != "stopped" && s.State != "uninstalled")
	starting := !o.RuntimeReceived && showMetrics && o.Snapshot.APIError == ""
	var status string
	switch {
	case stopped:
		status = tr("dashboard.status.stopped")
	case !available:
		status = tr("dashboard.status.unavailable")
	case awaiting && len(o.TrafficHistory) != 0:
		status = tr("dashboard.overview.trafficWaiting")
	case s.State == "ready" && s.Error != "":
		status = tr("runtime.status.api_unavailable")
	case !ready && !starting:
		status = runtimeStatus(s, o.RuntimeReceived, o.RuntimePending, o.Snapshot.Installed, o.Locale)
	}

	inner := overviewInnerWidth(width)
	var notices []string
	if !stopped && available {
		if !showMetrics && (!o.Snapshot.Installed || s.State == "stopped" || s.State == "uninstalled") {
			notices = append(notices, theme.Render(tr("dashboard.traffic.startHint"), theme.Muted, theme.Panel, o.Dim))
		}
		for _, issue := range []struct {
			text  string
			cause error
		}{{s.Error, s.Diagnostic}, {s.ConnectionsError, s.ConnectionsDiagnostic}, {s.TrafficError, s.TrafficDiagnostic}, {s.MemoryError, s.MemoryDiagnostic}} {
			if issue.text != "" {
				notices = append(notices, theme.Render(layout.Clean(o.Locale.Diagnostic(issue.text, issue.cause)), theme.Error, theme.Panel, o.Dim))
				break
			}
		}
	}
	notes := overviewTextBlock(notices, inner)
	heading := overviewTrafficHeading(o, inner, status, false)
	budget, height := trafficCardSize(o, width)
	// Reserve both panel edges and the time axis before sizing the readings.
	fixedRows := 3 + len(heading.Lines) + len(notes.Lines)
	fields := o.trafficReadings(ready && showMetrics).fields(o)
	readings := fields.lines(o, width, fixedRows+height)
	// Only a very short, narrow viewport can still overflow after going inline.
	if showMetrics && o.ViewportHeight > 0 {
		height = min(height, max(2, o.ViewportHeight-fixedRows-len(readings)))
	}
	lines := overviewTrafficChart(o, inner, height)
	if strings.Contains(lines[height], trafficChartGapMark) {
		// The key is optional and never adds a row.
		heading = overviewTrafficHeading(o, inner, status, true)
	}
	// Reserve the same plot position when the legend replaces live readings.
	space := budget - fixedRows - height - len(readings)
	o.compactSummary = budget > 0 && space < 2
	if budget == 0 || space >= 1 {
		lines = append(lines, "")
	}
	if showMetrics {
		lines = append(lines, readings...)
	} else {
		lines = append(lines, fields.up.label+"   "+fields.down.label)
	}
	body := overviewTextBlock(lines, inner)
	body.Append(notes)
	return overviewPanel(o, width, heading, body, nil)
}

func overviewTrafficHeading(o View, inner int, status string, hasGap bool) layout.Block {
	title := o.Locale.T("dashboard.traffic.title")
	window := o.Locale.T("dashboard.overview.historyWindow")
	// The three sources arrive independently. A missing reading already has
	// a dash, so never push the graph down for this extra annotation.
	s := o.Runtime
	if status == "" && o.RuntimeReceived && s.State == "ready" &&
		(s.Traffic != nil || s.Connections != nil || s.Memory != nil) &&
		(s.Traffic == nil || s.Connections == nil || s.Memory == nil) {
		partial := o.Locale.T("runtime.status.partial")
		if ansi.StringWidth(title)+ansi.StringWidth(partial)+ansi.StringWidth(window)+4 <= inner {
			status = partial
		}
	}
	if status != "" {
		status = theme.Render("  "+status, theme.Muted, theme.Panel, o.Dim)
	}
	if hasGap {
		withKey := trafficChartGapMark + " " + o.Locale.T("dashboard.overview.trafficGap") + "   " + window
		if ansi.StringWidth(title+status)+2+ansi.StringWidth(withKey) <= inner {
			window = withKey
		}
	}
	title = overviewActionTitle(o, inner-ansi.StringWidth(status), widget.CardTraffic, title, window) + status
	stamp := theme.Render(window, theme.Muted, theme.Panel, o.Dim)
	if ansi.StringWidth(window) > inner {
		return overviewTextBlock([]string{title, stamp}, inner)
	}
	return overviewLabelSlot(o, inner, title, stamp, "")
}

type trafficReadings struct {
	up, down, totalUp, totalDown, connections, memory string
}

func (o View) trafficReadings(ready bool) trafficReadings {
	r := trafficReadings{"—", "—", "—", "—", "—", "—"}
	if !ready {
		return r
	}
	s := o.Runtime
	if s.Traffic != nil && s.TrafficError == "" {
		if len(o.TrafficHistory) == 0 {
			// A complete one-shot sample can precede the streaming history.
			r.up, r.down = termtext.Rate(s.Traffic.Up), termtext.Rate(s.Traffic.Down)
		} else if down, up, current := o.TrafficRates(); current {
			r.down, r.up = down, up
		}
		r.totalUp, r.totalDown = termtext.Bytes(s.Traffic.UpTotal), termtext.Bytes(s.Traffic.DownTotal)
	}
	if s.Connections != nil && s.ConnectionsError == "" {
		r.connections = strconv.Itoa(len(s.Connections.Connections))
	}
	if s.Memory != nil && s.MemoryError == "" {
		r.memory = termtext.Bytes(*s.Memory)
	}
	return r
}
