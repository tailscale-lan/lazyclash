package corestatus

import "github.com/nelvko/lazyclash/internal/app"

// ListSource binds the full read to the currently displayed service. The shell
// can merge newer service metadata without replacing the pinned controller
// source. Only Config may authorize commands. StartedAt is recalibrated on each
// heartbeat, so only the monotonic start time participates in comparisons.
type ListSource struct {
	Config     app.ConfigSource
	Generation string
	PID        int
	Started    uint64
}

func ListSourceOf(s *app.Snapshot) ListSource {
	return ListSource{Config: s.Source, Generation: s.Generation,
		PID: s.Service.PID, Started: s.Service.StartTimestampMonotonic}
}

// A successful list read must belong to the displayed source. Unavailable
// reads can also identify a replacement discovered during the HTTP request.
// A stopped or missing core has no source and supplies its own diagnostic.
func (s ListSource) Changed(state string, actual app.ConfigSource) bool {
	return (state == "ready" || actual != (app.ConfigSource{})) && actual != s.Config
}
