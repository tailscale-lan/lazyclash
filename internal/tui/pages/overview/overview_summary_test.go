package overview

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/internal/traffic"
)

func TestOverviewStoppedTrafficCard(t *testing.T) {
	now := trafficChartTestNow()
	zero := traffic.Point{At: now.Add(-time.Second), Valid: true}
	for _, size := range []struct {
		width, height, plotHeight int
		language                  string
	}{
		{132, 45, 6, i18n.Chinese}, {95, 32, 6, i18n.English},
		{68, 32, 4, i18n.Chinese}, {68, 32, 4, i18n.English}, {36, 16, 4, i18n.Chinese},
	} {
		t.Run(fmt.Sprintf("%s/%dx%d", size.language, size.width, size.height), func(t *testing.T) {
			status := service.Status{State: "inactive"}
			o := View{
				Locale: i18n.New(size.language), Height: size.height, TrafficNow: now,
				Snapshot: app.Snapshot{Installed: true, Service: status},
				Runtime:  app.RuntimeSnapshot{State: "stopped", Service: status}, RuntimeReceived: true,
			}
			stoppedLabel := o.Locale.T("dashboard.status.stopped")
			title, window := o.Locale.T("dashboard.traffic.title"), o.Locale.T("dashboard.overview.historyWindow")
			plotWidth := overviewInnerWidth(size.width)
			emptyPlot := overviewTrafficChart(o, plotWidth, size.plotHeight)
			for _, tc := range []struct {
				name    string
				history []traffic.Point
				curve   bool
			}{
				{name: "empty"},
				{name: "zero", history: []traffic.Point{zero}},
				{name: "expired and invalid", history: []traffic.Point{
					{At: now.Add(-traffic.Window - time.Nanosecond), Down: 900, Valid: true},
					{At: now, Down: 100},
				}},
				{name: "only upload", history: []traffic.Point{{At: now.Add(-traffic.Window), Up: 900, Valid: true}}, curve: true},
				{name: "download to zero", history: []traffic.Point{{At: now.Add(-2 * time.Second), Down: 512, Valid: true}, zero}, curve: true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					o.TrafficHistory = tc.history
					rows := overviewTrafficCard(o, size.width).Lines
					heading := strings.TrimSpace(ansi.Strip(rows[1]))
					if !strings.HasPrefix(heading, title+"  "+stoppedLabel+" ") || !strings.HasSuffix(heading, window) {
						t.Fatalf("misplaced stop annotation or time window: %q", heading)
					}
					plot := overviewTrafficChart(o, plotWidth, size.plotHeight)
					if hasCurve := !slices.Equal(plot[:size.plotHeight], emptyPlot[:size.plotHeight]); hasCurve != tc.curve {
						t.Fatalf("has visible curve = %t, want %t", hasCurve, tc.curve)
					}
					plain := ansi.Strip(strings.Join(rows, "\n"))
					for _, key := range []string{"dashboard.overview.upload", "dashboard.overview.download"} {
						if !strings.Contains(rows[len(rows)-2], o.Locale.T(key)) {
							t.Fatalf("stopped card lost %q:\n%s", key, plain)
						}
					}
					for _, key := range []string{"dashboard.overview.totalUpload", "dashboard.overview.totalDownload", "dashboard.field.connections", "dashboard.field.coreMemory", "dashboard.traffic.startHint"} {
						if strings.Contains(plain, o.Locale.T(key)) {
							t.Fatalf("stopped card retained %q:\n%s", key, plain)
						}
					}
					if strings.Contains(plain, "—") {
						t.Fatalf("stopped card should only show the legend and history:\n%s", plain)
					}
					assertTrafficPlot(t, rows, 2, 3, plot)
				})
			}
		})
	}
}

func TestOverviewTrafficCardsDistinguishWaitingIdleAndFailure(t *testing.T) {
	o := View{
		Locale: i18n.New(i18n.Chinese), Snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true}},
		Runtime: app.RuntimeSnapshot{State: "ready"}, RuntimeReceived: true, Height: 45, TrafficNow: trafficChartTestNow(),
	}
	waiting, idle := o.Locale.T("dashboard.overview.trafficWaiting"), o.Locale.T("dashboard.overview.trafficIdle")
	check := func(want string) {
		t.Helper()
		for _, width := range []int{40, 100, 160} {
			card := ansi.Strip(strings.Join(overviewTrafficCard(o, width).Lines, "\n"))
			if strings.Contains(card, o.Locale.T("dashboard.status.stopped")) ||
				strings.Contains(card, waiting) != (want == waiting) || strings.Contains(card, idle) != (want == idle) ||
				want == waiting && strings.Contains(card, o.Locale.T("runtime.status.partial")) {
				t.Fatalf("width %d expected chart state %q:\n%s", width, want, card)
			}
		}
	}
	check(waiting)
	o.Runtime.Traffic = &controller.Traffic{}
	o.TrafficHistory = []traffic.Point{{At: o.TrafficNow, Valid: true}}
	check(idle)
	o.Runtime.TrafficError = "fixture traffic stream interrupted"
	check("")
}

func TestOverviewTrafficSummaryRejectsStaleValuesForEachFailedSource(t *testing.T) {
	for _, source := range []string{"traffic", "connections", "memory"} {
		t.Run(source, func(t *testing.T) {
			runtime := liveRuntime()
			runtime.Traffic = &controller.Traffic{Up: 7 << 10, Down: 11 << 10, UpTotal: 3 << 20, DownTotal: 5 << 20}
			runtime.Connections.Connections = make([]controller.Connection, 6)
			memory := uint64(64 << 20)
			runtime.Memory = &memory
			switch source {
			case "traffic":
				runtime.TrafficError = "fixture traffic source interrupted"
			case "connections":
				runtime.ConnectionsError = "fixture connections source interrupted"
			case "memory":
				runtime.MemoryError = "fixture memory source interrupted"
			}
			o := View{Locale: i18n.New(i18n.English), Snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true, State: "active"}}, Runtime: runtime, RuntimeReceived: true, Height: 45}
			plain := ansi.Strip(strings.Join(overviewTrafficCard(o, 100).Lines, "\n"))
			for _, value := range []string{"7.0 KiB/s", "11.0 KiB/s", "3.0 MiB", "5.0 MiB"} {
				if strings.Contains(plain, value) != (source != "traffic") {
					t.Fatalf("%s availability did not control %q:\n%s", source, value, plain)
				}
			}
			if strings.Contains(plain, "64.0 MiB") != (source != "memory") {
				t.Fatalf("memory source availability did not control the memory metric:\n%s", plain)
			}
			if slices.Contains(strings.Fields(plain), "6") != (source != "connections") {
				t.Fatalf("connections source availability did not control the count:\n%s", plain)
			}
			if !strings.Contains(plain, "—") || !strings.Contains(plain, "fixture "+source+" source interrupted") {
				t.Fatalf("missing-source placeholder or diagnostic omitted:\n%s", plain)
			}
		})
	}
}

func TestOverviewTrafficSummaryKeepsRunningUnavailableMetricsUnknown(t *testing.T) {
	runtime := liveRuntime()
	runtime.State, runtime.Error = "unavailable", "fixture ownership observation unavailable"
	o := View{Locale: i18n.New(i18n.English), Snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true, State: "active"}}, Runtime: runtime, RuntimeReceived: true, Height: 45}
	plain := ansi.Strip(strings.Join(overviewTrafficCard(o, 100).Lines, "\n"))
	for _, key := range []string{"dashboard.overview.upload", "dashboard.overview.download", "dashboard.field.connections", "dashboard.field.coreMemory", "dashboard.overview.totalUpload", "dashboard.overview.totalDownload"} {
		label := o.Locale.T(key)
		if !strings.Contains(plain, label) {
			t.Fatalf("running unavailable summary omitted %q:\n%s", label, plain)
		}
	}
	for _, stale := range []string{"2.0 KiB/s", "4.0 KiB/s", "1.0 MiB", "2.0 MiB", "16.0 MiB", o.Locale.T("dashboard.traffic.startHint"), o.Locale.T("dashboard.status.stopped")} {
		if strings.Contains(plain, stale) {
			t.Fatalf("running unavailable summary retained %q:\n%s", stale, plain)
		}
	}
	if strings.Count(plain, "—") != 6 {
		t.Fatalf("running unavailable summary did not mark all six metrics unknown:\n%s", plain)
	}
	// A previous ready snapshot must not override a newer observation error.
	o.Runtime = liveRuntime()
	for _, failure := range []string{"snapshot", "service", "runtime"} {
		failed := o
		status := o.Locale.T("dashboard.status.unavailable")
		switch failure {
		case "snapshot":
			failed.StateUnavailable = true
		case "service":
			failed.Snapshot.ServiceError = "service unavailable"
		case "runtime":
			failed.Runtime.Error = "runtime unavailable"
			status = o.Locale.T("runtime.status.api_unavailable")
		}
		got := ansi.Strip(strings.Join(overviewTrafficCard(failed, 100).Lines, "\n"))
		if !strings.Contains(got, status) || strings.Count(got, "—") != 6 {
			t.Fatalf("%s failure retained a live state or stale readings:\n%s", failure, got)
		}
	}
}

func assertTrafficPlot(t *testing.T, rows []string, x, y int, plot []string) {
	t.Helper()
	if y < 0 || y+len(plot) > len(rows) {
		t.Fatalf("plot outside card at y=%d:\n%s", y, ansi.Strip(strings.Join(rows, "\n")))
	}
	for i, want := range plot {
		if got := ansi.Strip(ansi.Cut(rows[y+i], x, x+ansi.StringWidth(want))); got != ansi.Strip(want) {
			t.Fatalf("plot row %d: got %q, want %q", i, got, ansi.Strip(want))
		}
	}
}

func TestTrafficMonitorLayout(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, tc := range []struct {
			width, height, viewport, plotHeight int
			zhCols, enCols                      int // Zero means inline labels and values.
		}{
			{36, 14, 11, 2, 0, 0}, {36, 15, 12, 3, 0, 0},
			{36, 16, 13, 4, 0, 0}, {36, 17, 14, 4, 2, 0},
			{45, 20, 17, 4, 2, 2}, {46, 20, 17, 4, 3, 2},
			{56, 20, 17, 4, 3, 2}, {63, 20, 17, 4, 3, 2}, {64, 20, 17, 4, 3, 3},
			{76, 14, 11, 4, 0, 0}, {76, 24, 20, 6, 3, 3}, {89, 32, 28, 6, 3, 3},
			{90, 32, 28, 6, 3, 3}, {95, 32, 28, 6, 3, 3},
			{95, 14, 11, 4, 0, 0}, {95, 15, 12, 4, 3, 3},
			{135, 45, 41, 5, 3, 3}, {135, 46, 42, 5, 3, 3}, {135, 47, 43, 5, 3, 3},
			{135, 48, 44, 6, 3, 3}, {135, 49, 45, 7, 3, 3},
		} {
			t.Run(fmt.Sprintf("%s/%dx%d", language, tc.width, tc.height), func(t *testing.T) {
				runtime := liveRuntime()
				runtime.Connections.Connections = make([]controller.Connection, 37)
				o := View{Locale: i18n.New(language), Height: tc.height, ViewportHeight: tc.viewport,
					Snapshot: app.Snapshot{Installed: true, Service: runtime.Service},
					Runtime:  runtime, RuntimeReceived: true, TrafficNow: trafficChartTestNow()}
				o.TrafficHistory = []traffic.Point{{At: o.TrafficNow, Up: runtime.Traffic.Up, Down: runtime.Traffic.Down, Valid: true}}
				card := overviewTrafficCard(o, tc.width)
				plain := ansi.Strip(strings.Join(card.Lines, "\n"))
				rows := strings.Split(plain, "\n")
				if len(rows) > tc.viewport || len(card.Targets) != 0 {
					t.Fatalf("read-only monitor should fit at once:\n%s", plain)
				}
				if tc.height >= 45 {
					page := o.Page(tc.width)
					wantScroll := max(0, 47-tc.height)
					if len(page.Cards) != 7 || len(page.Lines)-tc.viewport != wantScroll {
						t.Fatalf("160x%d should scroll %d rows, got %d cards in %d rows",
							tc.height, wantScroll, len(page.Cards), len(page.Lines))
					}
				}
				at := func(label string) (x, y int) {
					t.Helper()
					for y, row := range rows {
						if before, _, ok := strings.Cut(row, label); ok {
							return ansi.StringWidth(before), y
						}
					}
					t.Fatalf("missing %q:\n%s", label, plain)
					return 0, 0
				}

				_, axisY := at(o.Locale.T("dashboard.overview.trafficNow"))
				assertTrafficPlot(t, card.Lines, 2, axisY-tc.plotHeight, overviewTrafficChart(o, tc.width-4, tc.plotHeight))

				labels := []string{o.Locale.T("dashboard.overview.upload"), o.Locale.T("dashboard.overview.download"),
					o.Locale.T("dashboard.overview.totalUpload"), o.Locale.T("dashboard.overview.totalDownload"),
					o.Locale.T("dashboard.field.connections"), o.Locale.T("dashboard.field.coreMemory")}
				values := []string{"2.0 KiB/s", "4.0 KiB/s", "1.0 MiB", "2.0 MiB", "37", "16.0 MiB"}
				cols := tc.zhCols
				if language == i18n.English {
					cols = tc.enCols
				}
				if cols > 0 {
					order := []int{0, 1, 4, 2, 3, 5}
					if cols == 2 {
						order = []int{0, 1, 2, 3, 4, 5}
					}
					first := len(rows) - 1 - 2*len(order)/cols
					if first <= axisY {
						t.Fatalf("readings overlap the plot:\n%s", plain)
					}
					for i, field := range order {
						col, y := i%cols, first+2*(i/cols)
						left := 2 + col*(tc.width-4)/cols
						right := 2 + (col+1)*(tc.width-4)/cols
						for offset, want := range []string{labels[field], values[field]} {
							cell := ansi.Cut(rows[y+offset], left, right)
							padding := (right - left - ansi.StringWidth(want)) / 2
							if strings.TrimSpace(cell) != want || !strings.HasPrefix(cell, strings.Repeat(" ", padding)+want) {
								t.Fatalf("expected %q centered at row %d col %d, got %q:\n%s", want, y+offset, col, cell, plain)
							}
						}
					}
					return
				}
				if tc.width < 56 {
					if strings.Contains(plain, labels[0]) || strings.Contains(plain, labels[1]) {
						t.Fatalf("narrow rate labels should use arrows alone:\n%s", plain)
					}
					labels[0], labels[1] = "↑", "↓"
				}
				var starts, ends, ys [6]int
				for i, value := range values {
					x, y := at(labels[i])
					vx, vy := at(value)
					if y <= axisY || y != vy || x+ansi.StringWidth(labels[i]) >= vx {
						t.Fatalf("%q should be paired with %q below the time axis:\n%s", labels[i], value, plain)
					}
					starts[i], ends[i], ys[i] = x, vx+ansi.StringWidth(value), y
				}
				if ys[0] != ys[1] || ends[0] >= starts[1] {
					t.Fatalf("upload and download should share the first reading row:\n%s", plain)
				}
				switch {
				case tc.width >= 90:
					if ys[0] != ys[4] || ends[1] >= starts[4] {
						t.Fatalf("expected three groups below the chart:\n%s", plain)
					}
					for _, pair := range [][2]int{{0, 2}, {1, 3}, {4, 5}} {
						a, b := pair[0], pair[1]
						if starts[a] != starts[b] || ends[a] != ends[b] || ys[a]+1 != ys[b] {
							t.Fatalf("%q and %q should be aligned:\n%s", labels[a], labels[b], plain)
						}
					}
				case tc.width >= 76:
					if ys[2] != ys[3] || ys[4] != ys[5] || ys[2] != ys[0]+1 || ys[4] != ys[2]+1 {
						t.Fatalf("expected three rows of two readings:\n%s", plain)
					}
				case tc.width == 36:
					for i := 2; i < len(labels); i++ {
						if starts[i] != 2 || ends[i] != tc.width-2 || ys[i] != ys[i-1]+1 {
							t.Fatalf("%q misaligned in the narrow card:\n%s", labels[i], plain)
						}
					}
				}
			})
		}
	}
}

func TestTrafficMonitorKeepsPlotInPlaceAcrossSamples(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{36, 47, 56, 64, 76, 90, 135} {
			runtime := liveRuntime()
			o := View{Locale: i18n.New(language), Height: 24, ViewportHeight: 20,
				Snapshot: app.Snapshot{Installed: true, Service: runtime.Service},
				Runtime:  runtime, RuntimeReceived: true, TrafficNow: trafficChartTestNow()}
			if width == 36 {
				o.Height, o.ViewportHeight = 16, 13
			}
			var baseline [3]int
			check := func(sample string, missing int) {
				t.Helper()
				rows := overviewTrafficCard(o, width).Lines
				plain := ansi.Strip(strings.Join(rows, "\n"))
				if strings.Count(plain, "—") != missing {
					t.Fatalf("%s/%d %s expected %d unknown readings:\n%s", language, width, sample, missing, plain)
				}
				axis := slices.IndexFunc(rows, func(row string) bool { return strings.Contains(row, "-60s") })
				if axis < 0 {
					t.Fatalf("%s/%d missing time axis", language, width)
				}
				left, _, _ := strings.Cut(ansi.Strip(rows[axis]), "-60s")
				position := [3]int{len(rows), axis, ansi.StringWidth(left)}
				if baseline[0] == 0 {
					baseline = position
				} else if position != baseline {
					t.Fatalf("%s/%d %s moved plot %v -> %v:\n%s", language, width, sample, baseline, position, plain)
				}
			}
			for _, rate := range []int64{0, (1 << 20) - 1, 1 << 20, 1 << 40} {
				o.Runtime.Traffic = &controller.Traffic{Up: rate, Down: rate, UpTotal: rate, DownTotal: rate}
				o.TrafficHistory = []traffic.Point{{At: o.TrafficNow, Up: rate, Down: rate, Valid: true}}
				check(termtext.Rate(rate), 0)
			}
			o.Runtime.Memory = nil
			check("missing memory", 1)
			o.Runtime.Memory, o.Runtime.Traffic = runtime.Memory, nil
			o.TrafficHistory = []traffic.Point{{At: o.TrafficNow}}
			check("missing traffic", 4)
			o.Runtime.Connections, o.Runtime.Memory = nil, nil
			check("waiting for all sources", 6)
		}
	}
}

func TestOverviewTrafficKeepsMetricUnitsTogether(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for width := 28; width <= 140; width++ {
			runtime := liveRuntime()
			runtime.Traffic = &controller.Traffic{Up: 1023 << 20, Down: 993 << 10, UpTotal: 44238163149, DownTotal: 95133525606}
			memory := uint64(194 << 20)
			runtime.Memory = &memory
			o := View{Locale: i18n.New(language), Snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true, State: "active"}}, Runtime: runtime, RuntimeReceived: true, Height: 24}
			card := overviewTrafficCard(o, width)
			plain := ansi.Strip(strings.Join(card.Lines, "\n"))
			for _, metric := range []string{termtext.Bytes(runtime.Traffic.Up) + "/s", termtext.Bytes(runtime.Traffic.Down) + "/s", termtext.Bytes(runtime.Traffic.UpTotal), termtext.Bytes(runtime.Traffic.DownTotal), termtext.Bytes(int64(memory))} {
				if !strings.Contains(plain, metric) {
					t.Fatalf("%s width %d split metric %q:\n%s", language, width, metric, plain)
				}
			}
			assertCanvas(t, strings.Join(card.Lines, "\n"), width, len(card.Lines))
		}
	}
}
