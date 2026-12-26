package app

import (
	"context"
	"errors"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/profile"
)

func profileDownloadChanged() error {
	return diag.New("diagnostic.profile.downloadChanged", "the installation or subscription source changed")
}

// Bind a download to the source it read. A refresh advances UpdatedAt even
// when its response has the same YAML but different quota or title headers.
type profileDownloadTarget struct {
	installation, id, address, userAgent, revision string
	updatedAt                                      time.Time
	proxyUpdates                                   bool
}

func downloadTarget(installation, id string, record profile.Record) profileDownloadTarget {
	return profileDownloadTarget{
		installation: installation, id: id, address: record.Address,
		userAgent: record.UserAgent, revision: record.Spec.Revision, updatedAt: record.UpdatedAt.UTC(), proxyUpdates: record.ProxyUpdates,
	}
}

type profileSourceUpdate struct {
	target             profileDownloadTarget
	address, userAgent string
	proxyUpdates       bool
	changeAddress      bool
	settings           *ProfileSettings
}

type ProfileRefreshResult struct {
	RetriedThroughMihomo bool
}

// Refresh updates the saved source when no route feedback is needed.
func (a *App) Refresh(ctx context.Context, reference string) error {
	_, err := a.RefreshProfile(ctx, reference)
	return err
}

// RefreshProfile checks selection and overrides again when the source is ready;
// they may have changed during the download.
func (a *App) RefreshProfile(ctx context.Context, reference string) (ProfileRefreshResult, error) {
	return a.refreshProfile(ctx, reference, nil)
}

func (a *App) refreshProfile(ctx context.Context, reference string, batchTarget *profileDownloadTarget) (ProfileRefreshResult, error) {
	var request profileSourceUpdate
	err := a.locked(ctx, func() error {
		m, _, err := a.profileImportTarget()
		if err != nil {
			return err
		}
		index, err := a.library().LoadIndex()
		if err != nil {
			return err
		}
		id := reference
		if batchTarget == nil {
			id, err = index.ResolveID(reference)
			if err != nil {
				return err
			}
		}
		entry, ok := index.PrepareDownload(id)
		if !ok {
			return diag.New("diagnostic.profile.chooseUpdate", "choose a saved profile to update")
		}
		target := downloadTarget(m.ID, id, entry)
		if batchTarget != nil && target != *batchTarget {
			return profileDownloadChanged()
		}
		userAgent := entry.UserAgent
		if !profile.IsRemoteSource(entry.Address) {
			userAgent = ""
		}
		request = profileSourceUpdate{target: target, address: entry.Address, userAgent: userAgent, proxyUpdates: entry.ProxyUpdates}
		_, err = a.library().ReadSource(id, entry.Spec.Revision)
		return err
	})
	if err != nil {
		return ProfileRefreshResult{}, err
	}
	return a.downloadProfileUpdate(ctx, request)
}

func (a *App) downloadProfileUpdate(ctx context.Context, request profileSourceUpdate) (ProfileRefreshResult, error) {
	download, err := a.fetchProfileSource(ctx, request)
	if err != nil {
		return ProfileRefreshResult{}, err
	}
	err = a.locked(ctx, func() error {
		m, target, err := a.profileImportTarget()
		if err != nil {
			return err
		}
		id := request.target.id
		lib, old, err := a.library().LoadForRefresh(id)
		if err != nil {
			return err
		}
		previous, ok := lib.Profiles[id]
		if !ok || downloadTarget(m.ID, id, previous) != request.target || !download.source.StillAvailable(request.address) {
			return profileDownloadChanged()
		}
		if request.settings != nil {
			if profileSettings(id, previous).reviewed != request.settings.reviewed {
				return profileSettingsChanged()
			}
			request.settings.applyMetadata(&lib)
		}
		revision, removeCandidate, err := a.library().StageSource(id, previous.Spec.Revision, download.source.Raw)
		if err != nil {
			return err
		}
		defer removeCandidate()
		entry := lib.Profiles[id]
		entry.Spec.Revision, entry.UpdatedAt = revision, time.Now().UTC()
		entry.Spec.Source = string(download.source.Raw)
		entry.Quota = profile.ParseQuota(download.source.Headers)
		entry.Address, entry.UserAgent = request.address, request.userAgent
		lib.Profiles[id] = entry
		if entry.NameSource != profile.NameCustom {
			if request.changeAddress {
				lib.SetName(id, profile.ResolveName("", download.source.Headers, request.address))
			} else if name := profile.ProviderName(download.source.Headers); name != "" {
				lib.SetName(id, profile.NameCandidate{Name: name, Source: profile.NameProvider})
			}
		}
		// Validate the candidate against the latest saved edits. Publishing
		// the source and runtime in one transaction preserves both on error.
		return a.commitProfileEdit(ctx, lib, old, id, previous, m, target)
	})
	return ProfileRefreshResult{RetriedThroughMihomo: download.retried && err == nil}, err
}

type ProfileRefreshSummary struct {
	Updated              int
	Failed               int
	RetriedThroughMihomo int
}

// RefreshAllProfiles commits each profile independently, preserving successful
// downloads if another fails. Cancellation stops the remaining downloads.
func (a *App) RefreshAllProfiles(ctx context.Context) (ProfileRefreshSummary, error) {
	var summary ProfileRefreshSummary
	type item struct {
		name   string
		target profileDownloadTarget
	}
	var batch []item
	err := a.locked(ctx, func() error {
		m, _, err := a.profileImportTarget()
		if err != nil {
			return err
		}
		index, err := a.library().LoadIndex()
		if err != nil {
			return err
		}
		for _, id := range index.OrderedProfileIDs() {
			record, _ := index.PrepareDownload(id)
			batch = append(batch, item{record.Name, downloadTarget(m.ID, id, record)})
		}
		return nil
	})
	if err != nil {
		return summary, err
	}
	var failures []error
	for _, entry := range batch {
		if err := ctx.Err(); err != nil {
			return summary, errors.Join(append(failures, err)...)
		}
		if result, err := a.refreshProfile(ctx, entry.target.id, &entry.target); err != nil {
			if ctx.Err() != nil && diag.CancellationOnly(err) {
				return summary, errors.Join(append(failures, err)...)
			}
			summary.Failed++
			failures = append(failures, diag.New("diagnostic.profile.namedError", "%s: %w", profile.DisplayName(entry.name, entry.target.id), err))
		} else {
			summary.Updated++
			if result.RetriedThroughMihomo {
				summary.RetriedThroughMihomo++
			}
		}
	}
	return summary, errors.Join(failures...)
}
