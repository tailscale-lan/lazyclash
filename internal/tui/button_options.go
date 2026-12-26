package tui

import "github.com/nelvko/lazyclash/internal/tui/widget"

func (m *Model) controlShape() widget.Shape {
	return widget.ShapeFor(m.switchGlyphs.capsule() && !m.lowColor())
}

func (o dashboardOptions) controlShape() widget.Shape {
	return widget.ShapeFor(o.CapsuleSwitches && !o.PlainButtons)
}

func (o dashboardOptions) secondaryButton(id, surface string) widget.ButtonOptions {
	return widget.ButtonOptions{Kind: widget.ButtonSecondary, Surface: surface, Focused: o.pointerFocus.Keyboard(o.Focus) == id, Hovered: o.Hover == id, Plain: o.PlainButtons, Dim: o.Dim}
}

func (m *Model) modalButton(id, label string, kind widget.ButtonKind, focusID string) widget.ButtonSpec {
	return widget.ModalFooterButton(id, label, widget.ButtonOptions{Kind: kind,
		Focused: m.dialogPointer.Keyboard(focusID) == id, Hovered: m.hover == id, Plain: m.lowColor()})
}

// dialogAction uses the current dialog focus. An unavailable action may
// reserve its label without exposing a mouse or keyboard target.
func (m *Model) dialogAction(id, label string, kind widget.ButtonKind) widget.ButtonSpec {
	enabled := id != ""
	return widget.ModalFooterButton(id, label, widget.ButtonOptions{
		Kind: kind, Focused: enabled && m.dialogPointer.Keyboard(m.focus) == id,
		Hovered: enabled && m.hover == id, Plain: enabled && m.lowColor(),
		Disabled: !enabled || m.busy || m.quitting,
	})
}
