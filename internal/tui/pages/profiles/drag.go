package profiles

import (
	"image"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	DragPrefix = "profile.drag."
	GripPrefix = "profile.Grip."
	DropPrefix = "profile.drop."
)

type Drag struct {
	Order         []string
	From, To      int
	Press         image.Point
	Grip, Moved   bool
	SourceFocused bool
}

func (d Drag) Active() bool { return len(d.Order) > 0 }

func DropIndex(id string, count int) int {
	if _, index, ok := CardAction(id); ok && index < count {
		return index
	}
	for _, prefix := range []string{DragPrefix, GripPrefix, DropPrefix} {
		if index, ok := ActionIndex(id, prefix, count); ok {
			return index
		}
	}
	return -1
}

func (m View) paintProfileDropArrow(out *layout.Block, l Grid, start int) {
	d := m.Drag
	if !d.Active() || d.To < 0 || d.From == d.To {
		return
	}
	direction := widget.GridDragDirection(d.From, d.To, l.Columns)
	card := l.Card(d.To)
	card.Y -= start
	if direction == "→" || direction == "←" {
		card.Y = card.Anchor().Y
	}
	visible := layout.Block{Lines: out.Lines}
	widget.PaintGridDropArrowIcons(&visible, l.width, card, DropPrefix+strconv.Itoa(d.To), direction, theme.Background, false, m.Icons)
	for _, target := range visible.Targets {
		target.Y += start
		out.Targets = append(out.Targets, target)
	}
}

func (m View) DragHelp() string {
	d := m.Drag
	if !m.DragAvailable || !d.Active() || !d.Moved {
		return ""
	}
	if d.To < 0 || d.From == d.To {
		return m.Locale.T("profiles.dragging")
	}
	key := "profiles.drop_before"
	if d.To > d.From {
		key = "profiles.drop_after"
	}
	return m.Locale.T(key, profileview.Name(&m.Snapshot, d.Order[d.To], m.Locale))
}

func ActionIndex(id, prefix string, size int) (int, bool) {
	if !strings.HasPrefix(id, prefix) {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(id, prefix))
	return n, err == nil && n >= 0 && n < size
}
