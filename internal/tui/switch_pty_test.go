package tui

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// The fixture backend returns an observation after a delay. A failed operation
// returns the unchanged observation, and an external refresh supersedes it.
type switchObservation struct {
	index, generation int
	on, failed        bool
}

type switchFixture struct {
	controls         [2]widget.Switch
	generation       [2]int
	calls            [2]int
	focus, stale     int
	failures         int
	failNext         bool
	width, height    int
	profile          colorprofile.Profile
	pending, unknown string
	status           widget.StatusControl
}

func newSwitchFixture(english bool) switchFixture {
	m := switchFixture{width: 80, height: 24, profile: colorprofile.TrueColor, pending: "切换中…", unknown: "状态未知"}
	m.controls[1].On = true
	m.status = widget.StatusControl{OnLabel: "运行中", OffLabel: "已停止"}
	if english {
		m.status.OnLabel, m.status.OffLabel = "Running", "Stopped"
		m.pending, m.unknown = "Switching…", "Unknown"
	}
	return m
}

func (m switchFixture) Init() tea.Cmd { return nil }

func (m *switchFixture) request(index int, desired bool) tea.Cmd {
	control := &m.controls[index]
	m.focus = index
	m.calls[index]++
	m.generation[index]++
	result := switchObservation{index, m.generation[index], desired, m.failNext}
	if m.failNext {
		result.on = control.On
	}
	m.failNext = false
	control.Pending = true
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return result })
}

func (m switchFixture) face(index int) string {
	opts := widget.SwitchOptions{Surface: theme.Panel, Focused: index == m.focus, Plain: m.profile == colorprofile.ASCII}
	if index == 0 {
		return m.controls[index].View(opts)
	}
	m.status.Toggle = m.controls[index]
	if m.status.Toggle.Pending {
		m.status.Message = m.pending
	} else if m.status.Toggle.Disabled {
		m.status.Message = m.unknown
	}
	label, ink := m.status.StatusFace()
	return widget.Button(label, widget.ButtonOptions{Kind: widget.ButtonText, Surface: opts.Surface, TextColor: ink,
		Focused: opts.Focused, Disabled: !m.status.Toggle.Enabled(), Plain: opts.Plain})
}

const switchFixtureFirstRow = 2

func (m switchFixture) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.ColorProfileMsg:
		m.profile = theme.Profile(os.Environ(), msg.Profile)
	case switchObservation:
		if msg.generation != m.generation[msg.index] {
			m.stale++
			break
		}
		control := &m.controls[msg.index]
		control.On, control.Pending = msg.on, false
		if msg.failed {
			m.failures++
		}
	case tea.KeyPressMsg:
		control := &m.controls[m.focus]
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "tab":
			m.focus = (m.focus + 1) % len(m.controls)
		case "f":
			m.failNext = true
		case "r", "?":
			m.generation[m.focus]++
			control.On, control.Pending = false, false
			control.Disabled = msg.String() == "?"
		default:
			if on, ok := control.KeyIntent(msg, true); ok {
				cmd := m.request(m.focus, on)
				return m, cmd
			}
		}
	case tea.MouseClickMsg:
		index := msg.Y - switchFixtureFirstRow
		if msg.Button == tea.MouseLeft && index >= 0 && index < len(m.controls) && msg.X >= m.width-ansi.StringWidth(m.face(index)) && msg.X < m.width {
			if on, ok := m.controls[index].Intent(); ok {
				cmd := m.request(index, on)
				return m, cmd
			}
		}
	}
	return m, nil
}

func (m switchFixture) View() tea.View {
	lines := []string{"LazyClash / Switch", ""}
	for index, label := range []string{"Slider", "Status"} {
		face := m.face(index)
		lines = append(lines, layout.Pad(label, max(0, m.width-ansi.StringWidth(face)))+face)
	}
	lines = append(lines, "",
		fmt.Sprintf("focus=%d calls=%d,%d", m.focus, m.calls[0], m.calls[1]),
		fmt.Sprintf("actual=%t,%t", m.controls[0].On, m.controls[1].On),
		fmt.Sprintf("pending=%t,%t", m.controls[0].Pending, m.controls[1].Pending),
		fmt.Sprintf("stale=%d failures=%d", m.stale, m.failures))
	rows := make([]string, m.height)
	for i := range rows {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		rows[i] = theme.Render(layout.Pad(line, m.width), theme.Foreground, theme.Background, false)
	}
	view := tea.NewView(terminalTheme(strings.Join(rows, "\n"), m.profile))
	view.AltScreen, view.MouseMode = true, tea.MouseModeAllMotion
	return view
}

func TestSwitchPTYFixture(t *testing.T) {
	report := ptyReportPath(t, "SWITCH")
	m := newSwitchFixture(os.Getenv("LC_ALL") == "C")
	result, err := tea.NewProgram(m, tea.WithoutSignalHandler()).Run()
	testutil.NoError(t, err)
	final := result.(switchFixture)
	writePTYReport(t, report, map[string]any{"calls": final.calls, "stale": final.stale, "failures": final.failures})
}
