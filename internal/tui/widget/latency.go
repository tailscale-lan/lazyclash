package widget

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

const (
	LatencySamples = 8
	SlowLatencyMS  = 150
)

// The core reports failed probes as zero without a reason. Manual tests
// can additionally identify timeouts.
type LatencySample struct {
	Millis  int
	Timeout bool
}

type LatencyHistory struct {
	values [LatencySamples]LatencySample
	count  int
}

func (h LatencyHistory) Len() int { return h.count }

// Samples returns a snapshot ordered from oldest to newest.
func (h LatencyHistory) Samples() []LatencySample { return h.values[:h.count] }

func (h *LatencyHistory) Add(ms int) {
	h.append(LatencySample{Millis: ms})
}

func (h *LatencyHistory) AddTimeout() {
	h.append(LatencySample{Timeout: true})
}

func (h *LatencyHistory) append(sample LatencySample) {
	if h.count == len(h.values) {
		copy(h.values[:], h.values[1:])
	} else {
		h.count++
	}
	h.values[h.count-1] = sample
}

// Tooltip shows completed samples oldest first. The caller supplies the
// same color rule as its current reading, with zero for unsuccessful probes.
func (h LatencyHistory) Tooltip(title, timeout, failed string, monochrome bool, color func(int) string) string {
	var text strings.Builder
	text.WriteString(title)
	text.WriteByte('\n')
	for i, sample := range h.Samples() {
		if i > 0 {
			text.WriteString("  ")
		}
		label := failed
		if sample.Timeout {
			label = timeout
		} else if sample.Millis > 0 {
			label = strconv.Itoa(sample.Millis)
		}
		if !monochrome {
			label = lipgloss.NewStyle().Foreground(lipgloss.Color(color(sample.Millis))).Render(label)
		}
		text.WriteString(label)
	}
	return text.String()
}
