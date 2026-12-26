package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/nelvko/lazyclash/internal/store"
)

// Builtin supervises one installed core on Linux without systemd.
type Builtin struct {
	Home, Name string
}

func NewBuiltin(home, name string) *Builtin    { return &Builtin{Home: home, Name: name} }
func (b *Builtin) BackendName() string         { return BuiltinBackend }
func (b *Builtin) ServiceScope() Scope         { return CurrentScope() }
func (b *Builtin) Identity() (int, int, error) { return ServiceIdentity(b.Name) }
func (b *Builtin) PrepareIdentity(ctx context.Context) error {
	return PrepareServiceIdentity(ctx, b.Name)
}

type builtinRegistration struct {
	Instance string `json:"instance"`
	Home     string `json:"home"`
	Name     string `json:"service"`
	Scope    Scope  `json:"scope"`
}

func (b *Builtin) dir() string              { return filepath.Join(b.Home, "builtin-service") }
func (b *Builtin) registrationPath() string { return filepath.Join(b.dir(), "registration.json") }
func (b *Builtin) statePath() string        { return filepath.Join(b.dir(), "state.json") }
func (b *Builtin) bin() string              { return filepath.Join(b.Home, "installation", "mihomo") }
func (b *Builtin) config() string {
	return filepath.Join(b.Home, "installation", "current", "config.yaml")
}
func (b *Builtin) data() string { return filepath.Join(b.Home, "installation", "runtime") }

func (b *Builtin) Check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if runtime.GOOS != "linux" || !ValidName(b.Name) || !filepath.IsAbs(b.Home) || filepath.Clean(b.Home) != b.Home {
		return fmt.Errorf("builtin service requires Linux and a valid absolute instance path")
	}
	return builtinPlatformCheck()
}
func (b *Builtin) CheckPersistent(ctx context.Context) error { return b.Check(ctx) }

// Keep all control state outside the published installation and the dedicated
// service account's writable runtime. A damaged or foreign directory is never
// normalized as part of an inspection.
func (b *Builtin) privateDir(create bool) error {
	if create {
		if err := os.Mkdir(b.dir(), 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	info, err := os.Lstat(b.dir())
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || info.Mode().Perm() != 0700 || stat.Uid != uint32(os.Geteuid()) {
		return errors.New("unsafe builtin service control directory")
	}
	return nil
}

func (b *Builtin) read(path string) ([]byte, error) {
	if err := b.privateDir(false); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || stat.Uid != uint32(os.Geteuid()) {
		return nil, errors.New("unsafe builtin service control record")
	}
	return store.Read(path)
}

func (b *Builtin) Available(ctx context.Context) error {
	if err := b.Check(ctx); err != nil {
		return err
	}
	if err := b.privateDir(false); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, path := range []string{b.registrationPath(), b.statePath()} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			if err != nil {
				return err
			}
			return errors.New("builtin service registration or runtime state already exists")
		}
	}
	return nil
}

func (b *Builtin) expected(bin, config, data string) (builtinRegistration, error) {
	if bin != b.bin() || config != b.config() || data != b.data() {
		return builtinRegistration{}, errors.New("builtin service paths differ from this installation")
	}
	id, err := ReadInstance(filepath.Join(b.Home, "installation"))
	if err != nil {
		return builtinRegistration{}, err
	}
	if id.Backend != BuiltinBackend {
		return builtinRegistration{}, errors.New("installation belongs to a different service manager")
	}
	return builtinRegistration{Instance: id.ID, Home: b.Home, Name: b.Name, Scope: b.ServiceScope()}, nil
}

func (b *Builtin) registration() (builtinRegistration, []byte, error) {
	raw, err := b.read(b.registrationPath())
	if err != nil {
		return builtinRegistration{}, nil, err
	}
	expected, err := b.expected(b.bin(), b.config(), b.data())
	if err != nil {
		return builtinRegistration{}, nil, err
	}
	var actual builtinRegistration
	if json.Unmarshal(raw, &actual) != nil {
		return builtinRegistration{}, nil, errors.New("invalid builtin service registration")
	}
	canonical, _ := json.Marshal(expected)
	if !bytes.Equal(canonical, raw) {
		return builtinRegistration{}, nil, errors.New("builtin service registration differs from the installed instance")
	}
	return actual, raw, nil
}

func (b *Builtin) Install(ctx context.Context, bin, config, data string) error {
	if err := b.Available(ctx); err != nil {
		return err
	}
	expected, err := b.expected(bin, config, data)
	if err != nil {
		return err
	}
	if err := b.privateDir(true); err != nil {
		return err
	}
	raw, _ := json.Marshal(expected)
	return store.Replace(b.registrationPath(), raw, nil, 0600)
}

func (b *Builtin) Verify(ctx context.Context, bin, config, data string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := b.expected(bin, config, data); err != nil {
		return err
	}
	_, _, err := b.registration()
	return err
}

func (b *Builtin) RemoveOwned(ctx context.Context, bin, config, data string) error {
	registration, err := b.Registration()
	if err != nil || registration.Identity == "" {
		return err
	}
	return b.RemoveRegistered(ctx, bin, config, data, registration)
}

func (b *Builtin) RemoveRegistered(ctx context.Context, bin, config, data string, registration Registration) error {
	if err := b.Verify(ctx, bin, config, data); err != nil {
		return err
	}
	unlock, err := store.Lock(ctx, b.dir())
	if err != nil {
		return err
	}
	defer unlock()
	reg, old, err := b.registration()
	if err != nil {
		return err
	}
	if err := registration.check(b.Registration()); err != nil {
		return err
	}
	if err := b.recoverLocked(ctx, reg); err != nil {
		return err
	}
	st, err := b.Inspect(ctx)
	if err != nil {
		return err
	}
	if st.SupervisorPID != 0 || st.PID != 0 {
		return errors.New("builtin service is still running")
	}
	if raw, err := b.read(b.statePath()); err == nil {
		if err := registration.check(b.Registration()); err != nil {
			return err
		}
		if err := store.Remove(b.statePath(), raw); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := registration.check(b.Registration()); err != nil {
		return err
	}
	// The directory's lock inode is retained across install/remove so waiting
	// managers cannot acquire an unlinked lock independently of a new install.
	return store.Remove(b.registrationPath(), old)
}

func (b *Builtin) Recover(ctx context.Context) error {
	if _, err := b.read(b.registrationPath()); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	unlock, err := store.Lock(ctx, b.dir())
	if err != nil {
		return err
	}
	defer unlock()
	reg, _, err := b.registration()
	if err != nil {
		return err
	}
	return b.recoverLocked(ctx, reg)
}

func (b *Builtin) SetEnabled(ctx context.Context, enabled bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if enabled {
		return errors.New("boot activation requires an operating-system service manager")
	}
	return nil
}
