package core

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// A wide terminal can display the form and the actual host information
// side by side. Only the left column contains keyboard controls.
func (d *builder) buildWide(width int) {
	const inset, gap = 3, 2
	// Keep the longest English phase and the elapsed clock together.
	// At the breakpoint, the help column yields space before the controls do.
	const minForm = 64 + 2*inset
	d.Panel.W = min(188, max(minForm+gap+34, width-2*(width/20)))
	d.Panel.X = (width - d.Panel.W) / 2
	side := min(60, d.Panel.W*3/8, d.Panel.W-minForm-gap)
	main := d.Panel.W - side - gap
	d.width = main - 2*inset
	d.wideRows = 15
	d.Blank()
	d.StatusRow = len(d.Lines)
	if d.Model.Step == Source {
		d.installOptions(d.Locale.T("dashboard.setup.coreTitle"))
	} else if d.Model.Step == Confirm {
		d.installBlocked()
	} else {
		d.installHeader(theme.Panel)
		d.Blank()
		d.installJob()
	}
	left := widget.Panel(d.Lines, main, d.wideRows+2, inset, d.Controls.Dim)
	marker := theme.Render("▎", theme.PageTitleMarker, theme.Panel, d.Controls.Dim)
	layout.PutRows(left, inset-2, d.StatusRow+1, marker, main)
	d.offsetControls(d.Panel.X+inset, 1)
	right := d.sidePanel(side, len(left), inset)
	for i, line := range left {
		left[i] = line + strings.Repeat(" ", gap) + right[i]
	}
	d.Lines = left
	d.Panel.H = len(left)
}

func (d *builder) sidePanel(width, height, inset int) []string {
	side := builder{SetupView: d.SetupView, width: width - 2*inset}
	heading := func(key string) {
		side.line(lipgloss.NewStyle().Bold(true).Render(d.Locale.T(key)), theme.PageTitleForeground)
	}
	field := func(key, value string) {
		label := d.Locale.T(key)
		if ansi.StringWidth(label+value)+2 > side.width {
			side.line(label, theme.Muted)
			side.line(value, theme.Foreground)
			return
		}
		side.Lines = append(side.Lines, layout.Pair(theme.Render(label, theme.Muted, theme.Panel, d.Controls.Dim),
			theme.Render(value, theme.Foreground, theme.Panel, d.Controls.Dim), side.width))
	}
	side.Blank()
	heading("dashboard.setup.environment")
	side.Blank()
	field("wizard.platform", platformName())
	side.Blank()
	field("dashboard.setup.manager", corestatus.ManagerLabel(d.Locale, d.Snapshot.Capabilities))
	side.Blank()
	side.Blank()
	title, hint := "dashboard.setup.profilesTitle", "dashboard.setup.profilesHint"
	if d.hasProfile() {
		title, hint = "dashboard.setup.savedTitle", "dashboard.setup.savedHint"
	}
	heading(title)
	side.Blank()
	side.line(d.Locale.T(hint), theme.Muted)
	return widget.Panel(side.Lines, width, height, inset, d.Controls.Dim)
}

// The divider, gap above the actions and extra bottom padding are shared
// by every stage so the action row stays put as the content changes.
const wideFooterSpacing = 3

func (d *builder) wideFooter(actions layout.Block) {
	for len(d.Lines)+len(actions.Lines)+wideFooterSpacing < d.wideRows {
		d.Blank()
	}
	d.line(strings.Repeat("─", d.width), theme.Divider)
	d.Blank()
	d.appendFooter(actions)
	d.Blank()
}
