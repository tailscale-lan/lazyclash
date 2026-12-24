package network

import (
	"strings"

	"charm.land/bubbles/v2/textarea"

	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	BypassFullHeight      = 30
	BypassField           = "bypass.common"
	TerminalBypassField   = "bypass.terminal"
	SystemBypassField     = "bypass.system"
	TerminalBypassSection = "bypass.terminalSection"
	SystemBypassSection   = "bypass.systemSection"
)

func (p *Model) InitBypass(r proxy.BypassRules) {
	p.Step, p.Focus, p.BypassOriginal = "edit", BypassField, r
	p.Access.Sections = make(map[string]bool)
	area := func(list, example string) *textarea.Model {
		return widget.NewTextarea(strings.ReplaceAll(list, ",", "\n"), example, 3)
	}
	p.Access.Areas = map[string]*textarea.Model{
		BypassField:         area(r.CommonBypass, "example.org"),
		TerminalBypassField: area(r.TerminalBypass, "build.example.org"),
		SystemBypassField:   area(r.SystemBypass, "intranet.example.org"),
	}
	for _, field := range p.Access.Areas {
		if field.Err != nil {
			p.Step, p.Focus = "load-error", "ports.cancel"
		}
	}
}

// HasSpecificBypass reports entries saved before the shared rules covered them.
func (p *Model) HasSpecificBypass(section string) bool {
	if section == TerminalBypassSection {
		return p.BypassOriginal.TerminalBypass != ""
	}
	return p.BypassOriginal.SystemBypass != ""
}

// Folded fields remain part of the draft and are validated before any write.
func (p *Model) BypassValues() (proxy.BypassRules, proxy.BypassScope, error) {
	fields := p.Access.Areas
	return (proxy.BypassRules{
		CommonBypass:   fields[BypassField].Value(),
		TerminalBypass: fields[TerminalBypassField].Value(),
		SystemBypass:   fields[SystemBypassField].Value(),
	}).Normalized()
}
