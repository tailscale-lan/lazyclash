package core

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestInlineTransferResultsKeepFileOutcomesAndFitAtEveryWidth(t *testing.T) {
	v := setupCard(i18n.English, Result)
	v.Bar.Style = widget.ProgressThin
	now := time.Now()
	w := v.Model
	w.Result.GeoData = &app.GeoPreparation{Prepared: []string{"geoip.metadb"}, Failed: []string{"GeoSite.dat"}}
	w.Transfers = w.Transfers.Observe(download.Progress{Stage: "geodata", Detail: "geoip.metadb", Downloaded: 120, Total: 120, FileStatus: download.FileComplete}, now)
	w.Transfers = w.Transfers.Observe(download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 40, Total: 80, FileStatus: download.FileTimedOut}, now)
	// The bytes arrived, but this file was not published in the final result.
	w.Transfers = w.Transfers.Observe(download.Progress{Stage: "geodata", Detail: "GeoIP.dat", Downloaded: 50, Total: 50, FileStatus: download.FileStaged}, now)
	if row := v.TransferView.Row(w, "GeoSite.dat", now); row.Detail != v.Locale.T("dashboard.setup.transferTimeout") {
		t.Fatalf("file-specific timeout was lost: %+v", row)
	}
	for _, width := range []int{22, 32, 40, 64, 92, 160} {
		d := builder{SetupView: &v, width: width}
		v.Now = now.Add(time.Hour)
		d.transferRows()
		view := ansi.Strip(strings.Join(d.Lines, "\n"))
		for _, want := range append(app.DefaultGeoFiles(), "Mihomo", "40 / 80 B", "120 B", "Failed") {
			if !strings.Contains(view, want) {
				t.Fatalf("width %d lost %q:\n%s", width, want, view)
			}
		}
		flat := strings.Join(strings.Fields(view), " ")
		if !strings.Contains(flat, v.Locale.T("dashboard.setup.geoReady", 1, 4)) || !strings.Contains(flat, v.Locale.T("dashboard.setup.transferTimeout")) ||
			!strings.Contains(flat, v.Locale.T("dashboard.setup.transferNotReady")) || strings.Count(view, "✓") != 2 || strings.Contains(view, "/s") || strings.Contains(view, "left") {
			t.Fatalf("result counts or transient metrics: %s", view)
		}
		for _, line := range d.Lines {
			if ansi.StringWidth(line) > width {
				t.Fatalf("width %d overflow: %q", width, line)
			}
		}
	}
	w.Step, w.FailedStage, w.Problem = Result, "download", "test-interruption"
	w.Result = app.InstallResult{}
	w.Transfers = Transfers{}.Observe(download.Progress{Stage: "download", Downloaded: 25, Total: 60}, now)
	for _, name := range append([]string{"Mihomo"}, app.DefaultGeoFiles()...) {
		want := "Not started"
		if name == "Mihomo" {
			want = "Interrupted"
		}
		if row := v.TransferView.Row(w, name, now); row.State != want {
			t.Fatalf("%s result %+v", name, row)
		}
	}
	w.LocalMode, w.Problem = true, ""
	d := builder{SetupView: &v, width: 64}
	v.Now = now
	d.transferRows()
	local := ansi.Strip(strings.Join(d.Lines, "\n"))
	if strings.Contains(local, "GeoSite") || strings.Contains(local, " B") || !strings.Contains(local, "Verify Mihomo") || !strings.Contains(local, "✓") {
		t.Fatalf("local verification: %s", local)
	}
}

func TestGuidedGeoDownloadSummary(t *testing.T) {
	v := setupCard(i18n.Chinese, Installing)
	v.Guided = true
	w := v.Model
	w.Transfers.GeoStarted = true
	for i, name := range app.DefaultGeoFiles() {
		f := File{
			Progress: download.Progress{Stage: "geodata", Detail: name, Downloaded: 1024, Total: 8192, BytesPerSecond: 128},
			LastData: v.Now, ETASeconds: []float64{0, 60, 40, 50}[i],
		}
		if i == 0 {
			f.Downloaded, f.FileStatus = f.Total, download.FileStaged
		}
		w.Transfers.Files = append(w.Transfers.Files, f)
	}
	view := func() string {
		return ansi.Strip(strings.Join(v.Card(183, 47, 0, true).Lines, "\n"))
	}
	screen := view()
	if !strings.Contains(screen, "已下载 1/4") || strings.Contains(screen, "已就绪") ||
		!strings.Contains(screen, "约剩 1 分钟") || strings.Count(screen, "约剩") != 1 {
		t.Fatalf("expected a download count and only the longest estimate:\n%s", screen)
	}
	for _, name := range app.DefaultGeoFiles() {
		if strings.Count(screen, name) != 1 {
			t.Fatalf("expected one row for %s:\n%s", name, screen)
		}
	}
	_, staged, _ := strings.Cut(screen, "geoip.metadb")
	if line, _, _ := strings.Cut(staged, "\n"); !strings.Contains(line, "✓") {
		t.Fatalf("missing staged check mark:\n%s", screen)
	}
	f := &w.Transfers.Files[2]
	f.LastData = v.Now.Add(-StallTimeout)
	if screen := view(); strings.Contains(screen, "约剩") || !strings.Contains(screen, "未收到数据") {
		t.Fatalf("a stalled file should hide the estimate:\n%s", screen)
	}
	f.LastData, f.Downloaded = v.Now, f.Total
	if screen := view(); strings.Contains(screen, "约剩") || !strings.Contains(screen, "已下载 1/4") || !strings.Contains(screen, "100%") {
		t.Fatalf("the last byte alone should not count as a completed file:\n%s", screen)
	}
	for i := range w.Transfers.Files {
		w.Transfers.Files[i].FileStatus = download.FileStaged
	}
	if screen := view(); !strings.Contains(screen, "正在准备 GeoData") || !strings.Contains(screen, "已下载 4/4") || strings.Contains(screen, "安装完成") {
		t.Fatalf("staged files should wait for publication:\n%s", screen)
	}
	w.Cancelling = true
	if screen := view(); !strings.Contains(screen, v.Locale.T("wizard.cancelling_progress")) {
		t.Fatalf("file count obscured cancellation:\n%s", screen)
	}
}

func TestInstallMetersFollowReferenceGrid(t *testing.T) {
	const mib = 1 << 20
	t0 := time.Unix(100, 0)
	now := t0.Add(8 * time.Second)
	w := Model{Step: Installing, Plan: app.InstallPlan{Operation: "install"}}
	w.Transfers = w.Transfers.Observe(download.Progress{Stage: "download", Downloaded: 8 * mib, Total: 8 * mib}, t0)
	file := download.Progress{Stage: "geodata", Detail: "geoip.metadb", Downloaded: mib, Total: 8 * mib}
	w.Transfers = w.Transfers.Observe(file, t0)
	file.Downloaded, file.BytesPerSecond = 2*mib, mib/8
	w.Transfers = w.Transfers.Observe(file, now)
	// Receiving the last byte is not confirmation that the file is usable.
	w.Transfers = w.Transfers.Observe(download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: mib, Total: mib}, now)
	for _, width := range []int{128, 80, 40, 32} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			v := SetupView{SetupStatus: SetupStatus{TransferView: TransferView{Locale: i18n.New(i18n.English), Icons: widget.BasicIcons}}, Bar: widget.Progress{Style: widget.ProgressThin, Surface: theme.Panel, FullColor: theme.Info, EmptyColor: theme.Divider}}
			v.Locale = i18n.New("zh-Hans")
			v.Bar.Style = widget.ProgressStrip
			d := builder{SetupView: &v, width: width}
			v.Model, v.Now = &w, now
			d.transferRows()
			raw := strings.Join(d.Lines, "\n")
			lines := strings.Split(ansi.Strip(raw), "\n")
			findLine := func(text string) int {
				t.Helper()
				i := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, text) })
				if i < 0 {
					t.Fatalf("missing %q:\n%s", text, ansi.Strip(raw))
				}
				return i
			}
			coreRow, group := findLine("Mihomo"), findLine("GeoData")
			first, size, speed := findLine(file.Detail), findLine("2.0 / 8.0 MiB"), findLine("128.0 KiB/s")
			if coreRow >= group || first != group+2 || strings.TrimSpace(lines[group+1]) != "" || strings.TrimRight(lines[group], " ") != "GeoData  下载中 · 已就绪 0/4" {
				t.Fatalf("expected the GeoData heading, ready count and one blank line before the files:\n%s", ansi.Strip(raw))
			}
			last := coreRow - 1
			for _, name := range append([]string{"Mihomo"}, app.DefaultGeoFiles()...) {
				row := findLine(name)
				if row <= last || !strings.HasPrefix(lines[row], "  "+name) {
					t.Fatalf("indentation or order of %s:\n%s", name, ansi.Strip(raw))
				}
				last = row
			}
			eta := findLine("约剩 50 秒")
			if !strings.Contains(lines[first], "25%") || eta < speed {
				t.Fatalf("file status, size, rate and ETA:\n%s", ansi.Strip(raw))
			}
			meterRow := first
			if width >= 80 {
				coreBar, geoBar := strings.Index(lines[coreRow], "▂"), strings.Index(lines[first], "▂")
				if geoBar < 0 || coreBar != geoBar || size != first || speed != first || (width == 128 && eta != first) || (width == 80 && eta != first+1) {
					t.Fatalf("expected aligned meters and inline transfer speed:\n%s", ansi.Strip(raw))
				}
			} else {
				meterRow++
				if size != meterRow+1 || speed != size+1 || eta != speed || !strings.HasPrefix(lines[size], "  2.0 / 8.0 MiB") || !strings.HasPrefix(lines[speed], "  128.0 KiB/s") ||
					strings.TrimSpace(lines[meterRow]) != strings.Repeat("▂", width-2) {
					t.Fatalf("stacked progress should use the indented file width:\n%s", ansi.Strip(raw))
				}
			}
			for _, color := range []string{theme.Info, theme.Divider} {
				cell := lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Render("▂")
				open, _, _ := strings.Cut(cell, "▂")
				if open == "" || !strings.Contains(d.Lines[meterRow], open+"▂") {
					t.Fatalf("missing meter color %s: %q", color, d.Lines[meterRow])
				}
			}
			if width == 32 {
				v.Bar.Style = widget.ProgressThin
				d = builder{SetupView: &v, width: width}
				v.Now = now.Add(StallTimeout)
				d.transferRows()
				meter := strings.TrimSpace(ansi.Strip(d.Lines[meterRow]))
				if strings.Count(meter, "━") != 8 || strings.Count(meter, "─") != 22 ||
					!strings.HasPrefix(ansi.Strip(d.Lines[speed]), "  已 10 秒未收到数据") {
					t.Fatalf("monochrome or stalled rendering:\n%s", ansi.Strip(strings.Join(d.Lines, "\n")))
				}
			}
		})
	}
}

func TestInstallChartHeightKeepsCardSize(t *testing.T) {
	for _, tc := range []struct{ width, height, rows int }{
		{80, 24, 2}, {120, 24, 2}, {112, 30, 3}, {120, 32, 3}, {160, 45, 3},
	} {
		t.Run(fmt.Sprintf("%dx%d", tc.width, tc.height), func(t *testing.T) {
			v := setupCard(i18n.Chinese, Installing)
			v.Guided = true
			v.Model.Progress.Stage = "download"
			card := v.Card(tc.width, tc.height, 0, true)
			if card.Chart.H != tc.rows {
				t.Fatalf("chart height %d, want %d", card.Chart.H, tc.rows)
			}
			if tc.rows == 3 {
				top := card.Panel.Y
				bottom := card.Panel.Y + card.Panel.H - 1
				if card.Panel.H != 17 || card.StatusRow-top != 2 || bottom-card.Clock.Y != 2 {
					t.Fatalf("expected two rows of padding on both ends: %+v, title %d, clock %+v", card.Panel, card.StatusRow, card.Clock)
				}
			}
			v.Model.Progress.Stage = "verify"
			verify := v.Card(tc.width, tc.height, 0, true)
			if verify.Panel != card.Panel || verify.Clock.Y != card.Clock.Y {
				t.Fatal("verification moved the card or action row")
			}
		})
	}
}

func TestInstallRateBesideChartTitle(t *testing.T) {
	for _, width := range []int{46, 80, 120, 183} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			v := setupCard(i18n.English, Installing)
			v.Guided = true
			p := download.Progress{Stage: "download", Downloaded: 1 << 20, Total: 6 << 20, BytesPerSecond: 128 << 10}
			v.Model.Progress = p
			v.Model.Transfers.Files = []File{{Progress: p, LastData: v.Now, ETASeconds: 40}}
			card := v.Card(width, 32, 0, true)
			chart := card.Chart
			view := ansi.Strip(strings.Join(card.Lines, "\n"))
			lines := strings.Split(view, "\n")
			line := func(y int) string {
				return layout.Slice(lines[y], chart.X, chart.X+chart.W)
			}
			if chart.H < 1 || !strings.HasPrefix(line(chart.Y-1), "Download speed ") ||
				!strings.HasSuffix(line(chart.Y-1), " 128.0 KiB/s") || strings.Count(view, "128.0 KiB/s") != 1 {
				t.Fatalf("unexpected speed row:\n%s", view)
			}
			for y, row := range lines {
				if strings.Contains(row, "1.0 / 6.0 MiB") && strings.HasSuffix(line(y), "~40 s left") {
					return
				}
			}
			t.Fatal("missing ETA beside download size")
		})
	}
}

func TestInstallCancelAlignsWithProgress(t *testing.T) {
	for _, width := range []int{48, 80, 96, 120, 183} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			v := setupCard(i18n.Chinese, Installing)
			v.Guided = true
			v.Model.Progress = download.Progress{Stage: "download", Downloaded: 25, Total: 100}
			var left int
			for _, geo := range []bool{false, true} {
				v.Model.Transfers.GeoStarted = geo
				for _, focus := range []string{"content", "setup.cancel"} {
					v.Controls.Focus = focus
					card := v.Card(width, 32, 0, true)
					hit, ok := layout.Find(card.Targets, "setup.cancel")
					if !ok {
						t.Fatal("cancel target missing")
					}
					if !geo && focus == "content" {
						before, _, found := strings.Cut(ansi.Strip(strings.Join(card.Lines, "\n")), "▂")
						if !found {
							t.Fatal("progress strip missing")
						}
						left = ansi.StringWidth(before[strings.LastIndexByte(before, '\n')+1:])
					}
					row := ansi.Strip(card.Lines[hit.Y])
					label := "Esc  " + v.Model.CancelLabel(v.Locale)
					if hit.X != left || strings.TrimRight(layout.Slice(row, hit.X, hit.X+hit.W), " ") != label {
						t.Fatalf("progress starts at %d, cancel target %+v on %q", left, hit, row)
					}
					if (layout.Slice(row, left-2, left) == widget.IconFocus+" ") != (focus == "setup.cancel") {
						t.Fatalf("unexpected focus marker on %q", row)
					}
				}
			}
		})
	}
}

func TestInstallClockFitsTheCard(t *testing.T) {
	for _, tc := range []struct {
		lang       string
		width, row int
		inset      int
		clock      string
	}{
		{"zh-Hans", 128, -1, 2, "已用时 1:23:45"},
		{"en", 60, -1, 2, "Elapsed 1:23:45"},
		{"en", 40, 2, 2, "Elapsed 1:23:45"},
		{"en", 30, 1, 0, "Elapsed 1:23:45"},
		{"zh-Hans", 18, 1, 0, "已用时 1:23:45"},
		{"en", 10, 1, 0, "1:23:45"},
	} {
		t.Run(fmt.Sprintf("%s-%d", tc.lang, tc.width), func(t *testing.T) {
			v := setupCard(tc.lang, Installing)
			v.Compact = CompactSetup(tc.width, tc.width, 32)
			v.Model.Progress = download.Progress{Stage: "download"}
			v.Model.Transfers.Previous = time.Hour + 23*time.Minute + 45*time.Second
			card := v.Card(tc.width, 32, 0, false)
			if tc.row < 0 {
				cancel, ok := layout.Find(card.Targets, "setup.cancel")
				if !ok || cancel.X+cancel.W >= card.Clock.X {
					t.Fatalf("invalid cancel target %+v beside clock %+v", cancel, card.Clock)
				}
				tc.row = cancel.Y
			}
			if strings.Count(ansi.Strip(strings.Join(card.Lines, "\n")), tc.clock) != 1 {
				t.Fatalf("expected one clock %q", tc.clock)
			}
			line := ansi.Strip(card.Lines[tc.row])
			left, _, ok := strings.Cut(line, tc.clock)
			if !ok || ansi.StringWidth(left+tc.clock) != tc.width-tc.inset || card.Clock.Y != tc.row {
				t.Fatalf("expected %q at the right edge:\n%s", tc.clock, ansi.Strip(strings.Join(card.Lines, "\n")))
			}
			if !strings.Contains(ansi.Strip(strings.Join(card.Lines[:tc.row+1], "")), layout.Crop(v.Locale.T("dashboard.setup.coreDownload"), tc.width)) {
				t.Fatalf("clock displaced the heading:\n%s", ansi.Strip(strings.Join(card.Lines, "\n")))
			}
		})
	}
}

func TestInstallMetersStayInPlaceAcrossStagesAndTransferUpdates(t *testing.T) {
	const mib = 1 << 20
	start := time.Unix(100, 0)
	files := app.DefaultGeoFiles()
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, width := range []int{34, 40, 44, 52, 60, 72, 84, 128} {
			t.Run(fmt.Sprintf("%s/%d", lang, width), func(t *testing.T) {
				v := setupCard(lang, Installing)
				w := v.Model
				w.Transfers.Started = start.Add(-9*time.Minute - 59*time.Second)
				type track struct{ x, y, width int }
				clockRow := -1
				measure := func(now time.Time) []track {
					t.Helper()
					v.Now = now
					card := v.Card(width, 32, 0, false)
					if w.Step == Installing && !w.Cancelling && !w.ReadingStatus() {
						hit, ok := layout.Find(card.Targets, "setup.cancel")
						if !ok {
							t.Fatal("missing cancel button")
						}
						button := layout.Slice(ansi.Strip(card.Lines[hit.Y]), hit.X, hit.X+hit.W)
						if !strings.Contains(strings.Join(strings.Fields(button), " "), "Esc "+w.CancelLabel(v.Locale)) {
							t.Fatalf("incomplete shortcut or label: %q", button)
						}
					}
					if w.Step == Result {
						if card.Clock.Y > card.StatusRow+2 {
							t.Fatalf("result clock did not return to the heading: %+v", card.Clock)
						}
					} else if clockRow < 0 {
						clockRow = card.Clock.Y
					} else if card.Clock.Y != clockRow {
						t.Fatalf("at %s: clock moved from row %d to %d", w.Progress.Stage, clockRow, card.Clock.Y)
					}
					var tracks []track
					for y, line := range card.Lines {
						line = ansi.Strip(line)
						if left, _, found := strings.Cut(line, "▂"); found {
							tracks = append(tracks, track{ansi.StringWidth(left), y, strings.Count(line, "▂")})
						}
					}
					if len(tracks) != 1+len(files) {
						t.Fatalf("expected a core track and %d GeoData tracks, got %v", len(files), tracks)
					}
					return tracks
				}
				waiting := measure(start)
				check := func(now time.Time, event string) {
					t.Helper()
					if got := measure(now); !slices.Equal(got, waiting) {
						t.Fatalf("%s: got tracks (x,y,width) %v, waiting %v", event, got, waiting)
					}
				}
				for _, stage := range []string{"query", "download", "extract", "done", "verify", "deploy", "geodata"} {
					w.Progress = download.Progress{Stage: stage}
					w.Transfers = w.Transfers.Observe(w.Progress, start)
					check(start, stage)
					if stage == "download" {
						w.Cancelling = true
						check(start, "while cancelling")
						w.Cancelling = false
					}
				}
				check(start.Add(time.Second), "9:59 to 10:00")
				for _, frame := range []struct {
					seconds      int
					file         string
					bytes, total int64
					status       download.FileStatus
				}{
					{1, files[1], 1023 * 1024, 128 * mib, ""},
					{2, files[0], 650 * 1024, 0, ""},      // Unknown length.
					{6, files[1], 2 * mib, 128 * mib, ""}, // Speed and estimate.
					{7, files[2], mib, mib, download.FileStaged},
					{20, "", 0, 0, ""},                     // No bytes arrive while the clock ticks.
					{21, files[1], 3 * mib, 128 * mib, ""}, // Receiving again.
					{22, files[0], 650 * 1024, 0, download.FileTimedOut},
					{23, files[3], mib, mib, download.FileComplete},
					{24, files[1], 128 * mib, 128 * mib, download.FileComplete},
				} {
					now := start.Add(time.Duration(frame.seconds) * time.Second)
					if frame.file != "" {
						p := download.Progress{Stage: "geodata", Detail: frame.file, Downloaded: frame.bytes, Total: frame.total, FileStatus: frame.status}
						w.Transfers = w.Transfers.Observe(p, now)
					}
					check(now, fmt.Sprintf("at %ds (%s)", frame.seconds, frame.file))
				}
				w.Step = Result
				w.Result.GeoData = &app.GeoPreparation{Failed: files[:1], Prepared: files[1:]}
				check(start.Add(25*time.Second), "after completion")
				w.Problem = "install failed"
				check(start.Add(25*time.Second), "after failure")
			})
		}
	}
}
