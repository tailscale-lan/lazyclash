package widget

import (
	"math"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestProgressStyleIsPerTrack(t *testing.T) {
	usage := Progress{Style: ProgressThin, Width: 12, FullColor: theme.Success}
	task := Progress{Style: ProgressRounded, Width: 12, Surface: theme.Panel}
	original := usage.ViewAs(.25)
	if ansi.Strip(original) != "━━━─────────" || ansi.Strip(task.ViewAs(.5)) != "\ue0b6    \ue0b4     \ue0b4" {
		t.Fatal("usage and download should have independent treatments")
	}
	task.Style = ProgressSegmented
	if ansi.Strip(task.ViewAs(.5)) != "▍▍▍▍▍▍······" || usage.ViewAs(.25) != original {
		t.Fatal("a style change affected another instance")
	}
}

func TestProgressPreservesWidthAndEndpoints(t *testing.T) {
	for _, style := range []ProgressStyle{ProgressThin, ProgressRounded, ProgressSegmented, ProgressStrip} {
		for _, w := range []int{-1, 0, 1, 2, 3, 4, 7, 24, 51} {
			p := Progress{Style: style, Width: w}
			for _, value := range []float64{math.NaN(), -.1, 0, .001, .5, .999, 1, 1.5} {
				out := p.ViewAs(value)
				if strings.Contains(out, "%") || ansi.StringWidth(out) != max(0, w) || strings.ContainsAny(out, "\ue0b6\ue0b4") != (style == ProgressRounded && w >= 4) {
					t.Fatalf("style %d width %d fraction %g: %q", style, w, value, ansi.Strip(out))
				}
			}
			if p.ViewAs(math.NaN()) != p.ViewAs(0) || p.ViewAs(1.5) != p.ViewAs(1) {
				t.Fatal("invalid progress was not clamped")
			}
			if w >= 4 && style == ProgressRounded && (p.ViewAs(.999) == p.ViewAs(1) || p.ViewAs(.001) == p.ViewAs(0)) {
				t.Fatal("partial transfer looked empty or complete")
			}
		}
	}
}
