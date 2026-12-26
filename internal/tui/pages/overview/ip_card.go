package overview

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func overviewIPCard(o View, width int) cardBlock {
	tr := o.Locale.T
	inner := overviewInnerWidth(width)
	available := !o.StateUnavailable && ProxyAvailable(o.Snapshot)
	state := o.ipInfo
	var updated, notice string
	switch {
	case !available:
		message := tr("dashboard.ip.unavailable")
		if _, state := o.coreStatus(); state == "OFF" {
			message = tr("dashboard.ip.afterStart")
		}
		notice = theme.Render(message, theme.Muted, theme.Panel, o.Dim)
	case state.failed && !state.loading:
		notice = theme.Render(tr("dashboard.ip.failed"), theme.Warning, theme.Panel, o.Dim)
	case state.info.IP != "":
		if !state.failed {
			updated = profileview.Age(state.checkedAt, o.Now, o.Locale)
		}
	case state.loading:
		notice = theme.Render(tr("dashboard.ip.loading"), theme.Muted, theme.Panel, o.Dim)
	default:
		notice = theme.Render(tr("dashboard.ip.waiting"), theme.Muted, theme.Panel, o.Dim)
	}
	refresh := overviewControlButton{id: "ip.refresh", label: o.Icons.Glyph(widget.IconRefresh), enabled: available && !o.Busy}
	spinning := available && state.loading
	if spinning {
		refresh.label = theme.Render(o.probeFrame(), theme.ProxyNodeEmphasizedBlue, theme.Panel, o.Dim)
		// Preserve the focus of a manually refreshed card while its request finishes.
		refresh.enabled = refresh.enabled && o.Focus == refresh.id
		o.Hover = ""
	}
	heading := overviewIPHeading(o, inner, updated, refresh)
	for i, hit := range heading.Targets {
		if hit.ID == refresh.id && !spinning {
			heading.Targets[i] = hit.WithTooltip("header.refresh")
		}
	}
	if notice != "" {
		return overviewEmptyPanel(o, width, heading, overviewTextBlock([]string{notice}, inner), 1)
	}
	return overviewPanel(o, width, heading, overviewIPDetails(o, inner), nil)
}

func overviewIPDetails(o View, width int) layout.Block {
	const (
		gap      = 2
		minField = 8  // "Location" is the longest caption.
		halfIPv6 = 20 // Four complete hextets including their colons.
	)
	info, tr := o.ipInfo.info, o.Locale.T
	ip := layout.Clean(info.IP)
	family := "IPv4"
	if strings.Contains(ip, ":") {
		family = "IPv6"
	}

	paired := o.overviewCardHeight > 0
	columns := width >= 2*minField+gap
	left, right := width, width
	if columns {
		left = (width - gap + 1) / 2
		if paired {
			left = min(width-gap-minField, max(halfIPv6, left))
		}
		right = width - gap - left
	}
	if len(ip) > left {
		// Leave the address whole when possible. A full IPv6 address
		// fits on two balanced lines in even the narrowest pair.
		ip = ansi.Wrap(ip, min(left, halfIPv6), ":.")
	}
	address := ipField(o, left, family, ip, theme.OverviewAddressColor)
	location := ipLocation(o, right, info, paired)
	risk := ipRisk(o, left, info)
	typeValue := ipType(o, info)
	displayedType := layout.Crop(typeValue, right)
	typeField := ipField(o, right, tr("dashboard.ip.type"), displayedType, theme.Foreground)
	if displayedType != typeValue {
		ipDetailTooltip(o, &typeField, right, "ip.type", typeValue)
	}
	if !columns {
		body := address
		for _, field := range []layout.Block{location, risk, typeField} {
			body.Blank()
			body.Append(field)
		}
		return body
	}

	body := widget.Join(gap, address, location)
	// A second line of address or location takes the spacer, so the
	// bottom labels stay aligned as results change.
	if len(body.Lines) == 2 {
		body.Blank()
	}
	body.Append(widget.Join(gap, risk, typeField))
	for i, hit := range body.Targets {
		body.Targets[i].Tooltip.AvoidAbove = hit.Y
	}
	return body
}

// ipRiskBands follow the IPPure website: a lower score means a cleaner IP.
var ipRiskBands = []struct {
	below int
	key   string
	color string
}{
	{15, "dashboard.ip.risk.veryClean", theme.Success},
	{25, "dashboard.ip.risk.clean", theme.Success},
	{40, "dashboard.ip.risk.neutral", theme.WebsiteSlowLatency},
	{50, "dashboard.ip.risk.low", theme.Warning},
	{70, "dashboard.ip.risk.high", theme.Error},
	{101, "dashboard.ip.risk.veryHigh", theme.Error},
}

// ipRiskLevel returns the score's description and color.
func ipRiskLevel(o View, score int) (string, string) {
	for _, band := range ipRiskBands {
		if score < band.below {
			return o.Locale.T(band.key), band.color
		}
	}
	last := ipRiskBands[len(ipRiskBands)-1]
	return o.Locale.T(last.key), last.color
}

// ipRisk shows the score with its IPPure level, such as "2% 极度纯净". A
// narrow column keeps the number and reveals the level on hover.
func ipRisk(o View, width int, info netprobe.IPInfo) layout.Block {
	label := o.Locale.T("dashboard.ip.riskScore")
	if !info.RiskScoreKnown {
		return ipField(o, width, label, "—", theme.Foreground)
	}
	score := strconv.Itoa(info.RiskScore) + "%"
	level, color := ipRiskLevel(o, info.RiskScore)
	full := score + " " + level
	if ansi.StringWidth(full) <= width {
		return ipField(o, width, label, full, color)
	}
	field := ipField(o, width, label, score, color)
	ipDetailTooltip(o, &field, width, "ip.risk", full)
	return field
}

func ipType(o View, info netprobe.IPInfo) string {
	var parts []string
	if info.ResidentialKnown {
		if info.Residential {
			parts = append(parts, o.Locale.T("dashboard.ip.residential"))
		} else {
			parts = append(parts, o.Locale.T("dashboard.ip.nonResidential"))
		}
	}
	if info.BroadcastKnown {
		if info.Broadcast {
			parts = append(parts, o.Locale.T("dashboard.ip.broadcast"))
		} else {
			parts = append(parts, o.Locale.T("dashboard.ip.native"))
		}
	}
	return cmp.Or(strings.Join(parts, " · "), "—")
}

func ipField(o View, width int, label, value, color string) layout.Block {
	b := layout.Block{Lines: []string{theme.Render(label, theme.Muted, theme.Panel, o.Dim)}}
	for line := range strings.SplitSeq(value, "\n") {
		face := lipgloss.NewStyle().Bold(true).Render(line)
		b.Lines = append(b.Lines, theme.Render(face, color, theme.Panel, o.Dim))
	}
	return layout.Center(b, width, len(b.Lines))
}

func ipLocation(o View, width int, info netprobe.IPInfo, paired bool) layout.Block {
	var parts []string
	for _, part := range []string{info.Country, info.Region, info.City} {
		part = layout.Clean(part)
		if part != "" && !slices.Contains(parts, part) {
			parts = append(parts, part)
		}
	}
	full := cmp.Or(strings.Join(parts, " · "), "—")
	value := full
	if ansi.StringWidth(value) > width {
		if paired && len(parts) == 3 {
			parts = []string{parts[0], parts[2]}
		}
		for i, part := range parts {
			if paired {
				parts[i] = layout.Crop(part, width)
			} else {
				parts[i] = layout.Wrap(part, width)
			}
		}
		value = strings.Join(parts, "\n")
	}
	field := ipField(o, width, o.Locale.T("dashboard.ip.location"), value, theme.Foreground)
	if paired && strings.Join(parts, " · ") != full && len(parts) > 0 {
		ipDetailTooltip(o, &field, width, "ip.location", full)
	}
	return field
}

func ipDetailTooltip(o View, field *layout.Block, width int, id, full string) {
	if !o.Tooltips {
		return
	}
	w := 0
	for _, line := range field.Lines[1:] {
		w = max(w, ansi.StringWidth(strings.TrimSpace(ansi.Strip(line))))
	}
	tip := layout.Tooltip{Owner: id, Text: full}
	field.Targets = append(field.Targets, layout.Region{
		ID: tip.ID(), X: (width - w) / 2, Y: 1, W: w, H: len(field.Lines) - 1, Tooltip: tip,
	})
}

func overviewIPHeading(o View, width int, updated string, refresh overviewControlButton) layout.Block {
	title := o.Locale.T("dashboard.overview.ipInfo")
	face := overviewButton(o, refresh, widget.ButtonIcon)
	id := ""
	if refresh.enabled {
		id = refresh.id
	}
	stamp := theme.Render(updated, theme.Muted, theme.Panel, o.Dim)
	right := stamp + face
	if updated == "" || ansi.StringWidth(right) > width {
		label := overviewActionTitle(o, width, widget.CardIP, title, face)
		b := overviewLabelSlot(o, width, label, face, id)
		if updated != "" {
			b.Append(overviewTextBlock([]string{stamp}, width))
		}
		return b
	}
	// Right-align the timestamp and refresh as a group, but only the button is clickable.
	label := overviewActionTitle(o, width, widget.CardIP, title, right)
	b := overviewLabelSlot(o, width, label, right, "")
	if refresh.enabled {
		w := ansi.StringWidth(face)
		b.Targets = append(b.Targets, layout.Region{ID: id, X: width - w, Y: len(b.Lines) - 1, W: w, H: 1})
	}
	return b
}
