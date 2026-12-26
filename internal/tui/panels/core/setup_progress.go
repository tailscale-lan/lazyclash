package core

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (d *builder) installHeader(surface string) {
	w := d.Model
	title := d.Locale.T("dashboard.setup.coreTitle")
	status := ""
	switch {
	case w.ReadingStatus():
		title = d.Locale.T("model.refreshing")
	case w.Step == Installing:
		title = d.TransferView.Phase(w)
	case w.Step == Result && w.Problem != "":
		title = d.Locale.T("wizard.incomplete")
		status = theme.Render(d.Icons.Glyph(widget.IconClose), theme.Error, surface, false)
	case w.Step == Result:
		title = d.Locale.T("dashboard.setup.complete")
		status = theme.Render(d.Icons.Glyph(widget.IconCheck), theme.Success, surface, false)
		if !d.Guided && !d.Compact && d.Status != "" {
			status += "  " + theme.Render(d.Status, theme.Muted, surface, false)
		}
	}
	if d.Compact {
		title = layout.Crop(title, d.width)
	}
	d.heading(lipgloss.NewStyle().Bold(true).Render(title), status, surface)
}

func (d *builder) heading(title, status, surface string) {
	w := d.Model
	left := title
	if status != "" {
		left += "  " + status
	}
	left = theme.Render(left, theme.PageTitleForeground, surface, d.Controls.Dim)
	if w.Step != Installing && w.Step != Result {
		d.Lines = append(d.Lines, strings.Split(layout.Wrap(left, d.width), "\n")...)
		return
	}
	clock := d.TransferView.elapsed(w, d.Now, d.width)
	x := d.width - ansi.StringWidth(clock)
	clockWidth := max(ansi.StringWidth(clock), ansi.StringWidth(d.Locale.T("dashboard.setup.elapsed", "99:59:59")))
	// Reserve the wrapped rows before the clock for the whole transfer. These
	// are the longest phase, cancellation and result headings in the supported locales.
	headings := []string{left}
	if surface == theme.Panel {
		headings = append(headings,
			StageLabel(d.Locale, "extract"),
			d.Locale.T("wizard.cancelling_progress"),
			d.Locale.T("wizard.incomplete")+"  "+d.Icons.Glyph(widget.IconClose))
	}
	rows := 0
	for _, heading := range headings {
		if ansi.StringWidth(heading)+2+clockWidth > d.width {
			rows = max(rows, 1+strings.Count(layout.Wrap(heading, d.width), "\n"))
		}
	}
	if rows > 0 {
		lines := strings.Split(layout.Wrap(left, d.width), "\n")
		d.Lines = append(d.Lines, lines...)
		for n := len(lines); n < rows; n++ {
			d.Blank()
		}
		left = ""
	}
	// Keep this row available for results and for terminals where the
	// cancellation label and clock cannot fit together.
	d.Clock = Clock{X: x, Y: len(d.Lines), Label: clock}
	if w.Step == Installing && !d.Compact {
		d.Lines = append(d.Lines, left)
		return
	}
	d.Lines = append(d.Lines, layout.Pair(left, theme.Render(clock, theme.Muted, surface, false), d.width))
}

// A single grid keeps columns aligned across the core and GeoData groups.
func (d *builder) transferRows() (missingGeo bool) {
	w := d.Model
	names := []string{"Mihomo"}
	if (w.Plan.Operation == "install" || w.Transfers.GeoStarted || w.Result.GeoData != nil) && w.Plan.Local == "" && !w.LocalMode {
		names = append(names, app.DefaultGeoFiles()...)
	}
	for _, file := range w.Transfers.Files {
		if !slices.Contains(names, file.Name()) {
			names = append(names, file.Name())
		}
	}

	rows := make([]TransferRow, len(names))
	ready := 0
	for i, name := range names {
		rows[i] = d.TransferView.Row(w, name, d.Now)
		if i > 0 && rows[i].Ready {
			ready++
		}
	}
	files := rows[1:]
	summary := d.Locale.T("dashboard.setup.geoReady", ready, len(files))
	if d.Guided {
		switch {
		case w.Step == Installing && w.Transfers.GeoStarted && len(files) > 0:
			d.geoSummary(rows[0], files)
			return ready < len(files)
		case w.Step == Installing || w.Problem != "":
			d.archiveSummary(rows[0])
			return false
		case len(files) == 0 || ready == len(files):
			archive := rows[0]
			name := archive.Name + "  " + theme.Render(layout.Clean(w.Result.InstalledVersion), theme.Muted, theme.Panel, false)
			status := theme.Render(archive.Size, theme.Muted, theme.Panel, false) + "  " + theme.Render(d.Status, d.StatusColor, theme.Panel, false)
			d.Lines = append(d.Lines, layout.Pair(name, status, d.width))
			if len(files) > 0 {
				d.completedGeoFiles(summary, files)
			}
			return false
		}
	}
	bar := d.Bar
	grid := d.TransferView.grid(d.width, rows, !w.LocalMode && w.Plan.Local == "", bar)
	d.Lines = grid.append(d.Lines, rows[0])
	if len(files) == 0 {
		return false
	}

	title := lipgloss.NewStyle().Bold(true).Render("GeoData")
	if w.Step == Result && w.Problem == "" && w.Result.GeoData != nil && !w.Result.GeoData.Cancelled && ready == len(files) {
		d.completedGeoFiles(summary, files)
		return false
	}
	if w.Step == Installing && !w.Cancelling && slices.ContainsFunc(w.Transfers.Files, func(f File) bool {
		return f.Stage == "geodata" && f.FileStatus == "" && (f.Total <= 0 || f.Downloaded < f.Total)
	}) {
		active := d.Locale.T("dashboard.setup.downloading") + " · " + summary
		if ansi.StringWidth(title+"  "+active) <= d.width {
			summary = active
		}
	}
	d.line(title+"  "+theme.Render(summary, theme.Muted, theme.Panel, false), theme.Foreground)
	d.Blank()
	for _, file := range files {
		d.Lines = grid.append(d.Lines, file)
	}
	return ready < len(files)
}

// At completion the name, final size and checkmark fit on a single row per file.
func (d *builder) completedGeoFiles(summary string, files []TransferRow) {
	w := d.Model
	const id = "setup.geo-details"
	marker := d.Icons.Prefix(widget.DisclosureIcon(w.Details))
	label := widget.Button(marker+"GeoData "+summary, widget.ButtonOptions{
		Kind: widget.ButtonText, Surface: theme.Panel, Compact: true, Plain: d.Controls.Plain,
		Focused: d.Controls.KeyboardFocus() == id, Hovered: d.Controls.Hover == id,
	})
	d.Targets = append(d.Targets, layout.Region{ID: id, Y: len(d.Lines), W: d.width, H: 1})
	d.Lines = append(d.Lines, layout.Crop(label, d.width))
	if w.Details {
		for _, file := range files {
			d.line(file.completedLine(d.width), theme.Foreground)
		}
	}
}

func (d *builder) cancelShortcut(label string) string {
	key := theme.Render("Esc", theme.Muted, theme.Panel, d.Controls.Dim)
	return key + "  " + label
}

func (d *builder) installJob() {
	w := d.Model
	missingGeo := d.transferRows()
	var actions []modal.Action
	var footer layout.Block
	switch {
	case w.ReadingStatus():
		footer.Lines = []string{theme.Render(d.Locale.T("dashboard.setup.readingStatus"), theme.Muted, theme.Panel, false)}
	case w.Step == Installing:
		label := w.CancelLabel(d.Locale)
		if !w.Cancelling {
			label = d.cancelShortcut(label)
		}
		actions = []modal.Action{{ID: "cancel", Label: label}}
	case w.Problem != "":
		d.Blank()
		d.line(layout.Clean(w.Problem), theme.Warning)
		actions = []modal.Action{{ID: "done", Label: d.Locale.T("dashboard.setup.backToInstall")}}
		if !w.LocalMode {
			actions = append(actions, modal.Action{ID: "job-route", Label: d.Locale.T("dashboard.setup.changeRoute")})
		}
		actions = append(actions, modal.Action{ID: "retry", Label: d.Locale.T("wizard.retry")})
	default:
		geo := w.Result.GeoData
		if geo == nil {
			if !d.Floating() {
				d.Blank()
			}
			d.line(d.Locale.T("dashboard.setup.installed"), theme.Foreground)
		}
		if geo != nil && geo.Warning != "" {
			d.Blank()
			d.line(layout.Clean(d.Locale.Diagnostic(geo.Warning, geo.Diagnostic)), theme.Warning)
		}
		if missingGeo && geo != nil && (len(geo.Failed) > 0 || geo.Cancelled || geo.Warning != "") {
			d.Blank()
			d.line(d.Locale.T("dashboard.setup.geoIncomplete"), theme.Muted)
		}
		if !d.Fresh {
			d.Blank()
			d.line(d.Locale.T("dashboard.setup.refreshFailed"), theme.Warning)
		}
		if w.StartError != "" {
			d.Blank()
			d.line(layout.Clean(w.StartError), theme.Warning)
		}
		overview := modal.Action{ID: "done", Label: d.Locale.T("dashboard.setup.viewOverview")}
		if d.CanImport() {
			actions = append(actions, modal.Action{ID: "import", Label: d.Locale.T("dashboard.setup.importSubscription")})
		}
		switch d.ResultAction() {
		case "start":
			label := d.Locale.T("dashboard.action.start")
			if d.Starting {
				label = d.Locale.T("dashboard.status.starting")
			} else if d.Guided && d.CanImport() && !d.hasProfile() && !w.Details && w.StartError == "" {
				d.Blank()
				d.line(d.Locale.T("dashboard.setup.nextStep"), theme.Foreground)
			}
			actions = append(actions, modal.Action{ID: "start", Label: label})
		case "refresh":
			if !d.CanImport() {
				actions = append(actions, overview)
			}
			actions = append(actions, modal.Action{ID: "refresh", Label: d.Locale.T("header.refresh")})
		default:
			actions = append(actions, overview)
		}
	}

	if len(actions) > 0 {
		footer = d.buttonGroup(actions, true)
	}
	if d.wideRows != 0 {
		if w.Step == Installing && !w.ReadingStatus() && !w.Cancelling && d.Chart.W == 0 && !w.Transfers.GeoStarted {
			d.Blank()
			key := "wizard.verification.download"
			if w.LocalMode || w.Plan.Local != "" {
				key = "wizard.local.verification"
			}
			d.line(d.Locale.T(key), theme.Muted)
		}
		d.wideFooter(footer)
		return
	}
	d.jobDivider(len(footer.Lines))
	d.appendFooter(footer)
}

func (d *builder) appendFooter(footer layout.Block) {
	row := len(d.Lines)
	d.Append(footer)
	if d.Model.Step != Installing {
		return
	}
	// Reserve space for the longer GeoData action from the start. A
	// growing timer may drop its label, but must not move between rows.
	cancelWidth := ansi.StringWidth(d.cancelShortcut(d.Locale.T("dashboard.setup.cancelGeo"))) + 1 // trailing padding
	room := d.width - max(cancelWidth, ansi.StringWidth(d.Lines[row])) - 1
	if room >= ansi.StringWidth(d.Locale.T("dashboard.setup.elapsed", "0:00")) {
		label := d.TransferView.elapsed(d.Model, d.Now, room)
		d.Clock = Clock{X: d.width - ansi.StringWidth(label), Y: row, Label: label}
	}
	clock := theme.Render(d.Clock.Label, theme.Muted, theme.Panel, false)
	d.Lines[d.Clock.Y] = layout.Pair(d.Lines[d.Clock.Y], clock, d.width)
}

// Keep the actions at the same height as the source form while the
// summary changes from a transfer to verification, GeoData and result.
func (d *builder) jobDivider(footerRows int) {
	if d.Guided {
		// Before the footer is laid out, Clock.Y is the last heading row.
		rows := 9
		if d.roomy {
			rows += 2
		}
		for len(d.Lines)+1+footerRows < d.Clock.Y+rows {
			d.Blank()
		}
	} else {
		d.Blank()
	}
	d.line(strings.Repeat("─", d.width), theme.Divider)
}

func (d *builder) archiveSummary(archive TransferRow) {
	w := d.Model
	label := archive.Name
	if version := layout.Clean(w.Plan.Release.Version); version != "" {
		label += "  " + theme.Render(version, theme.Muted, theme.Panel, false)
	}
	d.Lines = append(d.Lines, layout.Pair(label, transferState(archive), d.width))
	bar := d.Bar
	bar.Style, bar.Width = widget.ProgressStrip, d.width
	archive.MeterColor, bar.GradientEnd = "#43cdec", "#a9b9ff"
	if d.Light {
		archive.MeterColor, bar.GradientEnd = theme.MistBlue, "#484c99"
	}
	d.Lines = append(d.Lines, archive.Progress(bar))
	metric := theme.Render(archive.ETA, theme.Muted, theme.Panel, false)
	if archive.Detail != "" {
		metric = theme.Render(archive.Detail, archive.DetailColor, theme.Panel, false)
	}
	route := ""
	if !w.LocalMode && w.Plan.Local == "" {
		route = d.Locale.T("wizard.method." + d.Method)
	}
	metadata := archive.Size
	if route != "" && ansi.StringWidth(metadata+route+metric)+5 <= d.width {
		if metadata != "" {
			metadata += " · "
		}
		metadata += route
	}
	d.Lines = append(d.Lines, layout.Pair(theme.Render(metadata, theme.Muted, theme.Panel, false), metric, d.width))
	if w.Step == Installing && w.Downloading() || w.Step == Result && w.FailedStage == "download" && !w.LocalMode && w.Plan.Local == "" {
		if d.wideRows != 0 {
			d.Blank()
		}
		title := theme.Render(d.Locale.T("dashboard.setup.speed"), chartInk(d.Light), theme.Panel, false)
		rate := theme.Render(archive.Rate, theme.Accent, theme.Panel, false)
		d.Lines = append(d.Lines, layout.Pair(title, rate, d.width))
		rows := 2
		if d.wideRows != 0 {
			rows = d.wideRows - len(d.Lines) - wideFooterSpacing - 1
		} else if d.roomy {
			rows++
		}
		d.Chart = layout.Region{Y: len(d.Lines), W: d.width, H: rows}
		for range d.Chart.H {
			d.Blank()
		}
	}
}

func transferState(row TransferRow) string {
	if strings.HasSuffix(row.State, "%") {
		return theme.Render(lipgloss.NewStyle().Bold(true).Render(row.State), theme.Accent, theme.Panel, false)
	}
	return theme.Render(row.State, row.StateColor, theme.Panel, false)
}

func (d *builder) geoSummary(archive TransferRow, files []TransferRow) {
	w := d.Model
	active := !w.Cancelling && !w.ReadingStatus()
	// Leave the summary and action row in place across all transfer phases.
	spacious := d.wideRows-len(d.Lines)-wideFooterSpacing-1 >= 2*len(files)
	// Reserve the same columns for waiting, active and staged files. Keep
	// the rate even when the terminal is too narrow for a byte count.
	const nameWidth, rateWidth, sizeWidth = 12, 12, 19
	stateWidth := d.stateWidth()
	bar := d.Bar
	bar.Style = widget.ProgressThin
	bar.Width = d.width - nameWidth - stateWidth - rateWidth - 3
	showSize := bar.Width >= sizeWidth+1+6
	if showSize {
		bar.Width -= sizeWidth + 1
	}

	downloaded := 0
	reliable := active
	var longest float64
	var eta string
	for i, file := range files {
		if i > 0 && spacious {
			d.Blank()
		}
		f := w.Transfers.File(file.Name)
		switch {
		case f.FileStatus == download.FileStaged || f.FileStatus == download.FileComplete:
			// A staged file has downloaded but is not yet ready for use.
			downloaded++
			file.State, file.StateColor = d.Icons.Glyph(widget.IconCheck), theme.Success
		case file.ETA == "":
			reliable = false
		case f.ETASeconds > longest:
			// The files download in parallel.
			longest, eta = f.ETASeconds, file.ETA
		}
		left := layout.Pad(file.Name, nameWidth) + " " + file.Progress(bar) + " "
		right := theme.Render(file.Rate, theme.Accent, theme.Panel, false)
		state := transferState(file)
		if file.Detail != "" {
			// A stall or error takes priority over the byte count.
			right = theme.Render(file.Detail, file.DetailColor, theme.Panel, false)
			stateWidth := min(stateWidth, d.width-ansi.StringWidth(left+right)-1)
			left += layout.Pair("", state, stateWidth)
		} else {
			left += layout.Pair("", state, stateWidth)
			if showSize {
				left += " " + layout.Pair("", theme.Render(file.Size, theme.Muted, theme.Panel, false), sizeWidth)
			}
		}
		d.Lines = append(d.Lines, layout.Pair(left, right, d.width))
	}

	// Preserve the current phase title during cancellation and status refresh.
	count := d.Locale.T("dashboard.setup.geoDownloaded", downloaded, len(files))
	d.Lines[d.StatusRow] = layout.Pair(d.Lines[d.StatusRow], theme.Render(count, theme.Muted, theme.Panel, false), d.width)

	if !spacious {
		d.Blank()
	}
	if !reliable {
		eta = ""
	}
	label := archive.Name + " " + d.Locale.T("dashboard.sidebar.installed") + " " + transferState(archive)
	d.Lines = append(d.Lines, layout.Pair(theme.Render(label, theme.Muted, theme.Panel, false), theme.Render(eta, theme.Muted, theme.Panel, false), d.width))
}
