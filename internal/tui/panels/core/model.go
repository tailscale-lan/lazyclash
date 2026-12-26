package core

import (
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/textinput"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type RemovalTarget struct {
	Settings    app.RuntimeSettings
	ServiceName string
	Scope       string
}

const SourceID = "version"

type Step string

const (
	Manage     Step = "Core"
	Remove     Step = "RemoveCore"
	Source     Step = "Version"
	Confirm    Step = "Confirm"
	Installing Step = "Installing"
	Result     Step = "Result"
)

// Model holds the current installation, replacement, upgrade or removal flow.
type Model struct {
	RemovalTarget                    RemovalTarget
	Upgrading, UpgradeCancelled      bool
	UpgradeCheck                     app.CoreUpdateCheck
	UpdateCheck                      app.CoreUpdateCheck
	UpgradeResult                    app.CoreUpgradeResult
	RefreshError                     string
	StartRequest                     uint64 // Service operation started from this installation result.
	StartError                       string
	Open, Inline                     bool
	Replacing                        bool
	Step                             Step
	Focus                            string
	Controls                         []string
	Scroll                           int
	Reveal, ResizeNotice             bool
	LocalMode, Specific, Reinstall   bool
	InstallRequested                 bool
	InstallCancelled                 bool // Show the acknowledged cancellation on the inline setup form.
	Version, Local                   textinput.Model
	Release                          release.Info
	Plan                             app.InstallPlan
	Result                           app.InstallResult
	Progress                         download.Progress
	Transfers                        Transfers
	Logs                             []string
	Details, Cancelling              bool
	Problem, FailedKind, FailedStage string
	CachedRelease                    release.Info
	CachedSelection                  string
}

func New() Model {
	return Model{
		Step: Manage, Focus: "continue",
		Version: widget.NewTextInput("v1.19.35-rain.2"),
		Local:   widget.NewTextInput("/absolute/path/to/mihomo"),
	}
}

func (w *Model) Selection() string {
	if w.Specific {
		return strings.TrimSpace(w.Version.Value())
	}
	return "latest"
}

func (w *Model) ReadingStatus() bool {
	return w.Step == Installing && !w.Transfers.Stopped.IsZero()
}

func (w *Model) SelectSource(source string) {
	w.Local.Blur()
	w.Version.Blur()
	w.LocalMode, w.Specific = source == "local", source == "specific"
	w.Reinstall, w.InstallRequested = false, false
	w.Release, w.Plan = release.Info{}, app.InstallPlan{}
	w.Problem, w.FailedKind = "", ""
	w.Focus, w.Scroll, w.Reveal = SourceID, 0, true
	switch source {
	case "specific":
		w.Focus = "version-input"
	case "local":
		w.Focus = "local"
	}
}

func (w *Model) SourceReady(downloadUnavailable bool) bool {
	switch {
	case w.LocalMode:
		return filepath.IsAbs(strings.TrimSpace(w.Local.Value()))
	case downloadUnavailable:
		return false
	case w.Specific:
		return strings.TrimSpace(w.Version.Value()) != ""
	default:
		return true
	}
}

func (w *Model) UpgradeAvailable() bool {
	check := w.UpgradeCheck
	return !check.CheckedAt.IsZero() && check.Status == mihomo.UpdateAvailable && check.Channel == mihomo.ChannelStable
}

func (w *Model) Downloading() bool {
	return w.Progress.Stage == "download" && !w.LocalMode && w.Plan.Local == ""
}

func (w *Model) Installed() bool {
	// Online installation starts GeoData after committing the core. A local
	// install reports done here, while an online archive also reports done
	// before the executable has been deployed.
	switch w.Step {
	case Installing:
		return w.Transfers.GeoStarted || w.Plan.Local != "" && w.Progress.Stage == "done"
	case Result:
		return w.Problem == ""
	}
	return false
}

func (w *Model) ShowSummary() bool {
	// Keep all diagnostics and the individual outcomes immediately visible
	// if optional files need attention.
	if geo := w.Result.GeoData; w.Step == Result && geo != nil &&
		(geo.Cancelled || geo.Warning != "" || len(geo.Failed) > 0 || len(geo.Skipped) > 0) {
		return false
	}
	return w.Step != Confirm || w.Plan.BlockedReason != ""
}
