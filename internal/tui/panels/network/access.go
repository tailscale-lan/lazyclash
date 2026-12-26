package network

import (
	"errors"
	"net"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Each ID appears in the editor and in the same order on the review screen.
var ProxyFields = []string{"ports.mixed", "ports.http", "ports.socks", "ports.redir", "ports.tproxy"}

const ControlEnabledID = "ports.controlEnabled"

const RandomSecretID = "ports.randomSecret"

var ControllerFields = []string{ControlEnabledID, "ports.address", "ports.secret", "ports.https", "ports.cert", "ports.key", "ports.origins", "ports.private", "ports.mark", "ports.doh"}

type accessDraft struct {
	SavedSecret, Generation  string
	Inputs                   map[string]*textinput.Model
	Sections                 map[string]bool
	Areas                    map[string]*textarea.Model
	Private                  bool
	AllowLAN, ControlEnabled bool
	Auth                     authDraft
	BindMenu                 bindMenuState
	bindField, bindMessage   string // Last socket probe failure, cleared when its field changes.
}

func (p *Model) visibleProxyFields() []string {
	if !p.Current.SupportsRedirect() {
		return ProxyFields[:3]
	}
	if !p.Current.SupportsTProxy() {
		return ProxyFields[:4]
	}
	return ProxyFields
}

func (p *Model) proxyPortPlatformKnown() bool {
	switch p.Current.CoreOS {
	case "linux", "android", "darwin", "windows":
		return true
	}
	return false
}

func (p *Model) EditingAccess() bool {
	return p.Kind == "proxy" || p.Kind == "control" || p.Kind == "auth" || p.Kind == "lan" || p.Kind == "rules"
}

func (p *Model) FirstField() string {
	if p.Core != nil {
		return CoreEnabledID
	}
	if p.Kind == "terminal" {
		return "terminal.ports"
	}
	if p.Kind == "rules" {
		return AllowedNetworksID
	}
	if p.Kind == "lan" {
		return AllowLANID
	}
	if p.Kind == "auth" {
		return p.Access.Auth.firstField()
	}
	if p.Kind == "control" {
		return ControlEnabledID
	}
	return "ports.mixed"
}

func (p *Model) Field(id string) *textinput.Model {
	if p.Core != nil && !p.Core.Enabled {
		return nil
	}
	if p.Kind == "auth" {
		return p.Access.Auth.field(id)
	}
	if id == BindAddressID && !p.Access.AllowLAN || p.Kind == "control" && !p.Access.ControlEnabled {
		return nil
	}
	if id == "ports.mixed" && (p.Kind == "proxy" || p.Kind == "startPort") {
		return &p.Mixed
	}
	return p.Access.Inputs[id]
}

func AccessKey(id string) string { return "access." + strings.TrimPrefix(id, "ports.") }

func accessValues(s app.RuntimeSettings) map[string]string {
	return map[string]string{
		"ports.mixed": optionalPort(s.MixedPort), "ports.http": optionalPort(s.HTTPPort),
		"ports.socks": optionalPort(s.SOCKSPort), "ports.redir": optionalPort(s.RedirPort),
		"ports.tproxy": optionalPort(s.TProxyPort), "ports.address": s.HTTPControllerAddress(),
		ControlEnabledID: strconv.FormatBool(s.ExternalControlEnabled()),
		"ports.https":    s.HTTPSAddress, "ports.cert": s.CertificatePath, "ports.key": s.PrivateKeyPath,
		"ports.origins": s.AllowedOrigins, "ports.private": strconv.FormatBool(s.AllowPrivateNetwork),
		"ports.mark": strconv.FormatUint(uint64(s.RoutingMark), 10), "ports.doh": s.DoHPath,
	}
}

func optionalPort(port int) string {
	if port == 0 {
		return ""
	}
	return strconv.Itoa(port)
}

func (m Editor) InitAccess() {
	p := m.Panel
	fields := p.visibleProxyFields()
	if p.Kind == "control" {
		fields = ControllerFields
	}
	p.Access = accessDraft{Inputs: make(map[string]*textinput.Model), Sections: make(map[string]bool), Private: p.Current.AllowPrivateNetwork}
	if p.Kind == "lan" || p.Kind == "rules" {
		m.Panel.initNetworkAccess()
		return
	}
	values := accessValues(p.Current)
	for _, id := range fields {
		if id == ControlEnabledID || id == "ports.private" || id == "ports.origins" {
			continue
		}
		input := p.Field(id)
		if input == nil {
			v := textinput.New()
			v.SetVirtualCursor(false)
			input = &v
			p.Access.Inputs[id] = input
		}
		input.SetValue(values[id])
		if p.Kind == "proxy" {
			input.CharLimit = 0 // Validate the complete pasted value.
			input.Placeholder = m.Locale.T("access.disabled")
		}
		if id == "ports.address" || id == "ports.https" {
			input.Placeholder = m.Locale.T("access.disabled")
		}
	}
	if p.Kind == "control" {
		p.Access.ControlEnabled = p.Current.ExternalControlEnabled()
		p.Access.Areas = map[string]*textarea.Model{"ports.origins": widget.NewTextarea(p.Current.AllowedOrigins, m.Locale.T("access.originHint"), 3)}
	}
	p.Focus = p.FirstField()
}

func (p *Model) InvalidPortField(id, reason string) (app.RuntimeSettings, bool) {
	p.Problem, p.Focus, p.Reveal = reason, id, true
	if input := p.Field(id); input != nil {
		input.Err = errors.New(reason)
	}
	return app.RuntimeSettings{}, false
}

// Validation is authoritative in the backend. Reopen a collapsed section when
// its diagnostic identifies the field that needs attention.
func (p *Model) RevealControlError(err error) {
	var de *diag.Error
	if p.Kind != "control" || !p.Access.ControlEnabled || !errors.As(err, &de) {
		return
	}
	var field, section string
	switch de.Code {
	case "diagnostic.settings.controllerTLS":
		field, section = "ports.cert", "ports.tlsSection"
		if p.Field(field).Value() != "" {
			field = "ports.key"
		}
	case "diagnostic.settings.dohPath":
		field, section = "ports.doh", "ports.advancedSection"
	case "diagnostic.settings.corsOrigin":
		field, section = "ports.origins", "ports.corsSection"
	case "diagnostic.config.controllerSecret":
		field = "ports.secret"
	case "diagnostic.settings.controllerLocal", "diagnostic.settings.controllerAddress":
		field = "ports.address"
		if p.Field(field).Value() == p.Current.HTTPControllerAddress() && p.Field("ports.https").Value() != "" {
			field, section = "ports.https", "ports.tlsSection"
		}
	default:
		return
	}
	if section != "" {
		p.Access.Sections[section] = true
	}
	p.Focus, p.Reveal = field, true
	if v := p.Field(field); v != nil {
		v.Err = err
	}
}

func (p *Model) controlDraftChanged() bool {
	if p.Access.ControlEnabled != p.Current.ExternalControlEnabled() {
		return true
	}
	if !p.Access.ControlEnabled {
		return false
	}
	if p.Access.Private != p.Current.AllowPrivateNetwork || p.Textarea("ports.origins").Value() != p.Current.AllowedOrigins {
		return true
	}
	values := accessValues(p.Current)
	values["ports.secret"] = p.Access.SavedSecret
	for id, input := range p.Access.Inputs {
		if input.Value() != values[id] {
			return true
		}
	}
	return false
}

func (m Editor) AccessProposal() (app.RuntimeSettings, bool) {
	p := m.Panel
	if p.Kind == "rules" || p.Kind == "lan" {
		next, issues := m.Panel.AccessRules()
		return next, len(issues) == 0 && next != p.Current
	}
	if p.Kind == "proxy" {
		return m.PortProposal()
	}
	s := p.Current
	if !p.Access.ControlEnabled {
		if !s.ExternalControlEnabled() {
			return s, false
		}
		s.ExternalControlPaused = true
		return s, true
	}
	s.ExternalControlPaused = false
	value := func(id string) string { return strings.TrimSpace(p.Field(id).Value()) }
	s.ControllerHost, s.ControllerPort = "", 0
	if address := value("ports.address"); address != "" {
		host, port, err := net.SplitHostPort(address)
		number, parseErr := strconv.ParseUint(port, 10, 16)
		if err != nil || host == "" || parseErr != nil || number < 1024 {
			return m.Panel.InvalidPortField("ports.address", m.Locale.T("access.invalidAddress"))
		}
		if host == "127.0.0.1" && p.Current.ControllerHost == "" {
			host = ""
		}
		s.ControllerHost, s.ControllerPort = host, int(number)
	}
	if secret := p.Field("ports.secret").Value(); secret != p.Access.SavedSecret {
		if secret == "" {
			return m.Panel.InvalidPortField("ports.secret", m.Locale.T("diagnostic.config.controllerSecret"))
		}
		s.NewSecret = secret
	}
	s.HTTPSAddress, s.CertificatePath, s.PrivateKeyPath = value("ports.https"), value("ports.cert"), value("ports.key")
	if s.ControllerPort == 0 && s.HTTPSAddress == "" {
		return m.Panel.InvalidPortField("ports.address", m.Locale.T("access.listenerRequired"))
	}
	s.AllowedOrigins, s.AllowPrivateNetwork = p.Textarea("ports.origins").Value(), p.Access.Private
	s.DoHPath = value("ports.doh")
	mark := value("ports.mark")
	base := 10
	if strings.HasPrefix(strings.ToLower(mark), "0x") {
		base, mark = 16, mark[2:]
	}
	n, err := strconv.ParseUint(mark, base, 32)
	if err != nil && (mark != "" || base == 16) {
		p.Access.Sections["ports.advancedSection"] = true
		return m.Panel.InvalidPortField("ports.mark", m.Locale.T("access.invalidMark"))
	}
	s.RoutingMark = uint32(n)
	if s == p.Current {
		p.Problem = m.Locale.T("access.unchanged")
		return app.RuntimeSettings{}, false
	}
	return s, true
}

func (p *Model) ProxyFieldError(id string) string {
	if field := p.Field(id); field != nil && field.Err != nil {
		return field.Err.Error()
	}
	return ""
}

// Only the ports present in this editor contribute to validation and changes.
// The proposal starts with the complete snapshot so hidden values are retained.
func (m Editor) PortProposal() (app.RuntimeSettings, bool) {
	p := m.Panel
	next := p.Current
	ports := map[string]*int{
		"ports.mixed": &next.MixedPort, "ports.http": &next.HTTPPort, "ports.socks": &next.SOCKSPort,
		"ports.redir": &next.RedirPort, "ports.tproxy": &next.TProxyPort,
	}
	used := make(map[int]string)
	valid := true
	for _, id := range p.visibleProxyFields() {
		field := p.Field(id)
		field.Err = nil
		raw := strings.TrimSpace(field.Value())
		n, err := strconv.ParseUint(raw, 10, 16)
		if raw != "" && err != nil {
			field.Err = errors.New(m.Locale.T("access.portRange"))
			valid = false
			continue
		}
		port := int(n)
		*ports[id] = port
		if port == 0 {
			continue
		}
		if other := used[port]; other != "" {
			field.Err = errors.New(m.Locale.T("access.portConflict", port))
			p.Field(other).Err = field.Err
		}
		used[port] = id
		if next.ExternalControlEnabled() {
			listener := mihomo.ListenerEndpoint{Network: "tcp", Address: next.ProxyListenAddress(port)}
			for _, address := range []string{next.HTTPControllerAddress(), next.HTTPSAddress} {
				if address != "" && listener.Conflicts(mihomo.ListenerEndpoint{Network: "tcp", Address: address}) {
					field.Err = errors.New(m.Locale.T("access.portControllerConflict", port))
				}
			}
		}
		if id == p.Access.bindField {
			field.Err = errors.New(p.Access.bindMessage)
		}
		valid = valid && field.Err == nil
	}
	return next, valid && next != p.Current
}

func (m Editor) RevealProxyBindError(err error) bool {
	p := m.Panel
	var de *diag.Error
	if p.Kind != "proxy" || !errors.As(err, &de) || len(de.Args) < 2 {
		return false
	}
	if de.Code != "diagnostic.settings.portInUse" && de.Code != "diagnostic.settings.portUnavailable" && de.Code != "diagnostic.settings.portPermission" {
		return false
	}
	address, _ := de.Args[1].(string)
	for _, id := range p.visibleProxyFields() {
		n, parseErr := strconv.ParseUint(strings.TrimSpace(p.Field(id).Value()), 10, 16)
		if parseErr == nil && n != 0 && p.Current.ProxyListenAddress(int(n)) == address {
			p.Access.bindField, p.Access.bindMessage = id, layout.Clean(m.Locale.Error(err))
			p.Problem, p.Step, p.Focus, p.Reveal = "", "edit", id, true
			return true
		}
	}
	return false
}

func (m Editor) AccessReview(d *modal.Document) {
	if m.Panel.Kind == "rules" || m.Panel.Kind == "lan" {
		m.reviewNetworkAccess(d)
		return
	}
	if m.Panel.Kind == "auth" {
		m.proxyAuthReview(d)
		return
	}
	p := m.Panel
	old, next := accessValues(p.Plan.Current), accessValues(p.Plan.Proposed)
	fields := p.visibleProxyFields()
	if p.Kind == "control" {
		fields = ControllerFields
	}
	renderValue := func(id, v string) string {
		if id == "ports.private" || id == ControlEnabledID {
			if v == "true" {
				return m.Locale.T("dashboard.control.on")
			}
			return m.Locale.T("dashboard.control.off")
		}
		if v == "" {
			if p.Kind == "proxy" || id == "ports.address" || id == "ports.https" {
				return m.Locale.T("access.disabled")
			}
			return m.Locale.T("access.unset")
		}
		return strings.ReplaceAll(v, "\n", ", ")
	}
	for _, id := range fields {
		if id == "ports.secret" {
			if p.Plan.SecretChanged {
				d.ReviewRow(m.Locale.T("access.secret"), m.Locale.T("access.secretChange"))
			}
			continue
		}
		if old[id] != next[id] {
			d.ReviewRow(m.Locale.T(AccessKey(id)), renderValue(id, old[id])+" → "+renderValue(id, next[id]))
		}
	}
}

func (m Editor) ReviewLANExposure(d *modal.Document) {
	s := m.Panel.Plan.Proposed
	d.Pair(m.Locale.T("access.lanListenAddress"), m.Locale.T("access.lanInterfaces", s.ConfiguredBindAddress()))
	d.Pair(m.Locale.T("access.lanSources"), m.Locale.T("access.lanAllSources"))
	d.Line("  0.0.0.0/0, ::/0")
	auth := "access.lanNoAccounts"
	if s.ProxyUserCount > 0 {
		auth = "access.lanAuthBypassed"
	}
	d.Pair(m.Locale.T("access.lanAuth"), m.Locale.T(auth))
}

func (p *Model) setControlEnabled(enabled bool) {
	p.Access.ControlEnabled = enabled
	if enabled && strings.TrimSpace(p.Field("ports.address").Value()) == "" && strings.TrimSpace(p.Field("ports.https").Value()) == "" {
		p.Field("ports.address").SetValue("127.0.0.1:9090")
	}
}

// LoadAccess installs only the data for the active editor. A toggle requested
// from the overview is applied after the saved values have been loaded.
func (m Editor) LoadAccess(generation, secret string, addresses []app.BindAddressOption) {
	p := m.Panel
	m.InitAccess()
	switch p.Kind {
	case "control":
		p.Access.Generation, p.Access.SavedSecret = generation, secret
		p.Access.Inputs["ports.secret"].SetValue(secret)
		if p.PendingControlToggle != nil {
			p.setControlEnabled(*p.PendingControlToggle)
			p.PendingControlToggle = nil
			p.Focus = ControlEnabledID
		}
	case "lan":
		m.initBindMenu(addresses)
		if p.PendingLANToggle != nil {
			p.Access.AllowLAN = *p.PendingLANToggle
			p.PendingLANToggle = nil
			p.Focus = AllowLANID
		}
	}
}
