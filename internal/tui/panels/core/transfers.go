// Package core tracks installation progress and presents core management state.
package core

import (
	"slices"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
)

const StallTimeout = 10 * time.Second

type File struct {
	download.Progress
	sampling, LastData time.Time
	baseBytes          int64
	ETASeconds         float64
}

type Transfers struct {
	Files                       []File
	Rates                       Rates
	GeoStarted, ArchiveComplete bool
	Started, Stopped            time.Time
	Previous                    time.Duration
	Retryable                   bool
	version, asset              string
}

func (s Transfers) Start(plan app.InstallPlan, now time.Time) Transfers {
	next := Transfers{Started: now, version: plan.Release.Version, asset: plan.Release.Asset}
	if s.Retryable && plan.Local == "" && next.version == s.version && next.asset == s.asset {
		next.Previous = s.Elapsed(now)
	}
	return next
}

func (s Transfers) Elapsed(now time.Time) time.Duration {
	if s.Started.IsZero() {
		return s.Previous
	}
	if !s.Stopped.IsZero() {
		now = s.Stopped
	}
	return s.Previous + max(0, now.Sub(s.Started))
}

func (f File) Name() string {
	if f.Stage == "download" {
		return "Mihomo"
	}
	return f.Detail
}

func (s Transfers) File(name string) File {
	for _, f := range s.Files {
		if f.Name() == name {
			return f
		}
	}
	return File{}
}

// GEO workers may report progress while the UI renders an earlier snapshot.
func (s Transfers) Observe(p download.Progress, now time.Time) Transfers {
	switch p.Stage {
	case "geodata":
		s.GeoStarted, s.ArchiveComplete = true, true
		if p.Detail == "" {
			return s
		}
	case "download":
		s.Rates = s.Rates.observe(p, now)
	case "extract", "verify", "done":
		s.ArchiveComplete = true
		return s
	default:
		return s
	}
	next := File{Progress: p, sampling: now, LastData: now, baseBytes: p.Downloaded}
	s.Files = slices.Clone(s.Files)
	for i, old := range s.Files {
		if old.Name() != next.Name() {
			continue
		}
		if p.Downloaded == old.Downloaded {
			next.sampling, next.LastData, next.baseBytes = old.sampling, old.LastData, old.baseBytes
			if next.BytesPerSecond == 0 {
				next.BytesPerSecond = old.BytesPerSecond
			}
		} else if old.Downloaded > 0 && p.Downloaded > old.Downloaded && now.Sub(old.LastData) < StallTimeout {
			next.sampling, next.baseBytes = old.sampling, old.baseBytes
		}
		// Exclude any resumed prefix and time spent waiting for the first bytes.
		window := next.LastData.Sub(next.sampling)
		if window >= 3*time.Second && next.Downloaded > next.baseBytes {
			next.BytesPerSecond = float64(next.Downloaded-next.baseBytes) / window.Seconds()
			remaining := float64(next.Total-next.Downloaded) / next.BytesPerSecond
			// Once visible, keep updating the estimate through the end of this transfer.
			if next.FileStatus == "" && remaining > 0 && (remaining >= 30 || old.Total == next.Total && old.ETASeconds > 0) {
				next.ETASeconds = remaining
			}
		}
		s.Files[i] = next
		return s
	}
	s.Files = append(s.Files, next)
	return s
}
