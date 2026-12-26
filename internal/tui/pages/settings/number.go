package settings

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type NumberEditor struct {
	ID      string
	Input   textinput.Model
	Invalid bool
	Retry   *NumberChange
}

func NumberSetting(id string, s mihomo.GeneralSettings) (key, value string, enabled bool) {
	if id == "settings.geoUpdateInterval" {
		return "geo-update-interval", s.GeoUpdateInterval, s.GeoAutoUpdate == "on"
	}
	return "", "", false
}

func (e *NumberEditor) row(label string, width int, surface string, dim bool) layout.Block {
	fieldWidth := min(15, width)
	field := widget.Input(e.Input, widget.InputOptions{ID: e.ID, Width: fieldWidth, Surface: surface, Compact: true, Focused: true, Invalid: e.Invalid})
	var b layout.Block
	lines := strings.Split(layout.Wrap(label, width), "\n")
	for _, line := range lines {
		b.Lines = append(b.Lines, theme.Render(line, theme.Foreground, surface, dim))
	}
	last := len(b.Lines) - 1
	gap := width - fieldWidth - ansi.StringWidth(b.Lines[last])
	if gap < 1 {
		b.Blank()
		last++
		gap = width - fieldWidth
	}
	b.Lines[last] += theme.Render(strings.Repeat(" ", gap), theme.Foreground, surface, dim) + field.Lines[0]
	for _, hit := range field.Targets {
		hit.X += width - fieldWidth
		hit.Y += last
		b.Targets = append(b.Targets, hit)
	}
	return b
}

func (e *NumberEditor) Open(id, value string) tea.Cmd {
	// A failed save may outlive this page or the last good snapshot.
	// Never offer a draft over a newer value read from the service.
	if retry := e.Retry; retry != nil && retry.ID == id && retry.Previous == value {
		value = retry.Draft
	}
	input := textinput.New()
	input.Prompt = ""
	input.SetValue(value)
	input.CursorEnd()
	*e = NumberEditor{ID: id, Input: input}
	return e.Input.Focus()
}

type NumberChange struct {
	ID, Key, Previous, Value, Draft string
	Step                            int
}

func (e *NumberEditor) Update(msg tea.Msg, current mihomo.GeneralSettings, installed bool) (NumberChange, tea.Cmd) {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		if key.String() == "esc" {
			*e = NumberEditor{}
			return NumberChange{}, nil
		}
		if step, submit := widget.InputExit(key); submit {
			if key.IsRepeat {
				return NumberChange{}, nil
			}
			key, previous, enabled := NumberSetting(e.ID, current)
			draft := e.Input.Value()
			if !enabled || !installed {
				*e = NumberEditor{}
				return NumberChange{}, nil
			}
			next, err := current.With(key, strings.TrimSpace(draft))
			if err != nil {
				e.Invalid = true
				return NumberChange{}, nil
			}
			_, value, _ := NumberSetting(e.ID, next)
			change := NumberChange{ID: e.ID, Key: key, Previous: previous, Value: value, Draft: draft, Step: step}
			*e = NumberEditor{}
			return change, nil
		}
	}
	var cmd tea.Cmd
	before := e.Input.Value()
	e.Input, cmd = e.Input.Update(msg)
	if e.Input.Value() != before {
		e.Invalid = false
	}
	return NumberChange{}, cmd
}
