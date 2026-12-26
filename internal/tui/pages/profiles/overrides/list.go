package overrides

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// listView renders the filtered rules, proxies or groups below the search bar.
type listView struct {
	Focus, Hover string
	Icons        widget.Icons
	Plain, Roomy bool
	Actions      RowActions
	Fallback     string
}

// render keeps the selection and viewport in sync with the filtered indices.
func (v listView) render(w *Workspace, block layout.Block, filtered matches, width, limit int) layout.Block {
	if filtered.count == 0 {
		return block
	}
	const linesPerItem = 2
	gap := 0
	if v.Roomy {
		gap = 1
	}
	if v.Roomy && width >= 24 {
		block.Lines = append(block.Lines, theme.Render(strings.Repeat("─", width), theme.Divider, theme.ModalBackground, false))
	}
	remaining := limit - len(block.Lines)
	// The last item has no following gap, so exactly 2N+(N−1) lines
	// are enough for N items in the wide list.
	maxItems := max(1, (remaining+gap)/(linesPerItem+gap))
	selected := filtered.index(w.Page.Selected)
	if selected < 0 {
		selected, w.Page.Selected = 0, filtered.at(0)
	}
	w.Page.Top = min(max(0, w.Page.Top, selected-maxItems+1), selected, max(filtered.count-maxItems, 0))
	numberWidth := len(strconv.Itoa(filtered.total))
	titleIndent := 2 + numberWidth + 2
	rowsStart := len(block.Lines)
	rowWidth := width
	if filtered.count > maxItems && width >= 2 {
		rowWidth--
	}
	var areas []widget.RowArea
	for offset := range min(filtered.count-w.Page.Top, maxItems) {
		index := filtered.at(w.Page.Top + offset)
		if offset > 0 && gap > 0 {
			block.Blank()
		}
		number := strconv.Itoa(index + 1)
		number = strings.Repeat(" ", numberWidth-len(number)) + number + "  "
		item, surface := v.row(w, index, rowWidth, titleIndent, number)
		// Status colors stay within their own record so adjacent edits remain distinct.
		if v.Roomy && !v.Plain && (surface == theme.SelectionBackground || surface == theme.HoverBackground) {
			areas = append(areas, widget.RowArea{
				Region: layout.Region{Y: len(block.Lines), W: rowWidth, H: len(item.Lines)}, Surface: surface,
			})
		}
		block.Append(item)
	}
	widget.ExtendHighlights(block.Lines, areas, theme.ModalBackground)
	if rowWidth < width {
		drawScrollbar(block.Lines[rowsStart:], rowWidth, w.Page.Top, maxItems, filtered.count)
	}
	return block
}

type entry struct {
	title, detail, policy string
	added, removed        bool
	position              mihomo.RulePosition
}

func (v listView) entry(w *Workspace, index int) entry {
	if w.Page.Name == "rules" {
		rule := w.Rules()[index]
		title, detail, policy := RuleColumns(rule.Text, v.Fallback)
		return entry{
			title: title, detail: detail, policy: policy, position: rule.Position,
			added: rule.Source == mihomo.EditSourceCustom, removed: rule.Removed,
		}
	}
	row := w.Outbounds()[index]
	kind, _ := row.Fields["type"].(string)
	item := entry{
		title: layout.Clean(row.Name), detail: layout.Clean(kind),
		added: row.Source == mihomo.EditSourceCustom, removed: row.Removed,
		position: mihomo.RuleAppend,
	}
	if row.Prepend {
		item.position = mihomo.RulePrepend
	}
	if w.Page.Name == "groups" {
		for _, key := range []string{"proxies", "use"} {
			if names := OutboundNames(row.Fields[key]); len(names) != 0 {
				item.detail += "  ·  " + layout.Clean(strings.Join(names, "、"))
			}
		}
	}
	return item
}

const actionWidth = 3 // Inline icon with one padding cell on either side.

func (v listView) row(w *Workspace, index, width, indent int, number string) (layout.Block, string) {
	item := v.entry(w, index)
	id := RowID(index)
	selected := v.Focus == ListID && w.Page.Selected == index
	_, actionIndex, onAction := v.Actions.Parse(v.Focus)
	bg, secondary, marker := theme.ModalBackground, theme.Muted, "  "
	focused := selected || onAction && actionIndex == index
	if focused {
		secondary = theme.SelectionForeground
	}
	// Added and removed rows keep their status color even when focused.
	switch {
	case item.removed:
		bg = theme.IncrementalRuleRemovedBackground
	case item.added:
		bg = theme.IncrementalRuleAddedBackground
	case focused:
		bg = theme.SelectionBackground
	case !v.Plain && v.Hover == id:
		bg = theme.HoverBackground
	}
	if selected {
		marker = theme.Render(widget.IconFocus+" ", theme.Focus, bg, false)
	}
	actionX := max(0, width-2*actionWidth)
	bodyWidth := max(0, actionX-indent)
	gutter := marker + theme.Render(number, secondary, bg, false)
	body := item.header(width, bodyWidth, indent, bg)
	buttons, hits := v.buttons(item, index, width, bg, secondary)
	top := layout.Pad(gutter+body, actionX) + buttons
	return layout.Block{
		Lines: []string{
			theme.Render(layout.Pad(top, width), theme.Foreground, bg, false),
			theme.Render(layout.Pad(strings.Repeat(" ", indent)+layout.Crop(item.detail, bodyWidth), width), secondary, bg, false),
		},
		// Buttons must win hit testing where the two-line row overlaps them.
		Targets: append(hits, layout.Region{ID: id, W: width, H: 2}),
	}, bg
}

func (item entry) header(width, bodyWidth, indent int, bg string) string {
	title, policy := item.title, item.policy
	body := layout.Pad(title, bodyWidth)
	if policy != "" && bodyWidth >= 3 {
		policyWidth := min(20, max(1, bodyWidth/3))
		const gap, minTitleWidth = 1, 13
		// Center the policy against the full row, including gutter and actions.
		// In a tight pane, move it just enough to keep the rule title readable.
		titleWidth := min(minTitleWidth, bodyWidth-policyWidth-gap)
		policyStart := min(bodyWidth-policyWidth, max(titleWidth+gap, (width-policyWidth)/2-indent))
		policy = layout.Crop(policy, policyWidth)
		policy = strings.Repeat(" ", (policyWidth-ansi.StringWidth(policy))/2) + policy
		body = layout.Pad(title, policyStart-gap) + " " +
			theme.Render(layout.Pad(policy, bodyWidth-policyStart), theme.Foreground, bg, false)
	}
	return body
}

func (v listView) buttons(item entry, index, width int, bg, secondary string) (string, []layout.Region) {
	space := strings.Repeat(" ", actionWidth)
	if v.Actions == "" || width < 2*actionWidth {
		return space + space, nil
	}
	var hits []layout.Region
	button := func(slot int, action, glyph, tooltip, hoverColor string) string {
		id := v.Actions.ID(action, index)
		x := width - (2-slot)*actionWidth
		hits = append(hits, (layout.Region{ID: id, X: x, W: actionWidth, H: 1}).WithTooltip("customization.editor."+tooltip))
		return widget.Button(v.Icons.Glyph(glyph), widget.ButtonOptions{
			Kind: widget.ButtonInlineIcon, Surface: bg, TextColor: secondary, IconHoverColor: hoverColor,
			Focused: v.Focus == id, Hovered: v.Hover == id, Plain: v.Plain,
		})
	}
	if item.removed {
		restore := button(1, "restore", widget.IconUndo, "restore_rule", theme.Accent)
		return space + restore, hits
	}
	move := space
	if item.added {
		switch item.position {
		case mihomo.RulePrepend:
			move = button(0, "relocate", widget.IconAppend, "move_rule_to_end", theme.Accent)
		case mihomo.RuleAppend:
			move = button(0, "relocate", widget.IconPrepend, "move_rule_to_start", theme.Accent)
		}
	}
	remove := button(1, "remove", widget.IconClose, "remove_rule", theme.Error)
	return move + remove, hits
}
