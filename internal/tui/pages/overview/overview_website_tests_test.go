package overview

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestOverviewWebsiteSingleAndBatch(t *testing.T) {
	calls := make(map[string]int)
	test := func(_ context.Context, site prefs.Website) (netprobe.WebsiteResult, error) {
		calls[site.Name]++
		if site.Name == "Cloudflare" {
			return netprobe.WebsiteResult{}, context.DeadlineExceeded
		}
		return netprobe.WebsiteResult{StatusCode: 200, Duration: 73 * time.Millisecond}, nil
	}
	var m Model
	sites := prefs.DefaultWebsites()
	m.SetSites(sites)
	testTarget := func(id string) tea.Cmd {
		cmd, _ := m.TestWebsites(t.Context(), test, id)
		return cmd
	}
	accept := func(result WebsiteTestResult) tea.Cmd { return m.AcceptWebsiteTest(t.Context(), test, result) }
	github := testTarget(WebsiteActionID(sites[0]))
	all := testTarget("website.all")
	if github == nil || all == nil || testTarget(WebsiteActionID(sites[0])) != nil || testTarget("website.all") != nil {
		t.Fatal("expected an independent GitHub request and a nonblocking batch for the remaining websites")
	}
	cmds := all().(tea.BatchMsg)
	if len(cmds) != 2 {
		t.Fatalf("batch issued %d new requests, want 2", len(cmds))
	}
	if !m.websiteTests.rows[sites[3].URL].queued {
		t.Fatal("the fourth website should wait for a free slot")
	}
	bilibili := accept(cmds[1]().(WebsiteTestResult))
	if bilibili == nil || m.websiteTests.rows[sites[3].URL].queued {
		t.Fatal("a timeout should release its slot to the fourth website")
	}
	cloudflare := m.websiteTests.rows[sites[2].URL]
	if cloudflare.pending() || !errors.Is(cloudflare.err, context.DeadlineExceeded) ||
		!m.websiteTests.rows[sites[0].URL].pending() || testTarget("website.all") != nil {
		t.Fatal("a timeout should update just its own row while the batch is running")
	}
	accept(github().(WebsiteTestResult))
	retest := testTarget(WebsiteActionID(sites[2]))
	accept(bilibili().(WebsiteTestResult))
	accept(cmds[0]().(WebsiteTestResult))
	if retest == nil || m.websiteTests.batchPending() || !m.WebsiteTestsPending() {
		t.Fatal("the independent retest should outlast the completed batch")
	}
	accept(retest().(WebsiteTestResult))
	for _, site := range sites {
		row := m.websiteTests.rows[site.URL]
		wantCalls := 1
		if site.Name == "Cloudflare" {
			wantCalls = 2
		}
		if calls[site.Name] != wantCalls || row.history.Len() != wantCalls || row.pending() {
			t.Fatalf("%s row after batch = %+v, calls = %d", site, row, calls[site.Name])
		}
		if site.Name != "Cloudflare" && (row.err != nil || row.result.StatusCode != 200 || row.result.Duration != 73*time.Millisecond) {
			t.Fatalf("%s result = %+v", site, row)
		}
	}
	if testTarget("website.example") != nil || testTarget(WebsiteActionID(sites[2])) == nil {
		t.Fatal("only the configured sites should accept a new test")
	}
	m.Stop()
}

func TestOverviewWebsiteDiscardsStaleRequests(t *testing.T) {
	test := func(ctx context.Context, _ prefs.Website) (netprobe.WebsiteResult, error) {
		return netprobe.WebsiteResult{StatusCode: 200}, ctx.Err()
	}
	var m Model
	s := app.Snapshot{Installed: true, MixedPort: 17890, Service: service.Status{State: "active", Active: true, PID: 42},
		Mode: app.ModeStatus{Actual: "rule"}}
	m.SetSites(prefs.DefaultWebsites())
	testTarget := func(id string) tea.Cmd {
		cmd, _ := m.TestWebsites(t.Context(), test, id)
		return cmd
	}
	accept := func(result WebsiteTestResult) tea.Cmd { return m.AcceptWebsiteTest(t.Context(), test, result) }
	m.ObserveRoute(s)
	old := testTarget(WebsiteActionID(prefs.DefaultWebsites()[1]))
	s.Mode.Actual = "global"
	m.ObserveRoute(s)
	canceled := old().(WebsiteTestResult)
	if !errors.Is(canceled.err, context.Canceled) || len(m.websiteTests.rows) != 0 {
		t.Fatal("a route change should cancel and invalidate the previous route's tests")
	}
	current := testTarget(WebsiteActionID(prefs.DefaultWebsites()[1]))
	canceled.err = nil // A completion can race with cancellation.
	accept(canceled)
	if !m.websiteTests.rows[prefs.DefaultWebsites()[1].URL].pending() {
		t.Fatal("late completion replaced the newer test")
	}
	accept(current().(WebsiteTestResult))
	s.Service.PID++
	m.ObserveRoute(s)
	if len(m.websiteTests.rows) != 0 {
		t.Fatal("a restarted process inherited website results")
	}
	pending := testTarget(WebsiteActionID(prefs.DefaultWebsites()[1]))
	s.Service.State, s.Service.Active = "inactive", false
	m.ObserveRoute(s)
	if !errors.Is(pending().(WebsiteTestResult).err, context.Canceled) || m.WebsiteTestsPending() || (View{Snapshot: s}).WebsiteTestsAvailable() {
		t.Fatal("a stopped core should have no pending or available test")
	}
	s.Service.State, s.Service.Active = "active", true
	m.ObserveRoute(s)
	pending = testTarget(WebsiteActionID(prefs.DefaultWebsites()[1]))
	m.Stop()
	if !errors.Is(pending().(WebsiteTestResult).err, context.Canceled) || len(m.websiteTests.rows) != 0 {
		t.Fatal("quit should cancel remaining website requests")
	}
}

func TestWebsiteBatchBoundsRequestsIncludingHiddenSites(t *testing.T) {
	sites := prefs.DefaultWebsites()
	for i := 4; i <= 8; i++ {
		sites = append(sites, prefs.Website{Name: fmt.Sprintf("Site %d", i), URL: fmt.Sprintf("https://s%d.example/", i)})
	}
	sites[4].Name = "all"
	calls := make(map[string]int)
	test := func(_ context.Context, site prefs.Website) (netprobe.WebsiteResult, error) {
		calls[site.URL]++
		return netprobe.WebsiteResult{StatusCode: 204}, nil
	}
	var m Model
	m.SetSites(sites)
	testTarget := func(id string) tea.Cmd {
		cmd, _ := m.TestWebsites(t.Context(), test, id)
		return cmd
	}
	accept := func(result WebsiteTestResult) tea.Cmd { return m.AcceptWebsiteTest(t.Context(), test, result) }
	cmd := testTarget("website.all")
	running := cmd().(tea.BatchMsg)
	removed := sites[1]
	stale := running[1]
	running = slices.Delete(running, 1, 2)
	retained := slices.Delete(slices.Clone(sites), 1, 2)
	m.SetSites(retained)
	m.SetSites(sites)
	// A newly added entry waits for an explicit test and for the canceled
	// probe's slot. Its replacement must reject the old URL's late result.
	if m.websiteTests.rows[removed.URL].pending() {
		t.Fatal("re-added URL joined an already-issued batch")
	}
	if cmd := testTarget(WebsiteActionID(removed)); cmd != nil || !m.websiteTests.rows[removed.URL].queued {
		t.Fatal("a fourth probe started before the canceled request returned")
	}
	old := stale().(WebsiteTestResult)
	replacement := accept(old)
	if replacement == nil || accept(old) != nil || !m.websiteTests.rows[removed.URL].pending() ||
		m.websiteTests.rows[removed.URL].result.StatusCode != 0 {
		t.Fatal("late completion for removed URL replaced its new request")
	}
	running = append(running, replacement)
	for len(running) > 0 {
		if len(running) > 3 {
			t.Fatalf("%d probes in flight", len(running))
		}
		job := running[0]
		running = running[1:]
		if next := accept(job().(WebsiteTestResult)); next != nil {
			running = append(running, next)
		}
	}
	if m.websiteTests.batchPending() || len(calls) != len(sites) {
		t.Fatalf("unfinished batch: calls=%v", calls)
	}
	for _, site := range sites {
		wantCalls := 1
		if site == removed {
			wantCalls++
		}
		if calls[site.URL] != wantCalls || m.websiteTests.rows[site.URL].result.StatusCode != 204 {
			t.Fatalf("incorrect result for %s: %+v", site.Name, m.websiteTests.rows[site.URL])
		}
	}
	single := testTarget(WebsiteActionID(sites[4]))
	if single == nil || m.websiteTests.batchPending() {
		t.Fatal("site named all launched a batch")
	}
	accept(single().(WebsiteTestResult))
	m.SetSites([]prefs.Website{})
	if testTarget("website.all") != nil {
		t.Fatal("empty list must only offer management")
	}
}

func TestWebsiteResultsFollowURLAcrossEditsAndReordering(t *testing.T) {
	sites := prefs.DefaultWebsites()
	m := Model{websites: sites}
	result := netprobe.WebsiteResult{StatusCode: 200, Duration: 42 * time.Millisecond}
	row := websiteTestRow{result: result}
	row.history.Add(42)
	m.websiteTests.rows = map[string]websiteTestRow{sites[0].URL: row}
	moved := []prefs.Website{sites[1], {Name: "New name", URL: sites[0].URL}, sites[2]}
	m.SetSites(moved)
	if got := m.websiteTests.rows[moved[1].URL]; got.result != result || got.history != row.history {
		t.Fatal("renaming or moving a site lost the result for its URL")
	}
	changed := slices.Clone(moved)
	changed[1].URL = "https://example.org/"
	m.SetSites(changed)
	if len(m.websiteTests.rows) != 0 {
		t.Fatal("editing the URL retained the old result")
	}
}

func TestWebsiteHistoryOnlyCountsCompletedProbes(t *testing.T) {
	var m Model
	defer m.Stop()
	site := prefs.DefaultWebsites()[0]
	m.SetSites([]prefs.Website{site})
	for i := 1; i <= 11; i++ {
		test := func(context.Context, prefs.Website) (netprobe.WebsiteResult, error) {
			if i == 11 {
				return netprobe.WebsiteResult{}, context.Canceled
			}
			return netprobe.WebsiteResult{StatusCode: 403, Duration: time.Duration(i) * time.Millisecond}, nil
		}
		cmd, _ := m.TestWebsites(t.Context(), test, WebsiteActionID(site))
		msg := cmd().(WebsiteTestResult)
		m.AcceptWebsiteTest(t.Context(), test, msg)
		m.AcceptWebsiteTest(t.Context(), test, msg)
	}
	got := m.websiteTests.rows[site.URL].history.Samples()
	if len(got) != 8 {
		t.Fatalf("wanted the last eight completed tests, got %v", got)
	}
	for i, sample := range got {
		if sample.Millis != i+3 {
			t.Fatalf("unexpected history after repeated completions and cancellation: %v", got)
		}
	}
}
