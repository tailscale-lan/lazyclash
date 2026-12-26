package widget

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestButtonFocusAndColorFallbackPreserveGeometry(t *testing.T) {
	for _, label := range []string{"Apply", "应用配置", "⋯", "↻"} {
		for _, kind := range []ButtonKind{ButtonSecondary, ButtonModalSecondary, ButtonPrimary, ButtonText, ButtonIcon, ButtonInlineIcon, ButtonDanger, ButtonDangerConfirm} {
			for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII} {
				t.Run(fmt.Sprintf("%s/%d/%s", label, kind, profile), func(t *testing.T) {
					o := ButtonOptions{Kind: kind, Surface: theme.Panel, Plain: profile <= colorprofile.ANSI}
					idle := Button(label, o)
					for _, state := range []string{"focus", "hover", "disabled", "working"} {
						o.Focused, o.Disabled, o.Busy = state == "focus", state == "disabled", state == "working"
						o.Hovered = state == "hover" || o.Disabled || o.Busy
						value := Button(label, o)
						if ansi.StringWidth(value) != ansi.StringWidth(idle) {
							t.Fatalf("%s moved adjacent controls", state)
						}
						prefix, _, _ := strings.Cut(ansi.Strip(value), label)
						idlePrefix, _, _ := strings.Cut(ansi.Strip(idle), label)
						if ansi.StringWidth(prefix) != ansi.StringWidth(idlePrefix) {
							t.Fatalf("%s moved the button label", state)
						}
						plain := ansi.Strip(theme.Adapt(value, profile, false))
						marker := " ›"
						if kind == ButtonInlineIcon {
							marker = "›"
						}
						if state == "focus" && !strings.HasPrefix(plain, marker) {
							t.Fatal("focus marker does not own its fixed gutter")
						}
						if o.Plain {
							icon := kind == ButtonIcon || kind == ButtonInlineIcon
							wantBoundary := !o.Disabled && !o.Busy && kind != ButtonText && (!icon || state == "hover")
							boundary := "[" + label + "]"
							if kind == ButtonDangerConfirm && state == "hover" {
								boundary = ">" + label + "<"
							}
							if strings.Contains(plain, boundary) != wantBoundary {
								t.Fatalf("unexpected low-color button boundary: %q", plain)
							}
						}
					}
				})
			}
		}
	}
}

func TestButtonRolesAndSurfacesRemainSeparate(t *testing.T) {
	for _, sample := range []struct {
		name, label, foreground, background string
		options                             ButtonOptions
	}{
		{"page", "Edit", theme.Foreground, theme.ButtonSecondaryBackground, ButtonOptions{}},
		{"card", "Edit", theme.Foreground, theme.ButtonSecondaryBackground, ButtonOptions{Surface: theme.Panel}},
		{"raised surface", "Edit", theme.Foreground, theme.ButtonSecondaryBackground, ButtonOptions{Surface: theme.Raised}},
		{"primary", "Apply", theme.PrimaryButtonForeground, theme.PrimaryButtonBackground, ButtonOptions{Kind: ButtonPrimary}},
		{"selected", "Rule", theme.Foreground, theme.ButtonSelectedBackground, ButtonOptions{Selected: true, Selectable: true}},
		{"danger", "Delete", theme.ButtonDangerForeground, theme.Raised, ButtonOptions{Kind: ButtonDanger}},
		{"confirmation", "Delete", theme.PrimaryButtonForeground, theme.Error, ButtonOptions{Kind: ButtonDangerConfirm}},
		{"text", "More", theme.Accent, theme.Panel, ButtonOptions{Kind: ButtonText, Surface: theme.Panel}},
		{"icon", "↻", theme.Muted, theme.Panel, ButtonOptions{Kind: ButtonIcon, Surface: theme.Panel}},
	} {
		t.Run(sample.name, func(t *testing.T) {
			label := sample.label
			if sample.options.Selectable {
				label = "Rule"
			}
			face := ansi.Cut(Button(label, sample.options), 2, 100)
			plain := ansi.Strip(face)
			if !strings.Contains(plain, sample.label) || strings.ContainsAny(plain, "[]") {
				t.Fatalf("colored button has the wrong face: %q", plain)
			}
			bold := sample.options.Kind == ButtonPrimary || sample.options.Kind == ButtonDangerConfirm || sample.options.Selected
			want := theme.Render(lipgloss.NewStyle().Bold(bold).Render(plain), sample.foreground, sample.background, false)
			if !strings.Contains(face, want) {
				t.Fatalf("button lost its role colors: got %q want %q", face, want)
			}
		})
	}
	value := Button("Rule", ButtonOptions{Selected: true, Selectable: true, Focused: true})
	if !strings.Contains(value, theme.Render(" ›", theme.Focus, theme.Background, false)) {
		t.Fatal("selected state replaced the separate orange focus marker")
	}
}

func TestSelectableButtonCentersLabelsWithoutMovingAcrossStates(t *testing.T) {
	for _, label := range []string{"Rule", "全局", "English", "简体中文"} {
		for _, plain := range []bool{false, true} {
			o := ButtonOptions{Selectable: true, Surface: theme.Panel, Width: 8, Plain: plain}
			idle := ansi.Strip(Button(label, o))
			for _, state := range []string{"selected", "focused", "hovered", "busy", "disabled"} {
				o.Selected = true
				o.Focused, o.Hovered = state == "focused", state == "hovered"
				o.Busy, o.Disabled = state == "busy", state == "disabled"
				value := Button(label, o)
				stripped := ansi.Strip(value)
				if ansi.StringWidth(stripped) != 12 || strings.Contains(stripped, "✓") {
					t.Fatalf("%s/%s changed the group's width or restored the check: %q", label, state, stripped)
				}
				faceText := ansi.Cut(stripped, 2, 12)
				before, after, _ := strings.Cut(faceText, label)
				if delta := ansi.StringWidth(after) - ansi.StringWidth(before); delta < 0 || delta > 1 {
					t.Fatalf("%s/%s has asymmetric label padding: %q", label, state, stripped)
				}
				idleBefore, _, _ := strings.Cut(idle, label)
				selectedBefore, _, _ := strings.Cut(stripped, label)
				if ansi.StringWidth(idleBefore) != ansi.StringWidth(selectedBefore) {
					t.Fatalf("%s/%s moved the label", label, state)
				}
				if plain {
					left, right := "<", ">"
					if o.Busy || o.Disabled {
						left, right = "*", " "
					}
					if !strings.HasPrefix(faceText, left) || !strings.HasSuffix(faceText, right) {
						t.Fatalf("%s/%s has incorrect monochrome selection boundaries: %q", label, state, stripped)
					}
				}
				if !plain && (o.Busy || o.Disabled) {
					face := ansi.Cut(value, 2, 12)
					want := theme.Render(lipgloss.NewStyle().Bold(true).Render(ansi.Strip(face)), theme.Foreground, theme.ButtonSelectedBackground, false)
					if !strings.Contains(face, want) {
						t.Fatalf("%s/%s cleared or dimmed the current selection", label, state)
					}
				}
			}
		}
	}
}

func TestButtonGutterKeepsFocusNextToItsOwnFace(t *testing.T) {
	first := Button("规则", ButtonOptions{Selectable: true, Surface: theme.Panel, Width: 6})
	second := Button("全局", ButtonOptions{Selectable: true, Surface: theme.Panel, Width: 6, Focused: true})
	width := ansi.StringWidth(first)
	row := ansi.Strip(first + second)
	if got := ansi.Cut(row, width, width+2); got != " ›" {
		t.Fatalf("focus needs one empty cell after the preceding face: %q", got)
	}
	if !strings.HasPrefix(second, theme.Render(" ›", theme.Focus, theme.Panel, false)) {
		t.Fatal("focus is not immediately followed by its own painted face")
	}
	if ansi.StringWidth(first) != 10 || ansi.StringWidth(second) != 10 {
		t.Fatal("selectable buttons no longer have an eight-cell face and two-cell gutter")
	}
}

func TestButtonHoverKeepsItsSemanticRole(t *testing.T) {
	for _, sample := range []struct {
		kind       ButtonKind
		selected   bool
		foreground string
		background string
	}{
		{ButtonSecondary, false, theme.Foreground, theme.ButtonSecondaryHoverBackground},
		{ButtonModalSecondary, false, theme.Foreground, theme.ModalButtonSecondaryHoverBackground},
		{ButtonSecondary, true, theme.Foreground, theme.ButtonSelectedHoverBackground},
		{ButtonPrimary, false, theme.PrimaryButtonForeground, theme.ButtonPrimaryHoverBackground},
		{ButtonText, false, theme.ButtonAccentHoverForeground, theme.Panel},
		{ButtonIcon, false, theme.Accent, theme.Panel},
		{ButtonDanger, false, theme.ButtonDangerForeground, theme.ButtonDangerHoverBackground},
		{ButtonDangerConfirm, false, theme.PrimaryButtonForeground, theme.ButtonDangerForeground},
	} {
		o := ButtonOptions{Kind: sample.kind, Hovered: true, Selected: sample.selected, Selectable: sample.selected, Surface: theme.Panel}
		face := ansi.Cut(Button("Action", o), 2, 100)
		bold := sample.kind == ButtonPrimary || sample.kind == ButtonDangerConfirm || sample.selected
		want := theme.Render(lipgloss.NewStyle().Bold(bold).Render(ansi.Strip(face)), sample.foreground, sample.background, false)
		if !strings.Contains(face, want) {
			t.Fatalf("kind %d selected=%t lost its hover role", sample.kind, sample.selected)
		}
	}
}

func TestIconHoverIgnoresUnavailableActions(t *testing.T) {
	for _, kind := range []ButtonKind{ButtonIcon, ButtonInlineIcon} {
		for _, state := range []ButtonOptions{{Disabled: true}, {Busy: true}, {Dim: true}} {
			state.Kind, state.Surface = kind, theme.Panel
			for _, icon := range []string{IconRefresh, NerdIcons.Glyph(IconRefresh)} {
				state.Hovered = false
				idle := Button(icon, state)
				state.Hovered = true
				if Button(icon, state) != idle {
					t.Errorf("inactive icon reacted to hover: %+v", state)
				}
			}
		}
	}
}

func TestIconHoverPreservesSurfaceAndFocus(t *testing.T) {
	for _, kind := range []ButtonKind{ButtonIcon, ButtonInlineIcon} {
		for _, surface := range []string{theme.Panel, theme.ModalBackground, theme.SelectionBackground, theme.ProxyNodeSelectedBackground} {
			for _, color := range []string{theme.Accent, theme.Error} {
				o := ButtonOptions{Kind: kind, Surface: surface, Focused: true, Width: 3, Hovered: true, IconHoverColor: color}
				hover := Button(IconRefresh, o)
				// Hover should look exactly like the same focused icon with only its ink changed.
				o.Hovered, o.TextColor = false, color
				if want := Button(IconRefresh, o); hover != want {
					t.Errorf("hover changed more than the icon color on %s (kind %d)", surface, kind)
				}
			}
		}
	}
}
