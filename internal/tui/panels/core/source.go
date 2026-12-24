package core

import (
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (w *Model) SourceSelector(locale i18n.Localizer, icons widget.Icons) widget.Select {
	value := "stable"
	if w.LocalMode {
		value = "local"
	} else if w.Specific {
		value = "specific"
	}
	stable := locale.T("dashboard.setup.stable")
	if w.UpdateCheck.LatestVersion != "" {
		stable = locale.T("dashboard.setup.stableRelease", layout.Clean(w.UpdateCheck.LatestVersion))
	}
	if w.UpdateCheck.Bundled {
		stable = locale.T("dashboard.setup.bundledRelease", layout.Clean(w.UpdateCheck.LatestVersion))
	}
	return widget.Select{Icons: icons, Value: value, Layout: widget.SelectField, Items: []widget.MenuItem{
		{ID: "stable", Label: stable},
		{ID: "specific", Label: locale.T("dashboard.setup.pinned")},
		{ID: "local", Label: locale.T("dashboard.setup.file")},
	}}
}

// UsesBundle reports whether the selected core is embedded in this client.
func (w *Model) UsesBundle() bool {
	return !w.LocalMode && !w.Specific && w.UpdateCheck.Bundled
}

// SourceForm presents the same source, tag and local file inputs on the
// overview and in the replacement dialog. The caller supplies the route.
type SourceForm struct {
	Model                 *Model
	Controls              widget.ControlState
	Menu                  *widget.Menu
	Locale                i18n.Localizer
	Method                widget.Select
	MethodLabel           string
	SourceHint            string
	Address               *textinput.Model
	Width, FileLabelWidth int
	Inline, Compact       bool
	Checking, LocalOnly   bool
}

const localPathExample = "/usr/local/bin/mihomo"

func (w *Model) sourceWidths(fileLabelWidth int) (int, int) {
	if w.LocalMode {
		return fileLabelWidth + 3, ansi.StringWidth(localPathExample) + 7
	}
	return 21, 19
}

func (f SourceForm) render(action layout.Block) layout.Block {
	w := f.Model
	source := w.SourceSelector(f.Locale, f.Controls.Icons)
	if source.Value == "stable" && f.Checking {
		source.Value, source.Placeholder = "", f.Locale.T("dashboard.setup.checking")
	}

	const gap = 1
	space := f.Width - gap
	if len(action.Lines) > 0 {
		space -= ansi.StringWidth(action.Lines[0]) + gap
	}
	minSource, minRoute := w.sourceWidths(f.FileLabelWidth)
	wrapAction := f.Compact && space < minSource+minRoute && f.Width-gap >= minSource+minRoute
	if wrapAction {
		space = f.Width - gap
	}
	stack := space < minSource+minRoute
	sourceWidth, routeWidth := f.Width, f.Width
	if !stack {
		sourceWidth = max(minSource, min(space*4/7, space-minRoute))
		routeWidth = space - sourceWidth
	}

	sourceFace := f.selector(SourceID, source, sourceWidth)
	if f.LocalOnly {
		sourceFace = layout.Block{Lines: []string{f.Locale.T("dashboard.setup.file")}}
	}
	sourceField := f.labeled("dashboard.setup.source", sourceWidth, sourceFace)
	var tagField, routeField layout.Block
	if w.LocalMode {
		input := w.Local
		input.Placeholder = localPathExample
		routeField = f.labeled("dashboard.setup.coreFile", routeWidth, f.Field("local", input, routeWidth))
	} else if w.UsesBundle() {
		hint := theme.Render(layout.Crop(f.Locale.T("dashboard.setup.bundledHelp"), routeWidth), theme.Muted, f.Controls.Surface, f.Controls.Dim)
		routeField = f.labeled("dashboard.setup.downloadMethod", routeWidth, layout.Block{Lines: []string{layout.Pad(hint, routeWidth)}})
	} else {
		routeField = f.labeled("dashboard.setup.downloadMethod", routeWidth, f.downloadMethod(routeWidth))
		if w.Specific {
			input := w.Version
			if w.UpdateCheck.LatestVersion != "" {
				input.Placeholder = layout.Clean(w.UpdateCheck.LatestVersion)
			}
			tagField = f.labeled("dashboard.setup.tag", sourceWidth, f.Field("version-input", input, sourceWidth))
		}
	}

	var body layout.Block
	if stack {
		body.Append(sourceField)
		if len(tagField.Lines) > 0 {
			body.Blank()
			body.Append(tagField)
		}
		body.Blank()
		body.Append(routeField)
		body.Append(f.routeAddress(f.Width))
	} else {
		if f.Inline && !wrapAction {
			body.Blank()
		}
		columns := []layout.Block{sourceField, routeField}
		if len(action.Lines) > 0 && !wrapAction {
			button := layout.Block{Lines: []string{""}}
			button.Append(action)
			columns = append(columns, button)
		}
		body.Append(widget.Join(gap, columns...))
		address := f.routeAddress(f.Width - sourceWidth - gap)
		if f.SourceHint != "" && len(tagField.Lines) == 0 {
			hint := theme.Render(f.SourceHint, theme.Muted, f.Controls.Surface, f.Controls.Dim)
			tagField.Lines = []string{layout.Pad(hint, sourceWidth)}
		}
		if len(address.Lines) > 0 || len(tagField.Lines) > 0 {
			body.Blank()
			if len(tagField.Lines) == 0 {
				tagField.Lines = []string{strings.Repeat(" ", sourceWidth)}
			}
			body.Append(widget.Join(gap, tagField, address))
		}
	}
	if (stack || wrapAction) && len(action.Lines) > 0 {
		body.Blank()
		offset := max(0, f.Width-ansi.StringWidth(action.Lines[0]))
		for i := range action.Targets {
			action.Targets[i].X += offset
		}
		action.Lines[0] = layout.Pair("", action.Lines[0], f.Width)
		body.Append(action)
	}
	if path := strings.TrimSpace(w.Local.Value()); w.LocalMode && path != "" && !filepath.IsAbs(path) {
		body.Lines = append(body.Lines, strings.Split(layout.Wrap(theme.Render(f.Locale.T("dashboard.setup.pathHint"), theme.Muted, f.Controls.Surface, f.Controls.Dim), f.Width), "\n")...)
	}
	return body
}

func (f SourceForm) id(action string) string {
	if f.Inline {
		return "setup." + action
	}
	return action
}

func (f SourceForm) buttonOptions(id string) widget.ButtonOptions {
	options := f.Controls.Button(id)
	options.Disabled = f.Controls.Disabled
	return options
}

func (f SourceForm) selector(action string, choice widget.Select, width int) layout.Block {
	id := f.id(action)
	face, hit := choice.Render(id, f.buttonOptions(id), f.Menu != nil && f.Menu.SelectOpen(id), width)
	block := layout.Block{Lines: []string{face}}
	if hit.ID != "" {
		block.Targets = []layout.Region{hit}
	}
	return block
}

func (f SourceForm) labeled(label string, width int, control layout.Block) layout.Block {
	heading := theme.Render(f.Locale.T(label), theme.Muted, f.Controls.Surface, f.Controls.Dim)
	b := layout.Block{Lines: []string{layout.Pad(heading, width)}}
	b.Append(control)
	return b
}

func (f SourceForm) downloadMethod(width int) layout.Block {
	if f.Inline {
		return f.selector("method", f.Method, width)
	}
	options := f.buttonOptions("network")
	options.Kind = widget.ButtonModalSecondary
	method := layout.Crop(f.MethodLabel, width-6)
	face := widget.ButtonWithin(width, method+" "+f.Controls.Icons.Glyph(widget.IconDetail), options)
	b := layout.Block{Lines: []string{face}}
	if !options.Disabled {
		b.Targets = []layout.Region{{ID: "network", W: ansi.StringWidth(face), H: 1}}
	}
	return b
}

func (f SourceForm) Field(action string, input textinput.Model, width int) layout.Block {
	id := f.id(action)
	options := f.buttonOptions(id)
	focus := f.Controls.Focus
	options.Focused = focus == id
	if options.Focused && !options.Disabled {
		input.Focus()
	} else {
		input.Blur()
	}
	surface := theme.FilledFieldSurface(options.Hovered, options.Disabled)
	b := widget.Input(input, widget.InputOptions{
		ID: id, Icons: f.Controls.Icons, ClearID: id + ".clear", ClearHovered: f.Controls.Hover == id+".clear", ClearFocused: focus == id+".clear",
		Width: min(width, widget.MaxInputWidth), Surface: surface, Focused: options.Focused,
		Hovered: options.Hovered, FieldFace: true, Plain: options.Plain, Invalid: input.Err != nil, Disabled: options.Disabled,
	})
	if options.Disabled && !f.Inline {
		b.Targets = nil
	}
	return b
}

func (f SourceForm) routeAddress(width int) layout.Block {
	w := f.Model
	if !f.Inline || w.LocalMode || w.UsesBundle() || f.Address == nil {
		return layout.Block{}
	}
	input := *f.Address
	switch f.Method.Value {
	case download.MethodAccelerated:
		input.Placeholder = f.Locale.T("wizard.network.prefix_placeholder")
		address := f.labeled("wizard.network.prefix", width, f.Field("prefix", input, width))
		address.Append(networkview.MirrorLinks(width, "setup.", f.Locale, f.Controls))
		return address
	case download.MethodProxy:
		input.Placeholder = "http://127.0.0.1:7890"
		return f.labeled("wizard.network.proxy_url", width, f.Field("proxy-url", input, width))
	default:
		return layout.Block{}
	}
}
