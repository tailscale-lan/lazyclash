package widget

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestButtonsAlignAsAGroupBeforeWrapping(t *testing.T) {
	for _, tc := range []struct {
		a, b          string
		narrow, wide  int
		first, second string
	}{
		{"取消", "保存", 16, 16, "   取消 ", " › 保存 "},
		{"Cancel", "Save", 18, 20, "   Cancel ", " ›  Save  "},
		{"取消", "确认并重启", 22, 22, "   取消 ", " › 确认并重启 "},
	} {
		buttons := []ButtonSpec{
			ModalFooterButton("cancel", tc.a, ButtonOptions{}),
			ModalFooterButton("save", tc.b, ButtonOptions{Kind: ButtonPrimary, Focused: true}),
		}
		original := slices.Clone(buttons)
		for w := tc.wide + 3; w >= tc.narrow-1; w-- {
			b := FooterButtons(w, buttons...)
			if len(b.Targets) != 2 || b.Targets[0].ID != "cancel" || b.Targets[1].ID != "save" {
				t.Fatalf("lost action at %d: %+v", w, b.Targets)
			}
			if w < tc.narrow {
				if len(b.Lines) != 2 || b.Targets[0].W != b.Targets[1].W {
					t.Fatalf("expected equal stacked controls at %d: %+v", w, b)
				}
				continue
			}
			if len(b.Lines) != 1 || ansi.StringWidth(b.Lines[0]) != w {
				t.Fatalf("failed to fit at %d: %+v", w, b)
			}
			line := ansi.Strip(b.Lines[0])
			if w >= tc.wide && line != strings.Repeat(" ", w-tc.wide)+tc.first+tc.second {
				t.Fatalf("width %d: %q", w, line)
			}
			if tc.a == "Cancel" && w >= 20 && b.Targets[0].W != b.Targets[1].W {
				t.Fatalf("short labels lost alignment at %d: %+v", w, b.Targets)
			}
			for i, hit := range b.Targets {
				text := ansi.Cut(line, hit.X, hit.X+hit.W)
				if !strings.Contains(text, buttons[i].Label) || !strings.HasSuffix(text, " ") {
					t.Fatalf("target %s at %d: %q", hit.ID, w, text)
				}
			}
			if w == tc.narrow && b.Targets[0].X != 0 {
				t.Fatalf("wasted space at %d", w)
			}
		}
		if !slices.Equal(buttons, original) {
			t.Fatal("sizing changed caller options on resize")
		}
	}
}

func TestButtonAlignmentLeavesFlatControlsAndFallbackAlone(t *testing.T) {
	for _, kind := range []ButtonKind{ButtonText, ButtonIcon, ButtonFlatLabel, ButtonInlineIcon, ButtonPrimary, ButtonSecondary, ButtonModalSecondary, ButtonModalAccent, ButtonDanger, ButtonDangerConfirm, ButtonSubtle} {
		for _, state := range []string{"idle", "focus", "hover", "busy", "disabled", "dim", "plain", "selectable", "left"} {
			o := ButtonOptions{Kind: kind, Surface: theme.Panel, Focused: state == "focus", Hovered: state == "hover", Busy: state == "busy", Disabled: state == "disabled", Dim: state == "dim", Plain: state == "plain", Selectable: state == "selectable", AlignLeft: state == "left"}
			b := ButtonSpec{ID: "a", Label: "OK", Options: o}
			group := FooterButtons(34, b)
			if len(group.Lines) != 1 {
				t.Fatal("expected a single button")
			}
			added := 2
			if kind == ButtonText || kind == ButtonIcon || kind == ButtonFlatLabel || kind == ButtonInlineIcon || o.Plain || o.AlignLeft || o.Selectable {
				added = 0
			}
			want := b.Width() + added
			if o.Busy || o.Disabled {
				if len(group.Targets) != 0 {
					t.Fatal("inactive button accepted input")
				}
			} else if len(group.Targets) != 1 || group.Targets[0].W != want || group.Targets[0].X != 34-want {
				t.Fatalf("kind %d %s: got %+v, want %d", kind, state, group.Targets, want)
			}
			got := ansi.Strip(group.Lines[0])
			if !strings.Contains(ansi.Cut(got, 34-want, 34), b.Label) || strings.ContainsAny(got, "\ue0b6\ue0b4") {
				t.Fatal("label left its button")
			}
		}
	}
}
