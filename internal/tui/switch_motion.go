package tui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

const (
	switchDuration = 180 * time.Millisecond
	switchImageFPS = 120 // Also the renderer ceiling. Only graphical switches tick this fast.
)

// Only the visual position lives here. Input always uses the current draft or
// observed value, even when a second activation reverses an unfinished slide.
type switchSlide struct {
	id                 string
	start              time.Time
	from, to, position float64
}

type switchMotion struct {
	slides []switchSlide
	due    time.Time       // One outstanding tick shared by the visible switches.
	locked []layout.Region // Visual-only tracks. Disabled tracks have no action ID.
}

type switchTick struct{ due, at time.Time }

func (s switchMotion) position(id string) *float64 {
	for i := range s.slides {
		if s.slides[i].id == id {
			return &s.slides[i].position
		}
	}
	return nil
}

func (m *Model) animateSwitch(id string, on bool) {
	if m.lowColor() || m.blurred || m.quitting {
		return
	}
	to := 0.0
	if on {
		to = 1
	}
	from := 1 - to
	s := &m.switchMotion
	next := make([]switchSlide, 0, len(s.slides)+1)
	for _, slide := range s.slides {
		if slide.id == id {
			from = slide.position
		} else {
			next = append(next, slide)
		}
	}
	if from != to {
		next = append(next, switchSlide{id: id, start: time.Now(), from: from, to: to, position: from})
	}
	s.slides = next
}

func (m *Model) observedPageSwitch(id string) (bool, bool) {
	if m.page == "overview" {
		v := networkview.State{Snapshot: m.snapshot, Locale: m.locale, StateUnavailable: !m.snapshotReady || m.snapshotStale}
		return v.SliderValue(id)
	}
	return m.observedSettingsSwitch(id)
}

func (m *Model) switchSlideObsolete(slide switchSlide) bool {
	if !m.targetVisible(slide.id) && !visibleTarget(m.switchMotion.locked, slide.id) {
		return true
	}
	if (m.page != "settings" && m.page != "overview") || m.dashboardDimmed() {
		return false // Dialogs edit local drafts.
	}
	// A newer background observation can supersede the save mid-slide.
	on, known := m.observedPageSwitch(slide.id)
	return !known || on != (slide.to == 1)
}

// Retire slides when a dialog closes or a switch scrolls out of view.
// A temporary input lock alone does not end the animation.
func (m *Model) syncSwitchMotion() tea.Cmd {
	s := &m.switchMotion
	if slices.ContainsFunc(s.slides, m.switchSlideObsolete) {
		s.slides = slices.DeleteFunc(slices.Clone(s.slides), m.switchSlideObsolete)
		// A partially covered control can still have visible cells.
		m.renderLayout()
	}
	if len(s.slides) == 0 || m.lowColor() || m.blurred || m.quitting {
		// The frame still owns its locked switch cells until the next layout.
		s.slides, s.due = nil, time.Time{}
		return nil
	}
	if !s.due.IsZero() {
		return nil
	}
	now := time.Now()
	frame := m.switchFrameInterval()
	var due time.Time
	for _, slide := range s.slides {
		// Keep frame times relative to the start so slow renders skip frames.
		elapsed := now.Sub(slide.start)
		next := slide.start.Add(min(switchDuration, (elapsed/frame+1)*frame))
		if due.IsZero() || next.Before(due) {
			due = next
		}
	}
	s.due = due
	return tea.Tick(time.Until(due), func(time.Time) tea.Msg {
		return switchTick{due: due, at: time.Now()}
	})
}

func (m *Model) switchFrameInterval() time.Duration {
	if m.switchGraphics.available() {
		return time.Second / switchImageFPS
	}
	if m.switchGlyphs.capsule() {
		return 18 * time.Millisecond
	}
	return time.Second / 60
}

// Accelerate and brake for the outer fifths of the slide, independently
// of how often the terminal can display an intermediate position.
func capsuleProgress(t float64) float64 {
	const ramp = 0.2
	const speed = 1 / (1 - ramp)
	switch {
	case t < ramp:
		return speed * t * t / (2 * ramp)
	case t > 1-ramp:
		return 1 - speed*(1-t)*(1-t)/(2*ramp)
	default:
		return speed * (t - ramp/2)
	}
}

func (m *Model) advanceSwitchMotion(tick switchTick) tea.Cmd {
	s := &m.switchMotion
	if s.due.IsZero() || tick.due != s.due {
		return nil
	}
	s.due = time.Time{}
	next := make([]switchSlide, 0, len(s.slides))
	for _, slide := range s.slides {
		t := max(0, float64(tick.at.Sub(slide.start))/float64(switchDuration))
		if t >= 1 {
			continue
		}
		progress := t * t * (3 - 2*t)
		if m.switchGraphics.available() || m.switchGlyphs.capsule() {
			progress = capsuleProgress(t)
		}
		slide.position = slide.from + (slide.to-slide.from)*progress
		next = append(next, slide)
	}
	s.slides = next
	m.renderLayout()
	return m.syncSwitchMotion()
}
