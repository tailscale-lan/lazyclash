package tui

import (
	"context"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
)

type snapshotReader interface {
	Snapshot(context.Context) (app.Snapshot, error)
}

const stateRefreshTimeout = 8 * time.Second

// A write can commit while its caller is cancelling. Give the follow-up
// reads a shared, bounded lifetime independent of the write.
func afterActionContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), stateRefreshTimeout)
}

func snapshotAfterAction(ctx context.Context, reader snapshotReader) (app.Snapshot, error) {
	read, cancel := afterActionContext(ctx)
	defer cancel()
	return reader.Snapshot(read)
}

// Only the writer knows whether a change committed. Neither a later read
// nor a failed follow-up (such as desktop proxy sync) can undo that receipt.
type saveOutcome struct {
	committed    bool
	snapshot     *app.Snapshot
	refreshError error
}

func observedSave(committed bool, snapshot app.Snapshot, err error) saveOutcome {
	out := saveOutcome{committed: committed, refreshError: err}
	if err == nil {
		out.snapshot = &snapshot
	}
	return out
}

func observeSave(ctx context.Context, reader snapshotReader, committed bool) saveOutcome {
	snapshot, err := snapshotAfterAction(ctx, reader)
	return observedSave(committed, snapshot, err)
}

// Reconcile only after the owning workflow has accepted the job ID.
// A zero outcome is a message that did not request a fresh observation.
func (m *Model) reconcileSave(out saveOutcome) {
	if out.snapshot != nil {
		m.adoptSnapshot(*out.snapshot)
	} else if out.refreshError != nil {
		m.markOperationStateUnknown()
	}
}
