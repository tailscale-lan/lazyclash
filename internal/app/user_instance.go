package app

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"

	"github.com/nelvko/lazyclash/internal/store"
)

// The account home gives both managers one registration guard across changes
// to XDG paths or to the login environment. Installation data stays under XDG.
func (a *App) resolveUserBinding() error {
	account, err := user.LookupId(strconv.Itoa(os.Geteuid()))
	if err != nil {
		return fmt.Errorf("find the current Linux account home: %w", err)
	}
	if !filepath.IsAbs(account.HomeDir) {
		return errors.New("the current Linux account has no absolute home directory")
	}
	a.userBinding = filepath.Join(account.HomeDir, ".local", "state", "lazyclash", "registry")
	if registered, err := a.registeredUserHome(); err != nil || registered != "" {
		return err
	}
	defaultHome := filepath.Join(account.HomeDir, ".local", "share", "lazyclash")
	if a.Home != defaultHome {
		// A previously installed default instance is discoverable even before
		// its first run with the registration guard.
		if _, err := os.Lstat(filepath.Join(defaultHome, "installation")); err == nil {
			return fmt.Errorf("lazyclash is already installed at %s; use that data directory", defaultHome)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (a *App) userBindingPath() string { return filepath.Join(a.userBinding, "instance-home") }

func (a *App) registeredUserHome() (string, error) {
	raw, err := store.Read(a.userBindingPath())
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read registered lazyclash data directory: %w", err)
	}
	home := string(raw)
	if home != a.Home {
		if !filepath.IsAbs(home) || filepath.Clean(home) != home {
			return "", errors.New("invalid registered lazyclash data directory")
		}
		return "", fmt.Errorf("lazyclash is registered at %s; restore the XDG_DATA_HOME used for that installation", home)
	}
	return home, nil
}

// Called with the per-account lock, independently of the installation lock.
func (a *App) bindUserInstance() error {
	if a.userBinding == "" {
		return nil
	}
	home, err := a.registeredUserHome()
	if err != nil || home != "" {
		return err
	}
	return store.Replace(a.userBindingPath(), []byte(a.Home), nil, 0600)
}

func (a *App) releaseUserInstance() error {
	if a.userBinding == "" {
		return nil
	}
	err := store.Remove(a.userBindingPath(), []byte(a.Home))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
