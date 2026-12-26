package settings

import (
	"cmp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const settingsDetailChevron = widget.IconDetail

type settingsControl uint8

const (
	settingsInline settingsControl = iota
	settingsTrailing
	settingsSelect
	settingsSwitch
	settingsLink
	settingsReadOnly
	settingsAddress
	settingsGroup
	settingsTabStrip
)

type settingsRow struct {
	label, value, note  string
	inlineNote          string
	middle, middleColor string
	color, noteColor    string
	configAction        string
	actions             []action
	control             settingsControl
	switchValue         widget.Switch
	selector            widget.Select
	selectWidth         int
	tip                 layout.Tooltip
	rightAlign          bool // Keep the current value at the trailing edge when the label wraps.
}

func ThemeItems(locale i18n.Localizer) []widget.MenuItem {
	return []widget.MenuItem{
		{ID: prefs.ThemeAuto, Label: locale.T("settings.theme.auto")},
		{ID: prefs.ThemeLight, Label: locale.T("settings.theme.light")},
		{ID: prefs.ThemeDark, Label: locale.T("settings.theme.dark")},
	}
}

func (o Options) Select(id string) widget.Select {
	switch id {
	case "settings.language":
		return widget.Select{Icons: o.Icons, Layout: widget.SelectColumn, Value: cmp.Or(o.LanguagePreference, i18n.Auto), Items: []widget.MenuItem{
			{ID: i18n.Auto, Label: o.Locale.T("language.auto")},
			{ID: i18n.English, Label: i18n.EnglishName},
			{ID: i18n.Chinese, Label: i18n.ChineseName},
		}}
	case "settings.startPage":
		pages := prefs.StartPages()
		items := make([]widget.MenuItem, len(pages))
		for i, page := range pages {
			items[i] = widget.MenuItem{ID: page, Label: o.Locale.T("dashboard.page." + page)}
		}
		return widget.Select{Icons: o.Icons, Layout: widget.SelectColumn, Items: items, Value: cmp.Or(o.StartPage, prefs.StartPageOverview)}
	case "settings.iconStyle":
		style := prefs.IconsBasic
		if o.Icons == widget.NerdIcons {
			style = prefs.IconsNerd
		}
		return widget.Select{Icons: o.Icons, Layout: widget.SelectColumn, Value: style, Items: []widget.MenuItem{
			{ID: prefs.IconsBasic, Label: o.Locale.T("settings.iconStyle.basic")},
			{ID: prefs.IconsNerd, Label: o.Locale.T("settings.iconStyle.nerd")},
		}}
	case "settings.theme":
		return widget.Select{Icons: o.Icons, Layout: widget.SelectColumn, Items: ThemeItems(o.Locale), Value: cmp.Or(o.Theme, prefs.ThemeDark)}
	case "settings.logLevel":
		return widget.Select{Icons: o.Icons, Layout: widget.SelectColumn, Items: coreLogLevelItems, Value: o.Snapshot.CoreSettings.LogLevel}
	case "settings.geodataLoader":
		return widget.Select{Icons: o.Icons, Layout: widget.SelectColumn, Value: o.Snapshot.CoreSettings.GeodataLoader, Items: []widget.MenuItem{
			{ID: "memconservative", Label: o.Locale.T("settings.loaderMemory")},
			{ID: "standard", Label: o.Locale.T("settings.loaderStandard")},
		}}
	case "settings.findProcessMode":
		return widget.Select{Icons: o.Icons, Layout: widget.SelectColumn, Value: o.Snapshot.CoreSettings.FindProcessMode, Items: []widget.MenuItem{
			{ID: "strict", Label: o.Locale.T("settings.processAsNeeded")},
			{ID: "always", Label: o.Locale.T("settings.processAlways")},
			{ID: "off", Label: o.Locale.T("settings.processOff")},
		}}
	}
	return widget.Select{}
}

func settingsSelectRow(o Options, id, label string) settingsRow {
	return settingsRow{label: label, control: settingsSelect, selector: o.Select(id), rightAlign: true, actions: []action{
		{id: id, enabled: !o.Busy},
	}}
}

// Measure every option, so changing a value cannot move its neighbours.
func selectColumnWidth(rows []settingsRow) int {
	width := 0
	for _, row := range rows {
		switch row.control {
		case settingsGroup, settingsTabStrip:
			return width
		case settingsSelect:
			width = max(width, row.selector.CompactWidth())
		}
	}
	return width
}

func (o Options) switchRow(id, label string) settingsRow {
	control, _ := o.Switch(id)
	return settingsRow{label: label, control: settingsSwitch, switchValue: control,
		actions: []action{{id: id, enabled: control.Enabled()}}}
}

func (o Options) group(id string) settingsRow {
	return settingsRow{label: o.Locale.T(id), control: settingsGroup}
}

// Keep keyboard focus distinct from both the card and the inactive rail in ANSI 256.
func (o Options) markSettingsRow() bool {
	return o.Monochrome || o.EffectiveTheme == prefs.ThemeLight
}

// Navigation, hints and tooltips use the logical focus even when the settings
// control itself has no visible focus indicator.
func (o Options) settingsControlAppearance() Options {
	if o.PlainButtons || o.Monochrome || o.Dim || o.OpenSelect != "" || o.Number != nil {
		o.Hover = ""
	}
	if o.PointerFocus || o.OpenSelect == o.Focus {
		o.Focus = ""
	}
	return o
}

func settingsSection(o Options, width int, id string, rows []settingsRow) Card {
	o = o.settingsControlAppearance()
	// Keep capsule switch colors available for the final modal shade. Flattening
	// each settings row first would erase the rail/thumb contrast.
	renderDim := o.Dim && !o.CapsuleSwitches
	inset := min(2, max(0, (width-1)/2))
	inner := max(1, width-2*inset)
	padding := strings.Repeat(" ", inset)
	blank := theme.Render(strings.Repeat(" ", width), theme.Foreground, theme.Panel, renderDim)
	b := Card{id: id, Block: layout.Block{Lines: []string{blank}}}
	header := lipgloss.NewStyle().Bold(true).Render(o.Locale.T(id))
	for _, line := range strings.Split(layout.Wrap(header, inner), "\n") {
		b.Lines = append(b.Lines, theme.Render(padding+layout.Pad(line, inner)+padding, theme.Foreground, theme.Panel, renderDim))
	}

	labelColumn := 0
	for _, row := range rows {
		labelColumn = max(labelColumn, ansi.StringWidth(row.label))
	}
	grouped := len(rows) > 0 && (rows[0].control == settingsGroup || rows[0].control == settingsTabStrip)
	rowIndent := 0
	if grouped && width >= 44 {
		rowIndent = 2
	}
	selectWidth := 0
	for i, row := range rows {
		heading := row.control == settingsGroup || row.control == settingsTabStrip
		if heading {
			selectWidth = 0
		} else if row.control == settingsSelect {
			if selectWidth == 0 {
				selectWidth = min(inner-rowIndent, selectColumnWidth(rows[i:]))
			}
			row.selectWidth = selectWidth
		}
		if i == 0 && !grouped {
			b.Lines = append(b.Lines, blank)
		} else if i == 0 || rows[i-1].control != settingsTabStrip {
			// The tab strip already ends with a full row for its divider.
			priority := beforeHeading
			if !heading {
				priority = gapBetween(rows[i-1].control, row.control)
			}
			b.gaps = append(b.gaps, cardGap{len(b.Lines), priority})
		}
		if row.control == settingsTabStrip {
			b.Append(settingsTabs(o, width, inset))
			continue
		}
		if row.control == settingsGroup {
			for _, line := range strings.Split(layout.Wrap(row.label, inner), "\n") {
				b.Lines = append(b.Lines, theme.Render(padding+layout.Pad(line, inner)+padding, theme.Accent, theme.Panel, renderDim))
			}
			continue
		}
		focused, hovered := false, false
		for _, action := range row.actions {
			// Only links expand their hit area to match the row highlight below.
			if action.enabled && o.Hover == action.id {
				hovered = row.control == settingsLink || row.control == settingsSwitch || row.control == settingsSelect
			}
			if o.Focus == action.id && (action.enabled || row.switchValue.Pending) {
				focused = true
			}
		}
		surface := theme.Panel
		switch {
		case focused && !o.markSettingsRow():
			surface = theme.SettingsRowHighlight
		case hovered:
			// Mist keeps its keyboard marker visible over the hover background.
			surface = theme.SettingsRowHover
		}
		item := renderSettingsRow(o, row, inner-rowIndent, min(28, labelColumn), surface)
		for y, line := range item.Lines {
			prefix := padding
			if y == 0 && focused && (o.markSettingsRow() || row.control == settingsLink) && inset > 0 {
				marker := widget.IconFocus
				if o.EffectiveTheme == prefs.ThemeLight {
					marker = theme.Render(marker, theme.Focus, surface, renderDim)
				}
				prefix = marker + padding[1:]
			}
			item.Lines[y] = theme.Render(prefix+layout.Pad(strings.Repeat(" ", rowIndent)+line, inner)+padding, theme.Foreground, surface, renderDim)
		}
		for j := range item.Targets {
			hit := &item.Targets[j]
			// Keep the help icon ahead of the full-row link for pointer events.
			if row.control == settingsLink && !hit.TooltipOnly() && hit.InputWidth == 0 {
				*hit = layout.Region{ID: hit.ID, W: width, H: len(item.Lines)}
			} else {
				hit.X += inset + rowIndent
			}
		}
		if !o.PlainButtons && !o.Monochrome && !o.Dim && surface != theme.Panel {
			b.rows = append(b.rows, widget.RowArea{
				Region:  layout.Region{Y: len(b.Lines), W: width, H: len(item.Lines)},
				Surface: surface,
			})
		}
		b.Append(item)
	}
	b.Lines = append(b.Lines, blank)
	b.measureSpacing()
	return b
}

func renderSettingsRow(o Options, row settingsRow, inner, labelColumn int, surface string) layout.Block {
	if o.Number != nil && len(row.actions) == 1 && row.actions[0].id == o.Number.ID {
		return o.Number.row(row.label, inner, surface, o.Dim)
	}
	var b layout.Block
	note, noteColor := row.note, row.noteColor
	style := func(s, color string) string { return theme.Render(s, color, surface, o.Dim) }
	addText := func(s, color string) {
		for _, line := range strings.Split(layout.Wrap(s, inner), "\n") {
			b.Lines = append(b.Lines, style(line, color))
		}
	}
	addTrailingLine := func(line, ink string) {
		line = layout.Crop(line, inner)
		b.Lines = append(b.Lines, style(strings.Repeat(" ", max(0, inner-ansi.StringWidth(line)))+line, ink))
	}
	addTrailingValue := func(value, ink string) {
		for line := range strings.SplitSeq(ansi.Hardwrap(value, inner, true), "\n") {
			addTrailingLine(line, ink)
		}
	}
	color := row.color
	if color == "" {
		color = theme.Muted
	}
	configTip := row.control == settingsSwitch && row.configAction != "" && row.tip.Text != "" && ansi.StringWidth(row.label)+o.Icons.SlotWidth(widget.TooltipIcon)+4 <= inner
	if row.tip.Text != "" && !configTip {
		hover := o.Hover
		if row.control == settingsReadOnly {
			hover = ""
		}
		b = o.Icons.TooltipLabel(row.tip, row.label, surface, inner, hover, o.Dim, o.Tooltips)
	} else if row.label != "" {
		addText(row.label, theme.Foreground)
	}
	if row.control == settingsLink && len(row.actions) == 1 && ansi.StringWidth(row.actions[0].label) > inner {
		action := row.actions[0]
		ink := cmp.Or(row.color, theme.Foreground)
		if action.enabled {
			b.Targets = append(b.Targets, layout.Region{ID: action.id, W: inner, H: 1})
		} else {
			ink = theme.Disabled
		}
		addTrailingValue(action.label, ink)
		return b
	}
	// A shared label column keeps values close to their names on wide cards.
	// Long labels, values and action groups flow below instead of truncating.
	valueWithAction := (row.control == settingsTrailing || row.control == settingsAddress) && row.rightAlign && row.value != ""
	if row.value != "" && row.control != settingsLink && !valueWithAction {
		valueWidth := ansi.StringWidth(row.value)
		column := labelColumn + 2
		if row.control == settingsReadOnly {
			column = inner - valueWidth
		}
		if len(b.Lines) == 1 && ansi.StringWidth(b.Lines[0])+2 <= column && column+valueWidth <= inner {
			gap := column - ansi.StringWidth(b.Lines[0])
			b.Lines[0] += style(strings.Repeat(" ", gap), theme.Foreground) + style(row.value, color)
		} else if row.rightAlign {
			addTrailingValue(row.value, color)
		} else {
			addText(row.value, color)
		}
	}
	if len(row.actions) > 0 {
		var values []string
		var selectHit layout.Region
		total := 0
		var buttons []widget.ButtonSpec
		if row.control == settingsTrailing {
			room := inner - ansi.StringWidth(row.label) - 2
			if valueWithAction {
				room -= ansi.StringWidth(row.value) + 1
			}
			for _, action := range row.actions {
				buttons = append(buttons, widget.ButtonSpec{Label: action.label, Options: o.button(action.id, action.primary, surface)})
			}
			buttons = widget.FitButtons(room, buttons...)
		}
		for i, action := range row.actions {
			var options widget.ButtonOptions
			if len(buttons) > 0 {
				options = buttons[i].Options
			} else {
				options = o.button(action.id, action.primary, surface)
			}
			options.Disabled = !action.enabled
			// One row marker suffices for a single control. When actions share
			// a row, mark the focused action as well.
			if o.markSettingsRow() && len(row.actions) == 1 {
				options.Focused = false
			}
			var face string
			switch row.control {
			case settingsSelect:
				face, selectHit = row.selector.Render(action.id, options, o.OpenSelect == action.id, row.selectWidth)
			case settingsLink:
				ink := cmp.Or(row.color, theme.Foreground)
				if !action.enabled {
					ink = theme.Disabled
				}
				caption := action.label
				if row.value != "" {
					// Keep the arrow visible when a command is too long for the row.
					suffixWidth := 1 + ansi.StringWidth(caption)
					room := inner - ansi.StringWidth(row.label) - 2
					if room <= suffixWidth {
						room = inner
					}
					if preview := layout.Crop(row.value, room-suffixWidth); preview != "" {
						caption = preview + " " + caption
					}
				}
				face = style(caption, ink)
			case settingsAddress:
				options.Kind, options.Compact = widget.ButtonIcon, true
				face = widget.Button(action.label, options)
			case settingsSwitch:
				if action.id == row.configAction {
					options.Kind = widget.ButtonInlineIcon
					face = widget.Button(action.label, options)
				} else {
					switchStyle := o.switchOptions(action.id, surface)
					switchStyle.Focused = options.Focused
					face = row.switchValue.View(switchStyle)
				}
			default:
				face = widget.Button(action.label, options)
			}
			value := layout.Crop(face, inner)
			values = append(values, value)
			total += ansi.StringWidth(value)
		}
		// Keep the value and its actions together at the trailing edge when they fit.
		prefix := ""
		if valueWithAction {
			value, gap := row.value, 1
			if row.control == settingsAddress {
				lines := termtext.WrapProxyAddress(value, inner)
				for _, line := range lines[:len(lines)-1] {
					addTrailingLine(line, color)
				}
				value, gap = lines[len(lines)-1], 0
			}
			if w := ansi.StringWidth(value) + gap; w+total <= inner {
				prefix = style(value+strings.Repeat(" ", gap), color)
				total += w
			} else {
				addTrailingValue(value, color)
			}
		}
		x := 0
		inlineNoteShown := false
		if len(b.Lines) == 1 {
			used := ansi.StringWidth(b.Lines[0])
			available := inner - used - total
			if row.inlineNote != "" {
				note := " · " + row.inlineNote
				width := ansi.StringWidth(note)
				if width+2 <= available {
					b.Lines[0] += style(note, color)
					used, available = used+width, available-width
					inlineNoteShown = true
				}
			}
			gap := labelColumn + 2 - used
			switch {
			case row.control == settingsSwitch && row.configAction != "":
				gap = 0
			case row.control != settingsInline:
				gap = max(2, available)
			case row.value != "":
				gap = 1
			}
			if gap > 0 && gap <= available {
				b.Lines[0] += style(strings.Repeat(" ", gap), theme.Foreground)
				x = used + gap
			}
		}
		appendHit := func(action action, actionX, actionW int) {
			if !action.enabled {
				return
			}
			hit := layout.Region{ID: action.id, X: actionX, Y: len(b.Lines) - 1, W: actionW, H: 1, SelectRight: row.control == settingsSelect && actionX > 0}
			switch row.control {
			case settingsSelect:
				hit.HoverInset = selectHit.HoverInset
			case settingsSwitch:
				if action.id != row.configAction {
					hit.Switch, hit.HoverInset = true, 2 // Skip the keyboard focus marker and its gap.
				}
			case settingsTrailing, settingsInline:
				hit.HoverInset = 2
			}
			// Keep the credential warning available across the entire copy target.
			if o.Tooltips {
				if row.tip.Text == "" && row.inlineNote != "" && !inlineNoteShown {
					hit.Tooltip = layout.Tooltip{Owner: action.id, Text: row.inlineNote, OnFocus: true}
				} else if action.id == "settings.copyProxyAddress" {
					hit.Tooltip = layout.Tooltip{Owner: action.id, Text: o.Locale.T(CopyAddressHint(o.Snapshot.RuntimeSettings.ProxyUserCount, "tooltip.copy")), OnFocus: true}
				}
			}
			b.Targets = append(b.Targets, hit)
		}
		configSwitchPlaced := false
		if row.control == settingsSwitch && row.configAction != "" && len(row.actions) == 2 && len(b.Lines) == 1 {
			gearIndex, switchIndex := -1, -1
			for i, action := range row.actions {
				if action.id == row.configAction {
					gearIndex = i
				} else {
					switchIndex = i
				}
			}
			if gearIndex >= 0 && switchIndex >= 0 {
				used := ansi.StringWidth(b.Lines[len(b.Lines)-1]) + ansi.StringWidth(prefix)
				gearWidth, switchWidth := ansi.StringWidth(values[gearIndex]), ansi.StringWidth(values[switchIndex])
				info := ""
				infoWidth := 0
				if configTip {
					icon := o.Icons.Slot(widget.TooltipIcon)
					iconColor := theme.Muted
					if o.Hover == row.tip.ID() {
						iconColor = theme.Accent
					}
					info = style(" "+theme.Render(icon, iconColor, surface, o.Dim), theme.Foreground)
					infoWidth = 1 + ansi.StringWidth(icon)
				}
				gearX, switchX := used, inner-switchWidth
				if gearX+gearWidth+infoWidth+1 <= switchX {
					leftEnd := gearX + gearWidth + infoWidth + 1
					middle := ""
					middleWidth := 0
					if row.middle != "" {
						middle = style(row.middle, cmp.Or(row.middleColor, color))
						middleWidth = ansi.StringWidth(middle)
					}
					middleEnd := switchX - 1
					middleX := leftEnd
					if middleWidth > 0 && middleWidth <= middleEnd-leftEnd {
						middleX = leftEnd + (middleEnd-leftEnd-middleWidth)/2
					} else if middleWidth > 0 {
						// Preserve the full explanation below the controls when a long
						// diagnostic cannot fit between the gear and the switch.
						note, noteColor = cmp.Or(note, row.middle), cmp.Or(noteColor, row.middleColor)
						middle = ""
						middleWidth = 0
					}
					b.Lines[len(b.Lines)-1] += prefix + values[gearIndex] + info
					if middleWidth > 0 {
						b.Lines[len(b.Lines)-1] += style(strings.Repeat(" ", middleX-leftEnd), theme.Foreground) + middle
						leftEnd = middleX + middleWidth
					}
					b.Lines[len(b.Lines)-1] += style(strings.Repeat(" ", switchX-leftEnd), theme.Foreground) + values[switchIndex]
					appendHit(row.actions[gearIndex], gearX, gearWidth)
					if configTip && o.Tooltips {
						b.Targets = append(b.Targets, layout.Region{ID: row.tip.ID(), X: gearX + gearWidth, Y: len(b.Lines) - 1, W: infoWidth, H: 1, Tooltip: row.tip})
					}
					appendHit(row.actions[switchIndex], switchX, switchWidth)
					configSwitchPlaced = true
				}
			}
		}
		if !configSwitchPlaced {
			if x == 0 {
				b.Blank()
				if row.rightAlign {
					if total > inner {
						total = ansi.StringWidth(values[0])
					}
					x = inner - total
					b.Lines[len(b.Lines)-1] = style(strings.Repeat(" ", x), theme.Foreground)
				}
			}
			b.Lines[len(b.Lines)-1] += prefix
			x += ansi.StringWidth(prefix)
			for i, action := range row.actions {
				w := ansi.StringWidth(values[i])
				if x+w > inner {
					b.Blank()
					x = 0
					if row.rightAlign {
						x = inner - w
						b.Lines[len(b.Lines)-1] = style(strings.Repeat(" ", x), theme.Foreground)
					}
				}
				appendHit(action, x, w)
				b.Lines[len(b.Lines)-1] += values[i]
				x += w
			}
		}
	}
	if note != "" {
		addText(note, cmp.Or(noteColor, color))
	}
	return b
}
