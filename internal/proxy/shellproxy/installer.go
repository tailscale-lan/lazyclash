package shellproxy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/store"
)

//go:embed scripts/bash.sh scripts/zsh.sh scripts/fish.fish
var integrationScripts embed.FS

const installReceiptVersion = 1

// A journal holds both versions of each startup file, base64-encoded.
const maxInstallMetadata = 48 << 20

var ErrUninstallPending = errors.New("uninstall pending: another live terminal still needs its first source; initialization files have been preserved")
var ErrInstallPending = errors.New("Shell Integration has an unfinished transaction; retry installation or uninstall")

type installReference struct {
	Path    string `json:"path"`
	Block   string `json:"block"`
	Created bool   `json:"created,omitempty"`
}

type installReceipt struct {
	Version    int                `json:"version"`
	Shell      string             `json:"shell"`
	Script     string             `json:"script"`
	ScriptHash string             `json:"script_hash"`
	Executable string             `json:"executable"`
	References []installReference `json:"references"`
}

type installChange struct {
	Path   string `json:"path"`
	Before []byte `json:"before"`
	After  []byte `json:"after"`
	Exists bool   `json:"exists"`
	Remove bool   `json:"remove,omitempty"`
	Mode   uint32 `json:"mode"`
}

// The private journal records the exact guarded edits, so interruption never
// requires restoring an entire old rc file over subsequent user edits.
type installJournal struct {
	Version   int             `json:"version"`
	Shell     string          `json:"shell"`
	Uninstall bool            `json:"uninstall,omitempty"`
	Receipt   installReceipt  `json:"receipt"`
	Changes   []installChange `json:"changes"`
}

func installerShell(shell string) bool {
	return shell == "bash" || shell == "zsh" || shell == "fish"
}

func (m *Manager) IntegrationPath(shell string) string {
	if !installerShell(shell) {
		return ""
	}
	name := shell + ".sh"
	if shell == "fish" {
		name = "fish.fish"
	}
	return filepath.Join(m.ConfigDir, name)
}

func (m *Manager) ActivationCommand(shell string) string {
	path := m.IntegrationPath(shell)
	if path == "" {
		return ""
	}
	return "source " + integrationQuote(path, shell)
}

func integrationQuote(value, shell string) string {
	if shell == "fish" {
		return "'" + strings.NewReplacer("\\", "\\\\", "'", "\\'").Replace(value) + "'"
	}
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func installerHash(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

func (m *Manager) installMetadata() string { return filepath.Join(m.ConfigDir, "metadata") }
func (m *Manager) installReceiptPath(shell string) string {
	return filepath.Join(m.installMetadata(), "installed-"+shell+".json")
}
func (m *Manager) installJournalPath(shell string) string {
	return filepath.Join(m.installMetadata(), "pending-"+shell+".json")
}

// Installation checks the published receipt and the actual script/reference
// bytes. An rc reference by itself does not mean that the current shell loaded
// the integration; Current separately validates its runtime session marker.
func (m *Manager) Installation(shell string) (bool, error) {
	state, err := m.installationState(shell)
	return state == "installed", err
}

func (m *Manager) installationState(shell string) (string, error) {
	if !installerShell(shell) {
		return "uninstalled", nil
	}
	if _, err := os.Lstat(m.installJournalPath(shell)); err == nil {
		return "", ErrInstallPending
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	receipt, _, err := m.readInstallReceipt(shell)
	if errors.Is(err, os.ErrNotExist) {
		return "uninstalled", nil
	}
	if err != nil {
		return "", err
	}
	script, missing, err := m.inspectInstallation(&receipt)
	if err != nil {
		return "conflict", err
	}
	if script == nil || len(missing) > 0 {
		return "incomplete", nil
	}
	_, header, err := integrationTemplate(filepath.Base(receipt.Script))
	if err != nil {
		return "", err
	}
	// A different installation may still own a working hook. Repair it only
	// if the recorded entry disappeared or its script template changed.
	if !bytes.HasPrefix(script, []byte(header)) || !filepath.IsAbs(receipt.Executable) {
		return "outdated", nil
	}
	entry, err := os.Stat(receipt.Executable)
	if err != nil || !entry.Mode().IsRegular() || entry.Mode().Perm()&0111 == 0 {
		return "outdated", nil
	}
	return "installed", nil
}

var errUnsupportedShell = errors.New("unsupported calling shell")

// InstallCurrent prepares startup files without changing any session's proxy request.
func (m *Manager) InstallCurrent() error {
	owner, err := m.currentOwner()
	if errors.Is(err, errUnsupportedShell) {
		return nil
	} // Manual shells need no startup hook.
	if err != nil {
		return err
	}
	return m.Install(owner.Shell)
}

// Install prepares the hook for the next interactive shell.
func (m *Manager) Install(shell string) error {
	return m.install(shell, false)
}

// UpdateCurrent refreshes an outdated, receipt-owned hook. A concurrent
// uninstall must not turn the update into a fresh installation.
func (m *Manager) UpdateCurrent() error {
	owner, err := m.currentOwner()
	if err != nil {
		return err
	}
	return m.install(owner.Shell, true)
}

func (m *Manager) install(shell string, outdatedOnly bool) error {
	if !installerShell(shell) {
		return fmt.Errorf("unsupported shell %q", shell)
	}
	if err := m.prepareInstallDirs(); err != nil {
		return err
	}
	unlock, err := m.lockInstaller()
	if err != nil {
		return err
	}
	defer unlock()
	if err := m.recoverInstall(shell); err != nil {
		return err
	}
	if outdatedOnly {
		state, err := m.installationState(shell)
		if err != nil || state != "outdated" {
			return err
		}
	}
	executable, err := integrationExecutable()
	if err != nil {
		return err
	}
	journal, err := m.planInstall(shell, executable)
	if err != nil || len(journal.Changes) == 0 {
		return err
	}
	return m.commitInstall(journal)
}

func (m *Manager) lockInstaller() (func(), error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return store.Lock(ctx, m.installMetadata())
}

func (m *Manager) prepareInstallDirs() error {
	if err := secureDir(m.ConfigDir); err != nil {
		return err
	}
	return secureDir(m.installMetadata())
}

// Homebrew removes version directories during upgrades. Prefer its stable
// entry only when it resolves to this exact image. Do not resolve a different
// installation from PATH or store an arbitrary wrapper in a startup file.
func integrationExecutable() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return stableEntry(path), nil
}

func stableEntry(path string) string {
	for _, marker := range []string{"/Caskroom/lazyclash/", "/Cellar/lazyclash/", "/lib/node_modules/lazyclash/", "/lib/node_modules/@nelvko/lazyclash-linux-"} {
		prefix, _, ok := strings.Cut(path, marker)
		if !ok || prefix == "" {
			continue
		}
		entry := filepath.Join(prefix, "bin/lazyclash")
		if actual, err := filepath.EvalSymlinks(entry); err == nil && actual == path {
			return entry
		}
	}
	return path
}

// The template fingerprint is independent of the executable's install path.
// inspectInstallation separately verifies ownership of the entire rendered file.
func integrationTemplate(filename string) (string, string, error) {
	script, err := integrationScripts.ReadFile("scripts/" + filename)
	if err != nil {
		return "", "", err
	}
	hash := sha256.Sum256([]byte(string(script) + "\x00" + proxy.Bypass))
	return string(script), fmt.Sprintf("# lazyclash hook %x\n", hash), nil
}

func renderIntegrationScript(filename, shell, executable string) ([]byte, error) {
	script, header, err := integrationTemplate(filename)
	if err != nil {
		return nil, err
	}
	bypass := proxy.Bypass
	if shell == "fish" {
		bypass = strings.ReplaceAll(bypass, ",", " ")
	}
	text := strings.NewReplacer("@LAZYCLASH_EXECUTABLE@", integrationQuote(executable, shell), "@LAZYCLASH_BYPASS@", bypass)
	return []byte(header + text.Replace(script)), nil
}

func (m *Manager) planInstall(shell, executable string) (installJournal, error) {
	journal := installJournal{Version: installReceiptVersion, Shell: shell}
	path := m.IntegrationPath(shell)
	script, err := renderIntegrationScript(filepath.Base(path), shell, executable)
	if err != nil {
		return journal, err
	}
	// A release install can replace a previously downloaded standalone binary.
	// Refresh only our verified script so new shells call the installed path.
	if receipt, _, err := m.readInstallReceipt(shell); err == nil {
		before, missing, err := m.inspectInstallation(&receipt)
		if err != nil {
			return journal, err
		}
		journal.Receipt = receipt
		if !bytes.Equal(before, script) || receipt.Executable != executable {
			journal.Receipt.Executable = executable
			journal.Receipt.ScriptHash = installerHash(script)
			journal.Changes = append(journal.Changes, installChange{Path: path, Before: before, After: script, Exists: before != nil, Mode: 0600})
		}
		journal.Changes = append(journal.Changes, missing...)
		return journal, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return journal, err
	}
	journal.Receipt = installReceipt{Version: installReceiptVersion, Shell: shell, Script: path, Executable: executable, ScriptHash: installerHash(script)}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return journal, err
		}
		return journal, errors.New("unmanaged integration script already exists; refusing to overwrite")
	}
	journal.Changes = append(journal.Changes, installChange{Path: path, After: script, Mode: 0600})
	paths, err := m.startupPaths(shell)
	if err != nil {
		return journal, err
	}
	for _, rc := range paths {
		before, mode, exists, err := readStartup(rc)
		if err != nil {
			return journal, err
		}
		if hasIntegrationReference(before, path) {
			return journal, referenceConflict(rc)
		}
		ref, change := m.appendReference(shell, rc, before, mode, exists)
		journal.Receipt.References = append(journal.Receipt.References, ref)
		journal.Changes = append(journal.Changes, change)
	}
	return journal, nil
}

// Also recognize an unmarked source line so repair cannot append a second hook.
func hasIntegrationReference(raw []byte, script string) bool {
	return bytes.Contains(raw, []byte("# >>> lazyclash Shell Integration")) ||
		bytes.Contains(raw, []byte("# <<< lazyclash Shell Integration")) ||
		bytes.Contains(raw, []byte("lazyclash/shell/"+filepath.Base(script)))
}

func referenceConflict(path string) error {
	return diag.New("diagnostic.shell.referenceConflict", "check the existing lazyclash startup reference in %s for edits or duplicates, then retry", path)
}

func (m *Manager) appendReference(shell, path string, before []byte, mode os.FileMode, exists bool) (installReference, installChange) {
	block := m.integrationReference(shell)
	if len(before) > 0 {
		block = "\n" + block
	}
	ref := installReference{Path: path, Block: block, Created: !exists}
	after := append(append([]byte{}, before...), block...)
	return ref, installChange{Path: path, Before: before, After: after, Exists: exists, Mode: uint32(mode.Perm())}
}

func (m *Manager) startupPaths(shell string) ([]string, error) {
	if !filepath.IsAbs(m.HomeDir) {
		return nil, errors.New("shell home directory must be absolute")
	}
	switch shell {
	case "bash":
		paths := []string{filepath.Join(m.HomeDir, ".bashrc")}
		// Bash login shells read only the first readable file in this order.
		// Do not create .bash_profile when that would shadow an existing .profile.
		for _, name := range []string{".bash_profile", ".bash_login", ".profile"} {
			path := filepath.Join(m.HomeDir, name)
			info, err := os.Lstat(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("refusing non-regular or symlink shell file: %s", path)
			}
			f, err := os.Open(path)
			if errors.Is(err, os.ErrPermission) {
				continue
			}
			if err != nil {
				return nil, err
			}
			f.Close()
			return append(paths, path), nil
		}
		return append(paths, filepath.Join(m.HomeDir, ".bash_profile")), nil
	case "zsh":
		dir := os.Getenv("ZDOTDIR")
		if dir == "" {
			dir = m.HomeDir
		}
		if !filepath.IsAbs(dir) {
			return nil, errors.New("ZDOTDIR must be absolute for automatic installation")
		}
		return []string{filepath.Join(dir, ".zshrc")}, nil
	case "fish":
		// ConfigDir is <resolved config home>/lazyclash/shell. Keep the
		// startup reference in the same scope (including sudo isolation).
		base := filepath.Dir(filepath.Dir(m.ConfigDir))
		return []string{filepath.Join(base, "fish", "conf.d", "lazyclash.fish")}, nil
	}
	return nil, fmt.Errorf("unsupported shell %q", shell)
}

func (m *Manager) integrationReference(shell string) string {
	path := integrationQuote(m.IntegrationPath(shell), shell)
	start := "# >>> lazyclash Shell Integration (" + shell + ") >>>\n"
	end := "# <<< lazyclash Shell Integration (" + shell + ") <<<\n"
	switch shell {
	case "bash":
		return start + "if [ -n \"${BASH_VERSION-}\" ] && [ -r " + path + " ]; then\n  . " + path + "\nfi\n" + end
	case "zsh":
		return start + "if [[ -o interactive ]] && [[ -r " + path + " ]]; then\n  source " + path + "\nfi\n" + end
	case "fish":
		return start + "if status is-interactive; and test -r " + path + "\n    source " + path + "\nend\n" + end
	}
	return ""
}

func readStartup(path string) ([]byte, os.FileMode, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0600, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, false, fmt.Errorf("refusing non-regular or symlink shell file: %s", path)
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || int(stat.Uid) != os.Geteuid() {
		return nil, 0, false, fmt.Errorf("shell file is not owned by current user: %s", path)
	}
	if info.Mode().Perm()&0022 != 0 {
		return nil, 0, false, fmt.Errorf("shell file is writable by another user: %s", path)
	}
	data, err := store.ReadObserved(path, info, store.MaxReadSize)
	return data, info.Mode(), true, err
}

func (m *Manager) readInstallReceipt(shell string) (installReceipt, []byte, error) {
	var receipt installReceipt
	raw, err := readInstallMetadata(m.installReceiptPath(shell))
	if err != nil {
		return receipt, nil, err
	}
	if json.Unmarshal(raw, &receipt) != nil || receipt.Version != installReceiptVersion || receipt.Shell != shell || receipt.Script != m.IntegrationPath(shell) || len(receipt.References) == 0 {
		return receipt, nil, errors.New("invalid Shell Integration installation receipt; preserving files")
	}
	for _, ref := range receipt.References {
		if !filepath.IsAbs(ref.Path) || ref.Block == "" || !strings.Contains(ref.Block, "# >>> lazyclash Shell Integration ("+shell+") >>>") {
			return receipt, nil, errors.New("invalid Shell Integration reference receipt; preserving files")
		}
	}
	return receipt, raw, nil
}

// Inspect all receipt-owned files before staging any writes. A missing reference
// can be appended to the current contents; a partially edited block needs review.
func (m *Manager) inspectInstallation(receipt *installReceipt) ([]byte, []installChange, error) {
	script, err := readInstallMetadata(receipt.Script)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	if err == nil && installerHash(script) != receipt.ScriptHash {
		return nil, nil, diag.New("diagnostic.shell.scriptConflict", "the integration script %s has local changes; move it to a backup location and retry", receipt.Script)
	}
	// Even an intact reference may no longer load after a higher-priority
	// Bash login file appears or ZDOTDIR changes. Leave both paths alone.
	paths, err := m.startupPaths(receipt.Shell)
	if err != nil {
		return nil, nil, err
	}
	var missing []installChange
	for i, ref := range receipt.References {
		if !slices.Contains(paths, ref.Path) {
			return nil, nil, diag.New("diagnostic.shell.startupMoved", "the recorded startup file %s is no longer selected by this shell; check the startup files before reinstalling", ref.Path)
		}
		raw, mode, exists, err := readStartup(ref.Path)
		if err != nil {
			return nil, nil, err
		}
		beforeBlock, afterBlock, found := bytes.Cut(raw, []byte(ref.Block))
		if found && !hasIntegrationReference(beforeBlock, receipt.Script) && !hasIntegrationReference(afterBlock, receipt.Script) {
			continue
		}
		if found || hasIntegrationReference(raw, receipt.Script) {
			return nil, nil, referenceConflict(ref.Path)
		}
		var change installChange
		receipt.References[i], change = m.appendReference(receipt.Shell, ref.Path, raw, mode, exists)
		missing = append(missing, change)
	}
	return script, missing, nil
}

// Check both versions of every file and prepare the receipt before publishing
// a transaction or resuming one. Bash can have two individually valid startup
// files whose combined payload already exceeds the journal limit.
func (j installJournal) preflight() (receipt []byte, err error) {
	payload := 0
	for _, c := range j.Changes {
		if len(c.Before) > store.MaxReadSize || len(c.After) > store.MaxReadSize {
			return nil, store.ErrFileSize
		}
		payload += base64.StdEncoding.EncodedLen(len(c.Before)) + base64.StdEncoding.EncodedLen(len(c.After))
		if payload > maxInstallMetadata {
			return nil, store.ErrFileSize
		}
	}
	if j.Uninstall {
		return nil, nil
	}
	receipt, err = json.MarshalIndent(j.Receipt, "", "  ")
	if len(receipt) > maxInstallMetadata {
		return nil, store.ErrFileSize
	}
	return receipt, err
}

func (m *Manager) commitInstall(journal installJournal) error {
	receipt, err := journal.preflight()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(journal)
	if err != nil {
		return err
	}
	if err := store.ReplaceWithLimit(m.installJournalPath(journal.Shell), raw, nil, 0600, maxInstallMetadata); err != nil {
		return err
	}
	return m.finishInstall(journal, raw, receipt)
}

func (m *Manager) recoverInstall(shell string) error {
	raw, err := readInstallMetadata(m.installJournalPath(shell))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var journal installJournal
	if json.Unmarshal(raw, &journal) != nil || journal.Version != installReceiptVersion || journal.Shell != shell || journal.Receipt.Shell != shell || journal.Receipt.Script != m.IntegrationPath(shell) {
		return errors.New("invalid Shell Integration journal; preserving files")
	}
	receipt, err := journal.preflight()
	if err != nil {
		return err
	}
	return m.finishInstall(journal, raw, receipt)
}

// Startup backups/journals can be larger than hook state, but remain private.
// Keep a finite limit while allowing two base64-encoded 16 MiB startup versions.
func readInstallMetadata(path string) ([]byte, error) {
	if err := managedDir(filepath.Dir(path), false); err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || !owned(info) || info.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("unsafe private Shell Integration metadata: %s", path)
	}
	return store.ReadObserved(path, info, maxInstallMetadata)
}

func (m *Manager) finishInstall(journal installJournal, raw, receipt []byte) error {
	for i, change := range journal.Changes {
		if !filepath.IsAbs(change.Path) || change.Path == m.installJournalPath(journal.Shell) || change.Path == m.installReceiptPath(journal.Shell) {
			return errors.New("invalid shell startup transaction path")
		}
		actual, actualMode, exists, err := readStartup(change.Path)
		if err != nil {
			return err
		}
		if change.Remove && !exists || !change.Remove && exists && bytes.Equal(actual, change.After) {
			continue
		}
		if exists != change.Exists || !bytes.Equal(actual, change.Before) {
			return fmt.Errorf("shell file changed during transaction: %s; preserving journal", change.Path)
		}
		if exists && !change.Remove && actualMode.Perm() != os.FileMode(change.Mode).Perm() {
			return fmt.Errorf("shell file permissions changed during transaction: %s; preserving journal", change.Path)
		}
		if change.Exists {
			backup := filepath.Join(m.installMetadata(), fmt.Sprintf("backup-%s-%d-%s", journal.Shell, i, installerHash(change.Before)))
			if old, _, present, err := readStartup(backup); err != nil {
				return err
			} else if present && !bytes.Equal(old, change.Before) {
				return errors.New("Shell Integration backup was modified")
			} else if !present {
				if err := store.Replace(backup, change.Before, nil, 0600); err != nil {
					return err
				}
			}
		}
		if err := ensureStartupParent(change.Path); err != nil {
			return err
		}
		if change.Remove {
			err = store.Remove(change.Path, change.Before)
		} else {
			expected := change.Before
			if !change.Exists {
				expected = nil
			}
			err = store.Replace(change.Path, change.After, expected, os.FileMode(change.Mode))
		}
		if err != nil {
			return err
		}
	}
	path := m.installReceiptPath(journal.Shell)
	_, old, err := m.readInstallReceipt(journal.Shell)
	if !errors.Is(err, os.ErrNotExist) && err != nil {
		return err
	}
	if journal.Uninstall {
		if old != nil {
			if err := store.RemoveWithLimit(path, old, maxInstallMetadata); err != nil {
				return err
			}
		}
	} else if !bytes.Equal(receipt, old) {
		if err := store.ReplaceWithLimit(path, receipt, old, 0600, maxInstallMetadata); err != nil {
			return err
		}
	}
	return store.RemoveWithLimit(m.installJournalPath(journal.Shell), raw, maxInstallMetadata)
}

// Existing user configuration directories need not be private, but must not be
// symlinks or writable by another user. Newly created parents are private.
func ensureStartupParent(path string) error {
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(parent)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 {
		return fmt.Errorf("unsafe shell configuration directory: %s", parent)
	}
	if stat, ok := info.Sys().(*syscall.Stat_t); !ok || int(stat.Uid) != os.Geteuid() {
		return fmt.Errorf("shell configuration directory is not owned by current user: %s", parent)
	}
	return nil
}

// removeInstallation removes installation files only. The caller must first wait
// for its shell's restoration ACK; live sessions in other terminals retain their
// state and in-memory hooks. Never restore a backup over the user's current rc.
func (m *Manager) removeInstallation() error {
	if _, err := os.Lstat(m.ConfigDir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := m.prepareInstallDirs(); err != nil {
		return err
	}
	unlock, err := m.lockInstaller()
	if err != nil {
		return err
	}
	defer unlock()
	unlockState, err := m.stateLock()
	if err != nil {
		return err
	}
	defer unlockState()
	if err := m.preservePendingActivation(); err != nil {
		return err
	}
	for _, shell := range []string{"bash", "zsh", "fish"} {
		if err := m.recoverInstall(shell); err != nil {
			return err
		}
		receipt, _, err := m.readInstallReceipt(shell)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		journal, err := m.planUninstall(receipt)
		if err != nil {
			return err
		}
		if err := m.commitInstall(journal); err != nil {
			return err
		}
	}
	return nil
}

func pendingNeedsIntegration(pending pendingRecord, now time.Time, alive bool) bool {
	return pending.Enabled && alive && !pending.UpdatedAt.IsZero() && !pending.UpdatedAt.After(now.Add(time.Minute)) && now.Sub(pending.UpdatedAt) <= pendingTTL
}

func (m *Manager) preservePendingActivation() error {
	entries, err := os.ReadDir(filepath.Join(m.StateDir, "pending"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	now := time.Now()
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		var pending pendingRecord
		if err := readJSON(filepath.Join(m.StateDir, "pending", entry.Name()), &pending); err != nil {
			return fmt.Errorf("cannot verify another terminal's pending activation; preserving initialization files: %w", err)
		}
		if pendingNeedsIntegration(pending, now, m.isOwnerAlive(pending.Owner)) {
			return ErrUninstallPending
		}
	}
	return nil
}

func (m *Manager) planUninstall(receipt installReceipt) (installJournal, error) {
	journal := installJournal{Version: installReceiptVersion, Shell: receipt.Shell, Uninstall: true, Receipt: receipt}
	for _, ref := range receipt.References {
		before, mode, exists, err := readStartup(ref.Path)
		if err != nil {
			return journal, err
		}
		if !exists {
			continue
		}
		if bytes.Count(before, []byte(ref.Block)) != 1 {
			return journal, fmt.Errorf("owned Shell Integration reference was modified: %s; preserving file", ref.Path)
		}
		after := bytes.Replace(before, []byte(ref.Block), nil, 1)
		journal.Changes = append(journal.Changes, installChange{Path: ref.Path, Before: before, After: after, Exists: true, Remove: ref.Created && len(after) == 0, Mode: uint32(mode.Perm())})
	}
	script, err := readInstallMetadata(receipt.Script)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return journal, err
	}
	if err == nil {
		if installerHash(script) != receipt.ScriptHash {
			return journal, errors.New("owned Shell Integration script was modified; preserving it")
		}
		journal.Changes = append(journal.Changes, installChange{Path: receipt.Script, Before: script, Exists: true, Remove: true})
	}
	return journal, nil
}
