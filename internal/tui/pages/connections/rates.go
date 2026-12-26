package connections

import (
	"math"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

type Rate struct {
	Upload, Download int64
	Valid            bool
}

// Rates is an immutable view of speeds from one pair of consecutive samples.
type Rates struct {
	values map[string]Rate
}

func (s Rates) record(previous, current *controller.Connection, elapsed time.Duration) {
	if elapsed <= 0 || previous.Upload < 0 || previous.Download < 0 || current.Upload < previous.Upload || current.Download < previous.Download {
		return
	}
	s.values[current.ID] = Rate{
		Upload:   connectionBytesPerSecond(current.Upload-previous.Upload, elapsed),
		Download: connectionBytesPerSecond(current.Download-previous.Download, elapsed),
		Valid:    true,
	}
}

func (s Rates) For(id string) Rate {
	if value, found := s.values[id]; found && value.Valid {
		return value
	}
	return Rate{Upload: -1, Download: -1}
}

func connectionBytesPerSecond(delta int64, elapsed time.Duration) int64 {
	value := float64(delta) / elapsed.Seconds()
	if value >= float64(math.MaxInt64) {
		return math.MaxInt64
	}
	return int64(value)
}
