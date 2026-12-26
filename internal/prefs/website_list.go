package prefs

import (
	"context"
	"slices"

	"github.com/nelvko/lazyclash/internal/diag"
)

// WebsiteList edits the ordered probe targets stored in an instance's preferences.
type WebsiteList struct {
	Home, SettingsDir string
}

func (l WebsiteList) Add(ctx context.Context, site Website) ([]Website, error) {
	site, err := site.Normalized()
	if err != nil {
		return nil, err
	}
	var updated []Website
	err = Edit(ctx, l.Home, l.SettingsDir, func(p *Values) error {
		sites := p.Sites()
		if err := checkUniqueWebsite(sites, site); err != nil {
			return err
		}
		updated = append(sites, site)
		p.Websites = updated
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (l WebsiteList) Update(ctx context.Context, original, replacement Website) ([]Website, error) {
	return l.editAt(ctx, original, func(sites []Website, i int) ([]Website, error) {
		site, err := replacement.Normalized()
		if err != nil {
			return nil, err
		}
		others := slices.Delete(sites, i, i+1)
		if err := checkUniqueWebsite(others, site); err != nil {
			return nil, err
		}
		return slices.Insert(others, i, site), nil
	})
}

func (l WebsiteList) Remove(ctx context.Context, site Website) ([]Website, error) {
	return l.editAt(ctx, site, func(sites []Website, i int) ([]Website, error) {
		return slices.Delete(sites, i, i+1), nil
	})
}

// Relocate resolves both ends of a drag against the same saved list.
func (l WebsiteList) Relocate(ctx context.Context, site, neighbor Website, after bool) ([]Website, error) {
	return l.editAt(ctx, site, func(sites []Website, from int) ([]Website, error) {
		to := slices.Index(sites, neighbor)
		if to < 0 {
			return nil, errWebsiteMissing
		}
		if to == from {
			return sites, nil
		}
		others := slices.Delete(sites, from, from+1)
		if from < to {
			to--
		}
		if after {
			to++
		}
		return slices.Insert(others, to, site), nil
	})
}

var errWebsiteMissing = diag.New("diagnostic.website.missing", "This site has changed or was removed")

func (l WebsiteList) editAt(ctx context.Context, original Website, edit func([]Website, int) ([]Website, error)) ([]Website, error) {
	var current, updated []Website
	err := Edit(ctx, l.Home, l.SettingsDir, func(p *Values) error {
		current = p.Sites()
		i := slices.Index(current, original)
		if i < 0 {
			return errWebsiteMissing
		}
		var err error
		updated, err = edit(current, i)
		if err != nil {
			return err
		}
		p.Websites = updated
		return nil
	})
	if err == errWebsiteMissing {
		return current, err
	}
	if err != nil {
		return nil, err
	}
	return updated, nil
}
