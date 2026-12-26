package overview

import (
	"math"
	"math/bits"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/traffic"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type trafficChartCell struct{ up, down uint8 }

type trafficChartGeometry struct {
	columns, height, axis, dotsX, dotsY int
	scale                               trafficChartScale
	now, start                          time.Time
}

func newTrafficChartGeometry(width, height int, scale trafficChartScale, now time.Time) trafficChartGeometry {
	if scale.maximum <= 0 || math.IsNaN(scale.maximum) || math.IsInf(scale.maximum, 0) {
		scale = makeTrafficChartScale(0)
	}
	minAxis := 12
	if width < 72 {
		// The two ticks share a unit. Reserve room for "1.25MiB/s" and a gutter.
		minAxis = 10
		scale.top = strings.Replace(scale.top, " ", "", 1)
		scale.mid, _, _ = strings.Cut(scale.mid, " ")
	}
	axis := max(minAxis, max(ansi.StringWidth(scale.top), ansi.StringWidth(scale.mid))+1)
	if width-axis < 8 {
		axis = 0
	}
	columns := max(0, width-axis)
	return trafficChartGeometry{columns: columns, height: height, axis: axis, dotsX: columns * 2, dotsY: height * 4, scale: scale, now: now, start: now.Add(-traffic.Window)}
}

// Values, grid lines and tick labels all originate in this full 2x4 dot plane.
// Rounding the final coordinate gives at most half a dot error. Integer text
// labels occupy the character cell containing their grid line (nearest center).
func (g trafficChartGeometry) rateY(rate float64) int {
	if g.dotsY <= 1 {
		return 0
	}
	fraction := max(0.0, min(1.0, rate/g.scale.maximum))
	return max(0, min(g.dotsY-1, int(math.Round((1-fraction)*float64(g.dotsY-1)))))
}

func (g trafficChartGeometry) position(at time.Time, rate float64) (int, int) {
	x := int(math.Round(float64(at.Sub(g.start)) / float64(traffic.Window) * float64(g.dotsX-1)))
	return max(0, min(g.dotsX-1, x)), g.rateY(rate)
}

func (g trafficChartGeometry) valid(point traffic.Point) bool {
	return point.Valid && point.Up >= 0 && point.Down >= 0 && !point.At.IsZero() && !point.At.Before(g.start) && !point.At.After(g.now)
}

// height is unchanged: the plot uses every Braille dot in its character rows,
// followed by one existing time-label row. Original remains Bresenham width 1.
func overviewTrafficChart(o View, width, height int) []string {
	if width <= 0 || height <= 0 {
		return nil
	}
	now := o.TrafficNow
	if now.IsZero() {
		for _, point := range o.TrafficHistory {
			if point.At.After(now) {
				now = point.At
			}
		}
	}
	scale := o.scale.current
	if scale.maximum <= 0 {
		maximum, _ := trafficWindowMaximum(o.TrafficHistory, now)
		scale = makeTrafficChartScale(maximum)
	}
	g := newTrafficChartGeometry(width, height, scale, now)
	return trafficChartRows(o, g, trafficChartOriginalCells(o.TrafficHistory, g))
}

func trafficChartOriginalCells(history []traffic.Point, g trafficChartGeometry) []trafficChartCell {
	cells := make([]trafficChartCell, g.columns*g.height)
	var previous traffic.Point
	havePrevious := false
	for _, point := range history {
		if !g.valid(point) {
			havePrevious = false
			continue
		}
		delta := point.At.Sub(previous.At)
		connected := havePrevious && delta > 0 && delta <= traffic.MaxGap
		for _, series := range []struct {
			before, current int64
			upload          bool
		}{{previous.Up, point.Up, true}, {previous.Down, point.Down, false}} {
			x, y := g.position(point.At, float64(series.current))
			if connected {
				// Zero is still valid history. Suppress only an all-zero segment; both
				// nonzero-to-zero and zero-to-nonzero transitions retain their endpoints.
				if series.before != 0 || series.current != 0 {
					px, py := g.position(previous.At, float64(series.before))
					trafficChartStroke(cells, g.columns, g.height, px, py, x, y, series.upload)
				}
			} else if series.current != 0 {
				trafficChartDot(cells, g.columns, g.height, x, y, series.upload)
			}
		}
		previous, havePrevious = point, true
	}
	return cells
}

func trafficChartEmptyLabel(o View, g trafficChartGeometry) string {
	s := o.Runtime
	if o.StateUnavailable || !o.Snapshot.Installed || !o.Snapshot.Service.Active || o.Snapshot.ServiceError != "" ||
		s.Error != "" || s.TrafficError != "" || (o.RuntimeReceived && s.State != "ready") ||
		(!o.RuntimeReceived && o.Snapshot.APIError != "") {
		return ""
	}
	if len(o.TrafficHistory) == 0 && s.Traffic == nil {
		return o.Locale.T("dashboard.overview.trafficWaiting")
	}
	if !o.RuntimeReceived || s.Traffic == nil || s.Traffic.Up != 0 || s.Traffic.Down != 0 {
		return ""
	}
	// Use observation times even when a narrow terminal cannot show a gap mark.
	// A status or memory refresh does not make an old zero-traffic frame fresh.
	var last time.Time
	for _, point := range o.TrafficHistory {
		if point.At.Before(g.start) || point.At.After(g.now) {
			continue
		}
		if !g.valid(point) || point.Up != 0 || point.Down != 0 || (!last.IsZero() && point.At.Sub(last) > traffic.MaxGap) {
			return ""
		}
		last = point.At
	}
	if !last.IsZero() && g.now.Sub(last) <= traffic.MaxGap {
		return o.Locale.T("dashboard.overview.trafficIdle")
	}
	return ""
}

func trafficChartRows(o View, g trafficChartGeometry, cells []trafficChartCell) []string {
	labels := make([]string, g.height)
	grid := make([]uint8, g.height)
	// First and last labels take priority in a tiny plot where ticks share a row.
	ticks := []struct {
		value float64
		label string
	}{{g.scale.maximum / 2, g.scale.mid}, {g.scale.maximum, g.scale.top}, {0, "0"}}
	for _, tick := range ticks {
		y := g.rateY(tick.value)
		labels[y/4] = tick.label
		grid[y/4] |= layout.BrailleBit(0, y) | layout.BrailleBit(1, y)
	}
	rows := make([]string, g.height+1)
	hasCurve := false
	for row := range g.height {
		var line strings.Builder
		if g.axis > 0 {
			line.WriteString(theme.Render(strings.Repeat(" ", g.axis-1-ansi.StringWidth(labels[row]))+labels[row]+" ", theme.Muted, theme.Panel, o.Dim))
		}
		color, run := "", strings.Builder{}
		flush := func() {
			if run.Len() > 0 {
				line.WriteString(theme.Render(run.String(), color, theme.Panel, o.Dim))
				run.Reset()
			}
		}
		gridStep := 1
		if o.Monochrome {
			gridStep = 4
			if row == g.height-1 {
				gridStep = 2
			}
		}
		for column := range g.columns {
			cell := cells[row*g.columns+column]
			glyph, foreground := ' ', theme.Divider
			if grid[row] != 0 && column%gridStep == 0 {
				glyph = rune(0x2800 + int(grid[row]))
			}
			if mask := cell.up | cell.down; mask != 0 {
				hasCurve = true
				glyph = rune(0x2800 + int(mask))
				// A Braille glyph has one foreground. Count each direction's dots independently.
				foreground = theme.TrafficUploadColor
				if bits.OnesCount8(cell.down) > bits.OnesCount8(cell.up) {
					foreground = theme.TrafficDownloadColor
				}
			}
			if foreground != color {
				flush()
				color = foreground
			}
			run.WriteRune(glyph)
		}
		flush()
		rows[row] = line.String()
	}
	// In a two- or three-row plot the message shares the top grid line.
	// Keep both axes and the surrounding grid intact.
	if row := g.rateY(g.scale.maximum/2)/4 - 1; !hasCurve && row >= 0 {
		label := trafficChartEmptyLabel(o, g)
		if width := ansi.StringWidth(label); width > 0 && width <= g.columns {
			left := g.axis + (g.columns-width)/2
			rows[row] = ansi.Cut(rows[row], 0, left) + theme.Render(label, theme.Muted, theme.Panel, o.Dim) +
				ansi.Cut(rows[row], left+width, g.axis+g.columns)
		}
	}
	nowLabel := o.Locale.T("dashboard.overview.trafficNow")
	if nowLabel == "dashboard.overview.trafficNow" {
		nowLabel = "Now"
	}
	timeAxis := trafficChartTicks(g.columns, nowLabel, trafficChartGapColumns(g, o.TrafficHistory))
	rows[g.height] = theme.Render(strings.Repeat(" ", g.axis)+timeAxis, theme.Muted, theme.Panel, o.Dim)
	return rows
}

func trafficChartDot(cells []trafficChartCell, columns, rows, x, y int, upload bool) {
	if x < 0 || x >= columns*2 || y < 0 || y >= rows*4 {
		return
	}
	cell := &cells[(y/4)*columns+x/2]
	if upload {
		cell.up |= layout.BrailleBit(x, y)
	} else {
		cell.down |= layout.BrailleBit(x, y)
	}
}

func trafficChartStroke(cells []trafficChartCell, columns, rows, x, y, endX, endY int, upload bool) {
	layout.RasterLine(x, y, endX, endY, func(x, y int) {
		trafficChartDot(cells, columns, rows, x, y, upload)
	})
}

func trafficChartTicks(width int, now string, gaps []bool) string {
	cells := make([]string, width)
	occupied := make([]bool, width)
	for i := range cells {
		cells[i] = " "
	}
	put := func(x int, value string) {
		w := ansi.StringWidth(value)
		if x < 0 || x+w > width {
			return
		}
		for i := max(0, x-1); i < min(width, x+w+1); i++ {
			if occupied[i] {
				return
			}
		}
		for _, char := range value {
			w := ansi.StringWidth(string(char))
			cells[x] = string(char)
			for i := 0; i < w; i++ {
				occupied[x+i] = true
				if i > 0 {
					cells[x+i] = ""
				}
			}
			x += w
		}
	}
	put(width-ansi.StringWidth(now), now)
	if width >= ansi.StringWidth(now)+6 {
		put(0, "-60s")
	}
	center := func(fraction float64, label string) {
		x := int(math.Round(fraction*float64(width*2-1))) / 2
		put(x-ansi.StringWidth(label)/2, label)
	}
	if width >= ansi.StringWidth(now)+12 {
		center(0.5, "-30s")
	}
	if width >= 56 {
		center(0.25, "-45s")
		center(0.75, "-15s")
	}
	for x, gap := range gaps {
		if gap && !occupied[x] && (x == 0 || !occupied[x-1]) && (x+1 == width || !occupied[x+1]) {
			cells[x] = trafficChartGapMark
		}
	}
	return strings.Join(cells, "")
}
