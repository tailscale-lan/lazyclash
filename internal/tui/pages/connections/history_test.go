package connections

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
)

func historySnapshot(at time.Time, rows ...controller.Connection) app.RuntimeSnapshot {
	return app.RuntimeSnapshot{
		State: "ready", ObservedAt: at, Service: service.Status{PID: 123}, RunningVersion: "v1.19.33",
		Connections: &controller.ConnectionSnapshot{UploadTotal: 1000, DownloadTotal: 2000, Connections: rows},
	}
}

func TestConnectionHistoryRetainsLatestObservedValuesAndClosureTime(t *testing.T) {
	at := time.Unix(1000, 0)
	one := controller.Connection{ID: "one", Start: at.Add(-time.Minute), Upload: 10, Download: 20, Chains: []string{"DIRECT"}}
	two := controller.Connection{ID: "two", Start: at.Add(-time.Minute)}
	var history History
	history.Observe(historySnapshot(at, two, one), at.Add(time.Hour), "installation")
	if len(history.Snapshot()) != 0 {
		t.Fatal("first observation fabricated closed connections")
	}
	one.Upload, one.Download = 100, 200
	history.Observe(historySnapshot(at.Add(time.Second), two, one), at.Add(time.Hour), "installation")
	closedAt := at.Add(2 * time.Second)
	history.Observe(historySnapshot(closedAt, two), at.Add(time.Hour), "installation")
	entries := history.Snapshot()
	if len(entries) != 1 || entries[0].Connection.ID != "one" || entries[0].Connection.Upload != 100 || entries[0].Connection.Download != 200 || !entries[0].ClosedAt.Equal(closedAt) {
		t.Fatalf("incorrect closed observation: %+v", entries)
	}
	lastAt := at.Add(3 * time.Second)
	history.Observe(historySnapshot(lastAt), at, "installation")
	entries = history.Snapshot()
	if len(entries) != 2 || entries[0].Connection.ID != "two" || !entries[0].ClosedAt.Equal(lastAt) || entries[1].Connection.ID != "one" {
		t.Fatalf("history is not ordered by latest closure: %+v", entries)
	}
	history.Observe(historySnapshot(lastAt.Add(time.Second)), at, "installation")
	if len(history.Snapshot()) != 2 {
		t.Fatal("unchanged empty observation duplicated closures")
	}
}

func TestConnectionHistoryDoesNotAliasSnapshotsOrReturnedEntries(t *testing.T) {
	at := time.Unix(1000, 0)
	row := controller.Connection{ID: "one", Start: at, Download: 20, Chains: []string{"PROXY", "node"}}
	initial := historySnapshot(at, row)
	var history History
	history.Observe(initial, at, "installation")
	initial.Connections.Connections[0].Download = 999
	initial.Connections.Connections[0].Chains[0] = "MUTATED"
	history.Observe(historySnapshot(at.Add(time.Second)), at, "installation")
	entries := history.Snapshot()
	if entries[0].Connection.Download != 20 || entries[0].Connection.Chains[0] != "PROXY" {
		t.Fatalf("snapshot mutation changed stored history: %+v", entries[0])
	}
	entries[0].Connection.Download = 888
	entries[0].Connection.Chains[0] = "RETURNED"
	entries[0].ClosedAt = time.Time{}
	again := history.Snapshot()
	if again[0].Connection.Download != 20 || again[0].Connection.Chains[0] != "PROXY" || again[0].ClosedAt.IsZero() {
		t.Fatal("returned entries alias retained history")
	}
}

func TestConnectionHistoryIgnoresDuplicateAndOutOfOrderSuccessfulSamples(t *testing.T) {
	at := time.Unix(1000, 0)
	one := controller.Connection{ID: "one", Start: at}
	var history History
	history.Observe(historySnapshot(at, one), at, "installation")
	history.Observe(historySnapshot(at), at, "installation")
	history.Observe(historySnapshot(at.Add(-time.Second)), at, "installation")
	stale := historySnapshot(at.Add(-2 * time.Second))
	stale.Connections.UploadTotal, stale.Connections.DownloadTotal = 0, 0
	history.Observe(stale, at, "installation")
	if len(history.Snapshot()) != 0 || len(history.active) != 1 {
		t.Fatal("same or older timestamp changed successful baseline")
	}
	history.Observe(historySnapshot(at.Add(time.Second)), at, "installation")
	if entries := history.Snapshot(); len(entries) != 1 || entries[0].Connection.ID != "one" {
		t.Fatal("new successful sample did not observe closure")
	}
	history.Observe(historySnapshot(at.Add(time.Second), one), at, "installation")
	history.Observe(historySnapshot(at.Add(2*time.Second)), at, "installation")
	if len(history.Snapshot()) != 1 {
		t.Fatal("replayed same-time sample reintroduced a closed connection")
	}
}

func TestConnectionHistoryInterruptionsPreserveHistoryWithoutInferringClosures(t *testing.T) {
	at := time.Unix(1000, 0)
	one := controller.Connection{ID: "one", Start: at}
	two := controller.Connection{ID: "two", Start: at}
	for _, state := range []string{"stopped", "uninstalled", "unsupported", "unavailable", "missing-connections"} {
		t.Run(state, func(t *testing.T) {
			var history History
			history.Observe(historySnapshot(at, one, two), at, "installation")
			history.Observe(historySnapshot(at.Add(time.Second), two), at, "installation")
			gap := app.RuntimeSnapshot{State: state, ObservedAt: at.Add(2 * time.Second)}
			if state == "missing-connections" {
				gap.State = "ready"
			}
			history.Observe(gap, at, "")
			if len(history.Snapshot()) != 1 || len(history.active) != 0 {
				t.Fatal("observation gap cleared history or inferred active closures")
			}
			history.Observe(historySnapshot(at.Add(3*time.Second)), at, "installation")
			if len(history.Snapshot()) != 1 {
				t.Fatal("first recovery sample inferred closures across the gap")
			}
			history.Observe(historySnapshot(at.Add(4*time.Second), two), at, "installation")
			history.Observe(historySnapshot(at.Add(5*time.Second)), at, "installation")
			if entries := history.Snapshot(); len(entries) != 2 || entries[0].Connection.ID != "two" {
				t.Fatal("consecutive successful observations after gap did not recover")
			}
		})
	}
}

func TestConnectionHistoryClearsForNewCoreIdentity(t *testing.T) {
	at := time.Unix(1000, 0)
	one := controller.Connection{ID: "one", Start: at}
	two := controller.Connection{ID: "two", Start: at}
	for _, changed := range []string{"pid", "version", "installation", "upload-reset", "download-reset"} {
		t.Run(changed, func(t *testing.T) {
			var history History
			history.Observe(historySnapshot(at, one, two), at, "installation")
			history.Observe(historySnapshot(at.Add(time.Second), two), at, "installation")
			next := historySnapshot(at.Add(2 * time.Second))
			installation := "installation"
			switch changed {
			case "pid":
				next.Service.PID++
			case "version":
				next.RunningVersion = "v1.20.0"
			case "installation":
				installation = "replacement"
			case "upload-reset":
				next.Connections.UploadTotal = 0
			case "download-reset":
				next.Connections.DownloadTotal = 0
			}
			history.Observe(next, at, installation)
			if len(history.Snapshot()) != 0 || history.generation != 1 {
				t.Fatal("new core inherited previous history or closed its active rows")
			}
		})
	}
}

func TestConnectionHistoryFindMatchesIDAndStartAndClearInvalidatesGeneration(t *testing.T) {
	at := time.Unix(1000, 0)
	one := controller.Connection{ID: "same", Start: at.Add(-time.Minute), Download: 100}
	two := controller.Connection{ID: "same", Start: at, Download: 20}
	var history History
	history.Observe(historySnapshot(at, one), at, "installation")
	history.Observe(historySnapshot(at.Add(time.Second), two), at, "installation")
	history.Observe(historySnapshot(at.Add(2*time.Second)), at, "installation")
	if found, ok := history.Rows().Find(one); !ok || found.Connection.Download != 100 {
		t.Fatal("find confused original connection with newer lifetime")
	}
	if found, ok := history.Rows().Find(two); !ok || found.Connection.Download != 20 {
		t.Fatal("find did not retrieve the later lifetime")
	}
	if _, ok := history.Rows().Find(controller.Connection{ID: "same", Start: at.Add(time.Hour)}); ok {
		t.Fatal("find ignored the connection start time")
	}
	if history.generation != 0 {
		t.Fatal("ordinary closures invalidated the core generation")
	}
	history.reset()
	if len(history.Snapshot()) != 0 || history.active != nil || history.observed || history.generation != 1 {
		t.Fatal("clear did not reset history and baseline or invalidate the generation")
	}
}

func TestConnectionHistoryArchivesReusedIDAsSeparateLifetimes(t *testing.T) {
	at := time.Unix(1000, 0)
	one := controller.Connection{ID: "same", Start: at.Add(-time.Minute), Download: 100}
	var history History
	history.Observe(historySnapshot(at, one), at, "installation")
	two := controller.Connection{ID: "same", Start: at.Add(time.Second), Download: 20}
	history.Observe(historySnapshot(at.Add(time.Second), two), at, "installation")
	if entries := history.Snapshot(); len(entries) != 1 || !entries[0].Connection.Start.Equal(one.Start) || entries[0].Connection.Download != 100 {
		t.Fatal("replacement lifetime overwrote the original connection")
	}
	history.Observe(historySnapshot(at.Add(2*time.Second)), at, "installation")
	entries := history.Snapshot()
	if len(entries) != 2 || !entries[0].Connection.Start.Equal(two.Start) || entries[0].Connection.Download != 20 {
		t.Fatal("reused ID did not produce its own closed entry")
	}
	// A previously absent identifier may be observed again and close later.
	three := controller.Connection{ID: "same", Start: at.Add(3 * time.Second), Download: 30}
	history.Observe(historySnapshot(at.Add(3*time.Second), three), at, "installation")
	history.Observe(historySnapshot(at.Add(4*time.Second)), at, "installation")
	if entries := history.Snapshot(); len(entries) != 3 || !entries[0].Connection.Start.Equal(three.Start) {
		t.Fatal("later reuse was deduplicated against an earlier lifetime")
	}
}

func TestConnectionHistoryReappearingLifetimeUpdatesItsExistingEntry(t *testing.T) {
	at := time.Unix(1000, 0)
	one := controller.Connection{ID: "same", Start: at.Add(-time.Minute), Download: 100, Chains: []string{"old-node"}}
	other := controller.Connection{ID: "other", Start: at}
	var history History
	history.Observe(historySnapshot(at, one, other), at, "installation")
	history.Observe(historySnapshot(at.Add(time.Second), other), at, "installation")
	history.Observe(historySnapshot(at.Add(2*time.Second)), at, "installation")
	one.Download, one.Chains = 300, []string{"new-node"}
	history.Observe(historySnapshot(at.Add(3*time.Second), one), at, "installation")
	closedAt := at.Add(4 * time.Second)
	history.Observe(historySnapshot(closedAt), at, "installation")
	entries := history.Snapshot()
	if len(entries) != 2 || entries[0].Connection.ID != "same" || entries[0].Connection.Download != 300 || entries[0].Connection.Chains[0] != "new-node" || !entries[0].ClosedAt.Equal(closedAt) || entries[1].Connection.ID != "other" {
		t.Fatalf("reappearing lifetime was duplicated or failed to update and move to newest: %+v", entries)
	}
	if found, ok := history.Rows().Find(one); !ok || found.Connection.Download != 300 || !found.ClosedAt.Equal(closedAt) {
		t.Fatal("find returned the replaced observation of the same lifetime")
	}
	// A distinct lifetime with the same identifier still gets a separate row.
	two := controller.Connection{ID: "same", Start: at.Add(5 * time.Second)}
	history.Observe(historySnapshot(at.Add(5*time.Second), two), at, "installation")
	history.Observe(historySnapshot(at.Add(6*time.Second)), at, "installation")
	if entries := history.Snapshot(); len(entries) != 3 || !entries[0].Connection.Start.Equal(two.Start) || !entries[1].Connection.Start.Equal(one.Start) {
		t.Fatal("lifetime deduplication removed a distinct connection with the same ID")
	}
}

func TestConnectionHistoryRetainsOnlyNewestFiveHundred(t *testing.T) {
	at := time.Unix(1000, 0)
	var history History
	for i := 0; i < historyLimit+3; i++ {
		current := at.Add(time.Duration(2*i) * time.Second)
		row := controller.Connection{ID: fmt.Sprintf("row-%03d", i), Start: current}
		history.Observe(historySnapshot(current, row), current, "installation")
		history.Observe(historySnapshot(current.Add(time.Second)), current, "installation")
	}
	entries := history.Snapshot()
	if len(entries) != historyLimit || entries[0].Connection.ID != "row-502" || entries[len(entries)-1].Connection.ID != "row-003" {
		t.Fatalf("incorrect retained history boundaries: count=%d first=%s last=%s", len(entries), entries[0].Connection.ID, entries[len(entries)-1].Connection.ID)
	}
	// A single large batch also releases entries beyond the retained limit.
	var rows []controller.Connection
	for i := 0; i < 2*historyLimit; i++ {
		rows = append(rows, controller.Connection{ID: fmt.Sprintf("batch-%04d", i), Start: at})
	}
	history = History{}
	history.Observe(historySnapshot(at, rows...), at, "installation")
	history.Observe(historySnapshot(at.Add(time.Second)), at, "installation")
	if len(history.closed) != historyLimit || cap(history.closed) >= len(rows) {
		t.Fatal("large closure batch retained backing storage for discarded entries")
	}
}

func TestConnectionHistoryDeterministicBatchOrderAndReceiptTimestampFallback(t *testing.T) {
	at := time.Unix(1000, 0)
	var history History
	history.Observe(historySnapshot(time.Time{}, controller.Connection{ID: "z"}, controller.Connection{ID: "a"}), at, "installation")
	closedAt := at.Add(time.Second)
	history.Observe(historySnapshot(time.Time{}), closedAt, "installation")
	entries := history.Snapshot()
	var ids []string
	for _, entry := range entries {
		ids = append(ids, entry.Connection.ID)
		if !entry.ClosedAt.Equal(closedAt) {
			t.Fatal("missing source timestamp did not use receipt timestamp")
		}
	}
	if !reflect.DeepEqual(ids, []string{"a", "z"}) {
		t.Fatalf("unstable same-time closure order: %v", ids)
	}
}
