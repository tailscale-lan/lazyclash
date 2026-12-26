package widget

import "slices"

// PointerFocus remembers the control activated by a click in one input layer.
// Only its keyboard decoration is hidden. Keep the logical focus for traversal,
// tooltips, editing, and activation, including when a dialog returns.
type PointerFocus string

func (p PointerFocus) Keyboard(focus string) string {
	if string(p) == focus {
		return ""
	}
	return focus
}

// NextFocus follows the caller's ordered list of enabled controls. A missing
// focus enters at the first or last stop, just like entering a new group.
func NextFocus(order []string, current string, reverse bool) string {
	next := NextFocusIndex(slices.Index(order, current), len(order), reverse)
	if next < 0 {
		return ""
	}
	return order[next]
}

// NextFocusIndex is the same traversal for controls that carry more than an
// ID, such as hit regions. An empty group has no next index.
func NextFocusIndex(index, count int, reverse bool) int {
	if count <= 0 {
		return -1
	}
	if reverse {
		if index <= 0 || index >= count {
			return count - 1
		}
		return index - 1
	}
	if index < 0 || index >= count-1 {
		return 0
	}
	return index + 1
}
