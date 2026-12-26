package profiles

import (
	"image"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Bubbles supplies the URL editor; the responsive card grid is a small custom
// view because a vertical list/table would not preserve its spatial navigation.

func (m View) paintProfileRow(grid Grid, first int) layout.Block {
	var cards []layout.Block
	height := grid.Card(first).H
	for index := first; index < min(first+grid.Columns, len(grid.Names)); index++ {
		name := grid.Names[index]
		cards = append(cards, m.paintProfileCard(grid, index, grid.CardWidth, height, grid.failures[name]))
	}
	var row layout.Block
	gap := theme.Render(strings.Repeat(" ", profileColumnGap), theme.Foreground, theme.Background, false)
	for y := range cards[0].Lines {
		line := ""
		for column, card := range cards {
			if column > 0 {
				line += gap
			}
			line += card.Lines[y]
		}
		row.Lines = append(row.Lines, layout.Pad(line, grid.width))
	}
	for column, card := range cards {
		for _, hit := range card.Targets {
			hit.X += column * (grid.CardWidth + profileColumnGap)
			row.Targets = append(row.Targets, hit)
		}
	}
	return row
}

// The same installation shortcut appears in the empty library and above saved cards.
func (m View) profilesInstallNotice(width int, empty bool) layout.Block {
	var notice layout.Block
	message := m.Locale.T("profiles.install_required")
	if empty {
		title := layout.Wrap(m.Locale.T("empty.profiles.none"), width)
		bold := lipgloss.NewStyle().Bold(true)
		for _, line := range strings.Split(title, "\n") {
			notice.Lines = append(notice.Lines, theme.Render(bold.Render(line), theme.Foreground, theme.Background, false))
		}
	} else {
		for _, line := range strings.Split(layout.Wrap(message, width), "\n") {
			notice.Lines = append(notice.Lines, theme.Render(line, theme.Muted, theme.Background, false))
		}
	}
	if reason := corestatus.InstallIssue(m.Snapshot, m.Locale); reason != "" {
		notice.Lines = append(notice.Lines, strings.Split(layout.Wrap(theme.Render(reason, theme.Warning, theme.Background, false), width), "\n")...)
		return notice
	}
	options := widget.ButtonOptions{Kind: widget.ButtonPrimary, Surface: theme.Background,
		Focused: m.Focus == "profiles.install", Hovered: m.Hover == "profiles.install", Disabled: m.Quitting, Plain: m.Plain, Dim: m.Dim}
	room := width
	if !empty {
		room -= ansi.StringWidth(message) + 1
	}
	label := widget.ButtonWithin(room, m.Locale.T("profiles.go_install"), options)
	if ansi.StringWidth(label) > width {
		label = widget.ButtonWithin(room, m.Locale.T("profiles.go_install_short"), options)
	}
	button := layout.Block{Lines: []string{layout.Crop(label, width)}}
	if !m.Quitting {
		button.Targets = []layout.Region{{ID: "profiles.install", W: min(width, ansi.StringWidth(label)), H: 1}}
	}
	if !empty && ansi.StringWidth(message)+1+ansi.StringWidth(label) <= width {
		return widget.Join(1, notice, button)
	}
	if empty {
		notice.Blank()
	}
	notice.Append(button)
	return notice
}

const CancelImportID = "profiles.cancel-import"

func (m View) Toolbar(width int) layout.Block {
	if m.NeedsCore {
		return m.profilesInstallNotice(width, false)
	}
	input := m.URL
	input.Placeholder = m.Locale.T("profiles.url_placeholder")
	importing := m.ImportActive
	buttons := m.toolbarButtons(width)
	inline := width >= 70 && len(buttons.Lines) == 1
	fieldWidth := min(width, InputMaxWidth)
	if inline {
		fieldWidth = min(InputMaxWidth, width-ansi.StringWidth(buttons.Lines[0])-2)
	}
	invalid := m.URLError != "" && m.URLErrorValue == input.Value()
	disabled := m.Busy || m.Quitting
	cancelLabel := m.Locale.T("profiles.create_cancel")
	actionID, label, kind := "profiles.url.paste", m.Icons.Glyph(widget.IconPaste), widget.ButtonIcon
	if importing {
		actionID, label, kind = CancelImportID, cancelLabel, widget.ButtonText
	}
	action := widget.Button(label, widget.ButtonOptions{Kind: kind, Surface: theme.Background, Compact: true, Plain: m.Plain,
		Width: ansi.StringWidth(cancelLabel), Hovered: m.Hover == actionID, Focused: m.Focus == actionID,
		Disabled: m.Quitting || m.Busy && !importing})
	var trailing layout.Block
	if w := ansi.StringWidth(action); w <= fieldWidth {
		hit := layout.Region{ID: actionID, W: w, H: 1}
		if !importing {
			hit = hit.WithTooltip("profiles.paste")
		}
		trailing = layout.Block{Lines: []string{action}, Targets: []layout.Region{hit}}
	}
	body := widget.Input(input, widget.InputOptions{ID: "profiles.url", Icons: m.Icons, ClearID: "profiles.url.clear", ClearHovered: m.Hover == "profiles.url.clear", ClearFocused: m.Focus == "profiles.url.clear", Width: fieldWidth, Surface: theme.Background,
		Focused: m.Focus == "profiles.url", Hovered: m.Hover == "profiles.url", Invalid: invalid,
		Disabled: disabled, Trailing: trailing, TrailingActiveWhenDisabled: importing && !m.Quitting})
	if inline {
		body.Lines[1] += theme.Render("  ", theme.Foreground, theme.Background, false) + buttons.Lines[0]
		for _, hit := range buttons.Targets {
			hit.X += fieldWidth + 2
			hit.Y++
			body.Targets = append(body.Targets, hit)
		}
	}
	if m.PasteUnavailable {
		for _, line := range strings.Split(layout.Wrap(m.Locale.T("profiles.clipboard_unavailable"), fieldWidth), "\n") {
			body.Lines = append(body.Lines, theme.Render(line, theme.Muted, theme.Background, false))
		}
	} else if invalid {
		for _, line := range strings.Split(layout.Wrap(layout.Clean(m.URLError), fieldWidth), "\n") {
			body.Lines = append(body.Lines, theme.Render(line, theme.Error, theme.Background, false))
		}
	}
	if !inline {
		body.Append(buttons)
	}
	return body
}

type button struct {
	ID, Label string
	Primary   bool
}

func (m View) buttonOptions(b button, surface string) widget.ButtonOptions {
	kind := widget.ButtonSecondary
	if b.Primary {
		kind = widget.ButtonPrimary
	}
	options := widget.ButtonOptions{Kind: kind, Surface: surface,
		Focused: m.Focus == b.ID && b.ID != "", Hovered: m.Hover == b.ID && b.ID != "",
		Disabled: b.ID == "" || m.Busy || m.Quitting, Plain: b.ID != "" && m.Plain}
	if b.ID == "profiles.add" {
		// MiniDot occupies one cell, followed by a space before the label.
		options.Width = max(ansi.StringWidth(m.Locale.T("profiles.add")), 2+ansi.StringWidth(m.Locale.T("profiles.importing")))
		options.Busy = m.ImportActive
		options.Disabled = m.Quitting || !options.Busy && (m.Busy || m.Source() == "")
	}
	return options
}

func (m View) toolbarButtons(width int) layout.Block {
	importLabel := m.Locale.T("profiles.add")
	if m.ImportActive {
		importLabel = m.Spinner + " " + m.Locale.T("profiles.importing")
	}
	buttons := []button{{"profiles.add", importLabel, true}, {"profiles.create", m.Locale.T("profiles.create"), false}}
	row := make([]widget.ButtonSpec, len(buttons))
	for i, b := range buttons {
		options := m.buttonOptions(b, theme.Background)
		options.Dim = m.Dim
		row[i] = widget.ButtonSpec{ID: b.ID, Label: b.Label, Options: options}
	}
	room := width
	if width >= 70 {
		// Do not shrink the URL input just to pad the buttons.
		room -= InputMaxWidth + 2
	}
	body := layout.Block{Lines: []string{""}}
	x, y := 0, 0
	for _, b := range widget.FitButtons(room, row...) {
		options := b.Options
		value := widget.Button(b.Label, options)
		w := min(width, ansi.StringWidth(value))
		if x > 0 && x+w > width {
			body.Lines = append(body.Lines, "")
			x, y = 0, y+1
		}
		body.Lines[y] += layout.Crop(value, w)
		if !options.Disabled && !options.Busy {
			body.Targets = append(body.Targets, layout.Region{ID: b.ID, X: x, Y: y, W: w, H: 1})
		}
		x += w
	}
	return body
}

func (m View) Card(index, width int) layout.Block {
	grid := m.Grid(m.BodyWidth)
	reason := m.failureLines(profileview.Info(&m.Snapshot, grid.Names[index]), width, len(grid.Names) > 1)
	return m.paintProfileCard(grid, index, width, 0, reason)
}

const DiagnosticsPrefix = "profiles.diagnostics."

func (m View) paintProfileCard(grid Grid, index, width, height int, reason []string) layout.Block {
	name, reorderable := grid.Names[index], len(grid.Names) > 1
	titleRow := grid.CardHeight - profileCardContentRows
	info := profileview.Info(&m.Snapshot, name)
	suffix := strconv.Itoa(index)
	id, dragID, gripID := "profile."+suffix, DragPrefix+suffix, GripPrefix+suffix
	controls := m.profileCardControls(index, width, len(reason) > 0)
	selected := name == m.Snapshot.Applied
	d := m.Drag
	dragging := d.Active() && d.From == index
	hovered := m.Hover == id || m.Hover == dragID || m.Hover == gripID
	surface := theme.GridCardBackground
	if hovered || m.Focus == id {
		surface = theme.Raised
	}
	for _, control := range controls {
		if m.Focus == control.ID {
			surface = theme.Raised
		}
	}
	inner := max(1, width-3) // One marker cell on the left and two padding cells on the right.
	draggable := reorderable && m.DragAvailable
	actions, widths := m.profileCardActions(controls, surface)
	titleWidth, nameStart := m.profileTitleSize(inner, actions, reorderable)
	prefix, grip := "", ""
	focused := dragging && d.SourceFocused || !dragging && m.Focus == id
	if nameStart > 1 {
		grip = m.Icons.DragGrip(dragging, draggable && !d.Active() && hovered, surface, false)
		// The Nerd slot includes a pointer cell. Keep the glyph itself when
		// the profile title uses the compact two-cell inset instead of adding
		// an ellipsis while truncating that slot.
		prefix = layout.Slice(grip, 0, nameStart-1)
	}
	// Keep the keyboard focus marker in the last cell before the name.
	if nameStart > 0 {
		marker := " "
		if focused {
			marker = theme.Render(widget.IconFocus, theme.Focus, surface, false)
		}
		prefix += marker
	}
	fullName := profile.DisplayName(info.Name, name)
	label := profileview.CropName(fullName, titleWidth-nameStart)
	style, titleSurface := lipgloss.NewStyle().Bold(true), surface
	if dragging {
		titleSurface = theme.SelectionBackground
	} else if d.Active() && d.To == index {
		style, titleSurface = style.Underline(true), theme.HoverBackground
	}
	title := prefix + theme.Render(style.Render(label), theme.Foreground, titleSurface, false)
	title = layout.Pad(title, titleWidth) + actions
	detailInset := strings.Repeat(" ", nameStart)
	lines := make([]string, titleRow, titleRow+profileCardContentRows)
	lines = append(lines, title)
	details, diagnostic := m.profileCardDetails(info, inner, nameStart, surface, len(reason) != 0, titleRow)
	for _, line := range details {
		lines = append(lines, detailInset+line)
	}
	for _, line := range reason {
		lines = append(lines, detailInset+theme.Render(line, theme.Warning, surface, false))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	picture := profileCardSurface(lines, width, surface, selected, titleRow > 0 && !m.Plain && !m.Dim)
	if diagnostic.ID != "" && m.Focus == diagnostic.ID && diagnostic.X > 1 {
		marker := theme.Render(widget.IconFocus, theme.Focus, surface, false)
		layout.PutRows(picture, diagnostic.X-1, diagnostic.Y, marker, width)
	}
	// Only the content and original top padding belong to the card's hit area.
	parent := layout.Region{ID: id, W: width, H: len(picture), TitleRow: uint8(titleRow + 1)}
	if grid.bottomEdge {
		picture = append(picture, profileCardEdge(width, surface, selected, false))
	}
	var targets []layout.Region
	x, labelWidth := 1+nameStart, ansi.StringWidth(label)
	if label != fullName && !d.Active() {
		parent.Tooltip = layout.Tooltip{
			Owner: id, Text: fullName, KeepKeyHints: true, AboveRows: m.Height,
			TextAnchor: image.Rect(x, titleRow, x+labelWidth, titleRow+1),
		}
	}
	if draggable && labelWidth > 0 {
		// F1 belongs to the card. Pointer events over the name go to its drag handle.
		titleHit := layout.Region{ID: dragID, X: x, Y: titleRow, W: labelWidth, H: 1, Tooltip: parent.Tooltip}
		if titleHit.Tooltip.Text != "" {
			titleHit.Tooltip.TextAnchor = image.Rect(0, 0, labelWidth, 1)
		}
		targets = append(targets, titleHit)
		if grip != "" {
			// Include the gap so the grip stays visible on the way to the name.
			gripHit := layout.Region{ID: gripID, X: x - nameStart, Y: titleRow, W: nameStart, H: 1}.WithTooltip("profiles.drag_hint")
			gripHit.Tooltip.Owner, gripHit.Tooltip.OnFocus = id, false
			targets = append(targets, gripHit)
		}
	}
	if diagnostic.ID != "" {
		targets = append(targets, diagnostic)
	}
	targets = m.appendProfileCardTargets(targets, parent, controls, widths)
	return layout.Block{Lines: picture, Targets: targets}
}

func (m View) profileCardDetails(info app.ProfileInfo, inner, inset int, surface string, hasFailure bool, titleRow int) ([3]string, layout.Region) {
	status, diagnostic := profileview.CardStatus(info, &m.Snapshot, m.Locale)
	if m.Checking != nil && m.Checking(info.ID) {
		status, diagnostic = m.Locale.T("profiles.validation_running"), false
	}
	width := inner - inset
	details := profileview.Details(info, time.Now(), m.Locale, width, profileview.DetailOptions{
		Surface: surface, Status: status, LabelExpiry: true,
	})
	row := 2
	if titleRow > 0 && status != "" && !hasFailure && ansi.StringWidth(details[1]) == 0 {
		// A standalone warning shares the quota baseline with neighboring cards.
		details[1], details[2], row = details[2], "", 1
	}
	if !diagnostic || m.Busy || m.Quitting {
		return details, layout.Region{}
	}
	label := layout.Crop(status, width)
	w := ansi.StringWidth(label)
	offset := ansi.StringWidth(details[row]) - w
	if w == 0 || offset < 0 {
		return details, layout.Region{}
	}
	id := DiagnosticsPrefix + info.ID
	link := lipgloss.NewStyle().Underline(true)
	if m.Hover == id || m.Focus == id {
		link = link.Bold(true)
	}
	details[row] = layout.Slice(details[row], 0, offset) + theme.Render(link.Render(label), theme.Warning, surface, false)
	return details, layout.Region{ID: id, X: 1 + inset + offset, Y: titleRow + 1 + row, W: w, H: 1}
}

// The inset reserves the focus marker and, when space allows, a drag grip.
// Hovering reveals the grip without shifting the title or diagnostic link.
func (m View) profileTitleSize(inner int, actions string, reorderable bool) (width, inset int) {
	width = max(1, inner-ansi.StringWidth(actions))
	// The focus marker occupies the gap after the drag grip. Nerd Fonts use a
	// wider label gap for ordinary icon + text rows, but reserving that extra
	// cell here leaves subscription names one column farther right than their
	// basic-icon counterparts.
	grip := m.Icons.DragGripWidth()
	switch {
	case reorderable && width >= grip+2:
		return width, grip
	case width > 1:
		return width, 1
	default:
		return width, 0
	}
}

func (m View) failureLines(info app.ProfileInfo, width int, reorderable bool) []string {
	// Match the name inset and keep the original wrap width for a single card.
	inset := 2
	if reorderable {
		inset = m.Icons.DragGripWidth()
	}
	return profileview.FailureLines(info, width-3-inset, m.Locale)
}

func (m View) profileCardControls(index, width int, failed bool) []button {
	suffix := strconv.Itoa(index)
	controls := make([]button, 0, 2)
	if width >= 16 && !m.NeedsCore {
		if failed {
			controls = append(controls, button{ID: "profiles.validate." + suffix, Label: m.Locale.T("profiles.retry")})
		} else {
			controls = append(controls, button{ID: "profiles.refresh." + suffix, Label: m.Icons.Glyph(widget.IconRefresh)})
		}
	}
	if width >= 12 {
		controls = append(controls, button{ID: "profiles.menu." + suffix, Label: m.Icons.Glyph(widget.IconMore)})
	}
	return controls
}

func (m View) profileCardActions(controls []button, surface string) (string, []int) {
	var actions string
	// Virtualized cards reuse these widths for the same control order with different IDs.
	widths := make([]int, len(controls))
	paired := len(controls) == 2 && strings.HasPrefix(controls[0].ID, "profiles.refresh.")
	if paired {
		// Keep the title width and right inset fixed; the two compact icons share a leading gap.
		actions = "  "
	}
	for i, control := range controls {
		options := m.buttonOptions(control, surface)
		options.Kind, options.Compact = widget.ButtonIcon, paired
		value := widget.Button(control.Label, options)
		actions += value
		widths[i] = ansi.StringWidth(value)
	}
	return actions, widths
}

func (m View) appendProfileCardTargets(hits []layout.Region, card layout.Region, controls []button, widths []int) []layout.Region {
	if len(controls) > 0 && !m.Busy && !m.Quitting {
		totalWidth := 0
		for _, w := range widths {
			totalWidth += w
		}
		x := card.X + 1 + max(1, card.W-3-totalWidth)
		y := card.Anchor().Y
		for i, control := range controls {
			w := widths[i]
			hit := layout.Region{ID: control.ID, X: x, Y: y, W: w, H: 1}
			switch {
			case strings.HasPrefix(control.ID, "profiles.refresh."):
				hit = hit.WithTooltip("profiles.update")
			case strings.HasPrefix(control.ID, "profiles.menu."):
				hit = hit.WithTooltip("tooltip.profileMenu")
			}
			hits = append(hits, hit)
			x += w
		}
	}
	// Card controls win hit testing over the containing card.
	return append(hits, card)
}

func profileCardEdge(width int, surface string, selected, top bool) string {
	fill, stripe := "▀", "▘"
	if top {
		fill, stripe = "▄", "▖"
	}
	start := ""
	if selected {
		start = theme.Render(stripe, theme.Accent, theme.Background, false)
		width--
	}
	return start + theme.Render(strings.Repeat(fill, width), surface, theme.Background, false)
}

func profileCardSurface(lines []string, width int, surface string, selected, halfTop bool) []string {
	marker := " "
	if selected {
		marker = theme.Render("▌", theme.Accent, surface, false)
	}
	rows := make([]string, len(lines))
	for i, line := range lines {
		if i == 0 && halfTop {
			rows[i] = profileCardEdge(width, surface, selected, true)
			continue
		}
		rows[i] = theme.Render(layout.Pad(marker+layout.Crop(line, max(0, width-3)), width), theme.Foreground, surface, false)
	}
	return rows
}

// An unreadable library is not an empty library. Keep the first-load failure
// separate from the last successful snapshot, which survives refresh errors.
func (m View) unavailableProfiles(width int) (string, []layout.Region) {
	height := m.ViewportHeight
	state := m.Initial
	state.Title = m.Locale.T("profiles.loading")
	if state.Error {
		state.Title = m.Locale.T("profiles.unavailable")
		state.ActionID, state.ActionLabel = "page.refresh", m.Locale.T("profiles.retry")
	}
	body := m.empty(width, height, state)
	return strings.Join(body.Lines, "\n"), body.Targets
}
