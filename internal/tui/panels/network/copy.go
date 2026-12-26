package network

import (
	"strconv"
	"strings"
)

func (p *Model) CopyCredentialField(action string) string {
	if p.Kind == "control" && action == "ports.copyControlSecret" {
		return "ports.secret"
	}
	if p.Kind == "auth" {
		if control, i := p.Access.Auth.target(action); control == "copy" {
			return AuthRowID("password", i)
		}
	}
	return ""
}

func (p *Model) CanCopyAccessValue(action string) bool {
	if !p.Open || p.Step != "edit" {
		return false
	}
	if field := p.CopyCredentialField(action); field != "" {
		return p.CredentialCopyValue(field) != ""
	}
	if p.Kind != "control" || p.Access.Inputs == nil || !p.Current.ExternalControlEnabled() || !p.Access.ControlEnabled {
		return false
	}
	switch action {
	case "ports.copyHTTPControl":
		return p.Field("ports.address").Value() == p.Current.HTTPControllerAddress() && p.Current.ControllerPort != 0
	case "ports.copyHTTPSControl":
		return p.Access.Sections["ports.tlsSection"] && p.Current.HTTPSAddress != "" && p.Field("ports.https").Value() == p.Current.HTTPSAddress
	default:
		return false
	}
}

func (p *Model) CredentialCopyValue(field string) string {
	if input := p.Field(field); input != nil {
		return input.Value()
	}
	if field == "ports.secret" {
		return p.Access.SavedSecret
	}
	return ""
}

func CopyHint(id string) string {
	switch id {
	case "ports.copyControlSecret":
		return "access.copySecret"
	case "ports.copyHTTPControl":
		return "access.copyHTTPControl"
	case "ports.copyHTTPSControl":
		return "access.copyHTTPSControl"
	case "terminal.copyApply":
		return "network.manualConfig.apply"
	case "terminal.copyRestore":
		return "network.manualConfig.restore"
	case "terminal.copyCredentialHTTP", "terminal.copyCredentialSOCKS", "terminal.copyHTTP", "terminal.copySOCKS":
		return "network.manualConfig." + strings.TrimPrefix(id, "terminal.")
	case "terminal.copyActivation":
		return "terminal.activationCopy"
	}
	if strings.HasPrefix(id, "ports.auth.copy.") {
		return "access.copyPassword"
	}
	return ""
}

// Reject late clipboard results when navigation, the owner, or its port changed.
type CopyTarget struct {
	Action, Page, Dialog, Generation, Shell string
	Port                                    int
}

const CopyAccountPrefix = "ports.copyUser."

func CopyAccountID(index int) string { return CopyAccountPrefix + strconv.Itoa(index) }
