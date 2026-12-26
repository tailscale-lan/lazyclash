package overrides

import (
	"image"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	FormTabID     = "customization.editor.form-tab"
	YAMLTabID     = "customization.editor.yaml-tab"
	RuleTypeID    = "customization.editor.rule-type"
	RuleContentID = "customization.editor.rule-content"
	PolicyID      = "customization.editor.policy"
	LinksID       = "customization.editor.links"
	GroupTypeID   = "customization.editor.group-type"
	GroupNameID   = "customization.editor.group-name"
	MembersID     = "customization.editor.members"
	memberQueryID = "customization.editor.member-query"
	MemberRowsID  = "customization.editor.member-rows"
	MemberDoneID  = "customization.editor.member-done"
	FilterID      = "customization.editor.filter"
	PrependID     = "customization.editor.prepend"
	AppendID      = "customization.editor.append"
	YAMLTextID    = "customization.editor.yaml"
)

const MemberPrefix = "customization.editor.member."

type EditMode uint8

const (
	FormMode EditMode = iota + 1
	YAMLMode
)

// Widgets are copied once per active Bubble Tea frame, never by workers.
type Widgets struct {
	Text   textarea.Model
	Inline Preview
	parent *Preview
	Editor Editor
}

// Editor owns the fields, focus and pending changes of one incremental pane.
type Editor struct {
	Form
	template                         *template
	pending                          pendingEdit
	rule, name, filter, memberFilter textinput.Model
	links                            textarea.Model
	YAML                             document.Editor
	ruleSearch                       widget.MatchOptions
	Mode                             EditMode

	yamlOriginal                string
	yamlDirty, yamlCRLF         bool
	Zoomed, Picking             bool
	AreaOrigin                  image.Point
	memberIndex, memberTop      int
	scroll, scrollMax, PageSize int
	FollowFocus                 bool
	BlockedDelete               *DeleteBlock
}

// Rule and group forms retain their values after a successful addition. Link
// input is cleared on success, so it never needs a second copy here.
type template struct {
	Form
	rule, name string
}

func (e *Editor) HasUnaddedInput() bool {
	if e.links.Value() != "" {
		return true
	}
	rule, name := e.rule.Value(), e.name.Value()
	if rule == "" && name == "" && len(e.Members) == 0 {
		return false
	}
	t := e.template
	return t == nil || t.rule != rule || t.name != name || t.RuleType != e.RuleType ||
		t.Target != e.Target || t.GroupType != e.GroupType || !slices.Equal(t.Members, e.Members)
}

const (
	FilterClearID = FilterID + ".clear"
	FilterCaseID  = FilterID + ".case"
	FilterWordID  = FilterID + ".word"
	FilterRegexID = FilterID + ".regex"
)

const ReferencesID = "customization.editor.references"

// Only commit selection and retained input after the preview succeeds.
type pendingEdit struct {
	template        *template
	count           int
	prepend, visual bool
	outbound        string
}

type DeleteBlock struct {
	Name string
	Refs []mihomo.OutboundReference
}

func (e *Editor) Input(id string) *textinput.Model {
	switch id {
	case RuleContentID:
		return &e.rule
	case GroupNameID:
		return &e.name
	case FilterID:
		return &e.filter
	case memberQueryID:
		return &e.memberFilter
	}
	return nil
}

func (e *Editor) Area(id string) *textarea.Model {
	switch id {
	case LinksID:
		return &e.links
	case YAMLTextID:
		return e.YAML.Model
	}
	return nil
}

func (c *Workspace) BeginEditor(locale i18n.Localizer) tea.Cmd {
	if !c.IncrementalPage() {
		return nil
	}
	input := func(placeholder string) textinput.Model {
		v := widget.NewSearchInput(placeholder, 0, theme.ModalBackground)
		v.Prompt = ""
		v.SetVirtualCursor(true)
		return v
	}
	hint := "customization.editor.outbound_filter_hint"
	if c.Page.Name == "rules" {
		hint = "rules.search_placeholder"
	}
	c.Editor = Editor{
		rule: input("example.com"), name: input(""), filter: input(locale.T(hint)),
		memberFilter: input(locale.T("customization.editor.filter_hint")),
		Form:         NewForm(),
		links:        *widget.NewTextarea("", "socks5://host:1080#Name", 3),
		YAML:         document.NewEditor(""),
		Mode:         FormMode,
	}

	c.Editor.filter.SetVirtualCursor(false)
	return c.FocusEditor(c.bodyControls(false)[0])
}

func (c *Workspace) bodyControls(canAdd bool) []string {
	e := &c.Editor
	if e.Mode == YAMLMode {
		return []string{YAMLTextID}
	}
	var ids []string
	switch c.Page.Name {
	case "rules":
		ids = []string{RuleTypeID, RuleContentID, PolicyID}
	case "proxies":
		ids = []string{LinksID}
	case "groups":
		ids = []string{GroupTypeID, GroupNameID, MembersID}
		if e.Picking {
			return append(ids, memberQueryID, MemberRowsID, MemberDoneID, FilterID, ListID)
		}
	}
	if canAdd {
		ids = append(ids, PrependID, AppendID)
	}
	return append(ids, FilterID, ListID)
}

func (c *Workspace) FocusEditor(id string) tea.Cmd {
	e := &c.Editor
	if previous := e.Input(c.Page.Focus); previous != nil {
		previous.Blur()
	}
	if previous := e.Area(c.Page.Focus); previous != nil {
		previous.Blur()
	}
	c.Page.Focus = id
	e.FollowFocus = true
	if next := e.Input(id); next != nil {
		return next.Focus()
	}
	if next := e.Area(id); next != nil {
		return next.Focus()
	}
	return nil
}

// EditInput returns a message key on failure. A nil command can still change the draft.
func (c *Workspace) EditInput(msg tea.Msg) (cmd tea.Cmd, changed bool, problem string) {
	e := &c.Editor
	if paste, ok := msg.(tea.PasteMsg); ok && len(paste.Content) > pasteLimit {
		return nil, false, "customization.editor.paste_limit"
	}
	if input := e.Input(c.Page.Focus); input != nil {
		changed, cmd = widget.UpdateText(input, msg)
		if changed {
			switch c.Page.Focus {
			case FilterID:
				c.filterEdited()
			case memberQueryID:
				e.memberTop, e.memberIndex = 0, 0
			}
		}
	}
	if area := e.Area(c.Page.Focus); area != nil {
		before := area.Value()
		if c.Page.Focus == YAMLTextID {
			var failure string
			cmd, failure = e.YAML.Handle(msg, before)
			if failure != "" {
				return nil, false, failure
			}
		} else {
			*area, cmd = area.Update(msg)
		}
		if value := area.Value(); value != before {
			changed = true
			if c.Page.Focus == YAMLTextID {
				e.yamlDirty = value != e.yamlOriginal
			}
		}
	}
	return cmd, changed, ""
}

func (c *Workspace) Candidates() []string {
	return c.memberCandidates(c.Editor.name.Value(), c.Editor.memberFilter.Value())
}

// The picker is a single Tab stop, but only a painted member row is actionable.
func (c *Workspace) FocusTarget() string {
	if c.Page.Focus != MemberRowsID {
		return c.Page.Focus
	}
	names := c.Candidates()
	if i := c.Editor.memberIndex; i >= 0 && i < len(names) {
		return MemberPrefix + names[i]
	}
	return ""
}

func (c *Workspace) HasChoice(id string) bool {
	value, _ := c.choice(id)
	return value != nil
}

func (c *Workspace) Selector(id string) (widget.Select, bool) {
	value, choices := c.choice(id)
	if value == nil {
		return widget.Select{}, false
	}
	items := make([]widget.MenuItem, len(choices))
	for i, choice := range choices {
		items[i] = widget.MenuItem{ID: choice, Label: choice}
	}
	return widget.Select{Items: items, Value: *value, Layout: widget.SelectField}, true
}

func (c *Workspace) ApplyChoice(id, action string) {
	if value, choices := c.choice(id); value != nil && slices.Contains(choices, action) {
		*value = action
	}
}

func (c *Workspace) choice(id string) (*string, []string) {
	e := &c.Editor
	if e.Mode != FormMode {
		return nil, nil
	}
	switch {
	case c.Page.Name == "rules" && id == RuleTypeID:
		return &e.RuleType, ruleTypes
	case c.Page.Name == "rules" && id == PolicyID:
		return &e.Target, c.Draft.View.GroupMemberNames
	case c.Page.Name == "groups" && id == GroupTypeID:
		return &e.GroupType, groupTypes
	}
	return nil, nil
}

func (c *Workspace) Actions() RowActions {
	if c.Editor.Mode != FormMode || c.Draft.Token == "" {
		return ""
	}
	switch c.Page.Name {
	case "rules":
		return RuleActions
	case "proxies", "groups":
		return OutboundActions
	}
	return ""
}

func (w *Workspace) MemberAction(id string) string {
	e := &w.Editor
	switch id {
	case MembersID:
		e.Picking = !e.Picking
		e.memberIndex, e.memberTop = 0, 0
		e.memberFilter.Reset()
		if e.Picking {
			return memberQueryID
		}
		return MembersID
	case MemberDoneID:
		e.Picking = false
		return MembersID
	}
	if name, ok := strings.CutPrefix(id, MemberPrefix); ok && e.Picking {
		if index := slices.Index(w.Candidates(), name); index >= 0 {
			e.memberIndex = index
			e.toggleMember(name)
			return MemberRowsID
		}
	}
	return ""
}
