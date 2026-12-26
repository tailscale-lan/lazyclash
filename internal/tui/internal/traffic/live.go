package traffic

import (
	"time"

	"github.com/nelvko/lazyclash/internal/app"
)

// SameProcess rejects a sample from a previous service even after PID reuse.
// Reloading configuration does not change the identity of the process.
func SameProcess(s *app.Snapshot, r *app.RuntimeSnapshot) bool {
	a, b := s.Service, r.Service
	return s.Installed && s.ServiceError == "" && a.Active && a.PID == b.PID &&
		a.StartTimestampMonotonic == b.StartTimestampMonotonic && a.Restarts == b.Restarts
}

// Latest checks the traffic timestamp, not the time of the latest heartbeat,
// memory reading or connection list. A measured zero is a valid sample.
func Latest(s *app.Snapshot, r *app.RuntimeSnapshot, history []Point, now time.Time) (Point, bool) {
	if !SameProcess(s, r) || r.State != "ready" || r.Error != "" || r.TrafficError != "" || r.Traffic == nil || len(history) == 0 {
		return Point{}, false
	}
	if now.IsZero() {
		now = time.Now()
	}
	last := history[len(history)-1]
	return last, last.Valid && !last.At.After(now) && now.Sub(last.At) <= MaxGap
}
