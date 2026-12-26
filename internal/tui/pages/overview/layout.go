package overview

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// cardBlock carries section locations and vertical padding anchors for the two card layouts.
type cardBlock struct {
	layout.Block
	cards               []layout.Region
	footerY, emptyBodyY int
}

func (b *cardBlock) appendCards(block cardBlock) {
	offset := len(b.Lines)
	b.Append(block.Block)
	for _, card := range block.cards {
		card.Y += offset
		b.cards = append(b.cards, card)
	}
}

const (
	overviewPairedWidth   = 90
	overviewSummaryHeight = 9
	// Three pairs and the two gutters between them must fit in the viewport.
	overviewSummaryRows = 3*overviewSummaryHeight + 2
)

func (o View) pairedHeight(id string) int {
	if o.ViewportHeight < overviewSummaryRows && (id == "dashboard.control.core" || id == "dashboard.profile.title") {
		return 7
	}
	return overviewSummaryHeight
}

var cards = [...]struct {
	id     string
	render func(View, int) cardBlock
}{
	{"dashboard.control.core", overviewCoreCard},
	{"dashboard.profile.title", overviewProfileCard},
	{"dashboard.overview.network", overviewNetworkCard},
	{"dashboard.control.routingMode", overviewModeCard},
	{"dashboard.website.title", overviewWebsiteCard},
	{"dashboard.overview.ipInfo", overviewIPCard},
	{"dashboard.traffic.title", overviewTrafficCard},
}

// Keep card identities independent of their position and translated contents.
func (o View) Page(width int) PageLayout {
	if o.Initial.Title != "" {
		return PageLayout{Block: o.emptyState(width, o.ViewportHeight, o.Initial)}
	}
	if !o.StateUnavailable && !o.Snapshot.Installed {
		card := overviewNamedCard("dashboard.control.core", overviewCoreCard(o, width), width)
		return PageLayout{Block: card.Block, Cards: card.cards}
	}
	// Carry disabled tracks through the card geometry for image-capable terminals.
	o.collectDisabledSwitches = o.SwitchPosition != nil
	paired := width >= overviewPairedWidth
	columnWidth := (width - 2) / 2
	var body cardBlock
	index := 0
	if !paired && o.Snapshot.Installed && o.ViewportHeight > 0 {
		body = o.stackedSummary(width)
		index = summaryCards
	}
	for index < len(cards) {
		if index > 0 {
			body.Blank()
		}
		if paired && cards[index].id != "dashboard.traffic.title" {
			row := o.pairedRow(index, columnWidth)
			// An odd spare cell stays outside the cards, preserving equal widths.
			if 2*columnWidth+2 < width {
				for y := range row.Lines {
					row.Lines[y] += theme.Render(" ", theme.Foreground, theme.Background, o.Dim)
				}
			}
			body.appendCards(row)
			index += 2
		} else {
			body.appendCards(o.renderCard(index, width))
			index++
		}
	}
	page := PageLayout{Block: body.Block, Cards: body.cards}
	if o.collectDisabledSwitches {
		page.Targets = slices.DeleteFunc(page.Targets, func(hit layout.Region) bool {
			if hit.Switch && hit.ID == "" {
				page.DisabledSwitches = append(page.DisabledSwitches, hit)
				return true
			}
			return false
		})
	}
	return page
}

func (o View) renderCard(index, width int) cardBlock {
	card := cards[index]
	return overviewNamedCard(card.id, card.render(o, width), width)
}

const summaryCards = 4

// Measure the controls and path before deciding how much subscription detail
// fits. Keep all outlines even when the viewport cannot hold the four cards.
func (o View) stackedSummary(width int) cardBlock {
	var blocks [summaryCards]cardBlock
	const gaps = summaryCards - 1
	measure := func(compact bool) int {
		view := o
		view.compactSummary = compact
		room := o.ViewportHeight
		for _, index := range [...]int{0, 2, 3, 1} { // Subscription last.
			if compact && index == 1 {
				view.overviewCardHeight = room
			}
			blocks[index] = view.renderCard(index, width)
			room -= len(blocks[index].Lines)
		}
		return room
	}
	// Each regular card needs at least a title, gap, content and perimeter.
	spaced := o.ViewportHeight >= 5*summaryCards+gaps && measure(false) >= gaps
	if !spaced {
		spaced = measure(true) >= gaps
	}
	var b cardBlock
	for i, block := range blocks {
		if i > 0 && spaced {
			b.Blank()
		}
		b.appendCards(block)
	}
	return b
}

type PageLayout struct {
	layout.Block
	Cards            []layout.Region
	DisabledSwitches []layout.Region
}

func (p PageLayout) FocusTargets() []layout.Region {
	stops := make([]layout.Region, len(p.Cards), len(p.Cards)+len(p.Targets))
	copy(stops, p.Cards)
	return overviewFocusRegions(stops, p.Targets)
}

func overviewNamedCard(id string, block cardBlock, width int) cardBlock {
	if width >= 4 {
		block.cards = []layout.Region{{ID: "overview.card." + id, W: width, H: len(block.Lines)}}
	}
	return block
}

// Reserve the same perimeter as a framed panel so focus can draw an outline
// without moving the content, actions or adjacent cards.
func overviewSurface(lines []string, width, height int, o View) []string {
	return widget.Panel(lines, width, height, 2, o.Dim)
}

func (o View) pairedRow(index, width int) cardBlock {
	o.overviewCardHeight = o.pairedHeight(cards[index].id)
	left, right := o.renderCard(index, width), o.renderCard(index+1, width)
	height := max(o.overviewCardHeight, len(left.Lines), len(right.Lines))
	left = overviewCardHeight(o, left, width, height)
	right = overviewCardHeight(o, right, width, height)
	var b cardBlock
	for y := 0; y < height; y++ {
		b.Lines = append(b.Lines, layout.Pad(left.Lines[y], width)+theme.Render("  ", theme.Foreground, theme.Background, o.Dim)+layout.Pad(right.Lines[y], width))
	}
	b.Targets = append(b.Targets, left.Targets...)
	b.cards = append(b.cards, left.cards...)
	for _, target := range right.Targets {
		target.X += width + 2
		b.Targets = append(b.Targets, target)
	}
	for _, card := range right.cards {
		card.X += width + 2
		b.cards = append(b.cards, card)
	}
	return b
}

func overviewCardHeight(o View, block cardBlock, width, height int) cardBlock {
	padding := height - len(block.Lines)
	if padding <= 0 {
		return block
	}
	insert := len(block.Lines) - 1
	if block.footerY > 0 {
		insert = block.footerY
		block.footerY += padding
	}
	blank := overviewSurface(nil, width, 3, o)[1]
	above := 0
	if block.emptyBodyY > 0 {
		above = padding / 2
	}
	lines := make([]string, 0, height)
	lines = append(lines, block.Lines[:block.emptyBodyY]...)
	for range above {
		lines = append(lines, blank)
	}
	lines = append(lines, block.Lines[block.emptyBodyY:insert]...)
	for range padding - above {
		lines = append(lines, blank)
	}
	block.Lines = append(lines, block.Lines[insert:]...)
	for i := range block.Targets {
		if block.Targets[i].Y >= insert {
			block.Targets[i].Y += padding
		} else if block.Targets[i].Y >= block.emptyBodyY {
			block.Targets[i].Y += above
		}
	}
	for i := range block.cards {
		block.cards[i].H = height
	}
	return block
}

// HasControls evaluates only the focused card with its current viewport.
func (o View) HasControls(width int) bool {
	if o.Focus == "overview.card.dashboard.traffic.title" {
		return false
	}
	if width >= overviewPairedWidth && (o.StateUnavailable || o.Snapshot.Installed) {
		width = (width - 2) / 2
		o.overviewCardHeight = o.pairedHeight(strings.TrimPrefix(o.Focus, "overview.card."))
	}
	return slices.ContainsFunc(o.Card(o.Focus, width).Targets, overviewFocusable)
}

// Card lays out a single card at the given cell width.
func (o View) Card(id string, width int) layout.Block {
	for _, card := range cards {
		if id == "overview.card."+card.id {
			return card.render(o, width).Block
		}
	}
	return layout.Block{}
}

func WebsiteInnerWidth(width int) int {
	if width >= overviewPairedWidth {
		width = (width - 2) / 2
	}
	return overviewInnerWidth(width)
}

func (o View) RouteEnd(width int) (layout.Region, bool) {
	for _, card := range o.Page(width).Cards {
		if card.ID != "overview.card.dashboard.control.routingMode" {
			continue
		}
		height := card.H
		if card.W < width {
			o.overviewCardHeight = height
			height = len(overviewModeCard(o, card.W).Lines)
		}
		return layout.Region{Y: card.Y + height - 2, H: 1}, true
	}
	return layout.Region{}, false
}
