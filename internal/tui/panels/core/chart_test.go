package core

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
)

func TestInstallChartUsesOnlyBytesReceivedInThisAttempt(t *testing.T) {
	start := time.Unix(100, 0)
	var s Transfers
	sample := func(ms, n int64) {
		s = s.Observe(download.Progress{Stage: "download", Downloaded: n}, start.Add(time.Duration(ms)*time.Millisecond))
	}
	sample(0, 100000)
	sample(100, 100010)
	before := s
	sample(120, 100012)
	sample(300, 100060)
	sample(600, 100060)
	if h := s.Rates; len(h) != 3 || h[0].rate != 0 || h[1].rate != 100 || h[2].rate != 250 {
		t.Fatalf("offset, duplicate or fractional interval affected the graph: %+v", h)
	}
	sample(3100, 100090)
	sample(3200, 100100)
	dots := s.Rates.plot(16, 2)
	for _, column := range []int{3, 4, 5, 6, 7, 8, 9, 10, 11, 12} {
		if dots[column]|dots[column+16] != 0 {
			t.Fatalf("graph connected a gap: %v", dots)
		}
	}
	if dots[15]|dots[31] == 0 {
		t.Fatalf("missing last sample after the gap: %v", dots)
	}
	if !slices.Equal(before.Rates, s.Rates[:2]) || len(before.Rates) != 2 {
		t.Fatal("earlier progress snapshot changed")
	}
	s = s.Observe(download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 2}, start.Add(4*time.Second))
	if len(s.Rates) != 5 {
		t.Fatal("GeoData contaminated the archive graph")
	}
	if len(s.Start(app.InstallPlan{}, start).Rates) != 0 {
		t.Fatal("retry carried over rates")
	}
	sample(4000, 0)
	if len(s.Rates) != 1 {
		t.Fatal("server restart carried over rates")
	}
	for i := int64(1); i <= 100; i++ {
		sample(4000+100*i, i)
	}
	if len(s.Rates) != 81 || s.Rates[0].bytes != 20 {
		t.Fatalf("window retained %d samples, first %v", len(s.Rates), s.Rates[0])
	}
}

func TestInstallChartDrawsOnlySampledCurve(t *testing.T) {
	const height = 3
	h := Rates{{At: time.Unix(0, 0)}, {At: time.Unix(2, 0), rate: 100}}
	for _, width := range []int{12, 46} {
		for _, day := range []bool{false, true} {
			view := ansi.Strip(h.chart(width, height, day))
			lines := strings.Split(view, "\n")
			// Only the last sample has a rate. All other cells must stay blank.
			if len(lines) != height || strings.TrimSpace(view) != "⠐" || !strings.HasSuffix(lines[0], "⠐") {
				t.Fatalf("width %d, day %v:\n%s", width, day, view)
			}
			for _, line := range lines {
				if ansi.StringWidth(line) != width {
					t.Fatalf("overflow: %q", line)
				}
			}
		}
	}
	for _, samples := range []Rates{nil, h[:1]} {
		if view := ansi.Strip(samples.chart(42, height, false)); strings.TrimSpace(view) != "" {
			t.Fatalf("expected a blank chart before the first rate, got %q", view)
		}
	}
	for _, rate := range []float64{math.NaN(), math.Inf(1), -1} {
		invalid := Rates(nil).observe(download.Progress{BytesPerSecond: rate}, time.Unix(1, 0))
		if slices.ContainsFunc(invalid.plot(8, 3), func(bits byte) bool { return bits != 0 }) {
			t.Fatal("an invalid initial speed was plotted")
		}
	}
}
