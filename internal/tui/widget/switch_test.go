package widget

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestSwitchEmitsIntentWithoutChangingObservation(t *testing.T) {
	for _, on := range []bool{false, true} {
		for _, control := range []Switch{{On: on}, {On: on, Disabled: true}, {On: on, Pending: true}} {
			before := control
			desired, ok := control.Intent()
			if ok != control.Enabled() || ok && desired == on {
				t.Fatalf("unexpected pointer intent %+v: (%t, %t)", control, desired, ok)
			}
			for _, focused := range []bool{false, true} {
				for _, k := range []tea.KeyPressMsg{
					{Code: tea.KeyEnter}, {Code: tea.KeySpace, Text: " "},
					{Code: tea.KeyEnter, IsRepeat: true}, {Code: tea.KeyEnter, Mod: tea.ModCtrl},
					{Code: tea.KeySpace, Text: " ", Mod: tea.ModAlt}, {Code: tea.KeyTab},
				} {
					desired, ok := control.KeyIntent(k, focused)
					want := !control.Pending && !control.Disabled && focused && !k.IsRepeat && k.Mod == 0 && (k.Code == tea.KeyEnter || k.Code == tea.KeySpace)
					if ok != want || ok && desired == on || control != before {
						t.Fatalf("%+v key=%v focused=%t: (%t, %t)", control, k, focused, desired, ok)
					}
				}
			}
		}
	}
}

func TestSwitchCapsuleUsesObservedSideAndSurface(t *testing.T) {
	const left, right = "\ue0b6", "\ue0b4"
	for _, tc := range []struct {
		control           Switch
		text, rail, thumb string
	}{
		{Switch{}, "› " + left + right + " " + right, theme.Divider, theme.Foreground},
		{Switch{On: true}, "› " + left + " " + left + right, theme.CapsuleOnRail, theme.CapsuleThumb},
		{Switch{Disabled: true}, "  " + left + right + " " + right, theme.Divider, theme.Disabled},
		{Switch{Disabled: true, On: true}, "  " + left + " " + left + right, theme.Divider, theme.Disabled},
		{Switch{Pending: true}, "› " + left + "◌ " + right, theme.Divider, theme.Divider},
		{Switch{Pending: true, On: true}, "› " + left + " ◌" + right, theme.Divider, theme.Divider},
	} {
		for _, surface := range []string{theme.Panel, theme.SettingsRowHighlight, theme.ModalBackground} {
			opts := SwitchOptions{Capsule: true, Focused: true, Surface: surface}
			got := tc.control.View(opts)
			if ansi.Strip(got) != tc.text || ansi.StringWidth(got) != switchViewWidth || ansi.StringWidthWc(got) != switchViewWidth {
				t.Fatalf("%+v: %q, want %q in %d cells", tc.control, ansi.Strip(got), tc.text, switchViewWidth)
			}
			l, r, inner, ink := tc.thumb, tc.rail, right, tc.thumb
			if tc.control.On {
				l, r, inner = tc.rail, tc.thumb, left
			}
			if tc.control.Pending {
				inner, ink = "◌", theme.Accent
			}
			for _, span := range []string{
				theme.Render(left, l, surface, false),
				theme.Render(right, r, surface, false),
				theme.Render(inner, ink, tc.rail, false),
				theme.Render(" ", tc.rail, tc.rail, false),
			} {
				if !strings.Contains(got, span) {
					t.Fatalf("%+v on %s missing %q in %q", tc.control, surface, span, got)
				}
			}
		}
	}
}

func TestSwitchCapsuleFallbackAndWidth(t *testing.T) {
	for _, s := range []Switch{{}, {On: true}, {Disabled: true}, {Pending: true}, {On: true, Pending: true}} {
		for _, opts := range []SwitchOptions{{Plain: true}, {Plain: true, Dim: true}} {
			pixel := s.View(opts)
			opts.Capsule = true
			if s.View(opts) != pixel {
				t.Fatalf("%+v: expected pixel fallback with %+v", s, opts)
			}
		}
		for w := 1; w <= 10; w++ {
			view := s.View(SwitchOptions{Capsule: true, Width: w})
			if ansi.StringWidth(view) != w || ansi.StringWidthWc(view) != w {
				t.Fatalf("expected width %d, got %q", w, view)
			}
		}
	}
}

func capsuleAt(x int) string {
	const left, right = "\ue0b6", "\ue0b4"
	return [...]string{
		left + right + " " + right,
		left + left + right + right,
		left + " " + left + right,
	}[x]
}

const switchViewWidth = switchTrackWidth + 2

func TestSwitchPositionMovesTwoCellThumb(t *testing.T) {
	for _, capsule := range []bool{false, true} {
		opts := SwitchOptions{Focused: true, Capsule: capsule, Surface: theme.Panel}
		for x := 0; x <= SwitchTravel; x++ {
			position := float64(x) / SwitchTravel
			opts.Position = &position
			got := (Switch{}).View(opts)
			if got != (Switch{On: true}).View(opts) {
				t.Fatalf("capsule=%t position=%v depends on direction", capsule, position)
			}
			want := strings.Repeat("░", x) + "██" + strings.Repeat("░", SwitchTravel-x)
			if capsule {
				want = capsuleAt(x)
			}
			if ansi.Strip(got) != "› "+want || ansi.StringWidth(got) != switchViewWidth || ansi.StringWidthWc(got) != switchViewWidth {
				t.Fatalf("capsule=%t position=%v: got %q, want %q in %d cells", capsule, position, ansi.Strip(got), "› "+want, switchViewWidth)
			}
			if x == 0 || x == SwitchTravel {
				opts.Position = nil
				if got != (Switch{On: x == SwitchTravel}).View(opts) {
					t.Fatalf("capsule=%t position=%v: endpoint changed", capsule, position)
				}
				continue
			}
			rail, thumb := theme.SwitchColors(capsule, position)
			span := theme.Render("██", thumb, thumb, false)
			if capsule {
				span = capsuleLeft(thumb, rail) + capsuleRight(thumb, rail)
			}
			if !strings.Contains(got, span) {
				t.Fatalf("capsule=%t position=%v: missing %q in %q", capsule, position, span, got)
			}
		}
	}
}

func TestSwitchIntermediateFrames(t *testing.T) {
	for _, capsule := range []bool{true, false} {
		o := SwitchOptions{Surface: theme.Panel, Capsule: capsule}
		steps := SwitchTravel * 8 // Pixel thumb moves in eighths of a cell.
		if capsule {
			steps = 32 // The color ramp is independent of the travel distance.
		}
		var previous string
		for step := 0; step <= steps; step++ {
			position := float64(step) / float64(steps)
			o.Position = &position
			view := (Switch{}).View(o)
			if view == previous || (Switch{On: true}).View(o) != view {
				t.Fatalf("capsule=%t step=%d repeated a frame or depended on direction", capsule, step)
			}
			if ansi.StringWidth(view) != switchViewWidth || ansi.StringWidthWc(view) != switchViewWidth {
				t.Fatalf("capsule=%t step=%d changed the switch width: %q", capsule, step, ansi.Strip(view))
			}
			if capsule {
				// A blended half-circle leaves a visible trail.
				x := (SwitchTravel*step + steps/2) / steps
				if got, want := ansi.Strip(view), "  "+capsuleAt(x); got != want {
					t.Fatalf("step %d: got %q, want one round thumb %q", step, got, want)
				}
				rail, thumb := theme.SwitchColors(true, position)
				left, right := rail, rail
				if x == 0 {
					left = o.Surface
				}
				if x == SwitchTravel {
					right = o.Surface
				}
				if !strings.Contains(view, capsuleLeft(thumb, left)+capsuleRight(thumb, right)) {
					t.Fatalf("step %d: missing solid thumb in %q", step, view)
				}
			} else if step%8 != 0 {
				block := string('█' + rune(8-step%8))
				if !strings.Contains(ansi.Strip(view), block+"█"+block) {
					t.Fatalf("step %d lost the two-cell pixel thumb: %q", step, ansi.Strip(view))
				}
			}
			previous = view
		}
	}
}

func TestSwitchPositionIgnoredWhenStatic(t *testing.T) {
	position := 0.5
	for _, capsule := range []bool{false, true} {
		for _, on := range []bool{false, true} {
			for _, tc := range []struct {
				control Switch
				opts    SwitchOptions
			}{
				{Switch{On: on}, SwitchOptions{Plain: true}},
				{Switch{On: on}, SwitchOptions{Dim: true}},
				{Switch{On: on, Pending: true}, SwitchOptions{}},
				{Switch{On: on, Disabled: true}, SwitchOptions{}},
			} {
				tc.opts.Capsule = capsule
				want := tc.control.View(tc.opts)
				tc.opts.Hovered = true
				tc.opts.Position = &position
				if got := tc.control.View(tc.opts); got != want {
					t.Fatalf("%+v with %+v: expected static output", tc.control, tc.opts)
				}
			}
		}
	}
}

func TestSwitchSliderUsesObservedThumbAndTheme(t *testing.T) {
	for _, tc := range []struct {
		control                          Switch
		marker, thumb, railInk, thumbInk string
	}{
		{Switch{}, "› ", "██", theme.Divider, theme.Muted},
		{Switch{On: true}, "› ", "██", theme.ButtonSelectedBackground, theme.SwitchOnThumb},
		{Switch{Disabled: true, On: true}, "  ", "██", theme.Divider, theme.Disabled},
		{Switch{Pending: true}, "› ", "◌ ", theme.Divider, theme.Accent},
		{Switch{Pending: true, On: true}, "› ", "◌ ", theme.Divider, theme.Accent},
	} {
		for _, plain := range []bool{false, true} {
			railBG, thumbBG := tc.railInk, tc.thumbInk
			if plain {
				railBG, thumbBG = theme.Panel, theme.Panel
			}
			if tc.control.Pending {
				thumbBG = theme.Panel
			}
			rail := theme.Render(strings.Repeat("░", switchTrackWidth-2), tc.railInk, railBG, false)
			thumb := theme.Render(tc.thumb, tc.thumbInk, thumbBG, false)
			track := thumb + rail
			if tc.control.On {
				track = rail + thumb
			}
			got := tc.control.View(SwitchOptions{Surface: theme.Panel, Focused: true, Plain: plain})
			if want := theme.Render(tc.marker, theme.Focus, theme.Panel, false) + track; got != want || ansi.StringWidth(got) != switchViewWidth {
				t.Fatalf("slider %+v plain=%t: %q, want %q", tc.control, plain, got, want)
			}
		}
	}
}
