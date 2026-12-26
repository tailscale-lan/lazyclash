package overrides

import (
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	CloseID           = "customization.close"
	SaveID            = "customization.save"
	IncrementalEditID = "customization.incremental.edit"
	OpenDocumentID    = "customization.open-document"
	ToggleID          = "customization.override.toggle"
	DeleteID          = "customization.override.delete"
	EditID            = "customization.override.edit"
)

func (v View) Buttons() []widget.ButtonSpec {
	c := v.Workspace
	button := func(id, key string, kind widget.ButtonKind) widget.ButtonSpec {
		return v.button(id, v.Locale.T("customization."+key), kind)
	}
	cancel := func() widget.ButtonSpec { return button(BackID, "cancel", widget.ButtonSecondary) }
	if c.IncrementalPage() {
		if v.Disabled && !v.Saving {
			return nil
		}
		back, save := cancel(), button(SaveID, "save", widget.ButtonPrimary)
		back.Options.Disabled = v.Saving
		save.Options.Disabled = v.Saving || !c.CanSave()
		if !v.Saving && c.Editor.BlockedDelete != nil {
			return []widget.ButtonSpec{button(ReferencesID, "editor.view_references", widget.ButtonModalAccent), back, save}
		}
		return []widget.ButtonSpec{back, save}
	}
	switch c.Page.Name {
	case "confirm":
		kind := widget.ButtonDanger
		if c.Confirmation == "delete" {
			kind = widget.ButtonDangerConfirm
		}
		return []widget.ButtonSpec{cancel(), button(SaveID, c.Confirmation, kind)}
	case "input":
		return []widget.ButtonSpec{cancel(), button(SaveID, "stage", widget.ButtonPrimary)}
	}
	var actions []widget.ButtonSpec
	add := func(id, key string, kind widget.ButtonKind) { actions = append(actions, button(id, key, kind)) }
	switch {
	case c.WorkspacePage():
		if c.Page.Name != "hub" && !c.RailVisible(v.Wide) {
			add(BackID, "workspace.back_list", widget.ButtonSecondary)
		}
		add(CloseID, "close", widget.ButtonSecondary)
	case c.Page.Name == GlobalPage:
		add(BackID, "close", widget.ButtonSecondary)
	default:
		add(BackID, "back", widget.ButtonSecondary)
	}
	switch c.Page.Name {
	case "profile":
		add(EditID, "workspace.edit_local", widget.ButtonPrimary)
	case GlobalPage:
		if c.Global == nil {
			return actions
		}
		_, present, enabled := c.Override(true)
		label := "workspace.create"
		if present {
			toggle := "workspace.enable"
			if enabled {
				toggle = "workspace.disable"
			}
			add(ToggleID, toggle, widget.ButtonSecondary)
			add(DeleteID, "workspace.delete", widget.ButtonDanger)
			label = "workspace.edit"
		}
		add(EditID, label, widget.ButtonPrimary)
	default:
		if label := v.ExpandLabel(); label != "" {
			add(OpenDocumentID, label, widget.ButtonSecondary)
		}
		if kind := c.PreviewKind(); kind != "" {
			add(IncrementalEditID, "editor."+kind, widget.ButtonPrimary)
		} else if c.Page.Name == "hub" && c.CanSave() && !c.Direct {
			add(SaveID, "save", widget.ButtonPrimary)
		}
	}
	return actions
}

func (v View) ModeTabs(shape widget.Shape) widget.Segmented {
	c := v.Workspace
	selected := FormTabID
	if c.Editor.Mode == YAMLMode {
		selected = YAMLTabID
	}
	return widget.Segmented{Shape: shape, Surface: v.Surface,
		Items: []widget.Segment{
			{ID: FormTabID, Label: v.label("form_tab")},
			{ID: YAMLTabID, Label: v.label("yaml_tab")},
		},
		Selected: selected, PointerFocus: v.PointerFocus, Focused: c.Page.Focus, Hovered: v.Hover,
		Disabled: v.Disabled || c.Draft.Token == "", Plain: v.Plain,
	}
}
