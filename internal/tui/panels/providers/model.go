package providers

import (
	"context"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type Kind string

const (
	Rules   Kind = "rules"
	Proxies Kind = "proxies"
)

type ruleProviderBackend interface {
	RuleProviders(context.Context) (app.RuleProviderSnapshot, error)
	UpdateObservedRuleProvider(context.Context, string, app.ConfigSource) error
}

type proxyProviderBackend interface {
	ProxyProviders(context.Context) (app.ProxyProviderSnapshot, error)
	UpdateObservedProxyProvider(context.Context, string, app.ConfigSource) error
}

// Source identifies the core state that supplied the panel's data.
type Source struct {
	corestatus.ListSource
	Profile, Version string
}

// Access contains the use cases available for one provider kind.
type Access struct {
	read   func(context.Context) (snapshot, error)
	update func(context.Context, string, app.ConfigSource) error
}

func AccessFor(backend any, kind Kind) Access {
	if kind == Proxies {
		b, ok := backend.(proxyProviderBackend)
		if !ok {
			return Access{}
		}
		return Access{
			read: func(ctx context.Context) (snapshot, error) {
				snapshot, err := b.ProxyProviders(ctx)
				return proxyProviderSnapshot(snapshot), err
			},
			update: b.UpdateObservedProxyProvider,
		}
	}
	b, ok := backend.(ruleProviderBackend)
	if !ok {
		return Access{}
	}
	return Access{
		read: func(ctx context.Context) (snapshot, error) {
			snapshot, err := b.RuleProviders(ctx)
			return ruleProviderSnapshot(snapshot), err
		},
		update: b.UpdateObservedRuleProvider,
	}
}

func (a Access) Available() bool { return a.read != nil }

// row is presentation metadata shared by both provider kinds. Raw
// provider payloads, URLs and node credentials never enter the panel.
type row struct {
	Name, Type, VehicleType, Behavior, Format string
	Count                                     int
	UpdatedAt                                 time.Time
	SubscriptionInfo                          *controller.SubscriptionInfo
	updateable                                bool
}

type snapshot struct {
	Source     app.ConfigSource
	State      string
	Providers  []row
	Error      string
	Diagnostic error
}

func ruleProviderSnapshot(raw app.RuleProviderSnapshot) snapshot {
	s := snapshot{Source: raw.Source, State: raw.State, Error: raw.Error, Diagnostic: raw.Diagnostic}
	for _, p := range raw.Providers {
		if !externalProviderVehicle(p.VehicleType) {
			continue
		}
		s.Providers = append(s.Providers, row{Name: p.Name, Type: p.Type, VehicleType: p.VehicleType,
			Behavior: p.Behavior, Format: p.Format, Count: p.RuleCount, UpdatedAt: p.UpdatedAt,
			updateable: true})
	}
	return s
}

func proxyProviderSnapshot(raw app.ProxyProviderSnapshot) snapshot {
	s := snapshot{Source: raw.Source, State: raw.State, Error: raw.Error, Diagnostic: raw.Diagnostic}
	for _, p := range raw.Providers {
		if !externalProviderVehicle(p.VehicleType) {
			continue
		}
		s.Providers = append(s.Providers, row{Name: p.Name, Type: p.Type, VehicleType: p.VehicleType,
			Count: p.ProxyCount, UpdatedAt: p.UpdatedAt, SubscriptionInfo: p.SubscriptionInfo,
			updateable: strings.EqualFold(p.Type, "Proxy")})
	}
	return s
}

// externalProviderVehicle identifies sources that have a user-managed backing
// resource. Mihomo also reports Inline and Compatible records, but those are
// runtime bookkeeping entries rather than collections that can be refreshed.
func externalProviderVehicle(vehicle string) bool {
	switch strings.ToLower(strings.TrimSpace(vehicle)) {
	case "http", "file":
		return true
	default:
		return false
	}
}

type rowUpdate struct {
	id     uint64
	state  string
	err    error
	cancel context.CancelFunc
}

type Model struct {
	kind                        Kind
	source                      Source
	snapshot                    snapshot
	search                      textinput.Model
	selected                    string
	selectedIndex               int
	revealAfterLayout           bool
	viewport                    viewport.Model
	controls, rowTargets        []layout.Region
	bounds, bodyBounds          layout.Region
	editing, active, pending    bool
	received                    bool
	generation, request, nextID uint64
	cancel                      context.CancelFunc
	err                         error
	updates                     map[string]rowUpdate
	queue                       []string
	indicator                   *spinner.Model
	firstTick                   tea.Cmd
}

type ReadResult struct {
	kind                Kind
	source              Source
	generation, request uint64
	snapshot            snapshot
	err                 error
}

type Poll struct {
	kind                Kind
	source              Source
	generation, request uint64
}

type UpdateResult struct {
	Kind               Kind
	Source             Source
	generation, update uint64
	name               string
	err                error
}

// ProviderName identifies the collection whose update completed without
// exposing the internal queue bookkeeping to the parent TUI.
func (r UpdateResult) ProviderName() string { return r.name }

// Err reports the update result for notification and diagnostics handling.
func (r UpdateResult) Err() error { return r.err }

func New() Model {
	search := widget.NewSearchInput("", 512, theme.InputBackground)
	return Model{kind: Rules, search: search, viewport: viewport.New(), updates: make(map[string]rowUpdate)}
}

func (p *Model) hasControl(id string) bool {
	for _, hit := range p.controls {
		if hit.ID == id {
			return true
		}
	}
	return false
}

func (p *Model) Stop() {
	p.indicator, p.firstTick = nil, nil
	if !p.active && !p.pending && !p.editing && p.cancel == nil && len(p.queue) == 0 && len(p.updates) == 0 {
		return
	}
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	for _, update := range p.updates {
		if update.cancel != nil {
			update.cancel()
		}
	}
	if p.active || p.pending || len(p.queue) > 0 || p.running() > 0 {
		p.generation++
	}
	p.active, p.pending, p.editing = false, false, false
	p.search.Blur()
	p.updates, p.queue = make(map[string]rowUpdate), nil
}

func (p Model) running() int {
	count := 0
	for _, update := range p.updates {
		if update.state == "updating" {
			count++
		}
	}
	return count
}

// HasActiveUpdates reports only queued or in-flight work. Completed outcomes
// remain briefly for row feedback and must not keep the spinner running.
func (p Model) HasActiveUpdates() bool {
	if len(p.queue) > 0 {
		return true
	}
	for _, update := range p.updates {
		if update.state == "queued" || update.state == "updating" {
			return true
		}
	}
	return false
}

// UpdateSucceeded is true only after the matching row accepted a successful
// completion. It prevents a late result from a closed panel becoming a toast.
func (p Model) UpdateSucceeded(name string) bool {
	return name != "" && p.updates[name].state == "success"
}

// Open retains the previous query and selection when reopening the same kind.
func (p *Model) Open(kind Kind) {
	p.Stop()
	if p.kind != kind {
		p.search.Reset()
		p.selected, p.selectedIndex = "", 0
	}
	p.kind = kind
	p.viewport.GotoTop()
}

// Invalidate retires queued updates and rows but preserves search and selection.
func (p *Model) Invalidate() {
	p.Stop()
	p.received, p.err, p.snapshot = false, nil, snapshot{}
	p.controls, p.rowTargets = nil, nil
}

func (p *Model) Close() {
	p.Stop()
	p.controls, p.rowTargets = nil, nil
}

func (p Model) Kind() Kind { return p.kind }

func (p Model) Controls() []layout.Region { return p.controls }

func (p Model) Input() (textinput.Model, bool) { return p.search, p.editing }

// FloatingHeight keeps the provider viewport aligned to complete records.
// Record heights come from the collection data, and adjacent records share
// one compact separator row. This leaves visible breathing room between
// collections while retaining complete records when the panel can grow.
func (p Model) FloatingHeight(maxHeight int) int {
	maxHeight = max(0, maxHeight)
	if maxHeight < 11 || !p.received || p.snapshot.State != "ready" || p.err != nil || p.snapshot.Error != "" {
		return maxHeight
	}
	// The regular search field uses three framed rows. Together with the
	// title, divider, leading row gap and footer this leaves ten shell rows
	// outside the body.
	bodyLimit := maxHeight - 10
	if bodyLimit < 3 {
		return maxHeight
	}
	// Keep this independent of the search query. A filtered result must not
	// move the search field or the footer while the user types.
	list := p.snapshot.Providers
	if len(list) == 0 {
		// Leave room for a centered empty state.
		return min(maxHeight, min(bodyLimit, 5)+10)
	}
	bodyLines := recordsHeight(list)
	for count := len(list) - 1; bodyLines > bodyLimit && count > 0; count-- {
		bodyLines = recordsHeight(list[:count])
	}
	bodyLines = max(3, min(bodyLines, bodyLimit))
	return min(maxHeight, bodyLines+10)
}

// Frame carries the shell inputs for one interaction. Model keeps the local
// search and requests, while the caller applies changes to focus and visibility.
type Frame struct {
	Icons        widget.Icons
	PointerFocus widget.PointerFocus
	*Model
	Context                  context.Context
	Source                   Source
	Access                   Access
	Locale                   i18n.Localizer
	Focus, Hover             string
	Visible, Disabled, Plain bool

	CloseRequested  bool
	SourceChanged   bool
	DetachedWarning error
}

func (m *Frame) tr(key string, args ...any) string { return m.Locale.T(key, args...) }

func (m *Frame) localizeError(err error) string { return layout.Clean(m.Locale.Error(err)) }

func (m *Frame) title() string {
	label := m.tr("providers.title." + string(m.kind))
	return m.Icons.Glyph(widget.IconCollection) + " " + label
}

func (m *Frame) searchPlaceholder() string { return m.tr("providers.search." + string(m.kind)) }
