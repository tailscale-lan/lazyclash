package providers

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Rule and proxy collections share one record layout. The two kinds only
// differ in the data they supply: rule collections add a behavior and a
// format, and HTTP proxy collections can add subscription quota.
//
//	▏› name  120 rules                       Updated 3h ago  ⟳ ▕
//	▏  HTTP · Domain · yaml                          Read only ▕
//	▏  ━━━━━━━━━━━━━━━━━━━━━━━━━━━━──────────────────────────  ▕   (quota only)
//
// The highlighted band reaches one cell beyond the content column on either
// side, like the rows of the other dialogs. The focus marker sits in the
// title icon column and the name starts in the title text column. Right
// aligned details end in the column of the refresh glyph.
const (
	recordPad       = 1 // Band padding outside the content column.
	recordMarker    = 2 // Focus marker and its gap.
	recordMinBand   = 12
	recordSeparator = 1 // Shared blank row between adjacent records.
)

// recordPadding is the band padding a body of the given width can afford.
func recordPadding(width int) int {
	if width >= recordMinBand {
		return recordPad
	}
	return 0
}

func rowID(name string) string    { return "provider.row." + name }
func updateID(name string) string { return "provider.update." + name }

func hasMeter(provider row) bool {
	return provider.SubscriptionInfo != nil && provider.SubscriptionInfo.Total > 0
}

func hasQuota(provider row) bool {
	info := provider.SubscriptionInfo
	return info != nil && (info.Total > 0 || info.Expire > 0)
}

// recordHeight depends only on collection data. Update progress and results
// replace existing lines so they never move the records below.
func recordHeight(provider row) int {
	if hasMeter(provider) {
		return 3
	}
	return 2
}

// recordsHeight counts the leading and trailing half-row gaps and the shared
// separators between records.
func recordsHeight(list []row) int {
	if len(list) == 0 {
		return 1
	}
	lines := 2 + recordSeparator*(len(list)-1)
	for _, provider := range list {
		lines += recordHeight(provider)
	}
	return lines
}

func (m *Frame) updatedLabel(provider row) string {
	if provider.UpdatedAt.IsZero() {
		return m.tr("providers.unknown_time")
	}
	age := time.Since(provider.UpdatedAt)
	if age < time.Minute {
		return m.tr("profiles.just_updated")
	}
	if age < time.Hour {
		return m.tr("profiles.updated_minutes", int(age/time.Minute))
	}
	if age < 24*time.Hour {
		return m.tr("profiles.updated_hours", int(age/time.Hour))
	}
	return m.tr("profiles.updated_days", int(age/(24*time.Hour)))
}

// groupDigits separates thousands so large rule sets stay readable, for
// example 120,000. Both supported locales use a comma separator.
func groupDigits(value int) string {
	digits := strconv.Itoa(value)
	sign := ""
	if strings.HasPrefix(digits, "-") {
		sign, digits = "-", digits[1:]
	}
	var b strings.Builder
	for i, digit := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(digit)
	}
	return sign + b.String()
}

func providerBytes(value uint64) string {
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	amount := float64(value)
	unit := 0
	for amount >= 1000 && unit < len(units)-1 {
		amount /= 1000
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d%s", value, units[unit])
	}
	// Verge keeps one decimal for smaller quantities and drops the trailing
	// decimal once the value reaches three digits, for example 11.0KB and
	// 100KB. Keep the same compact decimal-unit presentation here.
	if amount < 100 {
		return fmt.Sprintf("%.1f%s", amount, units[unit])
	}
	return fmt.Sprintf("%.0f%s", amount, units[unit])
}

// providerExpiry returns the label and whether the subscription has expired.
func (m *Frame) providerExpiry(expire int64) (string, bool) {
	// Match the profile quota formatter's supported calendar range and avoid
	// displaying a nonsensical date when a provider sends a millisecond value.
	if expire <= 0 || expire > 253402300799 {
		return "", false
	}
	if expire > time.Now().Unix() {
		return m.tr("profiles.expires_short", time.Unix(expire, 0).Format(time.DateOnly)), false
	}
	return m.tr("profiles.expired"), true
}

func quotaUsage(provider row) (used, total uint64) {
	info := provider.SubscriptionInfo
	if info == nil || info.Total <= 0 {
		return 0, 0
	}
	if info.Upload >= 0 && info.Download >= 0 && uint64(info.Upload) <= math.MaxUint64-uint64(info.Download) {
		used = uint64(info.Upload) + uint64(info.Download)
	}
	return used, uint64(info.Total)
}

func (m *Frame) updateLabel(provider row) (string, bool) {
	if !provider.updateable {
		return "", false
	}
	label := m.tr("providers.update")
	if strings.EqualFold(provider.VehicleType, "File") {
		label = m.tr("providers.reload")
	}
	update := m.updates[provider.Name]
	busy := update.state == "queued" || update.state == "updating"
	switch update.state {
	case "queued":
		label = m.tr("providers.queued")
	case "updating":
		label = m.tr("providers.updating")
	case "failed":
		label = m.tr("providers.retry")
	}
	return label, !busy && !m.Disabled && m.active && m.Visible
}

func (m *Frame) updateFace(provider row) string {
	update := m.updates[provider.Name]
	if (update.state == "queued" || update.state == "updating") && m.indicator != nil {
		return m.indicator.View()
	}
	return m.Icons.Glyph(widget.IconRefresh)
}

// updateFits keeps a name cell, the marker gutter and the gap beside a
// complete button. Smaller rows retain keyboard updates instead of an
// invisible hit target.
func updateFits(label string, content int) bool {
	return label != "" && content >= ansi.StringWidth(label)+8
}

func (m *Frame) updateButton(provider row, content int, surface string) string {
	label, enabled := m.updateLabel(provider)
	if !updateFits(label, content) {
		return ""
	}
	update := m.updates[provider.Name]
	options := m.buttonOptions(updateID(provider.Name), widget.ButtonModalSecondary)
	options.Kind = widget.ButtonInlineIcon
	options.TextColor = theme.Muted
	options.Surface = surface
	options.Disabled = !enabled
	options.Busy = update.state == "queued" || update.state == "updating"
	return widget.ButtonWithin(content, m.updateFace(provider), options)
}

func (m *Frame) recordSurface(provider row) string {
	focus := m.PointerFocus.Keyboard(m.Focus)
	switch {
	case m.Plain:
		return theme.ModalBackground
	case focus == rowID(provider.Name) || focus == updateID(provider.Name):
		return theme.ModalRowHighlight
	case m.Hover == rowID(provider.Name):
		return theme.ModalRowHover
	default:
		return theme.ModalBackground
	}
}

// recordStatus reports a transient update result. It replaces the last line
// of the record, which keeps every record at its data-driven height.
func (m *Frame) recordStatus(provider row) (string, string) {
	update := m.updates[provider.Name]
	switch update.state {
	case "unconfirmed":
		return m.localizeError(update.err), theme.Warning
	case "failed":
		return m.tr("providers.failed", m.localizeError(update.err)), theme.Error
	}
	return "", ""
}

type metaPart struct{ value, color string }

func joinMeta(surface string, parts ...metaPart) string {
	separator := theme.Render(" · ", theme.Muted, surface, false)
	var values []string
	for _, part := range parts {
		if value := strings.TrimSpace(layout.Clean(part.value)); value != "" {
			values = append(values, theme.Render(value, part.color, surface, false))
		}
	}
	return strings.Join(values, separator)
}

// rowLines renders one record across the full band width and returns its
// surface. Every line has exactly width cells.
func (m *Frame) rowLines(provider row, width int) ([]string, string) {
	surface := m.recordSurface(provider)
	pad := recordPadding(width)
	content := max(0, width-2*pad)
	// Details start in the name column and end in the refresh glyph column.
	detail := max(0, content-recordMarker-1)
	render := func(value, color string) string { return theme.Render(value, color, surface, false) }
	band := func(line string) string {
		edge := strings.Repeat(" ", pad)
		return render(edge+layout.Pad(line, content)+edge, theme.Foreground)
	}
	indent := strings.Repeat(" ", recordMarker)
	detailLine := func(line string) string { return indent + layout.Pad(line, detail) }

	marker := strings.Repeat(" ", recordMarker)
	if m.PointerFocus.Keyboard(m.Focus) == rowID(provider.Name) {
		marker = widget.IconFocus + " "
	}
	name := render(layout.Clean(provider.Name), theme.PageTitleForeground)
	count := render(m.tr("providers.entries."+string(m.kind), groupDigits(provider.Count)), theme.Muted)
	when := render(m.tr("providers.updated_at", m.updatedLabel(provider)), theme.Muted)
	left := name + render("  ", theme.Foreground) + count
	// Read-only and narrow records keep the action column empty so update
	// times stay aligned across the list.
	button := m.updateButton(provider, content, surface)
	if button == "" && updateFits(m.tr("providers.update"), content) {
		button = render(strings.Repeat(" ", ansi.StringWidth(m.Icons.Glyph(widget.IconRefresh))+2), theme.Foreground)
	}
	var title string
	if button != "" {
		title = layout.Pair(left, when+render(" ", theme.Foreground)+button, max(0, content-recordMarker))
	} else {
		title = layout.Pair(left, when, max(0, content-recordMarker-1))
	}
	lines := []string{band(render(marker, theme.Focus) + title)}

	source := metaPart{provider.VehicleType, theme.Accent}
	var meta, aside string
	asideColor := theme.Muted
	if hasQuota(provider) {
		usage := metaPart{}
		if used, total := quotaUsage(provider); total > 0 {
			usage = metaPart{providerBytes(used) + " / " + providerBytes(total), theme.Foreground}
		}
		meta = joinMeta(surface, source, usage)
		label, expired := m.providerExpiry(provider.SubscriptionInfo.Expire)
		aside = label
		if expired {
			asideColor = theme.Warning
		}
	} else {
		meta = joinMeta(surface, source, metaPart{provider.Behavior, theme.Muted}, metaPart{provider.Format, theme.Muted})
		if !provider.updateable {
			aside = m.tr("providers.readonly")
		}
	}
	second := meta
	if aside != "" {
		// Keep the source visible beside a long read-only explanation.
		room := max(detail/2, detail-ansi.StringWidth(meta)-2)
		second = layout.Pair(meta, render(layout.Crop(layout.Clean(aside), room), asideColor), detail)
	}
	lines = append(lines, band(detailLine(second)))
	if hasMeter(provider) {
		meter := ""
		if used, total := quotaUsage(provider); detail >= 4 {
			bar := widget.Progress{Style: widget.ProgressThin, Width: detail, Surface: surface,
				FullColor: profileview.UsageProgressColor(used, total), EmptyColor: theme.Border}
			meter = bar.ViewAs(float64(used) / float64(total))
		}
		lines = append(lines, band(detailLine(meter)))
	}
	if status, color := m.recordStatus(provider); status != "" {
		last := len(lines) - 1
		lines[last] = band(detailLine(render(layout.Crop(layout.Clean(status), detail), color)))
	}
	return lines, surface
}

func (m *Frame) body(width, height int, list []row) layout.Block {
	p := m.Model
	if len(list) == 0 {
		o := widget.EmptyStateOptions{Title: m.tr("providers.none." + string(p.kind)), Surface: theme.ModalBackground}
		switch {
		case !m.Access.Available():
			o.Title = m.tr("providers.unsupported")
		case !p.received:
			o.Title = m.tr("providers.loading")
		case p.snapshot.State == "stopped" || p.snapshot.State == "uninstalled":
			o.Title = m.tr("providers.core_idle." + string(p.kind))
		case p.snapshot.State == "unsupported":
			o.Title = m.tr("providers.unsupported")
		case p.err != nil || p.snapshot.Error != "" || p.snapshot.State != "ready":
			o.Title, o.Error = m.tr("empty.providers.read_failed"), true
			o.Detail = m.Locale.Diagnostic(p.snapshot.Error, p.snapshot.Diagnostic)
			if p.err != nil {
				o.Detail = m.localizeError(p.err)
			}
			if o.Detail == "" {
				o.Detail = m.tr("providers.unavailable")
			}
			o.ActionID, o.ActionLabel = "providers.reload", m.tr("providers.retry")
			o.ActionKind = widget.ButtonPrimary
			o.InlineAction, o.Disabled = true, p.pending || !p.active
			o.ActionLabel = m.Icons.Prefix(widget.IconRefresh) + o.ActionLabel
		case len(p.snapshot.Providers) > 0:
			o.Title = m.tr("providers.no_matches." + string(p.kind))
		}
		o.Disabled = o.Disabled || m.Disabled
		return widget.EmptyState(width, height, o, m.buttonOptions(o.ActionID, o.ActionKind))
	}
	var b layout.Block
	pad := recordPadding(width)
	content := max(1, width-2*pad)
	add := func(value, color string) {
		edge := strings.Repeat(" ", pad)
		for line := range strings.SplitSeq(layout.Wrap(layout.Clean(value), content), "\n") {
			b.Lines = append(b.Lines, edge+theme.Render(layout.Pad(line, content), color, theme.ModalBackground, false)+edge)
		}
	}
	if p.err != nil {
		add(m.localizeError(p.err), theme.Error)
	} else if p.snapshot.Error != "" {
		add(m.Locale.Diagnostic(p.snapshot.Error, p.snapshot.Diagnostic), theme.Error)
	}
	var areas []widget.RowArea
	// A stable leading row gives the first highlight the same half-row
	// breathing room as every later record.
	b.Blank()
	for index, provider := range list {
		if index > 0 {
			// ExtendHighlights paints the upper or lower half of a shared
			// separator when either neighbor is highlighted.
			b.Blank()
		}
		y := len(b.Lines)
		if label, enabled := m.updateLabel(provider); enabled && updateFits(label, content) {
			// Inline icon actions have one visible glyph with one cell of
			// padding on either side, flush with the content edge.
			w := ansi.StringWidth(m.updateFace(provider)) + 2
			id := updateID(provider.Name)
			b.Targets = append(b.Targets, layout.Region{ID: id, X: max(0, pad+content-w), Y: y, W: w, H: 1,
				Tooltip: layout.Tooltip{Owner: id, Text: label, OnFocus: true, Live: true}})
		}
		lines, surface := m.rowLines(provider, width)
		hit := layout.Region{ID: rowID(provider.Name), Y: y, W: width, H: len(lines)}
		b.Targets = append(b.Targets, hit)
		b.Lines = append(b.Lines, lines...)
		if surface != theme.ModalBackground {
			areas = append(areas, widget.RowArea{Region: hit, Surface: surface})
		}
	}
	// The last record has the same lower half row as the others.
	b.Blank()
	widget.ExtendHighlights(b.Lines, areas, theme.ModalBackground)
	for i, line := range b.Lines {
		b.Lines[i] = layout.Pad(layout.Crop(line, width), width)
	}
	return b
}
