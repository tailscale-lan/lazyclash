package overview

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const maxActiveWebsiteTests = 3

func WebsiteActionID(site prefs.Website) string { return "website.site." + site.URL }

type websiteTests struct {
	rows    map[string]websiteTestRow // keyed by normalized URL
	running map[uint64]bool           // canceled probes retain their slot until their command returns
	request uint64
}

type websiteTestRow struct {
	request uint64
	cancel  context.CancelFunc
	queued  bool
	batch   bool // this pending probe belongs to the current test-all run
	result  netprobe.WebsiteResult
	err     error
	history widget.LatencyHistory
}

func (r websiteTestRow) pending() bool { return r.queued || r.cancel != nil }

func (r websiteTestRow) millis() int {
	return int(max(1, r.result.Duration.Milliseconds()))
}

type WebsiteTestResult struct {
	url     string
	request uint64
	result  netprobe.WebsiteResult
	err     error
}

func (s websiteTests) canTestAll(sites []prefs.Website) bool {
	if !s.batchPending() {
		for _, site := range sites {
			if !s.rows[site.URL].pending() {
				return true
			}
		}
	}
	return false
}

func (m *Model) SetSites(sites []prefs.Website) {
	kept := make(map[string]bool, len(sites))
	for _, site := range sites {
		kept[site.URL] = true
	}
	for _, site := range m.websites {
		if !kept[site.URL] {
			row := m.websiteTests.rows[site.URL]
			if row.cancel != nil {
				row.cancel()
			}
			delete(m.websiteTests.rows, site.URL)
		}
	}
	m.websites = sites
}

func (m *Model) TestWebsites(ctx context.Context, test func(context.Context, prefs.Website) (netprobe.WebsiteResult, error), target string) (tea.Cmd, bool) {
	s := &m.websiteTests
	all := target == "website.all"
	if ctx.Err() != nil || all && !s.canTestAll(m.websites) {
		return nil, false
	}
	if s.rows == nil {
		s.rows = make(map[string]websiteTestRow)
	}
	for _, site := range m.websites {
		if all || target == WebsiteActionID(site) {
			row := s.rows[site.URL]
			if !row.pending() {
				row = websiteTestRow{queued: true, history: row.history}
			}
			row.batch = row.batch || all
			s.rows[site.URL] = row
		}
	}
	return m.nextWebsiteTests(ctx, test), all
}

func (m *Model) nextWebsiteTests(ctx context.Context, test func(context.Context, prefs.Website) (netprobe.WebsiteResult, error)) tea.Cmd {
	s := &m.websiteTests
	var commands []tea.Cmd
	for _, site := range m.websites {
		if len(s.running) >= maxActiveWebsiteTests {
			break
		}
		row := s.rows[site.URL]
		if !row.queued {
			continue
		}
		ctx, cancel := context.WithCancel(ctx)
		s.request++
		id := s.request
		if s.running == nil {
			s.running = make(map[uint64]bool)
		}
		s.running[id] = true
		row.request, row.cancel, row.queued = id, cancel, false
		s.rows[site.URL] = row
		commands = append(commands, func() tea.Msg {
			result, err := test(ctx, site)
			return WebsiteTestResult{url: site.URL, request: id, result: result, err: err}
		})
	}
	return tea.Batch(commands...)
}

func (m *Model) AcceptWebsiteTest(ctx context.Context, test func(context.Context, prefs.Website) (netprobe.WebsiteResult, error), msg WebsiteTestResult) tea.Cmd {
	s := &m.websiteTests
	delete(s.running, msg.request)
	row := s.rows[msg.url]
	if row.cancel != nil && row.request == msg.request {
		row.cancel()
		row = websiteTestRow{result: msg.result, err: msg.err, history: row.history}
		switch {
		case errors.Is(row.err, context.Canceled):
			// A canceled request did not measure the site.
		case row.result.StatusCode > 0:
			row.history.Add(row.millis())
		case errors.Is(row.err, context.DeadlineExceeded):
			row.history.AddTimeout()
		case row.err != nil:
			row.history.Add(0)
		}
		s.rows[msg.url] = row
	}
	// A removed site's canceled request also releases a slot for queued sites.
	return m.nextWebsiteTests(ctx, test)
}

func (s websiteTests) pending() bool {
	for _, row := range s.rows {
		if row.pending() {
			return true
		}
	}
	return false
}

func (s websiteTests) batchPending() bool {
	for _, row := range s.rows {
		if row.batch {
			return true
		}
	}
	return false
}

func (s *websiteTests) clear() {
	for _, row := range s.rows {
		if row.cancel != nil {
			row.cancel()
		}
	}
	s.rows = nil
}
