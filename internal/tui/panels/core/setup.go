package core

import (
	"errors"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// SetupView renders first installation inside the overview. It receives
// a single frame's form, service observation and terminal capabilities.
type SetupView struct {
	SetupStatus
	Model                          *Model
	Form                           SourceForm
	Controls                       widget.ControlState
	Now                            time.Time
	Bar                            widget.Progress
	Status, StatusColor            string
	Issue, Preparing, Method       string
	Busy, CanInstall, RouteChanged bool
	Compact, Guided, Light         bool
	InstallWidth                   int
}

// The chart shares the measured column with the rest of the download
// summary and never participates in focus traversal.
type InstallCard struct {
	layout.Block
	Panel, Chart layout.Region
	Clock        Clock
	StatusRow    int
}

type Clock struct {
	X, Y  int
	Label string
}

type builder struct {
	*SetupView
	InstallCard
	width        int
	roomy, tight bool
	wideRows     int // Inner height of each column on a wide first-run page.
}

func (d *InstallCard) Floating() bool { return d.Panel.X > 0 }

// Limit the reading width even when a panel spans the entire viewport.
func PanelInset(width int) int {
	const maxContent = 120
	return max(2, (width-maxContent+1)/2)
}

func (d *builder) line(value, color string) {
	d.Lines = append(d.Lines, strings.Split(layout.Wrap(theme.Render(value, color, theme.Panel, false), d.width), "\n")...)
}

func (d *builder) control(action, label string) {
	id := "setup." + action
	value := widget.ButtonWithin(d.width, label, widget.ButtonOptions{Kind: widget.ButtonSecondary, Surface: theme.Panel,
		Focused: d.Controls.KeyboardFocus() == id, Hovered: d.Controls.Hover == id, Plain: d.Controls.Plain})
	row := len(d.Lines)
	d.Lines = append(d.Lines, layout.Crop(value, d.width))
	d.Targets = append(d.Targets, layout.Region{ID: id, Y: row, W: min(d.width, ansi.StringWidth(value)), H: 1})
}

func (d *builder) buttons(buttons ...modal.Action) {
	d.Append(d.buttonGroup(buttons, false))
}

func (d *builder) buttonGroup(buttons []modal.Action, footer bool) layout.Block {
	room := d.width
	result := footer && d.Model.Step == Result && d.Model.Problem == ""
	row := make([]widget.ButtonSpec, len(buttons))
	for i, button := range buttons {
		id := "setup." + button.ID
		primary := false
		if i == len(buttons)-1 {
			switch button.ID {
			case "install", "retry", "start", "refresh", "done":
				primary = true
			case "resolve":
				// Error recovery uses this group; the ordinary Check again uses control.
				primary = d.Model.Problem != ""
			}
		}
		kind := widget.ButtonSecondary
		if primary {
			kind = widget.ButtonPrimary
		} else if footer && !result {
			kind = widget.ButtonText
		}
		blocked := button.ID == "install" && !d.CanInstall || d.Model.Cancelling && button.ID == "cancel" ||
			(button.ID == "start" || button.ID == "refresh" || button.ID == "import") && d.Busy || button.ID == "done" && d.Starting
		compact := button.ID == "cancel" || button.ID == "change-route" || button.ID == "choose-file" || button.ID == "resolve"
		options := widget.ButtonOptions{
			Kind: kind, Surface: theme.Panel, Compact: compact, Focused: !blocked && d.Controls.KeyboardFocus() == id, Hovered: d.Controls.Hover == id,
			Disabled: blocked && !d.Busy, Busy: blocked && d.Busy, Plain: d.Controls.Plain,
		}
		if button.ID == "install" && d.Model.Step == Source {
			options.Compact = true
			options.Width = d.InstallWidth
			if !footer {
				source, route := d.Model.sourceWidths(d.Form.FileLabelWidth)
				room -= source + route + 2 // Keep both fields and their gaps on the same line.
			}
		}
		row[i] = widget.ButtonSpec{ID: id, Label: button.Label, Options: options}
	}
	if result {
		return widget.FooterButtons(room, row...)
	}
	var group layout.Block
	line := ""
	for _, button := range widget.FitButtons(room, row...) {
		label := widget.Button(button.Label, button.Options)
		if button.ID == "setup.cancel" {
			// The panel inset supplies the compact button's marker and left padding.
			label = layout.Slice(label, 2, ansi.StringWidth(label))
		}
		label = layout.Crop(label, d.width)
		width := ansi.StringWidth(label)
		if line != "" && ansi.StringWidth(line)+width > d.width {
			group.Lines = append(group.Lines, line)
			line = ""
		}
		if footer && button.Options.Kind == widget.ButtonPrimary {
			if button.ID == "setup.install" && d.Model.Step == Source {
				note := d.Locale.T("dashboard.setup.manualStart")
				if ansi.StringWidth(note)+width < d.width {
					line = theme.Render(note, theme.Muted, theme.Panel, d.Controls.Dim)
				}
			}
			line += strings.Repeat(" ", d.width-ansi.StringWidth(line)-width)
		}
		if !button.Options.Disabled && !button.Options.Busy {
			group.Targets = append(group.Targets, layout.Region{ID: button.ID, X: ansi.StringWidth(line), Y: len(group.Lines), W: width, H: 1})
		}
		line += label
	}
	if line != "" {
		group.Lines = append(group.Lines, line)
	}
	return group
}

func (v SetupView) Card(width, height, top int, full bool) InstallCard {
	d := builder{SetupView: &v, tight: width < 76 && height < 16}
	d.Guided = width >= 46 && v.Guided && v.Issue == ""
	// Width and height already exclude the overview's sidebar and title.
	available := height + top
	wide := width >= 112 && (d.Model.Step != Confirm || d.Model.Plan.BlockedReason != "")
	standalone := full && width >= 96 && available >= 30
	if d.Guided && (standalone || wide && available >= 34) {
		page := d
		page.roomy = available >= 38
		if wide {
			page.buildWide(width)
		} else {
			cols := width - 8
			page.Panel.X = (width - cols) / 2
			page.buildPanel(cols)
		}
		// Long diagnostics and extra inputs can reclaim the gutters.
		if available-page.Panel.H >= 4 {
			d = page
		}
	}
	if !d.Floating() {
		d.roomy = d.Guided && full && width >= 96 && height >= 38
		d.buildPanel(width)
	}
	if d.Guided && (full || d.Floating()) {
		// The overview title already provides some space above the form.
		spare := available - d.Panel.H
		above := spare / 2
		if !full {
			above = spare / 3
		}
		d.Panel.Y = max(0, above-top)
		lines := make([]string, max(height, d.Panel.H))
		margin := strings.Repeat(" ", d.Panel.X)
		for i, line := range d.Lines {
			lines[d.Panel.Y+i] = margin + line
		}
		d.Lines = lines
		d.offsetControls(0, d.Panel.Y)
	}
	if d.Controls.KeyboardFocus() == "setup.cancel" {
		if hit, ok := layout.Find(d.Targets, "setup.cancel"); ok {
			marker := theme.Render(widget.IconFocus, theme.Focus, theme.Panel, d.Controls.Dim)
			layout.PutRows(d.Lines, hit.X-2, hit.Y, marker, width)
		}
	}
	if r := d.Chart; r.W > 0 {
		layout.PutRows(d.Lines, r.X, r.Y, d.Model.Transfers.Rates.chart(r.W, r.H, d.Light), width)
	}
	return d.InstallCard
}

func (d *builder) buildPanel(width int) {
	w := d.Model
	title := d.Locale.T("dashboard.setup.coreTitle")
	inset := 2
	if d.Guided {
		inset = PanelInset(width)
	} else if w.Step == Source {
		width = min(width, 72)
		if width == 72 {
			inset = 3
		}
	}
	d.width = width
	if d.Compact {
		if reason := d.Issue; w.Step == Source && reason != "" {
			d.heading(layout.Crop(title, width), "", theme.Background)
			d.line(reason, theme.Warning)
			return
		}
		status, color := d.Status, d.StatusColor
		if w.Step == Installing || w.Step == Result {
			d.installHeader(theme.Background)
			row := d.TransferView.Row(w, "Mihomo", d.Now)
			status, color = row.State, row.StateColor
		} else {
			d.heading(layout.Crop(title, width), "", theme.Background)
		}
		d.Lines = append(d.Lines,
			layout.Crop(theme.Render("Mihomo   ", theme.Foreground, theme.Background, false)+theme.Render(status, color, theme.Background, false), width),
			theme.Render(layout.Crop(d.Locale.T("wizard.enlarge"), width), theme.Foreground, theme.Background, false),
		)
		// The size notice has no interactive controls, but Esc still works.
		if w.Step == Installing && !w.Cancelling && !w.ReadingStatus() {
			hint := "Esc " + w.CancelLabel(d.Locale)
			if ansi.StringWidth(hint) > width {
				hint = "Esc " + d.Locale.T("wizard.cancel")
			}
			d.Lines = append(d.Lines, theme.Render(layout.Crop(hint, width), theme.Muted, theme.Background, false))
		}
		return
	}
	d.width = max(1, width-2*inset)
	if d.roomy {
		d.Blank()
	}
	d.StatusRow = len(d.Lines)
	if w.Step != Source && !(w.Step == Confirm && w.Plan.BlockedReason != "") {
		d.installHeader(theme.Panel)
		resultGap := w.Step == Result && (w.Problem != "" || w.Result.GeoData == nil && !d.Floating())
		if d.roomy || !d.Guided || resultGap {
			d.Blank()
		}
	}
	switch w.Step {
	case Installing, Result:
		d.installJob()
	case Confirm:
		if w.Plan.BlockedReason != "" {
			d.installBlocked()
			break
		}
		if w.Plan.ExistingVersion != "" {
			d.line(d.Locale.T("wizard.replace_summary"), theme.Warning)
			d.line(w.Plan.ExistingVersion+" → "+w.Plan.Release.Version, theme.Foreground)
		}
		d.buttons(modal.Action{ID: "back", Label: d.Locale.T("wizard.back")}, modal.Action{ID: "install", Label: d.Locale.T("wizard.install")})
	case Source:
		d.installOptions(title)
	}
	if d.roomy {
		d.Blank()
	}
	d.Lines = widget.Panel(d.Lines, width, len(d.Lines)+2, inset, d.Controls.Dim)
	d.Panel.W, d.Panel.H = width, len(d.Lines)
	d.offsetControls(d.Panel.X+inset, 1)
}

func (d *builder) installBlocked() {
	p := d.Model.Plan
	d.line(d.Locale.T("wizard.install_blocked"), theme.PageTitleForeground)
	d.Blank()
	d.line(layout.Clean(d.Locale.Diagnostic(p.BlockedReason, p.BlockedDiagnostic)), theme.Error)
	if issue, ok := errors.AsType[*diag.Error](p.BlockedDiagnostic); ok && issue.Code == "diagnostic.service.exists" {
		d.Blank()
		d.line(d.Locale.T("wizard.service_conflict"), theme.Foreground)
		if d.Snapshot.Capabilities.Scope == "user" {
			d.line("lazyclash core uninstall", theme.Accent)
		}
	}
	back := []modal.Action{{ID: "back", Label: d.Locale.T("wizard.back")}}
	if d.wideRows > 0 {
		d.wideFooter(d.buttonGroup(back, true))
	} else {
		d.Blank()
		d.buttons(back...)
	}
}

func (d *builder) offsetControls(x, y int) {
	d.StatusRow += y
	if d.Chart.W > 0 {
		d.Chart.X += x
		d.Chart.Y += y
	}
	if d.Clock.Label != "" {
		d.Clock.X += x
		d.Clock.Y += y
	}
	for i := range d.Targets {
		d.Targets[i].X += x
		d.Targets[i].Y += y
	}
}
