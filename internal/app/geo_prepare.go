package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
)

type GeoPreparation struct {
	Prepared, Present, Skipped, Failed []string `json:",omitempty"`
	Cancelled                          bool     `json:",omitempty"`
	Warning                            string   `json:",omitempty"`
	Diagnostic                         error    `json:"-"`
}

// FileStatus reports the final published outcome for a requested filename.
// Preparation can preserve an existing valid database under a Mihomo alias.
func (p GeoPreparation) FileStatus(name string) download.FileStatus {
	kind := geoFileKind(name)
	matches := func(actual string) bool {
		return actual == name || kind != "" && geoFileKind(actual) == kind
	}
	switch {
	case slices.ContainsFunc(p.Failed, matches):
		return download.FileFailed
	case slices.ContainsFunc(p.Prepared, matches), slices.ContainsFunc(p.Present, matches):
		return download.FileComplete
	case slices.ContainsFunc(p.Skipped, matches):
		return download.FileSkipped
	}
	return ""
}

func (p *GeoPreparation) setWarning(err error) {
	if errors.Is(err, context.Canceled) {
		p.Cancelled = true
	}
	if err != nil && !diag.CancellationOnly(err) {
		// Transport errors or caller-supplied paths need not be public.
		p.Diagnostic = diag.New("diagnostic.geo.prepareIncomplete", "default GEO data preparation is incomplete")
		var cause *diag.Error
		if errors.As(err, &cause) {
			switch cause.Code {
			case "diagnostic.geo.requireStopped", "diagnostic.geo.changed", "diagnostic.profile.serviceChanged":
				p.Diagnostic = cause
			}
		}
		p.Warning = p.Diagnostic.Error()
	}
}

// PrepareDefaultGeo fills missing official assets only for a stopped instance.
// It uses the same transaction as profile changes, so a new service cannot
// observe a partial replacement or consume a file validated under another URL.
func (a *App) PrepareDefaultGeo(ctx context.Context, cfg download.Config, progress func(download.Progress)) (GeoPreparation, error) {
	var result GeoPreparation
	err := a.locked(ctx, func() error {
		var err error
		result, err = a.prepareDefaultGeoLocked(ctx, cfg, progress)
		return err
	})
	result.setWarning(err)
	return result, err
}

// DefaultGeoFiles lists the optional first-install transfers in display order.
func DefaultGeoFiles() []string {
	geoSeedFiles := geodata.Defaults()
	names := make([]string, 0, len(geoSeedFiles))
	for _, asset := range geoSeedFiles {
		names = append(names, asset.Filename)
	}
	return names
}

type geoSeedResult struct {
	name    string
	present bool
	skipped bool
	err     error
	hash    string
	file    download.Progress
}

func (a *App) prepareDefaultGeoLocked(ctx context.Context, cfg download.Config, progress func(download.Progress)) (GeoPreparation, error) {
	var result GeoPreparation
	if progress != nil {
		progress(download.Progress{Stage: "geodata"})
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	m, deployed, err := a.loadCurrent()
	if err != nil {
		return result, err
	}
	status, err := a.profileServiceStatus(ctx)
	if err != nil {
		return result, err
	}
	if !serviceStopped(status) {
		return result, diag.New("diagnostic.geo.requireStopped", "stop the service before preparing default GEO data")
	}
	sources, err := mihomo.GeoSources(deployed.raw)
	if err != nil {
		return result, err
	}
	defaults, err := mihomo.GeoSources([]byte("{}"))
	if err != nil {
		return result, err
	}
	_, _, live := a.paths()
	before, err := hashGeoFiles(ctx, live)
	if err != nil {
		return result, err
	}
	stage, err := os.MkdirTemp(a.Home, geoStagePrefix)
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(stage)
	if err := os.WriteFile(filepath.Join(stage, "owner"), []byte(geoStageOwner), 0600); err != nil {
		return result, err
	}
	// Download workers never write into the live runtime. Keep the existing
	// caller progress contract (including CLI writers) single-threaded.
	var progressMu sync.Mutex
	report := func(p download.Progress) {
		if progress != nil {
			progressMu.Lock()
			defer progressMu.Unlock()
			progress(p)
		}
	}
	geoSeedFiles := geodata.Defaults()
	outcomes := make([]geoSeedResult, len(geoSeedFiles))
	var workers sync.WaitGroup
	for i, asset := range geoSeedFiles {
		file := download.Progress{Stage: "geodata", Detail: asset.Filename}
		if sources[asset.Kind] != defaults[asset.Kind] {
			outcomes[i].skipped = true
			file.FileStatus = download.FileSkipped
			report(file)
			continue
		}
		workers.Go(func() {
			observe := func(p download.Progress) {
				file.Downloaded, file.Total, file.BytesPerSecond = p.Downloaded, p.Total, p.BytesPerSecond
				report(file)
			}
			outcome := a.stageGeoSeed(ctx, asset.Kind, asset.Filename, live, stage, before, m.GeoSources[asset.Kind] == sources[asset.Kind], cfg, observe)
			if outcome.err == nil && !outcome.present {
				outcome.hash, outcome.err = fileDigest(filepath.Join(stage, outcome.name))
			}
			var transport *download.Error
			switch {
			case errors.Is(outcome.err, context.Canceled):
				file.FileStatus = download.FileCancelled
			case errors.Is(outcome.err, context.DeadlineExceeded), errors.As(outcome.err, &transport) && transport.Kind == "timeout":
				file.FileStatus = download.FileTimedOut
			case outcome.err != nil:
				file.FileStatus = download.FileFailed
			case outcome.present:
				file.FileStatus = download.FileComplete
			default:
				file.FileStatus = download.FileStaged
			}
			file.BytesPerSecond = 0
			outcome.file = file
			outcomes[i] = outcome
			report(file)
		})
	}
	workers.Wait()
	c := &geoCandidate{Data: stage, Before: before, After: maps.Clone(before), Sources: make(map[string]string)}
	maps.Copy(c.Sources, m.GeoSources)
	var completed []string
	var failures []error
	for i, outcome := range outcomes {
		asset := geoSeedFiles[i]
		switch {
		case outcome.skipped:
			result.Skipped = append(result.Skipped, asset.Filename)
		case errors.Is(outcome.err, context.Canceled):
			result.Cancelled = true
		case outcome.err != nil:
			result.Failed = append(result.Failed, asset.Filename)
			failures = append(failures, diag.New("diagnostic.geo.assetFailed", "could not prepare default GEO data for %s", asset.Filename))
		case outcome.present:
			result.Present = append(result.Present, outcome.name)
		default:
			for name := range c.After {
				if geoFileKind(name) == asset.Kind {
					delete(c.After, name)
				}
			}
			c.After[outcome.name] = outcome.hash
			c.Sources[asset.Kind] = sources[asset.Kind]
			completed = append(completed, outcome.name)
		}
	}
	if len(completed) != 0 {
		// Cancellation stops transfer; an asset whose download and validation
		// already completed is independently published and reported.
		publishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		err := a.publishPreparedGeo(publishCtx, deployed.target, m, deployed.raw, status, c)
		final := download.FileComplete
		if err != nil {
			final = download.FileFailed
			result.Failed = append(result.Failed, completed...)
			slices.Sort(result.Failed)
			// Preserve the transaction diagnostic ahead of individual transfer errors.
			failures = append([]error{err}, failures...)
		} else {
			result.Prepared = completed
		}
		for _, outcome := range outcomes {
			if outcome.file.FileStatus == download.FileStaged {
				outcome.file.FileStatus = final
				report(outcome.file)
			}
		}
	}
	return result, errors.Join(append(failures, ctx.Err())...)
}

// Mihomo selects the first recognized alias in directory order. If an earlier
// alias is broken, promote a later valid one and discard the obsolete aliases.
func (a *App) stageGeoSeed(ctx context.Context, kind, canonical, live, stage string, before map[string]string, trusted bool, cfg download.Config, progress func(download.Progress)) geoSeedResult {
	if trusted {
		var names []string
		for name := range before {
			if geoFileKind(name) == kind {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		for i, name := range names {
			if err := geodata.Validate(ctx, kind, filepath.Join(live, name)); err == nil {
				if i == 0 {
					return geoSeedResult{name: name, present: true}
				}
				return geoSeedResult{name: name, err: copyGeoForSwitch(ctx, live, stage, stage, name, before[name], -1, -1)}
			}
			if err := ctx.Err(); err != nil {
				return geoSeedResult{err: err}
			}
		}
	}
	if a.Bundle != nil && a.Bundle.HasGeo(kind) {
		return geoSeedResult{name: canonical, err: a.Bundle.ExtractGeo(ctx, kind, filepath.Join(stage, canonical), progress)}
	}
	download := a.DownloadGeo
	if download == nil {
		download = geodata.Download
	}
	return geoSeedResult{name: canonical, err: download(ctx, kind, filepath.Join(stage, canonical), cfg, progress)}
}
