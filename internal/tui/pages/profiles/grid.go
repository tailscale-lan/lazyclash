package profiles

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	profileCardMinWidth    = 48
	profileCompactWidth    = 44
	profileCardContentRows = 4 // Title, source, allowance and footer.
	profileColumnGap       = 2
	profileMaxColumns      = 4
)

type Grid struct {
	Names                                 []string
	Intro, Empty                          layout.Block
	width, Columns, CardWidth, CardHeight int
	emptyY, Total                         int
	bottomEdge                            bool // Paint into the row gutter, outside the card's hit region.
	failures                              map[string][]string
	extraRows                             []int // Cumulative error-detail rows before each grid row.
}

// CardAction identifies the card and the control that owns keyboard focus.
// Drag handles and other pointer-only regions are not focus stops.
func CardAction(id string) (prefix string, index int, ok bool) {
	prefix = id[:strings.LastIndexByte(id, '.')+1]
	switch prefix {
	case "profile.", "profiles.refresh.", "profiles.validate.", "profiles.menu.":
		n, err := strconv.Atoi(id[len(prefix):])
		return prefix, n, err == nil && n >= 0
	}
	return "", 0, false
}

// RestoreFocus follows a saved subscription across reorders. A removed
// subscription may leave its slot to a new card, never its action.
func RestoreFocus(profiles []string, focus, name string) string {
	prefix, previous, ok := CardAction(focus)
	ids := profileview.IDs(profiles)
	if !ok || len(ids) == 0 {
		return ""
	}
	if index := slices.Index(ids, name); index >= 0 {
		return prefix + strconv.Itoa(index)
	}
	return "profile." + strconv.Itoa(min(previous, len(ids)-1))
}

// EntryTarget resolves disappearing actions against the current list. Prefer
// the same subscription, then the applied one and finally the first card.
func (v View) EntryTarget(saved string) layout.Region {
	ids := profileview.IDs(v.Snapshot.Profiles)
	id := ""
	if len(ids) > 0 {
		index := slices.Index(ids, saved)
		if index < 0 {
			index = max(0, slices.Index(ids, v.Snapshot.Applied))
		}
		id = "profile." + strconv.Itoa(index)
	} else if v.Ready {
		id = "profiles.create"
		if v.NeedsCore {
			if corestatus.InstallIssue(v.Snapshot, v.Locale) != "" {
				return layout.Region{}
			}
			id = "profiles.install"
		}
	}
	if id == "" {
		return layout.Region{}
	}
	hit, ok := v.Target(v.BodyWidth, id)
	if !ok {
		hit.ID = id
	}
	return hit
}

func (m View) Grid(width int) Grid {
	return m.grid(width, nil)
}

// Collect the optional diagnostic index during the failure scan, without
// allocating it for painting, arrow navigation or ordinary button lookups.
func (m View) grid(width int, notices map[string]int) Grid {
	width = max(1, width)
	l := Grid{width: width, Columns: 1, CardHeight: profileCardContentRows}
	if !m.Ready {
		body, targets := m.unavailableProfiles(width)
		l.Intro = layout.Block{Lines: strings.Split(body, "\n"), Targets: targets}
		l.Total = len(l.Intro.Lines)
		return l
	}
	l.Columns = max(1, min(profileMaxColumns, (width+profileColumnGap)/(profileCardMinWidth+profileColumnGap)))
	// Keep a pair of cards when the sidebar opens and leaves 90 body cells.
	// Larger grids still reserve the full metadata width in each column.
	if l.Columns == 1 && width >= 2*profileCompactWidth+profileColumnGap {
		l.Columns = 2
	}
	l.CardWidth = (width - profileColumnGap*(l.Columns-1)) / l.Columns
	l.Names = profileview.IDs(m.Snapshot.Profiles)
	if len(l.Names) != 0 || !m.NeedsCore {
		l.Intro = m.Toolbar(width)
		l.Intro.Blank()
	}
	if rows := l.RowCount(); rows > 0 {
		for i, info := range m.Snapshot.ProfileDetails {
			if lines := m.failureLines(info, l.CardWidth, len(l.Names) > 1); len(lines) > 0 {
				if l.failures == nil {
					l.failures = make(map[string][]string)
				}
				l.failures[info.ID] = lines
			} else if notices != nil && info.EditNotices > 0 {
				notices[info.ID] = i
			}
		}
		if len(l.failures) > 0 {
			l.extraRows = make([]int, rows+1)
			for i, name := range l.Names {
				row := i/l.Columns + 1
				l.extraRows[row] = max(l.extraRows[row], len(l.failures[name]))
			}
			for row := 1; row <= rows; row++ {
				l.extraRows[row] += l.extraRows[row-1]
			}
		}
		// Keep whole rows visible. The lower edges share existing gutters,
		// so only the last row needs one more cell below it.
		l.Total = l.rowY(rows) - 1
		if l.Total+rows <= m.ViewportHeight {
			l.CardHeight++
			l.Total += rows
			if l.Total < m.ViewportHeight && !m.Plain && !m.Dim {
				l.bottomEdge = true
				l.Total++
			}
		}
		return l
	}
	l.emptyY = len(l.Intro.Lines)
	if m.NeedsCore {
		l.Empty = layout.Center(m.profilesInstallNotice(width, true), width, max(1, m.ViewportHeight-l.emptyY-2))
	} else {
		l.Empty = m.empty(width, max(1, m.ViewportHeight-l.emptyY), widget.EmptyStateOptions{Title: m.Locale.T("empty.profiles.none")})
	}
	l.Total = l.emptyY + len(l.Empty.Lines)
	return l
}

func (l Grid) RowCount() int {
	return (len(l.Names) + l.Columns - 1) / l.Columns
}

func (l Grid) rowY(row int) int {
	y := len(l.Intro.Lines) + row*(l.CardHeight+1)
	if l.extraRows != nil {
		y += l.extraRows[row]
	}
	return y
}

func (l Grid) Card(index int) layout.Region {
	row := index / l.Columns
	y := l.rowY(row)
	return layout.Region{ID: "profile." + strconv.Itoa(index), X: (index % l.Columns) * (l.CardWidth + profileColumnGap),
		Y: y, W: l.CardWidth, H: l.rowY(row+1) - y - 1, TitleRow: uint8(l.CardHeight - profileCardContentRows + 1)}
}

// Rendering and context menus use the same half-open window. A failed
// validation can make a row taller than the cards above and below it.
func (l Grid) visibleRows(start, end int) (int, int) {
	if start >= end {
		return 0, 0
	}
	rows := l.RowCount()
	first := sort.Search(rows, func(i int) bool { return l.rowY(i+1)-1 > start })
	last := sort.Search(rows, func(i int) bool { return l.rowY(i) >= end })
	return first, last
}

func (m View) Paint(l Grid, start, end int) layout.Block {
	out := layout.Block{Lines: make([]string, end-start)}
	out.CopyVisible(l.Intro, 0, start)
	// A clipped frame may start on the preceding row's decorative edge.
	from := start
	if l.bottomEdge {
		from--
	}
	first, last := l.visibleRows(from, end)
	for row := first; row < last; row++ {
		out.CopyVisible(m.paintProfileRow(l, row*l.Columns), l.rowY(row), start)
	}
	out.CopyVisible(l.Empty, l.emptyY, start)
	m.paintProfileDropArrow(&out, l, start)
	return out
}

// Tab needs the full keyboard order, including actions below the viewport.
func (m View) Targets(width int) []layout.Region {
	return m.targets(width, "")
}

// Target uses the same geometry as Tab but only measures the requested card.
func (m View) Target(width int, id string) (layout.Region, bool) {
	return layout.Find(m.targets(width, id), id)
}

func (l Grid) cardRange(id string) (int, int) {
	if id == "" {
		return 0, len(l.Names)
	}
	if _, index, ok := CardAction(id); ok && index < len(l.Names) {
		return index, index + 1
	}
	if name, ok := strings.CutPrefix(id, DiagnosticsPrefix); ok {
		if index := slices.Index(l.Names, name); index >= 0 {
			return index, index + 1
		}
	}
	return 0, 0 // Toolbar, empty state or a stale target.
}

func (m View) targets(width int, only string) []layout.Region {
	active := !m.Busy && !m.Quitting
	var notices map[string]int
	if active && (only == "" || strings.HasPrefix(only, DiagnosticsPrefix)) {
		notices = make(map[string]int)
	}
	l := m.grid(width, notices)
	first, end := l.cardRange(only)
	count := end - first
	extra := count + len(l.Empty.Targets)
	if active {
		extra += 2*count + min(count, len(notices)) // Up to two controls and an optional link per card.
	}
	targets := slices.Grow(l.Intro.Targets, extra)
	// All cards have the same width. Measure each action group only once.
	type actionSize struct {
		widths []int
		inset  int
	}
	var normal, retry actionSize
	inner := max(1, l.CardWidth-3)
	for i := first; i < end; i++ {
		card := l.Card(i)
		if !active || only == card.ID {
			targets = append(targets, card)
			continue
		}
		name := l.Names[i]
		failed := len(l.failures[name]) > 0
		controls := m.profileCardControls(i, card.W, failed)
		size := &normal
		if failed {
			size = &retry
		}
		if size.widths == nil {
			actions, widths := m.profileCardActions(controls, theme.Panel)
			size.widths = widths
			_, size.inset = m.profileTitleSize(inner, actions, len(l.Names) > 1)
		}
		if detail, ok := notices[name]; ok {
			_, hit := m.profileCardDetails(m.Snapshot.ProfileDetails[detail], inner, size.inset, theme.Panel, false, int(card.TitleRow)-1)
			if hit.ID != "" {
				hit.X, hit.Y = hit.X+card.X, hit.Y+card.Y
				targets = append(targets, hit)
			}
		}
		targets = m.appendProfileCardTargets(targets, card, controls, size.widths)
	}
	for _, target := range l.Empty.Targets {
		target.Y += l.emptyY
		targets = append(targets, target)
	}
	return targets
}

func (l Grid) Move(key, focus string) (layout.Region, bool) {
	switch key {
	case "home", "end", "up", "k", "down", "j", "left", "h", "right", "l":
	default:
		return layout.Region{}, false
	}

	count := len(l.Names)
	index, ok := ActionIndex(focus, "profile.", count)
	if !ok {
		if key == "down" || key == "j" {
			switch focus {
			case "profiles.url", "profiles.add", "profiles.create", "add", "profiles.runtime", "profiles.update-all":
				if count > 0 {
					return l.Card(0), true
				}
			case "profiles.install":
				if count > 0 {
					return l.Card(0), true
				}
			}
		}
		return layout.Region{}, false
	}
	next := index
	switch key {
	case "home":
		next = 0
	case "end":
		next = count - 1
	case "up", "k":
		if index >= l.Columns {
			next -= l.Columns
		}
	case "down", "j":
		if index+l.Columns < count {
			next += l.Columns
		}
	case "left", "h":
		if index%l.Columns > 0 {
			next--
		}
	case "right", "l":
		if index%l.Columns+1 < l.Columns && index+1 < count {
			next++
		}
	}
	card := l.Card(next)
	return card, true
}

func (l Grid) VisibleCards(start, end int) []layout.Region {
	first, last := l.visibleRows(start, end)
	lo, hi := min(first*l.Columns, len(l.Names)), min(last*l.Columns, len(l.Names))
	cards := make([]layout.Region, hi-lo)
	for i := range cards {
		cards[i] = l.Card(lo + i)
	}
	return cards
}
