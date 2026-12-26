package connections

import (
	"strconv"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

func TestCaptureSeparatesCoreLifetimesWithoutObservationGap(t *testing.T) {
	for _, change := range []string{"installation", "started", "version"} {
		t.Run(change, func(t *testing.T) {
			var capture Capture
			at := time.Unix(1000, 0)
			row := controller.Connection{ID: "active", Start: at}
			first := historySnapshot(at, row, controller.Connection{ID: "ended", Start: at})
			first.Service.StartTimestampMonotonic = 10
			capture.Observe(first, at, "original")

			// Missing metadata must neither split the process nor forget its identity.
			partial := historySnapshot(at.Add(time.Second), row)
			if change == "version" {
				partial.RunningVersion = ""
			}
			capture.Pause(first, at)
			if capture.Observe(partial, at, "") || !capture.Paused() || !capture.LiveRate(row.ID).Valid || len(capture.LiveArchive()) != 1 {
				t.Error("a partial observation lost continuity")
			}

			next := historySnapshot(at.Add(2*time.Second), row)
			next.Service.StartTimestampMonotonic = first.Service.StartTimestampMonotonic
			installation := "original"
			switch change {
			case "installation":
				installation = "replacement"
			case "started":
				next.Service.StartTimestampMonotonic++
			case "version":
				next.RunningVersion = "v1.20.0"
			}
			if !capture.Observe(next, at, installation) || capture.Generation() != 1 || capture.Paused() || len(capture.LiveArchive()) != 0 || capture.LiveRate(row.ID).Valid {
				t.Fatal("replacement inherited previous observations")
			}
			next.ObservedAt = next.ObservedAt.Add(time.Second)
			next.Connections.Connections[0].Upload = 120
			if capture.Observe(next, at, installation) || capture.LiveRate(row.ID).Upload != 120 {
				t.Fatal("second sample did not use the replacement's baseline")
			}
		})
	}
}

func TestCaptureArchiveCountIncludesEvictedPausedLifetimes(t *testing.T) {
	var capture Capture
	at := time.Unix(1000, 0)
	observe := func(rows ...controller.Connection) {
		at = at.Add(time.Second)
		capture.Observe(historySnapshot(at, rows...), at, "installation")
	}
	observe(controller.Connection{ID: "0", Start: at}, controller.Connection{ID: "1", Start: at})
	observe()
	capture.Pause(historySnapshot(at), at)
	rows := make([]controller.Connection, historyLimit-1)
	for i := range rows {
		rows[i] = controller.Connection{ID: strconv.Itoa(i + 1), Start: at}
	}
	observe(rows...)
	observe()
	// The old "0" is present in both copies, the old "1" only in the frozen
	// archive. Its newer lifetime must be counted separately.
	if capture.ArchiveCount() != historyLimit+1 || len(capture.Archive()) != 2 || len(capture.LiveArchive()) != historyLimit {
		t.Fatalf("incorrect scope for overlapping histories: %d", capture.ArchiveCount())
	}
	capture.ClearArchive()
	if capture.ArchiveCount() != 0 || capture.CanClearArchive() {
		t.Fatal("cleared history still advertises archived records")
	}
}
