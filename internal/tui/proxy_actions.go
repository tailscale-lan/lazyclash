package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/panels/providers"
)

func (m *Model) selectProxyMember(group controller.Group, node string) tea.Cmd {
	frame := m.proxyFrame()
	if !frame.ExpandedGroup(group.Name) {
		return nil
	}
	return m.submitProxyMember(group, node)
}

// Both the full list and the overview popup hand off a verified direct member.
// Use the same observed selection, in-flight state and post-write confirmation.
func (m *Model) submitProxyMember(group controller.Group, node string) tea.Cmd {
	if !group.Selectable() || node == "" || group.Now == node || m.busy || m.quitting ||
		!slices.Contains(group.All, node) || !m.proxyFrame().Ready() {
		return nil
	}
	backend, selection := m.backend, m.snapshot.ProxySelection(group.Name, node)
	cmd := m.begin(m.tr("model.switching_node"), m.tr("model.node_selected"), func(ctx context.Context) error {
		return backend.SelectObserved(ctx, selection)
	}, notificationOperation{Key: notificationKey("node.select", group.Name+"\x00"+node), Context: layout.Clean(group.Name) + " / " + layout.Clean(node)})
	m.proxies.PendingGroup, m.proxies.PendingNode = group.Name, node
	return cmd
}

func (m *Model) proxyActivate(id string) tea.Cmd {
	frame := m.proxyFrame()
	if id == "proxies.profiles" {
		if frame.CanOpenProfiles() {
			return m.openProfileLibrary()
		}
		return nil
	}
	if id == "proxies.retry" {
		state, _ := m.corePageState()
		if m.snapshotReady && state == "" && !m.busy && !m.quitting &&
			(!frame.Ready() || frame.MembersNeedRetry()) {
			return m.refresh()
		}
		return nil
	}
	if id == "proxies.providers" {
		return m.openProviders(providers.Proxies)
	}
	cmd := frame.Activate(id)
	return tea.Batch(m.applyProxyFrame(frame), cmd)
}
func (m *Model) reportProxyDelayError(err error) {
	n := &m.notification
	key := "proxy.test.error"
	index := slices.IndexFunc(n.Items, func(item notice.Item) bool { return item.Key == key })
	n.nextOperation++
	n.Publish(notice.Item{
		Operation: n.nextOperation, Key: key, Page: "proxies", Kind: "error",
		Message: m.localizeError(err), Remaining: 4 * time.Second,
	}, index)
}

func (m *Model) notifyProxyTestIssues(group proxies.LatencyReport) {
	key := notificationKey("proxy.group-test", m.snapshot.Applied+"\x00"+group.Group)
	n := &m.notification
	index := slices.IndexFunc(n.Items, func(item notice.Item) bool { return item.Key == key })
	if group.Total == 0 || group.Timeouts+group.Failures != group.Total {
		if index >= 0 {
			m.dismissNotificationID(n.Items[index].ID)
		}
		return
	}
	var issues []string
	if group.Timeouts > 0 {
		issues = append(issues, m.tr("proxies.test.timeouts", group.Timeouts))
	}
	if group.Failures > 0 {
		issues = append(issues, m.tr("proxies.test.failures", group.Failures))
	}
	n.nextOperation++
	n.Publish(notice.Item{
		Operation: n.nextOperation, Key: key, Page: "proxies", Kind: "info", GroupTestIssues: true,
		Message:   m.tr("proxies.test.no_latency", layout.Clean(group.Group)) + "\n" + strings.Join(issues, " · "),
		Remaining: 4 * time.Second,
	}, index)
}
