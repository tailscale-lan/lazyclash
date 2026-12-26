// Package sysproxy manages the manual proxy in the caller's local graphical login.
package sysproxy

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/proxy"

	"github.com/nelvko/lazyclash/internal/store"
)

// Status describes desktop settings, independently of the core's availability.
type Status struct {
	Bypass, InheritedBypass, LiveBypass string `json:"-"`
	HiddenBypass, ReversedBypass        bool   `json:"-"`
	Desktop                             string `json:"desktop,omitempty"`
	Available                           bool   `json:"available"`
	Owned                               bool   `json:"owned"`
	Applied                             bool   `json:"applied"`
	Conflict                            bool   `json:"conflict"`
	Port                                int    `json:"port,omitempty"`
	RefreshPending                      bool   `json:"refresh_pending,omitempty"`
	Detail                              string `json:"detail,omitempty"`
}

type journal struct {
	Owner    string   `json:"owner"`
	Original snapshot `json:"original"`
	Bypass   []string `json:"bypass"`
	Port     int      `json:"port"`
	// During a port change either complete settings transaction may be live.
	Previous       int     `json:"previous_port,omitempty"`
	PreviousBypass *string `json:"previous_bypass,omitempty"`
	// A KIO notification can fail independently of the configuration write.
	RefreshPending bool `json:"refresh_pending,omitempty"`
	Restoring      bool `json:"restoring,omitempty"`
}

var (
	errUnavailable = errors.New("desktop proxy settings are unavailable or read-only")
	errChanged     = errors.New("desktop proxy settings changed outside lazyclash")
)

type field struct {
	Value any  `json:"value"`
	User  bool `json:"user"`
}

type snapshot map[string]field

type change struct {
	Before snapshot `json:"before"`
	After  snapshot `json:"after"`
}

// A settings database may be shared by different desktop environments.
// Its name keys the ownership journal; desktop is only the display label.
type desktopSettings struct {
	database    string
	refresh     func(context.Context) error
	access      func(context.Context, *change) (snapshot, error)
	canTakeOver func(snapshot) bool
	target      func(*journal, int) snapshot
}

type manager struct {
	dir     string
	desktop string
	desktopSettings
}

// Desktop backends only operate on the account's default settings database.
// Ignore relative XDG values; do not broaden the trusted absolute path by
// lexically cleaning away "..", which may cross a symlink.
func desktopJournalDir(home, config string) (string, error) {
	dir := filepath.Join(home, ".config")
	if filepath.IsAbs(config) && config != dir {
		return "", errUnavailable
	}
	return filepath.Join(dir, "lazyclash", "desktop-proxy"), nil
}

func current(ctx context.Context) (manager, error) {
	family := CurrentDesktop(ctx)
	if family == "" {
		return manager{}, errUnavailable
	}
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || !filepath.IsAbs(account.HomeDir) || os.Getenv("HOME") != account.HomeDir {
		return manager{}, errUnavailable
	}
	dir, err := desktopJournalDir(account.HomeDir, os.Getenv("XDG_CONFIG_HOME"))
	if err != nil {
		return manager{}, err
	}
	m := manager{dir: dir}
	switch family {
	case "kde":
		m.desktop = "KDE Plasma"
		m.desktopSettings, err = plasmaSettings()
	default:
		m.desktop = map[string]string{
			"gnome": "GNOME", "cinnamon": "Cinnamon", "mate": "MATE",
			"budgie": "Budgie", "unity": "Unity", "deepin": "Deepin",
			"pantheon": "Pantheon", "ukui": "UKUI",
		}[family]
		if m.desktop == "" {
			return manager{}, errUnavailable
		}
		m.desktopSettings = gsettingsBackend(family)
	}
	return m, err
}

func Inspect(ctx context.Context, owner string) (Status, error) {
	m, err := current(ctx)
	if errors.Is(err, errUnavailable) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, err
	}
	return m.inspect(ctx, owner)
}

func (m manager) inspect(ctx context.Context, owner string) (Status, error) {
	unlock, err := store.ReadLock(ctx, m.dir)
	if err != nil {
		return Status{}, err
	}
	record, raw, recordErr := m.load()
	if record != nil && record.Owner == owner && record.Previous != 0 {
		// Observing the new port can complete an interrupted transaction.
		// Take the writer lock before reading desktop state and reload the
		// journal in case another operation finished while switching locks.
		unlock()
		unlock, err = store.Lock(ctx, m.dir)
		if err != nil {
			return Status{}, err
		}
		record, raw, recordErr = m.load()
	}
	defer unlock()
	live, err := m.access(ctx, nil)
	if errors.Is(err, errUnavailable) && (record == nil || record.Owner != owner) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, err
	}
	if recordErr != nil {
		return Status{Available: true, Desktop: m.desktop}, recordErr
	}
	status, _, err := m.observeLocked(record, raw, live, owner)
	return status, err
}

func (m manager) load() (*journal, []byte, error) {
	raw, err := store.Read(filepath.Join(m.dir, m.database+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var j journal
	if json.Unmarshal(raw, &j) != nil || j.Owner == "" || j.Port < 1 || j.Port > 65535 ||
		j.Previous < 0 || j.Previous > 65535 || j.Restoring && !j.RefreshPending ||
		j.RefreshPending && m.refresh == nil || !m.canTakeOver(j.Original) {
		return nil, nil, errors.New("invalid desktop proxy ownership record")
	}
	return &j, raw, nil
}

// After resetting a key its inherited default may have changed since takeover.
func sameOverrides(a, b snapshot) bool {
	if len(a) != len(b) {
		return false
	}
	for key, old := range a {
		cur, ok := b[key]
		if !ok || cur.User != old.User || cur.User && !reflect.DeepEqual(cur.Value, old.Value) {
			return false
		}
	}
	return true
}

func (m manager) observeLocked(j *journal, raw []byte, live snapshot, owner string) (Status, []byte, error) {
	s := Status{Available: true, Desktop: m.desktop}
	base := live
	if j != nil && j.Owner == owner {
		base = j.Original
	}
	s.LiveBypass, s.HiddenBypass, s.ReversedBypass = readBypass(live)
	inherited, hidden, reversed := readBypass(base)
	if !reversed {
		s.InheritedBypass = inherited
	}
	s.HiddenBypass = s.HiddenBypass || hidden
	switch {
	case j == nil:
		s.Conflict = !m.canTakeOver(live)
	case j.Owner != owner:
		s.Conflict = true
	default:
		s.Owned = true
		for i, port := range []int{j.Port, j.Previous} {
			target := *j
			if i == 1 && j.PreviousBypass != nil {
				target.Bypass = strings.FieldsFunc(*j.PreviousBypass, func(r rune) bool { return r == ',' })
			}
			if port > 0 && reflect.DeepEqual(live, m.target(&target, port)) {
				s.Bypass = strings.Join(target.Bypass, ",")
				s.Applied, s.Port, s.RefreshPending = true, port, j.RefreshPending
				// Once the new port has been observed the old port can only
				// be an external edit. Retire it without writing the desktop.
				if j.Previous != 0 && i == 0 {
					j.PreviousBypass = nil
					j.Previous = 0
					updated, err := saveJournal(filepath.Join(m.dir, m.database+".json"), j, raw)
					return s, updated, err
				}
				return s, raw, nil
			}
		}
		s.Conflict = !sameOverrides(j.Original, live) || !m.canTakeOver(live)
		s.RefreshPending = j.Restoring && !s.Conflict
	}
	if s.Conflict {
		s.Detail = "desktop proxy settings are managed elsewhere or have changed"
	}
	return s, raw, nil
}

// Reversed KDE exceptions name destinations to proxy. They are shown as such
// in readback and excluded from the inherited bypass preview.
func readBypass(s snapshot) (string, bool, bool) {
	if host, ok := s["NoProxyFor"].Value.(string); ok {
		flag, _ := s["ReversedException"].Value.(string)
		reversed := slices.Contains([]string{"true", "yes", "on", "1"}, strings.ToLower(flag))
		display, hidden := proxy.DisplayBypass(host)
		return display, hidden, reversed
	}
	var entries []string
	items, _ := s["ignore-hosts"].Value.([]any)
	for _, item := range items {
		if host, ok := item.(string); ok {
			entries = append(entries, host)
		}
	}
	display, hidden := proxy.DisplayBypass(entries...)
	return display, hidden, false
}

// Set explicitly enables the proxy or releases ownership (port zero).
func Set(ctx context.Context, owner string, port int, bypass []string) error {
	m, err := current(ctx)
	if err != nil {
		return err
	}
	return m.update(ctx, owner, port, bypass, false)
}

// Reconcile updates only an unchanged, currently applied proxy owned by this
// instance. The ownership check and update are serialized with explicit Set.
func Reconcile(ctx context.Context, owner string, port int, bypass []string) error {
	m, err := current(ctx)
	if errors.Is(err, errUnavailable) {
		return nil
	}
	if err != nil {
		return err
	}
	return m.update(ctx, owner, port, bypass, true)
}

func (m manager) update(ctx context.Context, owner string, port int, bypass []string, automatic bool) error {
	if owner == "" || port < 0 || port > 65535 {
		return errors.New("invalid desktop proxy owner or port")
	}
	path := filepath.Join(m.dir, m.database+".json")
	if automatic {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
	}
	// Explicit acquisition may start with no record. Check writability before
	// creating any files. Automatic updates only visit an existing record.
	if !automatic {
		if _, err := m.access(ctx, nil); err != nil {
			return err
		}
	}
	unlock, err := store.Lock(ctx, m.dir)
	if err != nil {
		return err
	}
	defer unlock()
	record, raw, err := m.load()
	if err != nil {
		return err
	}
	if automatic && (record == nil || record.Owner != owner) {
		return nil
	}
	live, err := m.access(ctx, nil)
	if err != nil {
		return err
	}
	status, raw, err := m.observeLocked(record, raw, live, owner)
	if err != nil {
		return err
	}
	if automatic && record.Restoring {
		// Finish a previously requested release even if the core restarted.
		port = 0
	}
	if automatic && !status.Applied && !(record.Restoring && !status.Conflict) {
		return nil
	}
	if port == 0 {
		if !status.Owned {
			return nil
		}
		if status.Applied {
			if m.refresh != nil && !record.Restoring {
				record.Restoring, record.RefreshPending = true, true
				raw, err = saveJournal(path, record, raw)
				if err != nil {
					return err
				}
			}
			if err := m.replace(ctx, live, record.Original); err != nil {
				return err
			}
		}
		if record.RefreshPending && !status.Conflict && m.refresh != nil {
			if err := m.refresh(ctx); err != nil {
				return err
			}
		}
		// An external change relinquishes the entire group. Restoring even
		// individually unchanged fields could break the new configuration.
		return store.Remove(path, raw)
	}
	if status.Conflict {
		return errChanged
	}
	if record == nil {
		record = &journal{Owner: owner, Original: live}
	}
	if !status.Applied || status.Port != port || status.Bypass != strings.Join(bypass, ",") || record.Restoring {
		record.PreviousBypass = nil
		if status.Applied {
			record.PreviousBypass = &status.Bypass
		}
		record.Bypass = slices.Clone(bypass)
		record.Previous, record.Port = status.Port, port
		record.RefreshPending, record.Restoring = m.refresh != nil, false
		raw, err = saveJournal(path, record, raw)
		if err != nil {
			return err
		}
		if err := m.replace(ctx, live, m.target(record, port)); err != nil {
			return err
		}
	}
	if record.RefreshPending {
		if err := m.refresh(ctx); err != nil {
			return err
		}
	} else if record.Previous == 0 {
		return nil
	}
	record.Previous, record.Port, record.RefreshPending = 0, port, false
	record.PreviousBypass = nil
	_, err = saveJournal(path, record, raw)
	return err
}

func saveJournal(path string, record *journal, previous []byte) ([]byte, error) {
	raw, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	return raw, store.Replace(path, raw, previous, 0600)
}

func (m manager) replace(ctx context.Context, before, after snapshot) error {
	// Compare all managed fields again in the writer, immediately before apply.
	if _, err := m.access(ctx, &change{before, after}); err != nil {
		return err
	}
	live, err := m.access(ctx, nil)
	if err != nil {
		return err
	}
	if !sameOverrides(after, live) {
		return errors.New("desktop did not confirm the requested proxy settings")
	}
	return nil
}
