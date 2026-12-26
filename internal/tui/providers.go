package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/providers"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) canOpenProviders(kind providers.Kind) bool {
	return !m.listsStale() && m.snapshotReady && m.snapshot.Installed && m.snapshot.Service.Active && m.snapshot.ServiceError == "" &&
		providers.AccessFor(m.backend, kind).Available()
}

func (m *Model) providerFrame() *providers.Frame {
	kind := m.providers.Kind()
	visible := m.providersOpen && !m.listsStale() && m.page == string(kind) && !m.busy && !m.quitting && !m.sidebarOpen &&
		!m.network.Open && !m.wizard.Open && !m.downloads.Open && m.form == "" && !m.notification.Panel.Open && m.ctx.Err() == nil
	return &providers.Frame{
		Icons: m.icons(),
		Model: &m.providers, Context: m.ctx, Access: providers.AccessFor(m.backend, kind), Locale: m.locale,
		Source: providers.Source{
			ListSource: corestatus.ListSourceOf(&m.snapshot), Profile: m.snapshot.Applied, Version: m.snapshot.RunningVersion,
		},
		PointerFocus: m.dialogPointer, Focus: m.focus, Hover: m.hover, Visible: visible, Disabled: m.busy || m.quitting, Plain: m.lowColor(),
	}
}

func (m *Model) openProviders(kind providers.Kind) tea.Cmd {
	if !m.canOpenProviders(kind) {
		return nil
	}
	m.providers.Open(kind)
	m.rules.Blur()
	m.rules.Stop()
	m.providersOpen = true
	m.sidebarOpen = false
	m.focus, m.hover = "providers.search", ""
	return m.providerFrame().Sync()
}

func (m *Model) closeProviders() {
	m.providers.Close()
	m.providersOpen = false
	m.providerBatch = providerBatch{}
	m.focus, m.hover = string(m.providers.Kind())+".providers", ""
}

func (m *Model) applyProviderFrame(frame *providers.Frame, cmd tea.Cmd) tea.Cmd {
	m.focus, m.hover = frame.Focus, frame.Hover
	if frame.CloseRequested {
		m.closeProviders()
	}
	if frame.SourceChanged {
		m.listSourceChanged()
	}
	return cmd
}

func (m *Model) updateProviders(msg tea.Msg) tea.Cmd {
	frame := m.providerFrame()
	var refresh tea.Cmd
	// A closed panel discards row completions. A request can still have
	// changed the current core before returning an error or being canceled.
	cmd := frame.Update(msg)
	if result, ok := msg.(providers.UpdateResult); ok {
		if result.Err() == nil && frame.UpdateSucceeded(result.ProviderName()) {
			m.publishProviderSuccess(result.Kind, result.ProviderName())
		}
		if frame.DetachedWarning != nil {
			n := &m.notification
			key := "providers.unconfirmed." + string(result.Kind)
			n.nextOperation++
			n.Publish(notice.Item{
				Operation: n.nextOperation, Key: key, Page: string(result.Kind),
				Kind: "warning", Critical: true, Message: m.localizeError(frame.DetachedWarning),
			}, n.Index(0, key))
		}
		if !m.listsStale() && result.Source == frame.Source {
			switch result.Kind {
			case providers.Rules:
				m.rules.Stop()
			case providers.Proxies:
				refresh = m.requestCoreRefresh()
			}
		}
		if !frame.HasActiveUpdates() {
			// The batch has finished. The next update starts a new summary.
			m.providerBatch = providerBatch{}
		}
	}
	return tea.Batch(refresh, m.applyProviderFrame(frame, cmd))
}

// providerBatch collects the collections updated by one run of the queue,
// so a batch produces one summary instead of a notification per collection.
type providerBatch struct {
	kind      providers.Kind
	operation uint64
	names     []string
}

func (m *Model) publishProviderSuccess(kind providers.Kind, name string) {
	n := &m.notification
	b := &m.providerBatch
	if b.operation == 0 || b.kind != kind {
		n.nextOperation++
		*b = providerBatch{kind: kind, operation: n.nextOperation}
	}
	if !slices.Contains(b.names, name) {
		b.names = append(b.names, name)
	}
	message := m.tr("providers.success") + " · " + name
	if len(b.names) > 1 {
		message = m.tr("providers.success_count."+string(kind), len(b.names))
	}
	// One summary per collection kind. A later batch replaces an earlier one
	// that is still on screen.
	key := "provider-update:" + string(kind)
	index := slices.IndexFunc(n.Items, func(item notice.Item) bool { return item.Key == key })
	n.Publish(notice.Item{
		Operation: b.operation, Key: key, Page: string(kind),
		Context: m.tr("providers.title." + string(kind)), Kind: "done",
		Message: message, Remaining: notice.SuccessDuration,
	}, index)
}

func (m *Model) providerSurface() widget.Surface {
	w, h := m.width, m.modalHeight()
	if m.canFloatDocument() {
		w, h = min(96, w-12), min(34, h-4)
		h = m.providers.FloatingHeight(h)
	}
	return m.newModalSurface(w, h)
}

func (m *Model) renderProviders(base string) (string, []layout.Region) {
	frame := m.providerFrame()
	view, hits := frame.Render(base, m.providerSurface)
	m.focus = frame.Focus
	return view, hits
}
