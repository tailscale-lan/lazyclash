package downloads

import (
	"charm.land/bubbles/v2/textinput"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// View captures the foreground state needed to render the route editor.
type View struct {
	*Model
	Focus, Error, Job, Spinner, ReleaseURL string
	Floating, Monochrome                   bool
}

func (v View) Document(d modal.Document) (modal.Document, []modal.Action, string) {
	method := v.Draft.Normalized().Method
	tabs := widget.Tabs{
		Variant: widget.LineTabs, Surface: theme.ModalBackground, Inset: min(1, d.Width/3), Gap: 4,
		Selected: "method-" + method, PointerFocus: d.Pointer, Focused: v.Focus, Hovered: d.Hover, Plain: v.Monochrome,
	}
	for _, method := range v.Methods() {
		tabs.Items = append(tabs.Items, widget.Tab{ID: "method-" + method, Label: d.Locale.T("wizard.method." + method)})
	}
	strip := tabs.Layout(d.Width)
	d.Lines, d.Targets = strip.Lines, strip.Targets
	d.Blank()
	panelStart := len(d.Lines)

	var inputErr string
	address := func(id, label, help string, input *textinput.Model) {
		d.Field(id, widget.InputLabel{
			Text: d.Locale.T(label), Required: true, Tooltip: layout.Tooltip{MessageKey: help},
		}, input, v.Focus, widget.IconClose, widget.TextFieldWidth)
		if input.Err != nil {
			inputErr = layout.Clean(d.Locale.Error(input.Err))
			d.Line(theme.Render(inputErr, theme.Error, theme.ModalBackground, false))
		}
	}
	switch method {
	case download.MethodDirect:
		d.Line(d.Locale.T("wizard.network.direct_help"))
	case download.MethodEnvironment:
		status, err := download.EnvironmentStatus()
		if err != nil {
			status = "invalid"
		}
		d.Line(d.Locale.T("wizard.environment." + status))
	case download.MethodAccelerated:
		address("prefix", "wizard.network.prefix", "wizard.network.prefixHelp", &v.Prefix)
		links := networkview.MirrorLinks(d.Width, "", d.Locale, widget.ControlState{
			Icons: d.Icons, PointerFocus: d.Pointer, Focus: v.Focus, Hover: d.Hover,
			Plain: d.Plain, Surface: theme.ModalBackground, Disabled: v.Job == "save-network",
		})
		for _, hit := range links.Targets {
			hit.Y += len(d.Lines)
			d.Targets = append(d.Targets, hit)
		}
		d.Lines = append(d.Lines, links.Lines...)
		label := d.Locale.T("wizard.network.preview_toggle")
		if v.PreviewURL {
			label = d.Locale.T("wizard.network.preview_hide")
		}
		d.Control("url-preview", label, v.Focus, widget.ButtonText)
		if v.PreviewURL && inputErr == "" {
			original := v.ReleaseURL
			if original == "" {
				original = "https://github.com/Hoxiee/rain-core/releases/latest/download/checksums.txt"
			}
			if value, err := v.Draft.Preview(original); err == nil {
				d.Line(theme.Render(value, theme.Muted, theme.ModalBackground, false))
			} else {
				d.Line(theme.Render(layout.Clean(d.Locale.Error(err)), theme.Error, theme.ModalBackground, false))
			}
		}
	case download.MethodProxy:
		address("proxy-url", "wizard.network.proxy_url", "wizard.network.proxy_protocols", &v.Proxy)
		d.Blank()
	}

	// Reserve the address editor's rows so switching methods leaves the
	// dialog and its actions in place. Short viewports use every available row.
	if v.Floating {
		for len(d.Lines)-panelStart < 6 {
			d.Blank()
		}
	}
	testLabel := d.Locale.T("wizard.test_connection")
	if v.Job == "network" {
		testLabel = d.Locale.T("wizard.network.stop_test")
		d.Line(v.Spinner + " " + d.Locale.T("wizard.network.testing"))
	} else if v.Version.Status == Passed || v.Version.Status == Failed {
		testLabel = d.Locale.T("wizard.network.retest")
		v.ShowChecks(&d, v.Focus)
	}
	if v.Error != "" && v.Error != inputErr {
		d.Blank()
		d.Line(theme.Render(layout.Clean(v.Error), theme.Error, theme.ModalBackground, false))
	}
	if v.Floating {
		d.Blank()
	}
	if v.Job == "save-network" {
		d.Line(d.Locale.T("wizard.network.saving"))
		d.Targets = nil
	}
	return d, []modal.Action{
		{ID: "back", Label: d.Locale.T("wizard.cancel")},
		{ID: "test", Label: testLabel},
		{ID: "save-network", Label: d.Locale.T("wizard.network.save")},
	}, d.Locale.T("wizard.network.title")
}

func (m *Model) ShowChecks(d *modal.Document, focus string) {
	summary, color := "wizard.network.tests_passed", theme.Success
	if m.Version.Status == Failed {
		summary, color = "wizard.network.version_failed", theme.Error
	} else if m.File.Status != Passed {
		summary, color = "wizard.network.package_failed", theme.Error
	}
	marker := d.Icons.Prefix(widget.DisclosureIcon(m.Details))
	const id = "test-details"
	label := widget.Button(marker+d.Locale.T(summary), widget.ButtonOptions{
		Kind: widget.ButtonText, Surface: theme.ModalBackground, TextColor: color, Compact: true, Plain: d.Plain,
		Focused: d.Pointer.Keyboard(focus) == id, Hovered: d.Hover == id, Disabled: d.Disabled != nil && d.Disabled(id),
	})
	y := len(d.Lines)
	d.Line(label)
	d.Targets = append(d.Targets, layout.Region{ID: id, Y: y, W: min(d.Width, ansi.StringWidth(label)), H: len(d.Lines) - y})
	if m.Details {
		checkLine(d, d.Locale.T("wizard.network.version_query"), m.Version)
		checkLine(d, d.Locale.T("wizard.network.file_download"), m.File)
		d.Line(theme.Render(d.Locale.T("wizard.network.test_limit"), theme.Muted, theme.ModalBackground, false))
	}
}

func checkColor(status string) string {
	switch status {
	case Passed:
		return theme.Success
	case Failed:
		return theme.Error
	case Testing:
		return theme.Info
	default:
		return theme.Muted
	}
}
func checkLine(d *modal.Document, label string, state Check) {
	color := checkColor(state.Status)
	status := state.Status
	switch state.Status {
	case NotTested:
		status = d.Locale.T("wizard.check.not_tested")
	case Testing:
		status = d.Locale.T("wizard.check.testing")
	case NotApplicable:
		status = d.Locale.T("wizard.check.not_applicable")
	case Passed:
		status = d.Locale.T("wizard.check.passed")
	case Failed:
		status = d.Locale.T("wizard.check.failed")
	}
	d.Line(theme.Render(label+": ", theme.Muted, theme.ModalBackground, false) + theme.Render(status, color, theme.ModalBackground, false))
	if state.Detail != "" {
		d.Line(theme.Render(layout.Clean(state.Detail), color, theme.ModalBackground, false))
	}
}

func (m *Model) Selector(locale i18n.Localizer, icons widget.Icons) widget.Select {
	items := make([]widget.MenuItem, 0, 5)
	for _, method := range m.Methods() {
		items = append(items, widget.MenuItem{ID: method, Label: locale.T("wizard.method." + method)})
	}
	items = append(items, widget.MenuItem{ID: "configure", Command: true, Label: locale.T("dashboard.setup.configureMethod")})
	return widget.Select{Icons: icons, Value: m.Route().Method, Items: items, Layout: widget.SelectField}
}
