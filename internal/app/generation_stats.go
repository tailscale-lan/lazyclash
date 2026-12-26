package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

// GenerationStats reports logical sizes, never names, profile data or paths.
// Current, Recovery and Unverified can overlap. History counts only verified
// generations with no known live reference. None of these authorize deletion.
type GenerationStats struct {
	Count        int
	LogicalBytes int64
	SourceCopies int
	SourceBytes  int64
	Current      int
	Recovery     int
	History      int
	Unverified   int
	Incomplete   bool
}

// GenerationStats takes no management actions, even with a pending journal.
func (a *App) GenerationStats(ctx context.Context) (GenerationStats, error) {
	var stats GenerationStats
	base := filepath.Join(a.Home, "installation")
	root := filepath.Join(base, "generations")
	if a.systemService() != nil {
		if err := trustedRootAncestors(root); err != nil {
			return stats, err
		}
	}
	unlock, err := store.ReadLock(ctx, a.Home)
	if err != nil {
		return stats, err
	}
	defer unlock()
	// A failed or interrupted retirement can leave private files outside
	// the installation. Do not follow or clean the detached directory.
	if _, err := os.Lstat(filepath.Join(a.Home, retiringGeneration)); !errors.Is(err, os.ErrNotExist) {
		stats.Incomplete = true
	}
	if err := existingDir(base); errors.Is(err, os.ErrNotExist) {
		// During installation or removal the tree may still be in staging.
		// Report the missing inventory without following private staging paths.
		refs := a.generationReferences(base, service.InstanceRecord{})
		stats.Incomplete = stats.Incomplete || refs.all
		return stats, ctx.Err()
	} else if err != nil {
		return stats, err
	}
	if err := existingDir(root); err != nil {
		return stats, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return stats, err
	}
	owner, err := service.ReadInstance(base)
	if err != nil || a.Service != nil && owner.Backend != a.backendName() {
		stats.Incomplete = true
		owner = service.InstanceRecord{}
	}
	refs := a.generationReferences(base, owner)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return GenerationStats{}, err
		}
		target := filepath.Join("generations", entry.Name())
		if !generationName.MatchString(target) || !entry.IsDir() {
			stats.Incomplete = true
			continue
		}
		stats.Count++
		pin, pending := refs.pins[target]
		recovery := pending || refs.all
		current := refs.current == target
		if current {
			stats.Current++
		}
		if recovery {
			stats.Recovery++
		}
		if !stats.inspectGeneration(a, target, owner, pin) || refs.current == "" {
			stats.Unverified++
		} else if !current && !recovery {
			stats.History++
		}
	}
	stats.Incomplete = stats.Incomplete || refs.uncertain || stats.Current == 0
	return stats, ctx.Err()
}

type generationPin struct {
	tree, manifest string
}

type generationRefs struct {
	current        string
	pins           map[string]generationPin
	all, uncertain bool
}

// Read only the references. Recovery itself owns validation of transitions,
// service policy and binaries. An unreadable journal protects the whole tree.
func (a *App) generationReferences(base string, owner service.InstanceRecord) generationRefs {
	current, _ := os.Readlink(filepath.Join(base, "current"))
	refs := generationRefs{current: current, pins: make(map[string]generationPin)}
	for _, name := range []string{installJournalName, removalJournalName} {
		if _, err := os.Lstat(filepath.Join(a.Home, name)); !errors.Is(err, os.ErrNotExist) {
			refs.all = true
			refs.uncertain = refs.uncertain || err != nil
		}
	}
	for _, name := range []string{applyJournalName, coreJournalName} {
		raw, err := store.Read(filepath.Join(a.Home, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		var old, next string
		var before, after generationPin
		if name == applyJournalName {
			var p pending
			if err == nil && json.Unmarshal(raw, &p) == nil {
				old, next = p.Old, p.New
				before.tree, after.tree = p.OldGuard, p.NewGuard
				if p.Geo != nil && current == geoBarrier(p.Old) {
					refs.current = p.Old
				}
			}
		} else {
			var j coreJournal
			if err == nil && json.Unmarshal(raw, &j) == nil && j.Service == a.Name && j.ID == owner.ID {
				old, next = j.Old, j.New
				before.manifest, after.manifest = j.OldManifestSHA, j.NewManifestSHA
			}
		}
		if !generationName.MatchString(old) || !generationName.MatchString(next) || old == next ||
			refs.current != old && refs.current != next || len(refs.pins) != 0 ||
			existingDir(filepath.Join(base, old)) != nil || existingDir(filepath.Join(base, next)) != nil {
			refs.all, refs.uncertain = true, true
			continue
		}
		refs.pins[old], refs.pins[next] = before, after
	}
	// Without a trustworthy current pointer no generation can be classified
	// as historical, even if its files still pass all integrity checks.
	if !generationName.MatchString(refs.current) || existingDir(filepath.Join(base, refs.current)) != nil {
		refs.current = ""
	}
	return refs
}

// A valid historical generation can refer to a different binary. Check the
// installation identity and its own pinned inputs without loading today's core.
func (s *GenerationStats) inspectGeneration(a *App, target string, owner service.InstanceRecord, pin generationPin) bool {
	dir := filepath.Join(a.Home, "installation", target)
	if existingDir(dir) != nil {
		s.Incomplete = true
		return false
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		s.Incomplete = true
		return false
	}
	system := a.systemService() != nil
	valid := owner.ID != "" && (!system || trustedRootAncestors(dir) == nil)
	hasSource := false
	for _, file := range files {
		info, err := file.Info()
		if err != nil || !info.Mode().IsRegular() {
			s.Incomplete, valid = true, false
			continue
		}
		s.LogicalBytes += info.Size()
		switch file.Name() {
		case generationRecipeSourceFile:
			s.SourceCopies++
			s.SourceBytes += info.Size()
			hasSource = true
		case "config.yaml", "manifest.json":
		default:
			valid = false
		}
		if system && trustedRootFile(filepath.Join(dir, file.Name())) != nil {
			valid = false
		}
	}
	if !valid {
		return false
	}
	m, ok := a.generationManifest(dir, owner, hasSource, pin.manifest)
	if !ok {
		return false
	}
	if pin.tree != "" {
		guard, err := a.generationGuard(target)
		return err == nil && guard == pin.tree
	}
	_, err = a.readGenerationConfig(target, m.SHA)
	return err == nil && readGenerationRecipeSource(dir, &m, system) == nil
}

func (a *App) generationManifest(dir string, owner service.InstanceRecord, hasSource bool, expected string) (manifest, bool) {
	raw, err := store.Read(filepath.Join(dir, "manifest.json"))
	var m manifest
	if err != nil || json.Unmarshal(raw, &m) != nil || m.ID != owner.ID || m.Backend != owner.Backend ||
		m.Service != a.Name || expected != "" && digest(raw) != expected {
		return manifest{}, false
	}
	required, err := m.expectsRecipeSource()
	return m, err == nil && required == hasSource && (m.selectedProfile() == "" || required)
}
