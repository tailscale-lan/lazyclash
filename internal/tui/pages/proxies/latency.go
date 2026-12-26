package proxies

import (
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/proxyroute"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type DelayBackend interface {
	NewProxyDelaySession(context.Context) *app.ProxyDelayScheduler
}

type Latency struct {
	Session     *app.ProxyDelayScheduler
	Directory   *app.ProxyDelayDirectory
	Wait        *DelayWait
	Running     int
	Obsolete    bool
	settings    prefs.DelaySettings
	Runs        map[app.ProxyDelayRunID]LatencyRun
	Groups      map[string]LatencyGroup
	Interactive map[app.ProxyDelayKey]app.ProxyDelayRunID
	Pending     map[app.ProxyDelayKey]DelayPending
	Samples     map[app.ProxyDelayKey]Measurement
}

type DelayPending struct {
	States  map[app.ProxyDelayRunID]app.ProxyDelayState
	Running int
}

type LatencyRun struct {
	Group string
	Key   app.ProxyDelayKey
}

type LatencyGroup struct {
	ID                 app.ProxyDelayRunID
	Completed, Total   int
	Timeouts, Failures int
	Testing, Canceled  bool
}

type Measurement struct {
	History widget.LatencyHistory
	Result  controller.ProxyDelay
	Last    controller.ProxyDelay
	Run     app.ProxyDelayRunID
}

type DelayWait struct {
	Cancel context.CancelFunc
}

type DelayWake struct {
	Session *app.ProxyDelayScheduler
	Wait    *DelayWait
}

type TestCanceledExpired struct {
	Group string
	ID    app.ProxyDelayRunID
}

func (m *Frame) Testable(group, node string) bool {
	if m.Model.Latency.Obsolete || m.Snapshot.ProxyMembersDiagnostic != nil {
		return false
	}
	if directory := m.Model.Latency.Directory; directory != nil {
		_, ok := directory.Target(group, node)
		return ok
	}
	path := proxyroute.Resolve(&m.Snapshot, group, node)
	p := path.Endpoint.Proxy
	return path.Issue == "" && p.Type != "" && !p.IsGroup() && controller.ProxyTypeSupportsDelay(p.Type)
}

func (m *Model) TestsRunning() bool {
	return m.Latency.Running > 0
}

func (m *Frame) GroupTesting(group string) bool {
	return m.Model.Latency.Groups[group].Testing
}

func (m *Frame) syncDelaySettings() {
	p := &m.Model.Latency
	if settings := m.Snapshot.ClientSettings.DelaySettings(); p.settings != settings {
		// Do not treat changed request policy as a changed proxy inventory:
		// keep the current group, selected node, and scroll.
		if p.settings.URL != "" {
			m.StopTests()
			p.Directory, p.Samples = nil, nil
		}
		p.settings = settings
	}
}

func (m *Frame) SyncDelayDirectory() tea.Cmd {
	m.syncDelaySettings()
	p := &m.Model.Latency
	if p.Directory != nil || p.Obsolete || m.Page != "proxies" || m.Quitting || m.Direct() || !m.Ready() {
		return nil
	}
	p.Directory = app.NewProxyDelayDirectory(m.Snapshot)
	if p.Directory.Complete() {
		for key := range p.Samples {
			if !p.Directory.Contains(key) {
				delete(p.Samples, key)
			}
		}
	}
	if p.Session != nil {
		directory := p.Directory
		p.Session.Invalidate(func(target app.ProxyDelayTarget) bool {
			return !directory.Contains(target.Key())
		})
		return m.ApplyDelayUpdates(p.Session.Updates())
	}
	return nil
}

func (m *Model) StopTests() {
	p := &m.Latency
	if p.Session != nil && len(p.Runs) > 0 {
		for id := range p.Runs {
			p.Session.Cancel(id)
		}
		p.Session.Updates()
	}
	p.Runs, p.Groups, p.Pending, p.Interactive = nil, nil, nil, nil
	p.Running = 0
	p.stopWait()
}

func (m *Model) CloseTests() {
	m.StopTests()
	if session := m.Latency.Session; session != nil {
		session.Close()
	}
}

func (m *Frame) DelayTarget(group, node string) (app.ProxyDelayTarget, bool) {
	if directory := m.Model.Latency.Directory; directory != nil {
		if target, ok := directory.Target(group, node); ok && target.Key().DelaySettings == m.Snapshot.ClientSettings.DelaySettings() {
			return target, true
		}
	}
	return app.ProxyDelayTarget{}, false
}

func (m *Frame) NodeTestState(group, node string) string {
	target, ok := m.DelayTarget(group, node)
	if !ok {
		return ""
	}
	pending := m.Model.Latency.Pending[target.Key()]
	if pending.Running > 0 {
		return "testing"
	}
	if len(pending.States) > 0 {
		return "queued"
	}
	return ""
}

func (m *Frame) Delay(group, node string) Measurement {
	directory := m.Model.Latency.Directory
	if m.Snapshot.ProxyMembersDiagnostic != nil || directory != nil && !directory.Complete() {
		return Measurement{}
	}
	if target, ok := m.DelayTarget(group, node); ok {
		if sample, found := m.Model.Latency.Samples[target.Key()]; found {
			return sample
		}
	}
	return m.delayHistory(group, node)
}

func (m *Frame) delayHistory(group, node string) Measurement {
	member, _ := m.member(group, node)
	url := m.Snapshot.ClientSettings.DelayURL()
	// The aggregate history does not identify which URL was measured.
	history := member.Proxy.DelayByURL[url].History
	// The core history for a group does not identify the path it measured.
	if member.Proxy.IsGroup() || len(history) == 0 {
		return Measurement{}
	}
	latest := history[len(history)-1]
	sample := Measurement{Result: controller.ProxyDelay{State: "failed", Delay: latest.Delay, Time: latest.Time, URL: url}}
	for _, probe := range history[max(0, len(history)-widget.LatencySamples):] {
		sample.History.Add(probe.Delay)
	}
	if latest.Delay > 0 {
		sample.Result.State = "success"
	}
	for i := len(history) - 1; i >= 0; i-- {
		if observed := history[i]; observed.Delay > 0 {
			sample.Last = controller.ProxyDelay{State: "success", Delay: observed.Delay, Time: observed.Time, URL: url}
			break
		}
	}
	return sample
}

func (m *Frame) TestNode(group, node string) tea.Cmd {
	if m.Page != "proxies" || m.Direct() || !m.Ready() || m.Busy || m.Quitting {
		return nil
	}
	if m.DelayBackend == nil {
		return nil
	}
	directoryUpdate := m.SyncDelayDirectory()
	target, ok := m.DelayTarget(group, node)
	if !ok || m.Model.Latency.Interactive[target.Key()] != 0 {
		return directoryUpdate
	}
	return tea.Batch(directoryUpdate, m.startDelay("", []app.ProxyDelayTarget{target}, true))
}

func (m *Frame) TestGroup() tea.Cmd {
	if m.Page != "proxies" || m.Direct() || !m.Ready() || m.Busy || m.Quitting {
		return nil
	}
	if m.DelayBackend == nil {
		return nil
	}
	gi, group, _, ok := m.AtFocus()
	if !ok {
		return nil
	}
	p := &m.Model.Latency
	if run := p.Groups[group.Name]; run.Testing {
		p.Session.Cancel(run.ID)
		return m.ApplyDelayUpdates(p.Session.Updates())
	}
	directoryUpdate := m.SyncDelayDirectory()
	if p.Directory == nil {
		return directoryUpdate
	}
	targets := p.Directory.Group(group.Name)
	if len(targets) == 0 {
		return directoryUpdate
	}
	if !m.ExpandedGroup(group.Name) {
		m.OpenGroup(gi)
	}
	return tea.Batch(directoryUpdate, m.startDelay(group.Name, targets, false))
}

func (m *Frame) startDelay(group string, targets []app.ProxyDelayTarget, interactive bool) tea.Cmd {
	p := &m.Model.Latency
	if p.Session == nil {
		p.Session = m.DelayBackend.NewProxyDelaySession(m.Context)
	}
	id, err := p.Session.Start(targets, interactive)
	if err != nil {
		m.Reports = append(m.Reports, LatencyReport{Err: err})
		return nil
	}
	if p.Runs == nil {
		p.Runs = make(map[app.ProxyDelayRunID]LatencyRun)
		p.Groups = make(map[string]LatencyGroup)
		p.Interactive = make(map[app.ProxyDelayKey]app.ProxyDelayRunID)
		p.Pending = make(map[app.ProxyDelayKey]DelayPending)
	}
	if interactive {
		key := targets[0].Key()
		p.Runs[id] = LatencyRun{Key: key}
		p.Interactive[key] = id
	} else {
		p.Runs[id] = LatencyRun{Group: group}
		p.Groups[group] = LatencyGroup{ID: id, Total: len(targets), Testing: true}
	}
	return tea.Batch(m.ApplyDelayUpdates(p.Session.Updates()), m.waitDelay())
}

func (p *Latency) stopWait() {
	if p.Wait != nil {
		p.Wait.Cancel()
		p.Wait = nil
	}
}

func (m *Frame) waitDelay() tea.Cmd {
	p := &m.Model.Latency
	if p.Wait != nil || len(p.Runs) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(m.Context)
	p.Wait = &DelayWait{cancel}
	wait, session := p.Wait, p.Session
	return func() tea.Msg {
		select {
		case <-ctx.Done():
			return nil
		case _, ok := <-session.Wake():
			if !ok {
				return nil
			}
		}
		// Coalesce fast node results into one terminal update without moving the
		// sort order or delaying admission and the initial progress indicator.
		timer := time.NewTimer(45 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		// A replaced waiter may already have consumed a wake for the next run.
		return DelayWake{session, wait}
	}
}

func (m *Frame) AcceptDelay(msg DelayWake) tea.Cmd {
	p := &m.Model.Latency
	if p.Session != msg.Session {
		return nil
	}
	if p.Wait == msg.Wait {
		p.stopWait()
	}
	return tea.Batch(m.ApplyDelayUpdates(p.Session.Updates()), m.waitDelay())
}

func (m *Frame) ApplyDelayUpdates(updates []app.ProxyDelayRunUpdate) tea.Cmd {
	p := &m.Model.Latency
	var cmds []tea.Cmd
	var controllerErr error
	refreshNeeded := false
	for _, update := range updates {
		run, ok := p.Runs[update.ID]
		if !ok {
			continue
		}
		group := p.Groups[run.Group]
		canceled := 0
		for _, target := range update.Targets {
			m.ApplyDelayTarget(update.ID, target)
			switch target.State {
			case app.ProxyDelayTimeout:
				group.Timeouts++
			case app.ProxyDelayFailed:
				group.Failures++
			case app.ProxyDelayCancelled:
				canceled++
				if target.Err != nil && !errors.Is(target.Err, context.Canceled) {
					refreshNeeded = true
				}
			}
		}
		if update.Err != nil {
			controllerErr = update.Err
		}
		if run.Group != "" {
			group.Total = update.Total
			if update.Cancelled {
				// Completion immediately before cancellation can be coalesced
				// with the newly canceled targets in this update.
				group.Completed = max(group.Completed, update.Completed-canceled)
			} else {
				group.Completed = update.Completed
			}
			group.Testing, group.Canceled = !update.Done, update.Cancelled && update.Err == nil
			p.Groups[run.Group] = group
			if group.Canceled {
				name, id := run.Group, update.ID
				cmds = append(cmds, tea.Tick(2*time.Second, func(time.Time) tea.Msg {
					return TestCanceledExpired{Group: name, ID: id}
				}))
			} else if update.Done && update.Err == nil {
				m.Reports = append(m.Reports, LatencyReport{Group: run.Group, Total: group.Total, Failures: group.Failures, Timeouts: group.Timeouts})
			}
		}
		if update.Done {
			delete(p.Runs, update.ID)
			if run.Group == "" {
				delete(p.Interactive, run.Key)
			}
		}
	}
	if len(p.Runs) == 0 {
		p.stopWait()
	}
	if controllerErr != nil {
		m.Reports = append(m.Reports, LatencyReport{Err: controllerErr})
		refreshNeeded = true
	}
	m.RefreshNeeded = m.RefreshNeeded || refreshNeeded
	return tea.Batch(cmds...)
}

func (m *Frame) ApplyDelayTarget(id app.ProxyDelayRunID, update app.ProxyDelayTargetUpdate) {
	p := &m.Model.Latency
	key := update.Target.Key()
	pending := p.Pending[key]
	previouslyRunning := pending.States[id] == app.ProxyDelayRunning
	if previouslyRunning {
		pending.Running--
		p.Running--
	}
	switch update.State {
	case app.ProxyDelayQueued, app.ProxyDelayRunning:
		if pending.States == nil {
			pending.States = make(map[app.ProxyDelayRunID]app.ProxyDelayState)
		}
		pending.States[id] = update.State
		if update.State == app.ProxyDelayRunning {
			pending.Running++
			p.Running++
		}
		p.Pending[key] = pending
		return
	default:
		delete(pending.States, id)
		if len(pending.States) == 0 {
			delete(p.Pending, key)
		} else {
			p.Pending[key] = pending
		}
	}
	if p.Directory == nil || !p.Directory.Contains(key) {
		return
	}
	result := update.Result
	switch update.State {
	case app.ProxyDelaySuccess:
		result.State = "success"
	case app.ProxyDelayTimeout:
		result.State = "timeout"
	case app.ProxyDelayFailed:
		result.State = "failed"
	case app.ProxyDelayError:
		result.State = "error"
	default:
		// Cancellation and obsolete targets do not replace a sample.
		return
	}
	if p.Samples == nil {
		p.Samples = make(map[app.ProxyDelayKey]Measurement)
	}
	sample, found := p.Samples[key]
	if !found {
		sample = m.delayHistory(update.Target.Group, update.Target.Name)
	}
	if !result.Time.IsZero() && result.Time.Before(sample.Result.Time) ||
		id < sample.Run && (result.Time.IsZero() || result.Time.Equal(sample.Result.Time)) {
		return
	}
	// Interactive and group runs may share the same underlying request.
	// A controller error gives no measurement, unlike a completed timeout.
	duplicate := (!result.Time.IsZero() && result.Time.Equal(sample.Result.Time)) || (found && id == sample.Run)
	if !duplicate {
		switch result.State {
		case "success":
			sample.History.Add(result.Delay)
		case "timeout":
			sample.History.AddTimeout()
		case "failed":
			sample.History.Add(0)
		}
	}
	if result.State == "success" {
		sample.Last = result
	}
	sample.Result, sample.Run = result, id
	p.Samples[key] = sample
}

func (m *Model) ExpireCanceledTest(msg TestCanceledExpired) {
	p := &m.Latency
	if group := p.Groups[msg.Group]; group.ID == msg.ID && group.Canceled {
		delete(p.Groups, msg.Group)
	}
}

func (m *Model) WaitForTests() {
	if session := m.Latency.Session; session != nil {
		session.Close()
		session.Wait()
	}
}
