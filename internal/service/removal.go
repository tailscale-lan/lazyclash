package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/store"
	"golang.org/x/sys/unix"
)

// Registration identifies the file at this manager's configured location.
// An empty identity means the exact path is absent. It is never authority to
// remove anything without the verified installation's pending transaction.
type Registration struct {
	Path     string `json:"path"`
	Identity string `json:"identity"`
}

func (r Registration) check(current Registration, err error) error {
	if err != nil {
		return err
	}
	if r.Identity == "" || r != current {
		return diag.New("diagnostic.removal.registrationChanged", "service registration changed during removal; preserving the installation")
	}
	return nil
}

func registrationAt(path string) (Registration, error) {
	r := Registration{Path: path}
	var st unix.Stat_t
	if err := unix.Lstat(path, &st); errors.Is(err, os.ErrNotExist) {
		return r, nil
	} else if err != nil {
		return Registration{}, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return Registration{}, diag.New("diagnostic.store.readRegular", "refusing to read a non-regular managed file")
	}
	// Include ctime to recognize an inode reused for an identical unit.
	r.Identity = fmt.Sprintf("%x:%x:%x:%x", st.Dev, st.Ino, st.Ctim.Sec, st.Ctim.Nsec)
	return r, nil
}

func (b *Builtin) Registration() (Registration, error) {
	if err := b.privateDir(false); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Registration{}, err
	}
	return registrationAt(b.registrationPath())
}

func (b *Builtin) VerifyRemoved(ctx context.Context) error {
	// Available checks both registration and process state. Confirm the
	// directory update in case a previous unlink failed at sync.
	if err := b.Available(ctx); err != nil {
		return err
	}
	if err := store.SyncDir(b.dir()); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Systemd) Registration() (Registration, error) {
	unit, err := s.unit()
	if err != nil {
		return Registration{}, err
	}
	return registrationAt(filepath.Join(s.UnitDir, unit))
}

// VerifyRemoved requires positive evidence of an inactive, unloaded unit.
// InspectProcess reports not-found in place of ActiveState and treats an
// omitted MainPID as zero, neither of which suffices for destructive cleanup.
func (s *Systemd) VerifyRemoved(ctx context.Context) error {
	name, err := s.unit()
	if err != nil {
		return err
	}
	if err := s.checkStoppedForRemoval(ctx, name, "not-found"); err != nil {
		return err
	}
	current, err := s.Registration()
	if err != nil {
		return err
	}
	if current.Identity != "" {
		return diag.New("diagnostic.service.exists", "service %s already exists; refusing to overwrite it", name)
	}
	return nil
}

func (s *Systemd) checkStoppedForRemoval(ctx context.Context, name, load string) error {
	out, err := s.command(ctx, "systemctl", "--user", "show", name, "--property=LoadState,ActiveState,MainPID,UnitFileState")
	if err != nil {
		return diag.New("diagnostic.service.checkRemoval", "check service before removal: %w", err)
	}
	// systemctl can omit an empty UnitFileState for an absent unit.
	if systemdProperty(out, "LoadState") != load || strings.HasPrefix(systemdProperty(out, "UnitFileState"), "enabled") {
		return diag.New("diagnostic.service.unknownAvailability", "service %s already exists or its availability is unknown", name)
	}
	switch systemdProperty(out, "ActiveState") {
	case "inactive", "failed":
	default:
		return diag.New("diagnostic.service.activeRemoval", "service is running or changing state; refusing to remove its installation")
	}
	switch systemdProperty(out, "MainPID") {
	case "0":
		return ctx.Err()
	case "":
		return diag.New("diagnostic.service.invalidPID", "systemd returned an invalid process ID")
	default:
		return diag.New("diagnostic.service.ownsProcess", "service still owns a process; refusing to remove its installation")
	}
}

// ReloadRemoved finishes an interrupted unlink. Never disable, stop or
// unlink a unit that has reappeared under the same service name.
func (s *Systemd) ReloadRemoved(ctx context.Context) error {
	current, err := s.Registration()
	if err != nil {
		return err
	}
	if current.Identity != "" {
		return diag.New("diagnostic.service.exists", "service %s already exists; refusing to overwrite it", s.Name)
	}
	if err := store.SyncDir(s.UnitDir); err != nil {
		return err
	}
	if _, err := s.command(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		return diag.New("diagnostic.service.reloadRemoval", "reload after service removal: %w", err)
	}
	return nil
}
