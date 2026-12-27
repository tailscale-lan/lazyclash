package downloads

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

type Backend interface {
	CheckUpdate(context.Context, mihomo.Channel, download.Config) (app.CoreUpdateCheck, error)
	ResolveRelease(context.Context, string, download.Config) (release.Info, error)
	TestReleaseFile(context.Context, release.Info, download.Config) error
}

// These stable state values are independent of the labels shown to the user.
const (
	NotTested     = "Not tested"
	Testing       = "Testing"
	NotApplicable = "Not applicable"
	Passed        = "Passed"
	Failed        = "Failed"
)

type Check struct{ Status, Detail string }

type Checks struct {
	Version, File Check
	Release       release.Info
	Pending       int
	Details       bool
}

type Result struct {
	ID      uint64
	Kind    string
	Release release.Info
	Err     error
}

// Start checks version metadata and any known release file concurrently.
// Both commands capture the selected route by value.
func (c *Checks) Start(ctx context.Context, backend Backend, id uint64, selection string, r release.Info, cfg download.Config, locale i18n.Localizer) (version, file tea.Cmd) {
	c.Version = Check{Status: Testing}
	c.File = Check{Status: NotApplicable, Detail: locale.T("wizard.network.resolve_file")}
	c.Pending = 1
	c.Release = r
	version = func() tea.Msg {
		target := selection
		if selection == "latest" {
			check, err := backend.CheckUpdate(ctx, mihomo.ChannelStable, cfg)
			if err != nil {
				return Result{ID: id, Kind: "version", Err: err}
			}
			if check.LatestVersion == "" {
				return Result{ID: id, Kind: "version", Err: diag.New("diagnostic.release.versionChoice", "choose latest or a stable Rain Core version such as v1.19.35-rain.2")}
			}
			target = check.LatestVersion
		}
		resolved, err := backend.ResolveRelease(ctx, target, cfg)
		return Result{ID: id, Kind: "version", Release: resolved, Err: err}
	}
	if r.Asset != "" {
		c.File = Check{Status: Testing}
		c.Pending++
		file = fileCmd(ctx, backend, id, r, cfg)
	}
	return version, file
}

func fileCmd(ctx context.Context, backend Backend, id uint64, r release.Info, cfg download.Config) tea.Cmd {
	return func() tea.Msg {
		err := backend.TestReleaseFile(ctx, r, cfg)
		return Result{ID: id, Kind: "file", Release: r, Err: err}
	}
}

// Accept accounts for late file replies but only shows results for the
// currently resolved release. The owner has already verified the job ID.
func (m *Model) Accept(ctx context.Context, backend Backend, v Result, locale i18n.Localizer) tea.Cmd {
	c := &m.Checks
	c.Pending--
	status := Check{Status: Passed}
	if v.Err != nil {
		status = Check{Status: Failed, Detail: layout.Clean(locale.Error(v.Err))}
	}
	var cmd tea.Cmd
	if v.Kind == "version" {
		c.Version = status
		if v.Err == nil {
			c.Version.Detail = locale.T("wizard.network.resolved", v.Release.Version)
			different := c.Release != v.Release
			c.Release = v.Release
			if different || c.File.Status == NotApplicable {
				c.File = Check{Status: Testing, Detail: v.Release.Asset}
				c.Pending++
				cmd = fileCmd(ctx, backend, v.ID, v.Release, m.Saved.WithRoute(m.Draft))
			}
		}
	} else if v.Release == c.Release {
		if v.Err == nil {
			status.Detail = v.Release.Asset
		} else {
			status.Detail = locale.T("wizard.network.asset", v.Release.Asset, status.Detail)
		}
		c.File = status
	}
	if c.Pending <= 0 {
		c.Details = c.Version.Status == Failed || c.File.Status == Failed
	}
	return cmd
}
