package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/store"
)

type InstallPlan struct {
	Release           release.Info
	Local             string
	ActualPath        string
	Backend           string
	ExistingVersion   string
	RunningVersion    string
	ServiceActive     bool
	Operation         string
	FreeBytes         uint64
	DiskKnown         bool
	Warnings          []string
	BlockedReason     string
	BlockedDiagnostic error `json:"-"`
	guard, localSHA   string
	seal              string
	reinstall         bool
}

const defaultMixedPort = 7897

type InstallResult struct {
	InstalledVersion string
	RunningVersion   string
	Operation        string
	ActualPath       string
	RestartRequired  bool
	GeoData          *GeoPreparation `json:",omitempty"`
}

func (a *App) ResolveRelease(ctx context.Context, selection string, cfg download.Config) (release.Info, error) {
	if selection == "" {
		selection = "latest"
	}
	if a.Bundle != nil {
		core := a.Bundle.Core()
		// A first installation must work offline. The same version needs no
		// second copy from the network either.
		if selection == core.Version || selection == "latest" && a.coreAbsent() {
			return core, nil
		}
	}
	if a.Resolve != nil {
		return a.Resolve(ctx, selection, cfg)
	}
	return (release.Resolver{}).Resolve(ctx, selection, cfg)
}

func (a *App) coreAbsent() bool {
	_, err := os.Lstat(filepath.Join(a.Home, "installation"))
	return errors.Is(err, os.ErrNotExist)
}

func (a *App) TestReleaseFile(ctx context.Context, asset release.Info, cfg download.Config) error {
	if a.TestFile != nil {
		return a.TestFile(ctx, asset, cfg)
	}
	return (release.Resolver{}).TestFile(ctx, asset, cfg)
}

func (a *App) PrepareInstall(ctx context.Context, asset release.Info, local string, reinstall bool) (InstallPlan, error) {
	var plan InstallPlan
	err := a.locked(ctx, func() error {
		var err error
		plan, err = a.prepareInstallLocked(ctx, asset, local, reinstall)
		return err
	})
	return plan, err
}

func (a *App) prepareInstallLocked(ctx context.Context, asset release.Info, local string, reinstall bool) (InstallPlan, error) {
	bin, config, data := a.paths()
	p := InstallPlan{Release: asset, Local: local, ActualPath: bin, Backend: a.backendName(), Operation: "install", reinstall: reinstall}
	// A local version probe executes that file. Never do this before checking
	// that the application has an authorized runtime (in particular as root).
	if err := a.requireService(); err != nil && local != "" {
		p.BlockedReason = err.Error()
		p.BlockedDiagnostic = err
		return p, nil
	}
	if local != "" {
		if !filepath.IsAbs(local) {
			return p, diag.New("diagnostic.install.localAbsolute", "local Mihomo path must be absolute")
		}
		info, err := os.Stat(local)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 256<<20 {
			return p, diag.New("diagnostic.install.localReadable", "local Mihomo must be a readable regular file at most 256 MiB")
		}
		if err := a.prepareSystemHome(ctx); err != nil {
			return p, err
		}
		version, err := a.binaryVersion(ctx, local)
		if err != nil {
			return p, err
		}
		p.Release = release.Info{Version: version, Asset: filepath.Base(local), Size: info.Size(), Platform: runtime.GOOS + "/" + runtime.GOARCH}
		p.localSHA, err = fileDigest(local)
		if err != nil {
			return p, err
		}
	}
	if p.Release.Version == "" {
		return p, diag.New("diagnostic.install.resolveFirst", "resolve a Mihomo version before preparing installation")
	}
	if free, err := a.freeSpace(a.Home); err == nil {
		p.FreeBytes, p.DiskKnown = free, true
	} else {
		p.Warnings = append(p.Warnings, "Free disk space could not be determined")
	}
	block := func(err error) {
		if err != nil && p.BlockedReason == "" {
			p.BlockedReason = err.Error()
			p.BlockedDiagnostic = err
		}
	}
	block(a.requireService())
	if a.Service != nil {
		block(a.Service.Check(ctx))
	}
	final := filepath.Join(a.Home, "installation")
	if _, err := os.Lstat(final); errors.Is(err, os.ErrNotExist) {
		p.guard = "absent"
		block(a.checkControlSocketLength())
		if a.Service != nil {
			block(a.Service.Available(ctx))
		}
	} else if err != nil {
		block(err)
	} else {
		m, target, err := a.load()
		if err != nil {
			block(err)
		} else {
			p.ExistingVersion = m.Version
			p.Operation = "update"
			if m.Version == p.Release.Version {
				p.Operation = "use existing"
				if reinstall {
					p.Operation = "reinstall"
				}
			}
			state := "unsupported"
			if a.Service != nil {
				block(a.Service.Verify(ctx, bin, config, data))
				status, err := a.Service.Inspect(ctx)
				block(err)
				state = status.State
				p.ServiceActive = status.Active
				if err == nil && status.Active && p.BlockedReason == "" {
					p.RunningVersion, err = a.client(m, status.PID).Version(ctx)
					if err != nil {
						p.Warnings = append(p.Warnings, "Running service version is unavailable; the running process will be left untouched")
					}
				}
			}
			raw, _ := json.Marshal([]string{target, m.ID, m.BinarySHA, m.SHA, m.Version, state, p.RunningVersion})
			p.guard = digest(raw)
			if p.Operation != "use existing" && state == "active" {
				p.Warnings = append(p.Warnings, "The running Mihomo process will keep its current binary until an explicit restart")
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return p, err
	}
	if p.DiskKnown && p.Operation != "use existing" {
		need := uint64(128 << 20)
		if p.Operation == "install" {
			need *= 2 // downloaded staging plus the complete first-install tree
		}
		if p.Release.Size > 0 {
			need += uint64(p.Release.Size)
		} else if local == "" {
			// HTTP servers may omit the archive's total length. Reserve the
			// download limit rather than assuming an unknown archive is empty.
			need += release.MaxArchiveSize
		}
		if p.FreeBytes < need {
			block(diag.New("diagnostic.install.diskSpace", "insufficient free disk space for staging and recovery"))
		}
	}
	probeDirs := []string{a.Home}
	if info, err := os.Lstat(filepath.Dir(bin)); err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
		probeDirs = append(probeDirs, filepath.Dir(bin))
	}
	for _, dir := range probeDirs {
		f, err := os.CreateTemp(dir, ".lazyclash-preflight-*")
		if err != nil {
			block(diag.New("diagnostic.install.destination", "installation destination is not writable"))
			continue
		}
		if err := errors.Join(f.Close(), os.Remove(f.Name())); err != nil {
			block(diag.New("diagnostic.install.probeCleanup", "installation destination write probe could not be cleaned up"))
		}
	}
	p.guard = digest([]byte(a.Home + "\x00" + a.Name + "\x00" + p.guard))
	p.seal = planSeal(p)
	return p, nil
}

func (a *App) freeSpace(path string) (uint64, error) {
	if a.DiskSpace != nil {
		return a.DiskSpace(path)
	}
	var disk unix.Statfs_t
	if err := unix.Statfs(path, &disk); err != nil {
		return 0, err
	}
	return uint64(disk.Bavail) * uint64(disk.Bsize), nil
}

func planSeal(p InstallPlan) string {
	raw, _ := json.Marshal(p)
	return digest(append(raw, []byte(p.guard+"\x00"+p.localSHA+fmt.Sprint(p.reinstall))...))
}

// InstallCore never stops or restarts a running service. A plan is an immutable
// review result; it is checked again under the same lock used for publication.
func (a *App) InstallCore(ctx context.Context, plan InstallPlan, cfg download.Config, progress func(download.Progress)) (InstallResult, error) {
	var result InstallResult
	err := a.locked(ctx, func() error {
		if plan.seal == "" || plan.seal != planSeal(plan) {
			return diag.New("diagnostic.install.planChanged", "installation plan was changed; prepare it again")
		}
		fresh, err := a.prepareInstallLocked(ctx, plan.Release, plan.Local, plan.reinstall)
		if err != nil {
			return err
		}
		if fresh.guard != plan.guard || fresh.localSHA != plan.localSHA || fresh.Operation != plan.Operation || fresh.Backend != plan.Backend {
			return diag.New("diagnostic.install.preflightChanged", "installation changed since preflight; prepare installation again")
		}
		if fresh.BlockedReason != "" {
			if fresh.BlockedDiagnostic != nil {
				return fresh.BlockedDiagnostic
			}
			return errors.New(fresh.BlockedReason)
		}
		result, err = a.installCoreLocked(ctx, fresh, cfg, progress, false)
		if err == nil && fresh.Operation == "install" {
			// The core is committed. Hint cleanup must not turn success into failure.
			_ = prefs.SetFirstInstallMirror(ctx, a.SettingsDir, "")
		}
		if err == nil && fresh.Operation == "install" && fresh.Local == "" {
			// Core and unit are already committed. Optional resource failures
			// have a distinct result, including cancellation after this point.
			preparation, prepErr := a.prepareDefaultGeoLocked(ctx, cfg, progress)
			preparation.setWarning(prepErr)
			result.GeoData = &preparation
			if progress != nil {
				progress(download.Progress{Stage: "done", Detail: "Mihomo binary installation complete"})
			}
		}
		return err
	})
	return result, err
}

// installCoreLocked shares staging and validation between installation and upgrade.
func (a *App) installCoreLocked(ctx context.Context, fresh InstallPlan, cfg download.Config, progress func(download.Progress), upgrading bool) (InstallResult, error) {
	restart := upgrading && fresh.ServiceActive
	result := InstallResult{InstalledVersion: fresh.Release.Version, RunningVersion: fresh.RunningVersion, Operation: fresh.Operation, ActualPath: fresh.ActualPath, RestartRequired: fresh.ServiceActive && fresh.RunningVersion != fresh.Release.Version}
	if fresh.Operation == "use existing" {
		return result, nil
	}
	report := func(stage, detail string) {
		if progress != nil {
			progress(download.Progress{Stage: stage, Detail: detail})
		}
	}
	if err := a.prepareSystemHome(ctx); err != nil {
		return result, err
	}
	ctx, err := a.executionContext(ctx)
	if err != nil {
		return result, err
	}
	stage, err := os.MkdirTemp(a.Home, ".core-stage-*")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(stage)
	if err := a.systemDirectory(stage); err != nil {
		return result, err
	}
	newBin := filepath.Join(stage, "mihomo")
	partial := filepath.Join(a.Home, ".core-download.partial")
	if fresh.Local != "" {
		os.Remove(partial)
		report("download", "Copying the selected local Mihomo binary")
		err = copyBinary(ctx, fresh.Local, newBin)
	} else if fresh.Release.Bundled {
		os.Remove(partial)
		if a.Bundle == nil {
			return result, diag.New("diagnostic.bundle.changed", "the bundled core differs from the reviewed version; prepare installation again")
		}
		err = a.Bundle.ExtractCore(ctx, newBin, fresh.Release, progress)
	} else if a.DownloadRelease != nil {
		err = a.DownloadRelease(ctx, newBin, fresh.Release, cfg, progress)
	} else {
		err = release.Download(ctx, newBin, partial, fresh.Release, cfg, progress)
	}
	if err != nil {
		return result, err
	}
	if fresh.Local != "" {
		copiedSHA, err := fileDigest(newBin)
		if err != nil || copiedSHA != fresh.localSHA {
			return result, diag.New("diagnostic.install.localChanged", "local Mihomo changed during staging; prepare installation again")
		}
	}
	report("verify", "Verifying the staged Mihomo executable")
	version, err := a.binaryVersion(ctx, newBin)
	if err != nil {
		return result, err
	}
	if err := a.systemFile(newBin, 0750); err != nil {
		return result, err
	}
	if version != fresh.Release.Version {
		return result, diag.New("diagnostic.install.stagedVersion", "staged Mihomo version differs from the reviewed version")
	}
	if upgrading {
		status, err := a.Service.Inspect(ctx)
		if err != nil {
			return result, err
		}
		if status.Active != fresh.ServiceActive || (status.State != "active" && status.State != "inactive" && status.State != "failed") {
			return result, diag.New("diagnostic.upgrade.serviceChanged", "service state changed while staging the upgrade; check updates again")
		}
	}
	report("deploy", "Validating configuration and committing the staged installation")
	if fresh.Operation == "install" {
		err = a.installFreshLocked(ctx, newBin, version, func(detail string) { report("deploy", detail) })
	} else {
		err = a.replaceCoreLocked(ctx, newBin, version, restart, progress)
	}
	if err != nil {
		return result, err
	}
	result.RestartRequired = fresh.ServiceActive && !restart
	if restart {
		result.RunningVersion = version
	}
	if fresh.Operation != "install" || fresh.Local != "" {
		report("done", "Mihomo binary installation complete")
	}
	return result, nil
}

type coreJournal struct {
	Old, New, Backup                          string
	OldBinarySHA, NewBinarySHA                string
	OldManifestSHA, NewManifestSHA, ConfigSHA string
	Service, ID                               string
	Committed                                 bool
	Restart                                   bool `json:",omitempty"`
}

// A restarting upgrade keeps its rollback journal until the new process is
// ready. Ordinary installation retains its existing no-restart contract.
func (a *App) replaceCoreLocked(ctx context.Context, newBin, version string, restart bool, progress func(download.Progress)) (result error) {
	m, deployed, err := a.loadCurrent()
	if err != nil {
		return err
	}
	bin, _, _ := a.paths()
	if err := a.verifyService(ctx); err != nil {
		return err
	}
	base := filepath.Join(a.Home, "installation")
	old, cfg := deployed.target, deployed.raw
	candidate, err := a.prepareGeoCandidate(ctx, newBin, m, cfg)
	if err != nil {
		return err
	}
	defer candidate.Close()
	if geoCandidateNeedsPublication(candidate, m) {
		status, err := a.profileServiceStatus(ctx)
		if err != nil {
			return err
		}
		if status.Active && !restart {
			return diag.New("diagnostic.geo.runningRepair", "the replacement core needs different GEO files; stop the service before replacing it without a restart")
		}
		// Repair the deployed generation first. Its old binary must also accept
		// these exact files, since the binary replacement may still roll back.
		if err := a.validateGeoCandidateConfig(ctx, bin, cfg, candidate); err != nil {
			return err
		}
		if err := a.publishPreparedGeo(ctx, old, m, cfg, status, candidate); err != nil {
			return err
		}
		m, deployed, err = a.loadCurrent()
		if err != nil {
			return err
		}
		old, cfg = deployed.target, deployed.raw
	}
	oldSHA := m.BinarySHA
	m.BinarySHA, err = fileDigest(newBin)
	if err != nil {
		return err
	}
	m.Version = version
	tx, err := a.stageGeneration(old, m, cfg, candidate)
	if err != nil {
		return err
	}
	defer tx.discard()
	oldManifest, err := store.Read(filepath.Join(base, old, "manifest.json"))
	if err != nil {
		return err
	}
	j := coreJournal{Old: old, New: tx.New, Backup: "core-backup-" + randomID(), OldBinarySHA: oldSHA, NewBinarySHA: m.BinarySHA, OldManifestSHA: digest(oldManifest), NewManifestSHA: tx.files.manifestSHA, ConfigSHA: digest(cfg), Service: a.Name, ID: m.ID, Restart: restart}
	backup := filepath.Join(base, j.Backup)
	if err := os.Link(bin, backup); err != nil {
		return err
	}
	journal := filepath.Join(a.Home, coreJournalName)
	raw, _ := json.Marshal(j)
	if err := store.SyncDir(base); err != nil {
		return errors.Join(err, os.Remove(backup))
	}
	if err := store.Replace(journal, raw, nil, 0600); err != nil {
		// A failed sync may follow publication. Keep the referenced backup.
		if _, statErr := os.Lstat(journal); errors.Is(statErr, os.ErrNotExist) {
			return errors.Join(err, os.Remove(backup))
		}
		return err
	}
	tx.adoptJournal(coreJournalName, raw)
	rollback := true
	defer func() {
		if rollback {
			if progress != nil {
				progress(download.Progress{Stage: "rollback", Detail: "Restoring the previous Mihomo binary and service state"})
			}
			c, cancel := cleanupContext()
			defer cancel()
			result = errors.Join(result, a.recoverCore(c, raw))
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(newBin, bin); err != nil {
		return err
	}
	if err := store.SyncDir(base); err != nil {
		return err
	}
	if err := tx.publish(); err != nil {
		return err
	}
	if restart {
		if progress != nil {
			progress(download.Progress{Stage: "restart", Detail: "Restarting Mihomo and checking the running version, API and proxy listener"})
		}
		if err := a.restartReady(ctx, m); err != nil {
			return diag.New("diagnostic.upgrade.restart", "new Mihomo failed to restart; attempting rollback: %w", err)
		}
		running, err := a.client(m, 0).Version(ctx)
		if err != nil {
			return err
		}
		if mihomo.CompareVersions(running, version, mihomo.ChannelStable) != mihomo.UpdateCurrent {
			return diag.New("diagnostic.upgrade.runningVersion", "running Mihomo does not match the upgraded version; attempting rollback")
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	j.Committed = true
	complete, _ := json.Marshal(j)
	if err := store.Replace(journal, complete, raw, 0600); err != nil {
		// The committed marker may already be visible despite a failed sync.
		// Never start rollback against a different record.
		_, checkErr := readRecoveryJournal(journal, raw)
		rollback = checkErr == nil
		return err
	}
	rollback = false
	if err := a.recoverCore(ctx, complete); err != nil {
		return diag.New("diagnostic.recovery.coreCleanup", "new binary installed; recovery cleanup remains pending: %w", err)
	}
	a.retainGenerations(tx.Old, tx.files)
	return nil
}

func (a *App) recoverCore(ctx context.Context, expected []byte) error {
	journal := filepath.Join(a.Home, coreJournalName)
	raw, err := readRecoveryJournal(journal, expected)
	if expected == nil && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := a.checkGenerationJournals(coreJournalName); err != nil {
		return err
	}
	var j coreJournal
	if json.Unmarshal(raw, &j) != nil || !generationName.MatchString(j.Old) || !generationName.MatchString(j.New) || j.Old == j.New || !regexpCoreBackup(j.Backup) || j.Service != a.Name || j.ID == "" {
		return diag.New("diagnostic.recovery.coreJournal", "invalid core recovery journal; preserving installation")
	}
	base := filepath.Join(a.Home, "installation")
	if err := existingDir(base); err != nil {
		return err
	}
	for _, dir := range []string{"generations", "runtime"} {
		if err := existingDir(filepath.Join(base, dir)); err != nil {
			return err
		}
	}
	for _, gen := range []struct{ target, manifestSHA, binarySHA string }{{j.Old, j.OldManifestSHA, j.OldBinarySHA}, {j.New, j.NewManifestSHA, j.NewBinarySHA}} {
		if err := existingDir(filepath.Join(base, gen.target)); err != nil {
			return err
		}
		manifestBytes, err := store.Read(filepath.Join(base, gen.target, "manifest.json"))
		if err != nil || digest(manifestBytes) != gen.manifestSHA {
			return diag.New("diagnostic.recovery.coreMetadataChanged", "core recovery metadata changed; preserving installation")
		}
		var m manifest
		if json.Unmarshal(manifestBytes, &m) != nil || m.ID != j.ID || m.Service != j.Service || m.BinarySHA != gen.binarySHA || m.SHA != j.ConfigSHA || m.Version == "" {
			return diag.New("diagnostic.recovery.coreTransactionMismatch", "core recovery metadata does not match its transaction; preserving installation")
		}
		cfg, err := store.Read(filepath.Join(base, gen.target, "config.yaml"))
		if err != nil || digest(cfg) != j.ConfigSHA || readGenerationRecipeSource(filepath.Join(base, gen.target), &m, a.systemService() != nil) != nil {
			return diag.New("diagnostic.recovery.coreConfigurationChanged", "core recovery configuration changed; preserving installation")
		}
	}
	bin, config, data := a.paths()
	if err := a.verifyService(ctx); err != nil {
		return err
	}
	info, err := os.Lstat(bin)
	if err != nil || !info.Mode().IsRegular() {
		return diag.New("diagnostic.recovery.coreBinaryChanged", "core recovery binary changed; preserving installation")
	}
	actualSHA, err := fileDigest(bin)
	if err != nil || (actualSHA != j.OldBinarySHA && actualSHA != j.NewBinarySHA) {
		return diag.New("diagnostic.recovery.coreBinaryModified", "core recovery binary was modified; preserving it")
	}
	current := filepath.Join(base, "current")
	target, err := os.Readlink(current)
	if err != nil || (target != j.Old && target != j.New) {
		return diag.New("diagnostic.recovery.coreGenerationChanged", "core recovery current generation changed; preserving it")
	}
	backup := filepath.Join(base, j.Backup)
	backupExists := false
	var backupInfo os.FileInfo
	if candidate, err := os.Lstat(backup); err == nil {
		if !candidate.Mode().IsRegular() {
			return diag.New("diagnostic.recovery.coreBackupRegular", "core recovery backup is not a regular file")
		}
		backupSHA, err := fileDigest(backup)
		if err != nil || backupSHA != j.OldBinarySHA {
			return diag.New("diagnostic.recovery.coreBackupModified", "core recovery backup was modified; preserving it")
		}
		backupExists = true
		backupInfo = candidate
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := readRecoveryJournal(journal, raw); err != nil {
		return err
	}
	if j.Committed {
		if target != j.New || actualSHA != j.NewBinarySHA {
			return diag.New("diagnostic.recovery.coreCommittedModified", "committed core transaction was modified; preserving installation")
		}
	} else {
		if !backupExists && (actualSHA != j.OldBinarySHA || target != j.Old) {
			return diag.New("diagnostic.recovery.coreBackupUnavailable", "core rollback backup is unavailable; preserving installation")
		}
		if backupExists && !os.SameFile(info, backupInfo) {
			restore := filepath.Join(base, ".core-restore-"+randomID())
			if err := os.Link(backup, restore); err != nil {
				return err
			}
			defer os.Remove(restore)
			if err := os.Rename(restore, bin); err != nil {
				return err
			}
		}
		if target != j.Old {
			if err := store.Switch(current, j.Old, j.New); err != nil {
				return err
			}
		}
	}
	if err := store.SyncDir(base); err != nil {
		return err
	}
	if !j.Committed && j.Restart {
		stopped, err := a.stopIntent()
		if err != nil {
			return err
		}
		old, _, err := a.load()
		if err != nil {
			return err
		}
		intent, _, err := a.loadRuntimeRecord(old)
		if err != nil && stopped == nil {
			return err
		}
		if stopped == nil && (!intent.Desired.Known || intent.Desired.Running) {
			if svc, ok := a.Service.(startLimitResetter); ok {
				if err := svc.ResetFailedOwned(ctx, bin, config, data); err != nil {
					return diag.New("diagnostic.upgrade.rollbackRestart", "previous Mihomo files restored, but service recovery failed; rollback journal retained: %w", err)
				}
			}
			if err := a.restartReady(ctx, old); err != nil {
				return diag.New("diagnostic.upgrade.rollbackRestart", "previous Mihomo files restored, but service recovery failed; rollback journal retained: %w", err)
			}
			running, err := a.client(old, 0).Version(ctx)
			if err != nil {
				return err
			}
			if mihomo.CompareVersions(running, old.Version, mihomo.ChannelStable) != mihomo.UpdateCurrent {
				return diag.New("diagnostic.upgrade.rollbackVersion", "previous Mihomo files restored, but the running version is incorrect; rollback journal retained")
			}
		}
	}
	// Restart and readiness can take time. Verify the rollback inputs
	// again before releasing the backup or either journal reference.
	final := j.Old
	if j.Committed {
		final = j.New
	}
	if err := a.checkGenerationOwner(final, coreJournalName); err != nil {
		return err
	}
	if _, err := readRecoveryJournal(journal, raw); err != nil {
		return err
	}
	if backupExists {
		if now, err := os.Lstat(backup); err != nil || !os.SameFile(now, backupInfo) {
			return errors.Join(err, generationChanged())
		}
		if j.Restart && !j.Committed {
			if hash, err := fileDigest(backup); err != nil || hash != j.OldBinarySHA {
				return errors.Join(err, generationChanged())
			}
		}
		if err := os.Remove(backup); err != nil {
			return err
		}
		if err := store.SyncDir(base); err != nil {
			return err
		}
	}
	if err := store.Remove(journal, raw); err != nil {
		return err
	}
	if !j.Committed {
		if err := a.checkGenerationOwner(j.Old, ""); err != nil {
			return err
		}
		return removeStagedGeneration(filepath.Join(base, j.New), j.NewManifestSHA, j.ConfigSHA)
	}
	return nil
}

func removeStagedGeneration(path, manifestSHA, configSHA string) error {
	if err := existingDir(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	entries, err := os.ReadDir(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	changed := diag.New("diagnostic.recovery.unusedChanged", "unused core generation changed; preserving it")
	raw, err := store.Read(filepath.Join(path, "manifest.json"))
	if err != nil || digest(raw) != manifestSHA {
		return changed
	}
	var m manifest
	if json.Unmarshal(raw, &m) != nil {
		return changed
	}
	required, err := m.expectsRecipeSource()
	if err != nil {
		return changed
	}
	count := 2
	if required {
		count++
	}
	if len(entries) != count {
		return diag.New("diagnostic.recovery.unusedUserFiles", "unused core generation contains user files; preserving it")
	}
	cfg, err := store.Read(filepath.Join(path, "config.yaml"))
	if err != nil || digest(cfg) != configSHA || readGenerationRecipeSource(path, &m, false) != nil {
		return changed
	}
	for _, entry := range entries {
		if err := os.Remove(filepath.Join(path, entry.Name())); err != nil {
			return err
		}
	}
	return os.Remove(path)
}

func regexpCoreBackup(name string) bool {
	return strings.HasPrefix(name, "core-backup-") && len(name) == len("core-backup-")+24 && strings.Trim(name[len("core-backup-"):], "0123456789abcdef") == ""
}
