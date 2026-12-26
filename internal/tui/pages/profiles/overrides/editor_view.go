package overrides

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// View renders the current workspace with frame-local presentation state.
type View struct {
	*Workspace
	widget.ControlState
	Locale    i18n.Localizer
	Expanded  string
	LocalDiff LocalDiff
	Wide      bool
	Saving    bool
}

func (v View) label(key string, args ...any) string {
	return v.Locale.T("customization.editor."+key, args...)
}

func (v View) button(id, label string, kind widget.ButtonKind) widget.ButtonSpec {
	options := v.Button(id)
	options.Kind = kind
	return widget.ModalFooterButton(id, label, options)
}

func (v View) FormBlock(width, depth int, roomy bool) layout.Block {
	c := v.Workspace
	e := &c.Editor
	if e.Mode == YAMLMode {
		return v.yamlBlock(width, depth)
	}
	var form layout.Block
	addField := func(field layout.Block) {
		form.Append(field)
		if roomy {
			form.Blank()
		}
	}
	switch c.Page.Name {
	case "rules":
		addField(v.field(RuleTypeID, "rule_type", "", width))
		addField(v.field(RuleContentID, "rule_content", "", width))
		addField(v.field(PolicyID, "policy", "", width))
	case "proxies":
		rows := 3
		if roomy {
			rows = min(7, max(3, depth-8))
		}
		lines := document.TextareaLines(&e.links, theme.Panel, width, rows)
		form.Append(layout.Block{
			Lines:   lines,
			Targets: []layout.Region{{ID: LinksID, W: width, H: len(lines)}},
		})
	case "groups":
		addField(v.field(GroupTypeID, "group_type", "", width))
		addField(v.field(GroupNameID, "group_name", "", width))
		members := strings.Join(e.Members, "、")
		if members == "" {
			members = v.label("choose_members")
		}
		addField(v.field(MembersID, "members", members, width))
		if e.Picking {
			form.Append(v.picker(width))
			return form
		}
	}
	if c.Page.Name == "proxies" {
		for _, hint := range strings.Split(layout.Wrap(v.label("links_hint"), width), "\n") {
			form.Lines = append(form.Lines, theme.Render(hint, theme.Muted, theme.ModalBackground, false))
		}
	} else if !roomy {
		form.Blank()
	}
	form.Append(v.AddButtons(width))
	return form
}

func (v View) field(id, key, value string, width int) layout.Block {
	c := v.Workspace
	e := &c.Editor
	label := v.label(key)
	labelWidth := min(16, max(10, width/3), width/2)
	fieldWidth := max(1, width-labelWidth)
	marker, bg := "  ", theme.Panel
	focus := c.Page.Focus
	if e.Input(id) == nil {
		focus = v.KeyboardFocus()
	}
	if focus == id && !v.Disabled && v.Expanded != id {
		marker = theme.Render(widget.IconFocus+" ", theme.Focus, theme.ModalBackground, false)
		bg = theme.SelectionBackground
	}
	head := layout.Pad(marker+label, labelWidth)
	if choice, choices := c.choice(id); choice != nil || id == MembersID {
		expanded := v.Expanded == id
		options := widget.ButtonOptions{
			Surface: theme.ModalBackground, Hovered: v.Hover == id, Disabled: v.Disabled || len(choices) == 0, Plain: v.Plain,
		}
		if id == MembersID {
			// The inline member picker shares the field face, not the single-choice menu.
			options.Disabled = v.Disabled
			expanded = e.Picking
		} else {
			value = *choice
		}
		selector := widget.Select{Icons: v.Icons, Value: value, Layout: widget.SelectField}
		face, hit := selector.Render(id, options, expanded, fieldWidth)
		block := layout.Block{Lines: []string{head + face}}
		if hit.H > 0 {
			if id == MembersID {
				hit.W = width
			} else {
				hit.X += labelWidth
			}
			block.Targets = []layout.Region{hit}
		}
		return block
	}
	if input := e.Input(id); input != nil {
		input.SetWidth(max(1, fieldWidth-3))
		widget.StyleInput(input, bg, false)
		value = input.View()
	}
	face := theme.Render(layout.Pad(" "+value, fieldWidth), theme.Foreground, bg, false)
	return layout.Block{Lines: []string{head + face}, Targets: []layout.Region{{ID: id, W: width, H: 1}}}
}

func (v View) AddButtons(width int) layout.Block {
	page := v.Page.Name
	prepend := v.button(PrependID, v.Icons.Prefix(widget.IconPrepend)+v.label("prepend_"+page), widget.ButtonModalAccent)
	appendButton := v.button(AppendID, v.Icons.Prefix(widget.IconAppend)+v.label("append_"+page), widget.ButtonModalAccent)
	disabled := !v.AddReady()
	for _, button := range []*widget.ButtonSpec{&prepend, &appendButton} {
		button.Options.Compact = true
		button.Options.Disabled = disabled
	}
	// Compact footer buttons leave one cell between faces. Give the group
	// just that much space so the existing trailing layout starts at column 0.
	pair := widget.FitButtons(width-1, prepend, appendButton)
	if pairWidth := pair[0].Width() + 1 + pair[1].Width(); pairWidth <= width {
		return widget.FooterButtons(pairWidth, prepend, appendButton)
	}
	var block layout.Block
	for _, button := range []widget.ButtonSpec{prepend, appendButton} {
		block.Append(widget.FooterButtons(min(width, button.Width()), button))
	}
	return block
}

func (v View) picker(width int) layout.Block {
	c := v.Workspace
	e := &c.Editor
	block := v.field(memberQueryID, "filter", "", width)
	names := c.Candidates()
	if len(names) == 0 {
		block.Lines = append(block.Lines, v.Locale.T("customization.empty"))
	}
	e.memberIndex = min(e.memberIndex, max(0, len(names)-1))
	e.memberTop = min(max(0, e.memberIndex-4, e.memberTop), e.memberIndex)
	for i := e.memberTop; i < min(len(names), e.memberTop+5); i++ {
		name := names[i]
		check := "[ ] "
		if slices.Contains(e.Members, name) {
			check = "[x] "
		}
		id := MemberPrefix + name
		label := layout.Clean(name)
		bg, prefix := theme.Panel, "  "
		if v.KeyboardFocus() == MemberRowsID && e.memberIndex == i {
			bg = theme.SelectionBackground
			prefix = theme.Render(widget.IconFocus+" ", theme.Focus, bg, false)
		} else if v.Hover == id {
			bg = theme.ButtonHoverBackground
		}
		block.Append(layout.Block{
			Lines:   []string{theme.Render(layout.Pad(prefix+check+label, width), theme.Foreground, bg, false)},
			Targets: []layout.Region{{ID: id, W: width, H: 1}},
		})
	}
	block.Append(widget.FooterButtons(width, v.button(MemberDoneID, v.label("members_done"), widget.ButtonPrimary)))
	return block
}

func (v View) yamlBlock(width, depth int) layout.Block {
	c := v.Workspace
	lines := c.Editor.YAML.Lines(width, depth)
	return layout.Block{
		Lines:   lines,
		Targets: []layout.Region{{ID: YAMLTextID, W: width, H: len(lines)}},
	}
}

func (v View) searchBar(width, count, total int, matchErr error) layout.Block {
	c := v.Workspace
	state := v.ControlState
	e := &c.Editor
	buttons := e.ruleSearch.Buttons(state, FilterID)
	bar := widget.SearchBar{
		CountWidth: 2 + widget.SearchCountWidth(total), Surface: theme.ModalBackground, CountID: ListID,
	}
	fieldWidth, _ := bar.SearchGeometry(width)
	widget.ResizeInput(&e.filter, widget.InputTextWidth(fieldWidth, widget.MatchControlsWidth, true))
	field := state.SearchField(e.filter, FilterID, FilterClearID, fieldWidth, buttons, matchErr != nil)
	prefix := "  "
	if v.KeyboardFocus() == ListID {
		prefix = theme.Render(widget.IconFocus+" ", theme.Focus, theme.ModalBackground, false)
	}
	countLabel := v.Locale.T("rules.count", total)
	if strings.TrimSpace(e.filter.Value()) != "" {
		countLabel = v.Locale.T("rules.filtered_count", count, total)
	}
	block := bar.Render(field, width, prefix+countLabel)
	if matchErr != nil {
		block.Lines = append(block.Lines, theme.Render(layout.Crop(v.Locale.T("rules.invalid_regex"), width), theme.Error, theme.ModalBackground, false))
	}
	return block
}

func (v View) List(width, limit int, roomy bool) layout.Block {
	filtered := v.matches()
	block := v.searchBar(width, filtered.count, filtered.total, filtered.err)
	list := listView{Focus: v.KeyboardFocus(), Hover: v.Hover, Icons: v.Icons, Plain: v.Plain, Roomy: roomy, Actions: v.Actions(), Fallback: v.label("fallback")}
	return list.render(v.Workspace, block, filtered, width, limit)
}

func (v View) AddReady() bool {
	id, value := v.AdditionInput()
	return id != "" && v.canAdd(v.Editor.Form, value)
}

// EditorFocus is the focus order inside the editor. The dialog supplies
// its shared YAML tools, cancel, references and save actions separately.
func (v View) EditorFocus(targets []layout.Region) []string {
	ids := []string{FormTabID, YAMLTabID}
	for _, id := range v.bodyControls(v.AddReady()) {
		ids = append(ids, id)
		if id == FilterID {
			if v.Editor.filter.Value() != "" {
				ids = append(ids, FilterClearID)
			}
			ids = append(ids, FilterCaseID, FilterWordID, FilterRegexID)
		}
	}
	return v.Actions().appendFocus(ids, targets, v.Page.Selected)
}

func (e *Editor) ScrollBy(delta int) {
	e.FollowFocus = false
	e.scroll = min(max(0, e.scroll+delta), e.scrollMax)
}

// PaintEditor uses a single logical form for focus, pointer coordinates
// and clipping. In a narrow pane the list scrolls with that form.
func (v View) PaintEditor(surface widget.Surface, x, y, width, height int, wide bool) []layout.Region {
	e := &v.Editor
	left := width
	if wide && e.Mode == FormMode {
		left = (width - 3) / 2
	}
	form := v.FormBlock(left, height, wide)
	var hits []layout.Region
	if e.Mode == FormMode {
		if wide {
			for row := y; row < y+height; row++ {
				surface.Put(x+left+1, row, theme.Render("│", theme.Divider, theme.ModalBackground, false))
			}
			hits = surface.PutBlock(x+left+3, y, v.List(width-left-3, height, true))
		} else {
			form.Lines = append(form.Lines, theme.Render(strings.Repeat("─", left), theme.Divider, theme.ModalBackground, false))
			form.Append(v.List(left, height-len(form.Lines), false))
		}
	}
	e.PageSize = height
	e.scrollMax = max(0, len(form.Lines)-height)
	e.scroll = min(e.scroll, e.scrollMax)
	if e.FollowFocus {
		v.revealFocus(form, height)
	}
	for _, target := range form.Targets {
		if e.Area(target.ID) != nil {
			e.AreaOrigin.X = surface.Bounds.X + x + target.X + document.TextareaInset
			e.AreaOrigin.Y = surface.Bounds.Y + y + target.Y - e.scroll
			break
		}
	}
	form.ClipRows(left, e.scroll, e.scroll+height)
	for i, line := range form.Lines {
		form.Lines[i] = layout.Crop(line, left)
	}
	for i := range form.Targets {
		form.Targets[i].Y -= e.scroll
	}
	return append(hits, surface.PutBlock(x, y, form)...)
}

func (v View) revealFocus(block layout.Block, height int) {
	c := v.Workspace
	e := &c.Editor
	id := c.FocusTarget()
	if id == ListID {
		row := RowID(c.Page.Selected)
		if slices.ContainsFunc(block.Targets, func(target layout.Region) bool { return target.ID == row }) {
			id = row
		}
	}
	for _, target := range block.Targets {
		if target.ID == id {
			e.scroll = min(e.scrollMax, max(0, min(e.scroll, target.Y), target.Y+target.H-height))
			return
		}
	}
}

func (v View) DeleteWarning() string {
	c := v.Workspace
	if blocked := c.Editor.BlockedDelete; blocked != nil {
		key := "node_referenced"
		if c.Page.Name == "groups" {
			key = "group_referenced"
		}
		return v.label(key, len(blocked.Refs), layout.Clean(blocked.Name))
	}
	return ""
}

func (v View) References() (title, body string) {
	c := v.Workspace
	blocked := c.Editor.BlockedDelete
	if c.Actions() != OutboundActions || blocked == nil {
		return "", ""
	}
	lines := make([]string, 0, len(blocked.Refs))
	for _, ref := range blocked.Refs {
		switch ref.Kind {
		case mihomo.OutboundReferenceRule:
			lines = append(lines, v.label("reference_rule", ref.Index, layout.Clean(ref.Rule)))
		case mihomo.OutboundReferenceSubRule:
			lines = append(lines, v.label("reference_sub_rule", layout.Clean(ref.Name), ref.Index, layout.Clean(ref.Rule)))
		case mihomo.OutboundReferenceMember:
			lines = append(lines, v.label("reference_member", layout.Clean(ref.Name), ref.Index))
		case mihomo.OutboundReferenceFallback:
			lines = append(lines, v.label("reference_fallback", layout.Clean(ref.Name)))
		case mihomo.OutboundReferenceDialer:
			lines = append(lines, v.label("reference_dialer", layout.Clean(ref.Name)))
		}
	}
	return v.label("references_title", layout.Clean(blocked.Name)), strings.Join(lines, "\n")
}
