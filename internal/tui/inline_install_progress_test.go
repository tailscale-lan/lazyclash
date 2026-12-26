package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func TestInlineInstallGlobalStatusFollowsTheCommittedCore(t *testing.T) {
	for _, width := range []int{76, 160} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := ready(&fakeBackend{})
			m.width, m.height = width, 40
			m.newJob("install")
			m.wizard.Step = core.Installing
			m.wizard.Plan = app.InstallPlan{Operation: "install", Release: testRelease()}
			for _, tc := range []struct {
				progress           download.Progress
				badge, card, group string
			}{
				{download.Progress{Stage: "query"}, "◌ Installing", "Connecting", "Ready 0/4"},
				{download.Progress{Stage: "download"}, "◌ Downloading", "Downloading Mihomo", "Ready 0/4"},
				{download.Progress{Stage: "extract"}, "◌ Installing", "Extracting and checking archive", "Ready 0/4"},
				{download.Progress{Stage: "done"}, "◌ Installing", "Installing Mihomo", "Ready 0/4"},
				{download.Progress{Stage: "verify"}, "◌ Installing", "Checking executable", "Ready 0/4"},
				{download.Progress{Stage: "deploy"}, "◌ Installing", "Installing Mihomo", "Ready 0/4"},
				{download.Progress{Stage: "geodata"}, "○ Stopped", "Downloading GeoData", "Ready 0/4"},
				{download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 30, Total: 100}, "○ Stopped", "Downloading GeoData", "Downloading · Ready 0/4"},
				{download.Progress{Stage: "geodata", Detail: "GeoIP.dat", FileStatus: download.FileStaged}, "○ Stopped", "Downloading GeoData", "Downloading · Ready 0/4"},
				{download.Progress{Stage: "geodata", Detail: "GeoIP.dat", FileStatus: download.FileComplete}, "○ Stopped", "Downloading GeoData", "Downloading · Ready 1/4"},
				{download.Progress{Stage: "geodata", Detail: "ASN.mmdb", FileStatus: download.FileComplete}, "○ Stopped", "Downloading GeoData", "Downloading · Ready 2/4"},
				{download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 100, Total: 100}, "○ Stopped", "Downloading GeoData", "Ready 2/4"},
				{download.Progress{Stage: "done"}, "○ Stopped", "Downloading GeoData", "Ready 2/4"},
			} {
				p := tc.progress
				m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: p, transfers: m.wizard.Transfers.Observe(p, time.Now())}})
				screen := ansi.Strip(m.View().Content)
				if !strings.Contains(screen, tc.badge) || !strings.Contains(screen, tc.card) ||
					!strings.Contains(screen, "GeoData  "+tc.group) || strings.Contains(screen, "Not installed") {
					t.Fatalf("wrong sidebar or job status at %+v:\n%s", p, screen)
				}
			}
			m, _ = update(m, wizardMsg{id: m.id, kind: "install", result: app.InstallResult{InstalledVersion: "v1.19.33"},
				hasSnapshot: true, snapshot: onboardingDefaultSnapshot()})
			status, _, _ := headerCoreState(m.navigationOptions())
			if status != "○ Stopped" || !m.inlineInstallVisible() {
				t.Fatalf("completed job should show observed status beside its pending result, got %s", status)
			}
			body, _ := m.inlineInstallBody(width)
			title := m.tr("dashboard.setup.complete") + "  ✓  " + status
			if !strings.Contains(ansi.Strip(body), title) {
				t.Fatalf("expected observed status beside the title:\n%s", ansi.Strip(body))
			}
			local := core.Model{Step: core.Installing, Plan: app.InstallPlan{Local: "/tmp/mihomo"}, Progress: download.Progress{Stage: "download"}}
			for _, tc := range []struct{ lang, downloading, copying string }{{"en", "Downloading Mihomo", "Copying core"}, {"zh-Hans", "正在下载 Mihomo", "正在复制内核"}} {
				m.locale = i18n.New(tc.lang)
				if got := m.installStatus().TransferView.Phase(&local); got != tc.copying {
					t.Fatalf("local copy phase = %q, want %q", got, tc.copying)
				}
				remote := local
				remote.Plan.Local = ""
				if got := m.installStatus().TransferView.Phase(&remote); got != tc.downloading {
					t.Fatalf("download phase = %q, want %q", got, tc.downloading)
				}
				remote.Cancelling = true
				if got := m.installStatus().TransferView.Phase(&remote); got != m.tr("wizard.cancelling_progress") {
					t.Fatalf("cancelling download phase = %q", got)
				}
			}
		})
	}
}

func TestInstallCheckmarkRequiresCommittedCore(t *testing.T) {
	m := ready(&fakeBackend{})
	defer m.cancel()
	now := time.Now()
	w := core.Model{Step: core.Installing, Plan: app.InstallPlan{Operation: "install"}}
	for _, stage := range []string{"download", "extract", "verify", "done", "verify", "deploy", "geodata", "done"} {
		w.Progress = download.Progress{Stage: stage, Downloaded: 100, Total: 100}
		w.Transfers = w.Transfers.Observe(w.Progress, now)
		row := m.installStatus().TransferView.Row(&w, "Mihomo", now)
		committed := w.Transfers.GeoStarted
		if row.Ready != committed || (row.State == "✓") != committed {
			t.Fatalf("%s: unexpected completion %+v", stage, row)
		}
		if !committed && stage != "download" && row.State != m.tr("dashboard.setup.transferStaged") {
			t.Fatalf("%s: expected downloaded archive, got %+v", stage, row)
		}
		if stage == "deploy" {
			failed := w
			failed.Step, failed.Problem = core.Result, "registration failed"
			if r := m.installStatus().TransferView.Row(&failed, "Mihomo", now); r.Ready || r.State != m.tr("dashboard.setup.transferFailed") {
				t.Fatalf("deployment failure hidden: %+v", r)
			}
		}
	}
	w = core.Model{Step: core.Installing, Plan: app.InstallPlan{Local: "/tmp/mihomo"}}
	for _, stage := range []string{"download", "verify", "deploy", "done"} {
		w.Progress = download.Progress{Stage: stage}
		w.Transfers = w.Transfers.Observe(w.Progress, now)
		if row := m.installStatus().TransferView.Row(&w, "Mihomo", now); row.Ready != (stage == "done") {
			t.Fatalf("%s: unexpected local completion %+v", stage, row)
		}
	}
}

func TestInlineInstallationRetainsOverlappingTransfersWhenUpdatesQueueFills(t *testing.T) {
	b := &fakeBackend{install: func(_ context.Context, _ app.InstallPlan, _ download.Config, report func(download.Progress)) (app.InstallResult, error) {
		report(download.Progress{Stage: "download", Downloaded: 120, Total: 120})
		report(download.Progress{Stage: "geodata"})
		report(download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 66, BytesPerSecond: 11})
		for n := int64(1); n <= 80; n++ {
			report(download.Progress{Stage: "geodata", Detail: "geoip.metadb", Downloaded: n, Total: 100, BytesPerSecond: 17})
		}
		return app.InstallResult{InstalledVersion: testRelease().Version}, nil
	}}
	m := ready(b)
	b.snapshot = onboardingDefaultSnapshot()
	m.wizard.Plan = app.InstallPlan{Release: testRelease()}
	cmds := commandBatch(t, m.runCoreInstall())
	result := cmds[0]() // Let the workers outrun rendering, then consume their reports.
	msg := cmds[1]()
	for msg != nil {
		v := msg.(nextProgressMsg)
		m, _ = update(m, v)
		msg = waitProgress(v.ctx, v.updates)()
	}
	body, _ := m.inlineInstallBody(160)
	wide := ansi.Strip(body)
	coreLine, rest, foundCore := strings.Cut(wide, "geoip.metadb")
	known, rest, foundKnown := strings.Cut(rest, "GeoSite.dat")
	unknown, _, foundUnknown := strings.Cut(rest, "GeoIP.dat")
	if !foundCore || !foundKnown || !foundUnknown || !strings.Contains(coreLine, "✓") ||
		!strings.Contains(known, "80 / 100 B") || !strings.Contains(known, "80%") || !strings.Contains(known, "17 B/s") ||
		!strings.Contains(unknown, "66 B") || !strings.Contains(unknown, "11 B/s") || strings.Contains(unknown, "%") {
		t.Fatalf("missing or mixed per-file progress: %s", wide)
	}
	narrow, _ := m.inlineInstallBody(40)
	for _, s := range []string{"Mihomo", "GeoSite.dat", "geoip.metadb", "80%", "66 B"} {
		if !strings.Contains(ansi.Strip(narrow), s) {
			t.Fatalf("narrow progress panel lost %q: %s", s, ansi.Strip(narrow))
		}
	}
	m, _ = update(m, result)
	m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: download.Progress{Stage: "download"}}})
	if len(m.wizard.Transfers.Files) != 3 || m.wizard.Step != core.Result {
		t.Fatal("late progress changed the completed install")
	}
	m.runCoreInstall()
	if len(m.wizard.Transfers.Files) != 0 || m.wizard.Transfers.GeoStarted {
		t.Fatal("new installation inherited the previous file progress")
	}
}

func TestInlineInstallSlowTransferLosesETAWhileStalledAndResamples(t *testing.T) {
	m := ready(&fakeBackend{})
	m.wizard.Step = core.Installing
	t0 := time.Now()
	file := download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 100, Total: 1000, BytesPerSecond: 10}
	sample := func(at time.Duration, received int64) {
		file.Downloaded = received
		m.wizard.Transfers = m.wizard.Transfers.Observe(file, t0.Add(at))
	}
	detail := func(at time.Duration) string {
		row := m.installStatus().TransferView.Row(&m.wizard, file.Detail, t0.Add(at))
		if row.Detail != "" {
			return row.Detail
		}
		return strings.TrimSpace(row.Rate + " " + row.ETA)
	}
	sample(0, 100)
	sample(time.Second, 110)
	if got := detail(time.Second); got != "10 B/s" {
		t.Fatalf("premature ETA %q", got)
	}
	sample(4*time.Second, 140)
	if got := detail(4 * time.Second); got != "10 B/s ~1 min left" {
		t.Fatalf("slow transfer %q", got)
	}
	// A repeated snapshot without new bytes must not clear the idle clock.
	sample(7*time.Second, 140)
	if got := detail(7 * time.Second); got != "10 B/s ~1 min left" {
		t.Fatalf("short gap hid the last sample: %q", got)
	}
	if got := detail(14 * time.Second); got != "No data for 10 s" {
		t.Fatalf("stalled transfer %q", got)
	}
	sample(15*time.Second, 150)
	if got := detail(15 * time.Second); got != "10 B/s" {
		t.Fatalf("stale estimate on recovery %q", got)
	}
	file.BytesPerSecond = 2 // The backend average still includes the stall.
	sample(19*time.Second, 190)
	if got := detail(19 * time.Second); got != "10 B/s ~1 min left" {
		t.Fatalf("recovery estimate used the stale rate: %s", got)
	}
	file.Total = 0
	sample(22*time.Second, 220)
	row := m.installStatus().TransferView.Row(&m.wizard, file.Detail, t0.Add(22*time.Second))
	if row.State != "Receiving" || row.Size != "220 B" || row.Rate != "10 B/s" || row.ETA != "" {
		t.Fatalf("unknown-length transfer %+v", row)
	}
}

func TestInstallFileETARemainsVisibleBelowTheSlowThreshold(t *testing.T) {
	m := ready(&fakeBackend{})
	m.wizard.Step = core.Installing
	t0 := time.Now()
	file := download.Progress{Stage: "download", Total: 500, BytesPerSecond: 10}
	for _, tc := range []struct {
		sec      int
		received int64
		wantETA  bool
	}{
		{0, 100, false},
		{3, 140, false}, // 27 seconds left: still a quick transfer.
		{4, 145, true},  // The continuous sample now predicts over 30 seconds.
		{5, 170, true},  // It falls below 30 seconds with the next burst.
		{7, 171, true},  // Above 30 again.
		{8, 490, true},  // Keep the estimate through the final bytes.
		{9, 500, false},
		{10, 120, false}, // Byte offset reset; begin sampling the new transfer.
	} {
		now := t0.Add(time.Duration(tc.sec) * time.Second)
		file.Downloaded = tc.received
		m.wizard.Transfers = m.wizard.Transfers.Observe(file, now)
		row := m.installStatus().TransferView.Row(&m.wizard, "Mihomo", now)
		if (row.ETA != "") != tc.wantETA {
			t.Fatalf("at %ds (%d/500 bytes): unexpected ETA %q", tc.sec, tc.received, row.ETA)
		}
	}
}

func TestInstallRetryElapsedMeasuresOnlyActiveAttempts(t *testing.T) {
	t0 := time.Now()
	plan := app.InstallPlan{Release: testRelease()}
	s := core.Transfers{}.Start(plan, t0)
	s = s.Observe(download.Progress{Stage: "download", Downloaded: 300, Total: 1000}, t0)
	s.Retryable, s.Stopped = true, t0.Add(8*time.Second)
	retryAt := t0.Add(9 * time.Minute)
	if got := s.Elapsed(retryAt); got != 8*time.Second {
		t.Fatalf("result time includes reading the result: %s", got)
	}
	for _, offset := range []int64{0, 300} {
		retry := s.Start(plan, retryAt).Observe(download.Progress{Stage: "download", Downloaded: offset, Total: 1000}, retryAt)
		if retry.Elapsed(retryAt.Add(time.Second)) != 9*time.Second || retry.File("Mihomo").Downloaded != offset || retry.File("Mihomo").BytesPerSecond != 0 {
			t.Fatalf("retry timing or server offset changed: %+v", retry)
		}
	}
	plan.Release.Version = "different"
	if s.Start(plan, retryAt).Elapsed(retryAt) != 0 {
		t.Fatal("a different version inherited the previous install clock")
	}
}

type delayedInstallReadback struct {
	*fakeBackend
	release chan struct{}
}

func (b *delayedInstallReadback) Snapshot(ctx context.Context) (app.Snapshot, error) {
	select {
	case <-b.release:
		return onboardingDefaultSnapshot(), nil
	case <-ctx.Done():
		return app.Snapshot{}, ctx.Err()
	}
}

func TestCompletedInstallFreezesElapsedTimeBeforeStatusReadback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &fakeBackend{install: func(context.Context, app.InstallPlan, download.Config, func(download.Progress)) (app.InstallResult, error) {
			time.Sleep(2 * time.Second)
			return app.InstallResult{InstalledVersion: testRelease().Version}, nil
		}}
		m := ready(b)
		release := make(chan struct{})
		m.backend = &delayedInstallReadback{b, release}
		m.wizard.Plan = app.InstallPlan{Operation: "install", Release: testRelease()}
		cmds := commandBatch(t, m.runCoreInstall())
		result := make(chan tea.Msg, 1)
		go func() { result <- cmds[0]() }()
		m.focus = "setup.cancel"
		m, _ = update(m, cmds[1]())
		time.Sleep(3 * time.Second)
		body, hits := m.inlineInstallBody(120)
		if !strings.Contains(ansi.Strip(body), m.tr("dashboard.setup.readingStatus")) || hasAction(hits, "setup.cancel") ||
			m.focus != "content" || m.wizard.Transfers.Elapsed(time.Now()) != 2*time.Second {
			t.Fatalf("incorrect status during readback:\n%s", ansi.Strip(body))
		}
		m, _ = update(m, special(tea.KeyEscape))
		m.cancelTask(false) // A late activation from the previous frame.
		if m.wizard.Cancelling || m.opCtx.Err() != nil {
			t.Fatal("an already completed installation could still be cancelled")
		}
		close(release)
		m, _ = update(m, <-result)
		if m.completedInstall == nil || m.completedInstall.Transfers.Elapsed(time.Now()) != 2*time.Second {
			t.Fatal("the result lost the duration of the installation")
		}
	})
}

func TestInstallTotalTimeRemainsVisibleWhileScrolling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &fakeBackend{}
		b.install = func(_ context.Context, plan app.InstallPlan, _ download.Config, report func(download.Progress)) (app.InstallResult, error) {
			b.snapshot = onboardingDefaultSnapshot()
			return app.InstallResult{InstalledVersion: plan.Release.Version, GeoData: &app.GeoPreparation{Prepared: app.DefaultGeoFiles()}}, nil
		}
		m := ready(b)
		m.locale = i18n.New("zh-Hans")
		m.width, m.height, m.focus = 60, 16, "setup.cancel"
		m.wizard.Plan = app.InstallPlan{Operation: "install", Release: testRelease()}
		finish := actionCmd(t, m.runCoreInstall())
		time.Sleep(13 * time.Second)
		m.layout()

		checkClock := func(total string, atTop bool) {
			t.Helper()
			screen := ansi.Strip(m.View().Content)
			label := m.tr("dashboard.setup.elapsed", total)
			if strings.Count(screen, label) != 1 {
				t.Fatalf("expected one visible %q at scroll %d:\n%s", label, m.scroll, screen)
			}
			timer := strings.Index(screen, label)
			lines := strings.Split(screen, "\n")
			row := slices.IndexFunc(lines, func(line string) bool { return strings.Contains(line, label) })
			left, _, _ := strings.Cut(lines[row], label)
			g := dashboardGeometry(m.navigationOptions())
			if end := ansi.StringWidth(left) + ansi.StringWidth(label); end != g.X+g.Width-2 {
				t.Fatalf("clock ends in column %d, want %d:\n%s", end, g.X+g.Width-2, screen)
			}
			if m.completedInstall == nil {
				if atTop {
					if m.scroll != 0 || row != g.ContentY-1 || strings.Contains(left, "安装完成") {
						t.Fatalf("offscreen action row should pin the clock above the files:\n%s", screen)
					}
				} else if m.scroll == 0 || !strings.Contains(left, "取消安装") {
					t.Fatalf("clock should follow the visible cancel button:\n%s", screen)
				}
			} else if atTop {
				if core := strings.Index(screen, "Mihomo"); m.scroll != 0 || core < 0 || timer >= core || !strings.Contains(left, "安装完成") {
					t.Fatalf("expected the clock at the right of the visible job heading:\n%s", screen)
				}
			} else if last := strings.Index(screen, "ASN.mmdb"); m.scroll == 0 || last < 0 || timer >= last || row != g.ContentY-1 || strings.Contains(left, "安装完成") {
				t.Fatalf("only the clock should stay pinned above the scrolled files:\n%s", screen)
			}
		}
		m, _ = update(m, special(tea.KeyHome))
		checkClock("0:13", true)
		// A spinner tick refreshes elapsed time even with no new transfer events.
		time.Sleep(2 * time.Second)
		m, _ = update(m, m.spinner.Tick())
		checkClock("0:15", true)
		m, _ = update(m, special(tea.KeyEnd))
		checkClock("0:15", false)

		time.Sleep(4 * time.Second)
		m, _ = update(m, finish())
		if m.completedInstall == nil {
			t.Fatal("missing install result")
		}
		// Both renders occur after the completion timestamp; the result must stay frozen.
		time.Sleep(time.Minute)
		m, _ = update(m, special(tea.KeyHome))
		checkClock("0:19", true)
		m, _ = clickTarget(t, m, "setup.geo-details")
		m, _ = update(m, special(tea.KeyEnd))
		checkClock("0:19", false)
	})
}

func TestCompletedGeoDataDisclosureKeepsImportVisible(t *testing.T) {
	m := ready(&fakeBackend{})
	t.Cleanup(m.cancel)
	m.locale = i18n.New(i18n.Chinese)
	m.width, m.height = 42, 26
	m.wizard.Step, m.focus = core.Installing, "setup.cancel"
	snapshot := onboardingDefaultSnapshot()
	files := app.DefaultGeoFiles()
	m, _ = update(m, wizardMsg{id: m.id, kind: "install", hasSnapshot: true, snapshot: snapshot,
		result: app.InstallResult{InstalledVersion: snapshot.Version, GeoData: &app.GeoPreparation{Prepared: files}}})

	screen := ansi.Strip(m.View().Content)
	rows := strings.Split(screen, "\n")
	if m.focus != "setup.start" || !strings.Contains(rows[len(rows)-1], "Enter 启动内核") ||
		!strings.Contains(screen, "▸ GeoData 已就绪 4/4") {
		t.Fatalf("completed install did not show its summary and focused start hint:\n%s", screen)
	}
	checkFiles := func(expanded bool) {
		t.Helper()
		screen := ansi.Strip(m.View().Content)
		for _, file := range files {
			if strings.Contains(screen, file) != expanded {
				t.Fatalf("expanded=%t: unexpected visibility for %s:\n%s", expanded, file, screen)
			}
		}
	}
	checkFiles(false)
	for _, id := range []string{"setup.import", "setup.geo-details"} {
		m, _ = update(m, shiftTab())
		assertFocus(t, m, id)
	}
	m, _ = update(m, special(tea.KeyEnter))
	checkFiles(true)
	if m.focus != "setup.geo-details" || !strings.Contains(ansi.Strip(m.View().Content), "▾ GeoData 已就绪 4/4") {
		t.Fatalf("opening the disclosure did not reveal its files at the focus:\n%s", ansi.Strip(m.screen))
	}
	m, _ = clickTarget(t, m, "setup.geo-details")
	checkFiles(false)
	m, _ = update(m, special(tea.KeyTab))
	assertFocus(t, m, "setup.import")
	m.locale = i18n.New(i18n.English)
	m.layout()
	rows = strings.Split(ansi.Strip(m.View().Content), "\n")
	if footer := rows[len(rows)-1]; !strings.Contains(footer, "Enter Import subscription") {
		t.Fatalf("English import hint missing from narrow footer: %q", footer)
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.page != "profiles" || m.focus != "profiles.url" {
		t.Fatalf("import opened %s with focus %s", m.page, m.focus)
	}
}

func TestInstallEscapeHintMatchesCurrentCancellationScope(t *testing.T) {
	for _, tc := range []struct{ lang, core, geo string }{
		{"en", "Cancel installation", "Cancel GeoData download"},
		{"zh-Hans", "取消安装", "取消 GeoData 下载"},
	} {
		m := readyInstallGuide()
		m.locale = i18n.New(tc.lang)
		m.wizard.Step = core.Installing
		for _, geo := range []bool{false, true} {
			m.wizard.Transfers.GeoStarted = geo
			scope := tc.core
			if geo {
				scope = tc.geo
			}
			for _, plain := range []bool{false, true} {
				m.noColor = plain
				for _, focus := range []string{"content", "setup.cancel"} {
					m.focus = focus
					body, hits := m.inlineInstallBody(120)
					if !hasAction(hits, "setup.cancel") || !strings.Contains(ansi.Strip(body), "Esc  "+scope) {
						t.Fatalf("%s, GEO %v: missing cancellation shortcut in card:\n%s", tc.lang, geo, ansi.Strip(body))
					}
				}
			}
		}
	}
}
