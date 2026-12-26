// Package downloads manages the proposed route and its independent release probes.
package downloads

import (
	"charm.land/bubbles/v2/textinput"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type Model struct {
	Open                                      bool
	ReturnFocus, ReturnProblem, ReturnFailure string
	ResumeVersionCheck                        bool
	Saved, Draft                              download.Config
	FirstInstallMirror                        string
	EditingSettings                           bool
	Prefix, Proxy                             textinput.Model
	PreviewURL                                bool
	Checks
}

func New() Model {
	return Model{
		Saved:  download.Config{Method: download.MethodDirect},
		Prefix: widget.NewTextInput(""),
		Proxy:  widget.NewTextInput("socks5://127.0.0.1:1080"),
	}
}

// Base is the route used by the current form before any edits. The settings
// dialog must show the persistent choice even during an inline installation.
func (m *Model) Base() download.Config {
	if m.Open && m.EditingSettings {
		return m.Saved.Normalized()
	}
	return m.Saved.ForInstall(m.FirstInstallMirror)
}

func (m *Model) Reset() {
	m.Draft = m.Base()
	m.Prefix.SetValue(m.Draft.Prefix)
	m.Proxy.SetValue(m.Draft.ProxyURL)
}

func (m *Model) FinishFirstInstall() {
	if m.FirstInstallMirror == "" {
		return
	}
	m.FirstInstallMirror = ""
	if !m.Open {
		m.Reset()
	}
}

func (m *Model) Field(id string) *textinput.Model {
	switch {
	case id == "prefix" && m.Draft.Method == download.MethodAccelerated:
		return &m.Prefix
	case id == "proxy-url" && m.Draft.Method == download.MethodProxy:
		return &m.Proxy
	}
	return nil
}

func (m *Model) Route() download.Config {
	if m.Draft.Method == "" {
		return m.Base()
	}
	return m.Saved.WithRoute(m.Draft)
}

func (m *Model) Changed() bool { return m.Route() != m.Base() }

func (m *Model) Methods() []string {
	methods := []string{download.MethodDirect, download.MethodAccelerated, download.MethodProxy}
	status, err := download.EnvironmentStatus()
	if status != "missing" || err != nil || m.Saved.Method == download.MethodEnvironment || m.Draft.Method == download.MethodEnvironment {
		methods = append(methods, download.MethodEnvironment)
	}
	return methods
}

func (m *Model) Select(method string) bool {
	if method == m.Draft.Method {
		return false
	}
	m.Draft = m.Draft.WithMethod(method)
	if method == download.MethodAccelerated {
		m.Prefix.SetValue(m.Draft.Prefix)
	}
	m.PreviewURL = false
	return true
}

func (m *Model) ClearChecks() {
	m.Checks = Checks{Version: Check{Status: NotTested}, File: Check{Status: NotTested}}
	m.Prefix.Err, m.Proxy.Err = nil, nil
}
