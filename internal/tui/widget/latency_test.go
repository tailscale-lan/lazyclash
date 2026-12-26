package widget

import (
	"testing"
)

func TestLatencyHistoryReportsLastEightSamplesInOrder(t *testing.T) {
	var h LatencyHistory
	h.Add(42)
	if h.Len() != 1 || h.Samples()[0].Millis != 42 {
		t.Fatalf("first probe: %+v", h.Samples())
	}
	for _, ms := range []int{180, 1, 30, 60, 90, 120, 150, 0, 45} {
		h.Add(ms)
	}
	if got := h.Tooltip("ms", "timeout", "failed", true, nil); got != "ms\n1  30  60  90  120  150  failed  45" {
		t.Fatalf("probe history: %q", got)
	}
}
