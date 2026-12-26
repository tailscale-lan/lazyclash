package app

import (
	"context"
	"net/url"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/profile"
)

type ProfileInfo struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Description  string    `json:"description,omitempty"`
	NameSource   string    `json:"name_source"`
	NameBase     string    `json:"name_base"`
	Core         string    `json:"core"`
	Kind         string    `json:"kind"`
	Origin       string    `json:"origin"`
	UpdatedAt    time.Time `json:"updated_at"`
	Pending      bool      `json:"pending"`
	Validated    bool      `json:"validated"`
	HasOverrides bool      `json:"has_overrides"`
	EditNotices  int       `json:"edit_notices,omitempty"`

	ValidationFailure profile.ValidationFailure `json:"validation_failure,omitzero"`
	Quota             *profile.Quota            `json:"quota,omitempty"`
}

func (a *App) profileInfo(lib profile.Library, name string, m manifest) (ProfileInfo, error) {
	entry, ok := lib.Profiles[name]
	if !ok {
		return ProfileInfo{}, diag.New("diagnostic.profile.missing", "profile does not exist")
	}
	info := ProfileInfo{
		ID: name, Name: entry.Name, Description: entry.Description,
		NameSource: entry.NameSource, NameBase: entry.NameBase,
		Core: entry.Spec.Core, UpdatedAt: entry.UpdatedAt,
		Kind: "local", Origin: "Local file",
		HasOverrides: entry.Spec.Overrides != "",
	}
	if quota := entry.Quota; quota != (profile.Quota{}) {
		info.Quota = &quota
	}
	if address, err := url.Parse(entry.Address); err == nil && (address.Scheme == "http" || address.Scheme == "https") {
		info.Kind, info.Origin = "remote", address.Hostname()
	}
	if m.Applied == name {
		record, _, err := a.recipeRecord(lib, name)
		info.Pending = err != nil || m.Build == nil || m.Build.fingerprint() != record.fingerprint()
		if !info.Pending {
			// A published generation already passed validation. An older
			// cached failure can reappear when a DNS policy is reverted.
			info.Validated, info.EditNotices = true, m.EditNotices
			return info, nil
		}
	}
	if entry.ValidatedGlobal == m.validationStamp(lib.Global) {
		info.Validated, info.ValidationFailure = entry.Validated, entry.ValidationFailure
		info.EditNotices = entry.EditNotices
	}
	return info, nil
}

func (a *App) ListProfiles(ctx context.Context) ([]ProfileInfo, error) {
	out := []ProfileInfo{}
	err := a.locked(ctx, func() error {
		lib, m, err := a.profileLibrary()
		if err != nil {
			return err
		}
		for _, name := range lib.OrderedProfileIDs() {
			info, err := a.profileInfo(lib, name, m)
			if err != nil {
				return err
			}
			out = append(out, info)
		}
		return nil
	})
	return out, err
}

func (a *App) ProfileDetails(ctx context.Context, name string) (ProfileInfo, error) {
	var info ProfileInfo
	err := a.locked(ctx, func() error {
		lib, m, err := a.profileLibrary()
		if err != nil {
			return err
		}
		id, err := lib.ResolveID(name)
		if err != nil {
			return err
		}
		info, err = a.profileInfo(lib, id, m)
		return err
	})
	return info, err
}
