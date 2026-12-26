package notice

import (
	"slices"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

const (
	MinWidth = 26
	MaxWidth = 52
)

type Overlay struct {
	Content string
	Bounds  layout.Region
	Targets []layout.Region
	Covered []string
	ItemID  uint64
	compact bool
	area    layout.Region
	IDs     []uint64
}

// Use the same occlusion decision for keyboard activation and pointer hits.
// The user can read the covering notice before choosing to dismiss it.
func Covering(cards []Overlay, id string) string {
	for _, card := range cards {
		if !slices.Contains(card.Covered, id) {
			continue
		}
		for _, target := range card.Targets {
			if strings.HasPrefix(target.ID, "notification.close.") {
				return target.ID
			}
		}
	}
	return ""
}

func (card *Overlay) position(x, y int) {
	card.Bounds.X, card.Bounds.Y = x, y
	for i := range card.Targets {
		card.Targets[i].X += x
		card.Targets[i].Y += y
	}
}

// Ordered lists the cards to draw now: errors first, then the
// newest entries. Quiet records and progress still inside its delay are
// skipped. modeFeedback marks a route change on the proxies page.
func Ordered(o View) (items []Item, hasError, modeFeedback bool) {
	now := o.Now
	if now.IsZero() {
		now = time.Now()
	}
	items = make([]Item, 0, len(o.Notifications))
	for _, errorsFirst := range []bool{true, false} {
		for _, item := range slices.Backward(o.Notifications) {
			if item.Silent || now.Before(item.ShowAfter) || (item.Kind == "error") != errorsFirst {
				continue
			}
			items = append(items, item)
			hasError = hasError || item.Kind == "error"
			if o.Page == "proxies" && item.Page == "proxies" && strings.HasPrefix(item.Key, "mode.") {
				modeFeedback = true
			}
		}
	}
	return items, hasError, modeFeedback
}

// Keep the card under the pointer or keyboard focus in its previous slot.
func Anchored(o View, right int, inputs, protected []layout.Region) []Overlay {
	held := o.Held
	if held == nil || held.area.X+held.area.W != right ||
		slices.ContainsFunc(inputs, func(r layout.Region) bool { return layout.Overlap(held.Bounds, r) }) {
		return nil
	}
	index := slices.IndexFunc(o.Notifications, func(item Item) bool { return item.ID == held.ItemID })
	if index < 0 {
		return nil
	}
	card := Card(o.Notifications[index], o, held.Bounds.W, held.Bounds.H, held.compact)
	card.position(right-card.Bounds.W, held.Bounds.Y)
	if card.Bounds != held.Bounds {
		return nil
	}
	card.area = held.area
	cards := []Overlay{card}
	o.Notifications = slices.Delete(slices.Clone(o.Notifications), index, index+1)
	for _, span := range [][2]int{{held.area.Y, card.Bounds.Y - 1}, {card.Bounds.Y + card.Bounds.H + 1, held.area.Y + held.area.H}} {
		slot := held.area
		slot.Y, slot.H = span[0], span[1]-span[0]
		more := Place(o, slot, held.compact, protected)
		for i := range more {
			more[i].area = held.area
		}
		cards = append(cards, more...)
		o.Notifications = o.Notifications[len(more):]
	}
	slices.SortFunc(cards, func(a, b Overlay) int { return a.Bounds.Y - b.Bounds.Y })
	return cards
}

// Apply the outer margin after choosing the location. A padded card may extend
// one row beyond its original area when its actual width clears nearby controls.
func Inset(o View, area layout.Region, compact bool, cards []Overlay, protected []layout.Region) []Overlay {
	if area.Y != 0 || len(cards) == 0 || cards[0].Bounds.Y != 0 {
		return cards
	}
	for _, card := range cards {
		bounds := card.Bounds
		bounds.Y++
		if bounds.Y+bounds.H > o.Bottom || slices.ContainsFunc(protected, func(r layout.Region) bool { return layout.Overlap(bounds, r) }) {
			// Reflow inside the original area. Use the top row for content
			// if taking it away would fold a previously readable notice.
			if area.H > 1 {
				area.Y++
				area.H--
				inset := Place(o, area, compact, protected)
				if len(inset) >= len(cards) && completeCount(inset) >= completeCount(cards) {
					return inset
				}
			}
			return cards
		}
	}
	for i := range cards {
		cards[i].area.Y++
		cards[i].Bounds.Y++
		for j := range cards[i].Targets {
			cards[i].Targets[j].Y++
		}
	}
	return cards
}

func completeCount(cards []Overlay) int {
	count := 0
	for _, card := range cards {
		count += len(card.IDs)
	}
	return count
}

func Place(o View, area layout.Region, compact bool, inputTargets []layout.Region) []Overlay {
	if area.W < 9 {
		return nil
	}
	var cards []Overlay
	y := area.Y
	bottom := y + area.H
	for _, item := range o.Notifications {
		if y >= bottom {
			break
		}
		card := Card(item, o, area.W, bottom-y, compact)
		card.position(area.X+area.W-card.Bounds.W, y)
		if card.Bounds.Y+card.Bounds.H > bottom || slices.ContainsFunc(inputTargets, func(r layout.Region) bool { return layout.Overlap(card.Bounds, r) }) {
			break
		}
		card.area = area
		cards = append(cards, card)
		y += card.Bounds.H + 1
	}
	return cards
}
