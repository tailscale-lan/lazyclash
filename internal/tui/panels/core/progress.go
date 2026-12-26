package core

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// TransferView formats one frame of transfer progress without touching the live job.
type TransferView struct {
	Locale i18n.Localizer
	Icons  widget.Icons
}

func (m TransferView) elapsed(w *Model, now time.Time, width int) string {
	seconds := int(w.Transfers.Elapsed(now) / time.Second)
	value := fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
	if seconds >= 3600 {
		value = fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	label := m.Locale.T("dashboard.setup.elapsed", value)
	if ansi.StringWidth(label) > width {
		return layout.Crop(value, width)
	}
	return label
}

type TransferRow struct {
	Name, State, Size, Rate, Detail, ETA string
	StateColor, DetailColor, MeterColor  string
	Fraction                             float64
	Ready                                bool
}

func (m TransferView) Row(w *Model, name string, now time.Time) TransferRow {
	f := w.Transfers.File(name)
	isCore := name == "Mihomo"
	local := isCore && (w.LocalMode || w.Plan.Local != "")
	row := TransferRow{Name: layout.Clean(name), StateColor: theme.Muted, DetailColor: theme.Muted, MeterColor: theme.Info}
	if local {
		row.Name = m.Locale.T("dashboard.setup.verifyLocal")
	}
	total := f.Total
	if isCore && total == 0 && f.Stage == "" {
		total = w.Plan.Release.Size
	}
	if total > 0 {
		row.Fraction = min(1, float64(f.Downloaded)/float64(total))
	}
	if !local && (total > 0 || f.Downloaded > 0) {
		row.Size = byteSize(m.Locale, f.Downloaded)
		if total > 0 {
			totalSize := byteSize(m.Locale, total)
			_, unit, _ := strings.Cut(totalSize, " ")
			if f.Downloaded == 0 && total >= 1024 {
				row.Size = "0.0"
			} else {
				row.Size = strings.TrimSuffix(row.Size, " "+unit)
			}
			row.Size += " / " + totalSize
		}
	}
	done := w.Step == Result
	outcome := f.FileStatus
	if isCore && w.Problem == "" {
		switch {
		case w.Installed():
			outcome = download.FileComplete
		case w.Transfers.ArchiveComplete && !local:
			// The release can finish before configuration and service registration.
			outcome = download.FileStaged
		}
	}
	if geo := w.Result.GeoData; !isCore && done && geo != nil {
		final := geo.FileStatus(name)
		switch {
		case final != "":
			outcome = final
		case geo.Cancelled && (outcome == "" || outcome == download.FileStaged || outcome == download.FileComplete):
			outcome = download.FileCancelled
		case outcome == download.FileStaged || outcome == download.FileComplete:
			// Transfer finished, but publication did not confirm this asset.
			row.State = m.Locale.T("dashboard.setup.transferNotReady")
			return row
		}
	}
	switch outcome {
	case download.FileStaged, download.FileComplete:
		row.Fraction = 1
		if outcome == download.FileComplete {
			row.State, row.StateColor, row.Ready = m.Icons.Glyph(widget.IconCheck), theme.Success, true
		} else {
			row.State = m.Locale.T("dashboard.setup.transferStaged")
		}
		if row.Size != "" {
			row.Size = byteSize(m.Locale, max(total, f.Downloaded))
		}
		return row
	case download.FileFailed, download.FileTimedOut:
		row.State, row.StateColor = m.Locale.T("dashboard.setup.transferFailed"), theme.Error
		if f.FileStatus == download.FileTimedOut {
			row.Detail, row.DetailColor = m.Locale.T("dashboard.setup.transferTimeout"), theme.Error
		}
		return row
	case download.FileSkipped:
		row.State = m.Locale.T("dashboard.setup.transferSkipped")
		return row
	case download.FileCancelled:
		row.State, row.MeterColor = m.Locale.T("dashboard.setup.transferCancelled"), theme.Disabled
		return row
	}
	if done {
		if isCore && w.Problem != "" {
			row.State = m.Locale.T("dashboard.setup.transferFailed")
			if w.FailedStage == "download" && f.Downloaded > 0 {
				row.State = m.Locale.T("dashboard.setup.interrupted")
			}
			row.StateColor = theme.Warning
		} else {
			row.State = m.Locale.T("dashboard.setup.notStarted")
		}
		return row
	}
	row.State = m.Locale.T("dashboard.setup.transferWaiting")
	if local {
		row.State = m.Locale.T("wizard.step.installing")
		return row
	}
	if f.Stage == "" {
		return row
	}
	if total > 0 {
		row.State = fmt.Sprintf("%d%%", min(f.Downloaded, total)*100/total)
	} else if f.Downloaded > 0 {
		row.State = m.Locale.T("dashboard.setup.receiving")
	}
	if f.Downloaded >= total && total > 0 {
		return row
	}
	idle := now.Sub(f.LastData)
	if idle >= StallTimeout {
		row.Detail = m.Locale.T("dashboard.setup.idleSeconds", int(idle/time.Second))
		row.DetailColor = theme.Warning
	} else if f.BytesPerSecond > 0 {
		row.Rate = byteSize(m.Locale, int64(f.BytesPerSecond)) + "/s"
		if remaining := f.ETASeconds; remaining > 0 {
			key, value := "dashboard.setup.etaSeconds", int(math.Ceil(remaining/10))*10
			if remaining >= 60 {
				key, value = "dashboard.setup.etaMinutes", int(math.Round(remaining/60))
			}
			row.ETA = m.Locale.T(key, value)
		}
	} else if idle >= 2*time.Second {
		row.Detail = m.Locale.T("dashboard.setup.waitingData")
	}
	return row
}

func (m TransferView) stateWidth() int {
	return max(6, ansi.StringWidth(m.Locale.T("dashboard.setup.interrupted")),
		ansi.StringWidth(m.Locale.T("dashboard.setup.notStarted")),
		ansi.StringWidth(m.Locale.T("dashboard.setup.transferStaged")),
		ansi.StringWidth(m.Locale.T("dashboard.setup.transferWaiting")),
		ansi.StringWidth(m.Locale.T("dashboard.setup.receiving")))
}

func (r TransferRow) Progress(bar widget.Progress) string {
	bar.FullColor = r.MeterColor
	if r.Ready {
		bar.FullColor = theme.Success
	}
	return bar.ViewAs(r.Fraction)
}

func (m TransferView) Phase(w *Model) string {
	if w.Cancelling {
		return m.Locale.T("wizard.cancelling_progress")
	}
	if w.Transfers.GeoStarted {
		// A staged file still needs to be published before it is ready.
		for _, name := range app.DefaultGeoFiles() {
			if w.Transfers.File(name).FileStatus == "" {
				return m.Locale.T("dashboard.setup.geoDownload")
			}
		}
		return StageLabel(m.Locale, "geodata")
	}
	switch w.Progress.Stage {
	case "query":
		return m.Locale.T("header.connecting")
	case "download":
		if w.Downloading() {
			return m.Locale.T("dashboard.setup.coreDownload")
		}
		return m.Locale.T("dashboard.setup.copyingCore")
	case "extract", "verify":
		return StageLabel(m.Locale, w.Progress.Stage)
	}
	return m.Locale.T("dashboard.setup.installingCore")
}
