package connections

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestConnectionTableNumbersAlignWithTheirHeaders(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{85, 95, 125, 155, 200} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				v := ListView{Locale: i18n.New(language)}
				c := fixtureConnection("aligned", "destination.example", 0)
				v.ObservedAt = c.Start.Add(65 * time.Second)
				c.Download += 2048
				prior := c
				prior.Download -= 2048
				at := v.ObservedAt
				var history History
				history.Observe(historySnapshot(at.Add(-time.Second), prior), at, "installation")
				v.Rates = history.Observe(historySnapshot(at, c), at, "installation")
				columns, _, numericColumn := columns(width, v.Locale)
				lines := v.Table([]controller.Connection{c}, width).Lines
				values := []string{"2.0 KiB/s", "0 B/s"}
				if width >= 155 {
					values = append(values, termtext.Bytes(c.Download), termtext.Bytes(c.Upload))
				}
				values = append(values, "1m05s")
				x := 0
				for index, column := range columns {
					if index >= numericColumn {
						for row, want := range []string{strings.TrimSpace(column.Title), values[index-numericColumn]} {
							cell := ansi.Strip(ansi.Cut(lines[row], x, x+column.Width))
							if strings.TrimSpace(cell) != want || !strings.HasSuffix(cell, want) {
								t.Fatalf("column %d row %d is not right aligned: got %q, want %q", index, row, cell, want)
							}
						}
					}
					x += column.Width + 1
				}
				if x != width || ansi.StringWidth(lines[0]) != width || ansi.StringWidth(lines[1]) != width {
					t.Fatal("header and row widths diverged")
				}
			})
		}
	}
}

func TestConnectionTablePrioritizesHostAndPreservesOutbound(t *testing.T) {
	v := ListView{}
	c := fixtureConnection("long", "abcdefghijklmnopqrstuvw.xy", 0)
	c.Chains = []string{"东京出口", "中间选择组", "入口策略组"}
	lines := v.Table([]controller.Connection{c}, 95).Lines
	plain := ansi.Strip(lines[1])
	if !strings.Contains(plain, Destination(c)) || !strings.Contains(plain, "… → 东京出口") {
		t.Fatalf("host or final outbound was clipped before intermediate groups: %q", plain)
	}
	if got := Chain(c); got != "入口策略组 → 中间选择组 → 东京出口" {
		t.Fatal("table shortening changed the complete routing path", got)
	}
	for _, width := range []int{1, 2, 8, 12, 20} {
		value := chainCell(c, width)
		if ansi.StringWidth(value) > width {
			t.Fatalf("wide outbound escaped %d cells: %q", width, value)
		}
		if width >= 8 && !strings.Contains(value, "东京出口") {
			t.Fatalf("outbound was lost although its name fits: %q", value)
		}
	}
}

func fixtureConnection(id, host string, offset int) controller.Connection {
	return controller.Connection{
		ID: id, Start: time.Unix(1000+int64(offset), 0), Upload: 123, Download: 456,
		Metadata: controller.ConnectionMetadata{Host: host, Network: "tcp", DestinationPort: "443", Process: "fixture"},
		Chains:   []string{"DIRECT", "PROXY"}, Rule: "MATCH",
	}
}

func TestWindowClipsCompactRowsWithoutChangingDocumentCoordinates(t *testing.T) {
	for _, width := range []int{38, 84, 85, 120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			snapshot := &controller.ConnectionSnapshot{}
			for i := range 18 {
				snapshot.Connections = append(snapshot.Connections, fixtureConnection(fmt.Sprint(i), fmt.Sprintf("server-%d.example", i), i))
			}
			v := ListView{Source: Source{Live: snapshot, ObservedAt: time.Unix(1200, 0)}, Locale: i18n.New(i18n.English)}
			list, err := v.Filter(Filter{}, ByNewest, false)
			testutil.NoError(t, err)
			leading := layout.Block{Lines: []string{"search", "sort", "warning"}}
			full := v.Window(leading, list, width, -1, 0)
			if full.Total != 3+len(list)*RowHeight(width) || len(full.Lines) != full.Total || len(full.Targets) != len(list) {
				t.Fatal("incorrect full geometry")
			}
			nav := layout.Block{Lines: leading.Lines, Targets: []layout.Region{{ID: "sort", W: width, H: 1}}}
			v.AppendTargets(&nav, list, width)
			if !slices.Equal(nav.Targets[1:], full.Targets) {
				t.Fatal("keyboard traversal lost offscreen rows")
			}
			for _, want := range nav.Targets {
				got, ok := v.Target(layout.Block{Lines: leading.Lines, Targets: nav.Targets[:1]}, list, width, want.ID, 0)
				if !ok || got != want {
					t.Fatalf("target %s = %+v, want %+v", want.ID, got, want)
				}
			}
			if _, ok := v.Target(leading, list, width, "connection.missing", 0); ok {
				t.Fatal("stale row was given a target")
			}
			for _, window := range []struct{ scroll, height int }{{0, 2}, {1, 3}, {3, 1}, {4, 5}, {9, 7}, {999, 8}, {-5, 6}, {1, 100}} {
				got := v.Window(leading, list, width, window.height, window.scroll)
				start := max(0, min(window.scroll, full.Total-window.height))
				end := min(full.Total, start+window.height)
				if got.Total != full.Total || got.Start != start || !slices.Equal(got.Lines, full.Lines[start:end]) {
					t.Fatalf("wrong visible slice at %+v, got start=%d total=%d lines=%d", window, got.Start, got.Total, len(got.Lines))
				}
				var targets []layout.Region
				for _, region := range full.Targets {
					if region.Y < end && region.Y+region.H > start {
						targets = append(targets, region)
					}
				}
				if !slices.Equal(got.Targets, targets) {
					t.Fatalf("wrong visible targets at %+v", window)
				}
			}
		})
	}
}

func TestWindowBoundsLineAndHitStorageForLargeSamples(t *testing.T) {
	snapshot := &controller.ConnectionSnapshot{Connections: make([]controller.Connection, 5000)}
	for i := range snapshot.Connections {
		snapshot.Connections[i] = fixtureConnection(fmt.Sprint(i), "server.example", i)
	}
	v := ListView{Source: Source{Live: snapshot}, Locale: i18n.New(i18n.English)}
	list, err := v.Filter(Filter{}, ByNewest, false)
	testutil.NoError(t, err)
	copy := list.At(0)
	copy.ID = "edited"
	if list.At(0).ID == copy.ID || list.Index("0", 0, false) != len(list)-1 {
		t.Fatal("match lookup mutated the captured sample or lost the last row")
	}
	for _, width := range []int{80, 120} {
		got := v.Window(layout.Block{}, list, width, 11, 2345)
		if len(got.Lines) != 11 || len(got.Targets) > 11 || cap(got.Lines) > 32 || cap(got.Targets) > 32 {
			t.Fatalf("viewport retained offscreen layout at %d: %d lines, %d targets", width, cap(got.Lines), cap(got.Targets))
		}
	}
}
