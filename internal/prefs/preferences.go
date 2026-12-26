// Package prefs owns the per-instance preference file and its defaults.
package prefs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/store"
)

const (
	ThemeLight = "light"
	ThemeDark  = "dark"
	ThemeAuto  = "auto"
)

const (
	IconsBasic = "basic"
	IconsNerd  = "nerd"
)

const StartPageOverview = "overview"

const (
	Filename     = "settings.json"
	LockFilename = "settings.lock"
)

// Directory resolves settings once, independently of changing working directories.
// Explicit instance homes and Linux system services own private settings.
func Directory(override, instanceHome string) (string, error) {
	return directory(override, instanceHome, runtime.GOOS, os.Geteuid())
}

func directory(override, instanceHome, goos string, euid int) (string, error) {
	if override != "" || (goos == "linux" && euid == 0) {
		return instanceHome, nil
	}
	base := store.XDGBase(os.Getenv("XDG_CONFIG_HOME"), "")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(home) {
			return "", errors.New("settings require an absolute home directory")
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "lazyclash"), nil
}

func readFile(dir string) ([]byte, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("settings path must be a real directory")
	}
	return store.Read(filepath.Join(dir, Filename))
}

// StartPages lists selectable startup pages in navigation order.
func StartPages() []string {
	return []string{StartPageOverview, "proxies", "profiles", "connections", "rules", "logs", "settings"}
}

// Values never contains controller credentials or subscription URLs.
type Values struct {
	proxy.BypassRules
	TerminalDefault bool `json:",omitempty"`
	Network         download.Config
	GuideDismissed  bool
	HasRun          bool
	Language        string         `json:",omitempty"`
	Theme           string         `json:",omitempty"`
	IconStyle       string         `json:",omitempty"`
	StartPage       string         `json:",omitempty"`
	Editor          string         `json:",omitempty"`
	Client          ClientSettings `json:",omitzero"`
	HideKeyHints    bool           `json:",omitempty"`
	Websites        []Website      `json:",omitzero"`

	// FirstInstallMirror is discarded once Mihomo is installed or Network is saved.
	FirstInstallMirror string `json:",omitempty"`
}

func defaults() Values {
	return Values{Network: download.Config{Method: download.MethodDirect}, Theme: ThemeDark, IconStyle: IconsBasic, StartPage: StartPageOverview}
}

// ReadAppearance reads only display preferences so help and About work without
// validating unrelated settings, taking a lock, or creating any files.
func ReadAppearance(dir string) (language, theme string) {
	raw, err := readFile(dir)
	if err != nil {
		return "", ""
	}
	var saved struct{ Language, Theme string }
	if json.Unmarshal(raw, &saved) != nil {
		return "", ""
	}
	return saved.Language, saved.Theme
}

// Read loads preferences and returns the original bytes for an atomic write.
func Read(dir string) (Values, []byte, error) {
	raw, err := readFile(dir)
	if errors.Is(err, os.ErrNotExist) {
		return defaults(), nil, nil
	}
	if err != nil {
		return Values{}, nil, err
	}
	var p Values
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if !json.Valid(raw) || dec.Decode(&p) != nil {
		return p, nil, diag.New("diagnostic.preferences.invalid", "invalid preferences file; preserving it for inspection")
	}
	if !ValidTheme(p.Theme) {
		p.Theme = ThemeDark
	}
	if !ValidIconStyle(p.IconStyle) {
		p.IconStyle = IconsBasic
	}
	if !slices.Contains(StartPages(), p.StartPage) {
		p.StartPage = StartPageOverview
	}
	if p.Client, err = p.Client.normalized(); err != nil {
		return Values{}, nil, err
	}
	p.Network = p.Network.Normalized()
	if err := p.Network.ValidateForSave(); err != nil || validateInstallMirror(p.FirstInstallMirror) != nil {
		return p, nil, diag.New("diagnostic.preferences.networkInvalid", "stored download settings are invalid or contain credentials; file preserved")
	}
	if p.BypassRules, _, err = p.BypassRules.Normalized(); err != nil {
		return Values{}, nil, err
	}
	for i, site := range p.Websites {
		normalized, err := site.Normalized()
		if err != nil {
			return Values{}, nil, err
		}
		if err := checkUniqueWebsite(p.Websites[:i], normalized); err != nil {
			return Values{}, nil, err
		}
		p.Websites[i] = normalized
	}
	return p, raw, nil
}

func validateInstallMirror(prefix string) error {
	if prefix == "" {
		return nil
	}
	if !strings.HasPrefix(prefix, "https://") || strings.Contains(prefix, "#") {
		return diag.New("diagnostic.network.prefixURL", "invalid GitHub acceleration prefix URL")
	}
	cfg := download.Config{Method: download.MethodAccelerated, Prefix: prefix}
	return cfg.ValidateForSave()
}

// SetFirstInstallMirror records only a bootstrap choice. Any existing settings
// without a pending hint may include a deliberate choice of direct downloads.
// The caller holds the instance lock. An empty prefix consumes the hint.
func SetFirstInstallMirror(ctx context.Context, dir, prefix string) error {
	p, old, err := Read(dir)
	if err != nil || (old != nil && p.FirstInstallMirror == "") || p.FirstInstallMirror == prefix {
		return err
	}
	if err := validateInstallMirror(prefix); err != nil {
		return err
	}
	p.FirstInstallMirror = prefix
	return Write(ctx, dir, p, old)
}

// Write publishes an edit based on the previously read bytes. The caller must
// hold the instance lock, or use Edit for a standalone preference change.
func Write(ctx context.Context, dir string, p Values, old []byte) error {
	unlock, err := store.LockFile(ctx, dir, LockFilename)
	if err != nil {
		return err
	}
	defer unlock()
	return write(dir, p, old)
}

func write(dir string, p Values, old []byte) error {
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return store.Replace(filepath.Join(dir, Filename), raw, old, 0600)
}

// Edit holds the instance lock across a read, edit and atomic publication.
func Edit(ctx context.Context, home, dir string, edit func(*Values) error) error {
	unlock, err := store.Lock(ctx, home)
	if err != nil {
		return err
	}
	defer unlock()
	// Separate data homes can share one XDG configuration directory.
	unlockSettings, err := store.LockFile(ctx, dir, LockFilename)
	if err != nil {
		return err
	}
	defer unlockSettings()
	p, old, err := Read(dir)
	if err != nil {
		return err
	}
	if err := edit(&p); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return write(dir, p, old)
}

func ValidIconStyle(style string) bool {
	return style == IconsBasic || style == IconsNerd
}

func ValidTheme(theme string) bool {
	return theme == ThemeLight || theme == ThemeDark || theme == ThemeAuto
}
