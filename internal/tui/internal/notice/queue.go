// Package notice owns feedback items, display timers and interactive cards.
package notice

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// Item is one entry in the queue.
type Item struct {
	ID, Operation                        uint64
	Key, Page, Context, Message, Details string
	Kind                                 string
	// scope ties a notification to one dialog instance, for example a
	// customization preview. It is shown only above that dialog and is
	// discarded when the dialog closes or moves on.
	Scope             string
	Critical          bool
	Silent            bool
	StandaloneFailure bool
	GroupTestIssues   bool
	ShowAfter         time.Time
	Generation        uint64
	Remaining         time.Duration
	Started           time.Time
}

const SuccessDuration = 3 * time.Second

type Expired struct{ ID, Generation uint64 }

type Queue struct {
	Items              []Item
	NextID, generation uint64
	Overlays           []Overlay
	Panel              Panel
}

// Pointer input must reconcile an open panel, toast visibility and notification timers.
func (n *Queue) NeedsMouseUpdate() bool {
	return n.Panel.Open || slices.ContainsFunc(n.Items, func(item Item) bool {
		return !item.Silent || item.Remaining > 0
	})
}

func (n *Queue) Index(operation uint64, key string) int {
	for i, item := range n.Items {
		if operation != 0 && item.Operation == operation {
			return i
		}
		if key != "" && item.Key == key && (item.Kind == "error" || item.Kind == "warning") {
			return i
		}
	}
	return -1
}

// Foreground tasks and independent preference saves share identities, retry
// replacement and expiry. Publishing a background warning never changes the job.
func (n *Queue) Publish(item Item, index int) {
	n.generation++
	item.Generation = n.generation
	if index < 0 {
		n.NextID++
		item.ID = n.NextID
		n.Items = append(n.Items, item)
	} else {
		item.ID = n.Items[index].ID
		// A new operation brings the replacement to the latest position.
		if n.Items[index].Operation != item.Operation || item.Kind == "error" && n.Items[index].Kind != "error" {
			n.Items = append(append(n.Items[:index:index], n.Items[index+1:]...), item)
		} else {
			n.Items[index] = item
		}
	}
}

func (n *Queue) Covers(x, y int) bool {
	point := layout.Region{X: x, Y: y, W: 1, H: 1}
	for _, card := range n.Overlays {
		if layout.Overlap(point, card.Bounds) {
			return true
		}
	}
	return false
}

func (n *Queue) CardAt(x, y int) *Overlay {
	point := layout.Region{X: x, Y: y, W: 1, H: 1}
	for i := range n.Overlays {
		if layout.Overlap(point, n.Overlays[i].Bounds) {
			return &n.Overlays[i]
		}
	}
	return nil
}

// targets lists the controls of the visible cards.
func (n *Queue) Targets() []layout.Region {
	var targets []layout.Region
	for _, card := range n.Overlays {
		targets = append(targets, card.Targets...)
	}
	return targets
}

// Remove retains other entries and invalidates the previous timer generation.
func (n *Queue) Remove(id uint64) (Item, bool) {
	n.generation++
	for i, item := range n.Items {
		if item.ID == id {
			n.Items = append(n.Items[:i:i], n.Items[i+1:]...)
			return item, true
		}
	}
	return Item{}, false
}

// Visible cards and quiet records consume their display time. Overflow and
// the notification panel, menus and the navigation drawer pause the timer
// and retain the remaining display time. Dialogs never pause it: the
// notification layer is drawn above them.
func (n *Queue) SyncTimers(now time.Time, held *Overlay, obscured bool) tea.Cmd {
	if len(n.Items) == 0 {
		return nil
	}
	visible := map[uint64]bool{}
	for _, overlay := range n.Overlays {
		for _, id := range overlay.IDs {
			visible[id] = true
		}
	}
	if held != nil {
		delete(visible, held.ItemID)
	}
	var commands []tea.Cmd
	for i := range n.Items {
		item := &n.Items[i]
		if item.Remaining <= 0 {
			continue
		}
		running := visible[item.ID] || item.Silent && !obscured
		if !running && !item.Started.IsZero() {
			item.Remaining = max(time.Nanosecond, item.Remaining-now.Sub(item.Started))
			item.Started = time.Time{}
			n.generation++
			item.Generation = n.generation
		}
		if running && item.Started.IsZero() {
			item.Started = now
			n.generation++
			item.Generation = n.generation
			id, generation := item.ID, item.Generation
			commands = append(commands, tea.Tick(item.Remaining, func(time.Time) tea.Msg {
				return Expired{ID: id, Generation: generation}
			}))
		}
	}
	return tea.Batch(commands...)
}

func (n *Queue) Expired(msg Expired) bool {
	return slices.ContainsFunc(n.Items, func(item Item) bool {
		return item.ID == msg.ID && item.Generation == msg.Generation && !item.Started.IsZero()
	})
}
