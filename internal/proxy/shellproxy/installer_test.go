package shellproxy

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func installerManager(t *testing.T) *Manager {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	testutil.NoError(t, err)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	return &Manager{HomeDir: home, ConfigDir: filepath.Join(home, ".config", "lazyclash", "shell"), StateDir: filepath.Join(home, ".cache", "lazyclash", "shell")}
}

func writeStartup(t *testing.T, path, value string) {
	t.Helper()
	testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	testutil.NoError(t, os.WriteFile(path, []byte(value), 0600))
}

func startupValue(t *testing.T, path string) string {
	t.Helper()
	value, err := os.ReadFile(path)
	testutil.NoError(t, err)
	return string(value)
}

func TestInstallBashUsesActualLoginPriority(t *testing.T) {
	for _, files := range [][]string{{}, {".profile"}, {".bash_login", ".profile"}, {".bash_profile", ".bash_login", ".profile"}} {
		t.Run(strings.Join(files, "+"), func(t *testing.T) {
			m := installerManager(t)
			for _, file := range files {
				writeStartup(t, filepath.Join(m.HomeDir, file), "# user "+file+"\n")
			}
			testutil.NoError(t, m.Install("bash"))
			selected := ".bash_profile"
			if len(files) > 0 {
				selected = files[0]
			}
			for _, file := range []string{".bash_profile", ".bash_login", ".profile"} {
				path := filepath.Join(m.HomeDir, file)
				content, err := os.ReadFile(path)
				if file == selected {
					if err != nil || !bytes.Contains(content, []byte("# >>> lazyclash Shell Integration (bash) >>>")) {
						t.Fatalf("selected startup %s: %s, %v", file, content, err)
					}
				} else if err == nil && bytes.Contains(content, []byte("lazyclash")) {
					t.Fatalf("modified lower-priority startup %s", file)
				} else if errors.Is(err, os.ErrNotExist) && file == ".bash_profile" && selected != file {
					// In particular, never shadow an existing .profile/.bash_login.
					continue
				}
			}
			if !strings.Contains(startupValue(t, filepath.Join(m.HomeDir, ".bashrc")), ". '"+m.IntegrationPath("bash")+"'") {
				t.Fatal("non-login interactive Bash has no initialization reference")
			}
		})
	}
}

func TestInstallationDetectsShadowedStartupFile(t *testing.T) {
	for _, shell := range []string{"bash", "zsh"} {
		t.Run(shell, func(t *testing.T) {
			m := installerManager(t)
			old := filepath.Join(m.HomeDir, ".profile")
			next := filepath.Join(m.HomeDir, ".bash_profile")
			if shell == "zsh" {
				old = filepath.Join(m.HomeDir, ".zshrc")
				next = filepath.Join(m.HomeDir, "custom", ".zshrc")
			}
			writeStartup(t, old, "# original\n")
			testutil.NoError(t, m.Install(shell))
			installed := startupValue(t, old)
			writeStartup(t, next, "# new login\n")
			if shell == "zsh" {
				t.Setenv("ZDOTDIR", filepath.Dir(next))
			}
			if state, err := m.installationState(shell); state != "conflict" || err == nil || !strings.Contains(err.Error(), old) {
				t.Fatalf("expected a conflict naming the old entry, got %s, %v", state, err)
			}
			if err := m.Install(shell); err == nil || startupValue(t, old) != installed || startupValue(t, next) != "# new login\n" {
				t.Fatal("moved a startup reference without approval")
			}
			testutil.NoError(t, m.removeInstallation())
			if startupValue(t, old) != "# original\n" || startupValue(t, next) != "# new login\n" {
				t.Fatal("uninstall must remove only the previously installed reference")
			}
		})
	}
}

func TestInstallIdempotentPreservesConfigAndPermissions(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			m := installerManager(t)
			paths, err := m.startupPaths(shell)
			testutil.NoError(t, err)
			const original = "# custom configuration without final newline"
			for _, path := range paths {
				writeStartup(t, path, original)
				testutil.NoError(t, os.Chmod(path, 0640))
			}
			testutil.NoError(t, m.Install(shell))
			first := startupValue(t, paths[0])
			testutil.NoError(t, m.Install(shell))
			if got := startupValue(t, paths[0]); got != first || strings.Count(got, "# >>> lazyclash") != 1 || !strings.HasPrefix(got, original) {
				t.Fatalf("repeat installation changed user configuration: %q", got)
			}
			if ok, err := m.Installation(shell); !ok || err != nil {
				t.Fatalf("installation not verified: %t %v", ok, err)
			}
			for _, path := range paths {
				info, err := os.Stat(path)
				if err != nil || info.Mode().Perm() != 0640 {
					t.Fatalf("startup permissions changed: %v %v", info, err)
				}
			}
			for _, path := range []string{m.ConfigDir, m.installMetadata()} {
				info, err := os.Stat(path)
				if err != nil || info.Mode().Perm() != 0700 {
					t.Fatalf("private directory mode: %v %v", info, err)
				}
			}
			for _, path := range []string{m.IntegrationPath(shell), m.installReceiptPath(shell)} {
				info, err := os.Stat(path)
				if err != nil || info.Mode().Perm() != 0600 {
					t.Fatalf("private integration mode: %v %v", info, err)
				}
			}
			backups, _ := filepath.Glob(filepath.Join(m.installMetadata(), "backup-*"))
			if len(backups) != len(paths) {
				t.Fatalf("backup count %d, want %d", len(backups), len(paths))
			}
			for _, backup := range backups {
				if got := startupValue(t, backup); got != original {
					t.Fatalf("backup differs: %q", got)
				}
			}
		})
	}
}

func TestUpdateOutdatedHookPreservesReferencesAndSessionIntent(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	testutil.NoError(t, m.InstallCurrent())
	testutil.NoError(t, m.Set(true, Endpoint{Host: "127.0.0.1", Port: 17891}))
	rc := filepath.Join(m.HomeDir, ".bashrc")
	beforeRC := startupValue(t, rc) + "# user's later change\n"
	writeStartup(t, rc, beforeRC)

	receipt, _, err := m.readInstallReceipt("bash")
	testutil.NoError(t, err)
	expected := startupValue(t, receipt.Script)
	_, old, _ := strings.Cut(expected, "\n")
	old = strings.ReplaceAll(old, "__shell _attach", "shell _attach")
	writeStartup(t, receipt.Script, old)
	receipt.ScriptHash = installerHash([]byte(old))
	testutil.NoError(t, jsonFile(m.installReceiptPath("bash"), receipt))
	s, err := m.Current()
	if err != nil || s.State != "outdated" || s.ActivationCommand != "" {
		t.Fatalf("outdated hook status: %+v, %v", s, err)
	}
	testutil.NoError(t, m.UpdateCurrent())
	if startupValue(t, rc) != beforeRC || startupValue(t, receipt.Script) != expected {
		t.Fatal("update should replace only the receipt-owned hook")
	}
	s, err = m.Current()
	if err != nil || !s.Installed || !s.Pending || !s.Desired || s.ActivationCommand == "" {
		t.Fatalf("lost existing pending request after update: %+v, %v", s, err)
	}
}

func TestUpdateAfterHookRemovalDoesNotReinstall(t *testing.T) {
	m := stateManager(t, testOwner(100))
	testutil.NoError(t, m.UpdateCurrent())
	if _, err := os.Stat(m.IntegrationPath("bash")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("update unexpectedly installed a hook: %v", err)
	}
}

func TestRepairMissingBashReferencePreservesUserFiles(t *testing.T) {
	m := stateManager(t, testOwner(100))
	rc := filepath.Join(m.HomeDir, ".bashrc")
	profile := filepath.Join(m.HomeDir, ".profile")
	writeStartup(t, profile, "# login\n")
	testutil.NoError(t, m.InstallCurrent())
	originalScript := startupValue(t, m.IntegrationPath("bash"))
	originalProfile := startupValue(t, profile)
	const userRC = "export MY_OPTION=yes" // no final newline
	writeStartup(t, rc, userRC)
	testutil.NoError(t, os.Chmod(rc, 0640))
	status, err := m.Current()
	if err != nil || status.State != "incomplete" || status.ActivationCommand != "" {
		t.Fatalf("expected a repairable installation, got %+v, %v", status, err)
	}
	for range 2 {
		testutil.NoError(t, m.InstallCurrent())
	}
	if got := startupValue(t, rc); got != userRC+"\n"+m.integrationReference("bash") {
		t.Fatalf("unexpected repaired rc: %q", got)
	}
	if startupValue(t, profile) != originalProfile || startupValue(t, m.IntegrationPath("bash")) != originalScript {
		t.Fatal("repair changed an intact file")
	}
	testutil.NoError(t, m.removeInstallation())
	if got := startupValue(t, rc); got != userRC {
		t.Fatalf("uninstall did not restore user's exact contents: %q", got)
	}
	info, err := os.Stat(rc)
	if err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("startup file lost original permissions: %v %v", info, err)
	}
}

func TestRepairPreservesConflictingStartupFilesAndScripts(t *testing.T) {
	for _, issue := range []string{"partial reference", "duplicate reference", "unmarked source", "edited script"} {
		t.Run(issue, func(t *testing.T) {
			m := stateManager(t, testOwner(100))
			testutil.NoError(t, m.InstallCurrent())
			rc := filepath.Join(m.HomeDir, ".bashrc")
			script := m.IntegrationPath("bash")
			path := rc
			switch issue {
			case "partial reference":
				writeStartup(t, rc, "# >>> lazyclash Shell Integration (bash) >>>\n# customized\n")
			case "duplicate reference":
				writeStartup(t, rc, strings.Repeat(m.integrationReference("bash"), 2))
			case "unmarked source":
				writeStartup(t, rc, "source "+script+"\n")
			case "edited script":
				path = script
				writeStartup(t, script, "# custom hook\n")
			}
			before := startupValue(t, path)
			status, err := m.Current()
			if err != nil || status.State != "conflict" || !strings.Contains(status.Detail, path) || status.ActivationCommand != "" {
				t.Fatalf("expected a conflict naming %s, got %+v, %v", path, status, err)
			}
			if err := m.InstallCurrent(); err == nil || !strings.Contains(err.Error(), path) {
				t.Fatalf("installation should explain the conflict at %s: %v", path, err)
			}
			if startupValue(t, path) != before {
				t.Fatal("changed user file")
			}
		})
	}
}

func TestRepairRecreatesMissingHookAndNeverShadowsBashLoginProfile(t *testing.T) {
	m := stateManager(t, testOwner(100))
	testutil.NoError(t, m.InstallCurrent())
	hook := m.IntegrationPath("bash")
	expected := startupValue(t, hook)
	testutil.NoError(t, os.Remove(hook))
	if err := m.InstallCurrent(); err != nil || startupValue(t, hook) != expected {
		t.Fatalf("failed to restore the missing hook: %v", err)
	}
	oldLogin := filepath.Join(m.HomeDir, ".bash_profile")
	testutil.NoError(t, os.Remove(oldLogin))
	writeStartup(t, filepath.Join(m.HomeDir, ".profile"), "# new login configuration\n")
	if err := m.InstallCurrent(); err == nil {
		t.Fatal("repair accepted a stale Bash login path")
	}
	if _, err := os.Lstat(oldLogin); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("repair shadowed the user's .profile: %v", err)
	}
}

func TestInstallZshRespectsZDOTDIR(t *testing.T) {
	m := installerManager(t)
	dot := filepath.Join(m.HomeDir, "custom-zsh")
	t.Setenv("ZDOTDIR", dot)
	testutil.NoError(t, m.Install("zsh"))
	if !strings.Contains(startupValue(t, filepath.Join(dot, ".zshrc")), "source ") {
		t.Fatal("custom ZDOTDIR not initialized")
	}
	if _, err := os.Lstat(filepath.Join(m.HomeDir, ".zshrc")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("default zshrc changed: %v", err)
	}
}

func TestInstallRejectsUnsafeOrUnmanagedFiles(t *testing.T) {
	for _, scenario := range []string{"symlink-rc", "writable-rc", "unmanaged-marker", "unmanaged-script", "symlink-config"} {
		t.Run(scenario, func(t *testing.T) {
			m := installerManager(t)
			rc := filepath.Join(m.HomeDir, ".bashrc")
			writeStartup(t, rc, "# original\n")
			switch scenario {
			case "symlink-rc":
				target := filepath.Join(m.HomeDir, "realrc")
				writeStartup(t, target, "# target\n")
				os.Remove(rc)
				testutil.NoError(t, os.Symlink(target, rc))
			case "writable-rc":
				testutil.NoError(t, os.Chmod(rc, 0666))
			case "unmanaged-marker":
				writeStartup(t, rc, "# >>> lazyclash Shell Integration (bash) >>>\n# unknown\n")
			case "unmanaged-script":
				writeStartup(t, m.IntegrationPath("bash"), "# unknown\n")
			case "symlink-config":
				target := filepath.Join(m.HomeDir, "actual-shell")
				testutil.NoError(t, os.MkdirAll(filepath.Dir(m.ConfigDir), 0700))
				testutil.NoError(t, os.Mkdir(target, 0700))
				testutil.NoError(t, os.Symlink(target, m.ConfigDir))
			}
			before := startupValue(t, rc)
			if err := m.Install("bash"); err == nil {
				t.Fatal("unsafe installation succeeded")
			}
			if after := startupValue(t, rc); after != before {
				t.Fatal("failed installation modified rc")
			}
			if ok, _ := m.Installation("bash"); ok {
				t.Fatal("failed installation reports installed")
			}
		})
	}
}

func TestInstallRecoveryCompletesInterruptedExactEdits(t *testing.T) {
	m := installerManager(t)
	writeStartup(t, filepath.Join(m.HomeDir, ".bashrc"), "# original\n")
	testutil.NoError(t, m.prepareInstallDirs())
	journal, err := m.planInstall("bash", "/bin/lazyclash")
	testutil.NoError(t, err)
	raw, _ := json.Marshal(journal)
	testutil.NoError(t, store.Replace(m.installJournalPath("bash"), raw, nil, 0600))
	change := journal.Changes[0]
	testutil.NoError(t, store.Replace(change.Path, change.After, nil, 0600))
	if ok, err := m.Installation("bash"); ok || err == nil {
		t.Fatal("unfinished installation was reported as complete")
	}
	testutil.NoError(t, m.Install("bash"))
	if ok, err := m.Installation("bash"); !ok || err != nil {
		t.Fatalf("recovered installation not verified: %t %v", ok, err)
	}
	if _, err := os.Lstat(m.installJournalPath("bash")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("completed journal was retained")
	}
}

func TestInstallRecoveryPreservesConcurrentUserEdits(t *testing.T) {
	m := installerManager(t)
	rc := filepath.Join(m.HomeDir, ".bashrc")
	writeStartup(t, rc, "# original\n")
	testutil.NoError(t, m.prepareInstallDirs())
	journal, err := m.planInstall("bash", "/bin/lazyclash")
	testutil.NoError(t, err)
	raw, _ := json.Marshal(journal)
	testutil.NoError(t, store.Replace(m.installJournalPath("bash"), raw, nil, 0600))
	const edited = "# user edited after interrupted installation\n"
	writeStartup(t, rc, edited)
	if err := m.Install("bash"); err == nil {
		t.Fatal("changed startup was overwritten")
	}
	if got := startupValue(t, rc); got != edited {
		t.Fatal("user edits lost")
	}
	if _, err := os.Lstat(m.installJournalPath("bash")); err != nil {
		t.Fatal("conflicting journal not retained")
	}
}

func TestInstallRecoveryPreservesConcurrentPermissionEdits(t *testing.T) {
	m := installerManager(t)
	rc := filepath.Join(m.HomeDir, ".bashrc")
	writeStartup(t, rc, "# original\n")
	testutil.NoError(t, m.prepareInstallDirs())
	journal, err := m.planInstall("bash", "/bin/lazyclash")
	testutil.NoError(t, err)
	raw, _ := json.Marshal(journal)
	testutil.NoError(t, store.Replace(m.installJournalPath("bash"), raw, nil, 0600))
	testutil.NoError(t, os.Chmod(rc, 0640))
	if err := m.Install("bash"); err == nil {
		t.Fatal("concurrent chmod was overwritten")
	}
	info, err := os.Stat(rc)
	if err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("concurrent chmod lost: %v %v", info, err)
	}
}

func TestInstallMetadataRequiresPrivateFiles(t *testing.T) {
	for _, target := range []string{"receipt", "script"} {
		t.Run(target, func(t *testing.T) {
			m := installerManager(t)
			testutil.NoError(t, m.Install("bash"))
			path := m.installReceiptPath("bash")
			if target == "script" {
				path = m.IntegrationPath("bash")
			}
			testutil.NoError(t, os.Chmod(path, 0644))
			if ok, err := m.Installation("bash"); ok || err == nil {
				t.Fatal("non-private metadata accepted")
			}
		})
	}
}

func TestInstallLargeStartupRecovery(t *testing.T) {
	m := installerManager(t)
	rc := filepath.Join(m.HomeDir, ".zshrc")
	original := strings.Repeat("# note\n", 960000)
	writeStartup(t, rc, original)
	testutil.NoError(t, m.prepareInstallDirs())
	executable, err := os.Executable()
	testutil.NoError(t, err)
	journal, err := m.planInstall("zsh", executable)
	testutil.NoError(t, err)
	raw, err := json.Marshal(journal)
	if err != nil || len(raw) <= store.MaxReadSize || len(raw) > maxInstallMetadata {
		t.Fatalf("expected journal larger than ordinary managed files, size=%d, err=%v", len(raw), err)
	}
	path := m.installJournalPath("zsh")
	testutil.NoError(t, os.WriteFile(path, raw, 0600))
	if _, err := store.Read(path); !errors.Is(err, store.ErrFileSize) {
		t.Fatalf("ordinary managed-file limit changed: %v", err)
	}
	testutil.NoError(t, m.Install("zsh"))
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("completed journal retained: %v", err)
	}
	if got := startupValue(t, rc); !strings.HasPrefix(got, original) || strings.Count(got, "# >>> lazyclash") != 1 {
		t.Fatal("large startup file changed outside its new reference")
	}
}

func TestInstallRejectsOversizedChangesBeforePublication(t *testing.T) {
	for _, tc := range []struct {
		name, shell string
		files       []string
		size        int64
	}{
		{"appended startup file", "zsh", []string{".zshrc"}, store.MaxReadSize},
		{"combined journal", "bash", []string{".bashrc", ".profile"}, 10 << 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := installerManager(t)
			for _, file := range tc.files {
				path := filepath.Join(m.HomeDir, file)
				writeStartup(t, path, "# user settings\n")
				testutil.NoError(t, os.Truncate(path, tc.size))
			}
			if err := m.Install(tc.shell); !errors.Is(err, store.ErrFileSize) {
				t.Fatalf("expected size error: %v", err)
			}
			for _, file := range tc.files {
				if info, err := os.Stat(filepath.Join(m.HomeDir, file)); err != nil || info.Size() != tc.size {
					t.Fatalf("changed startup file %s: %v, %v", file, info, err)
				}
			}
			for _, path := range []string{m.installJournalPath(tc.shell), m.installReceiptPath(tc.shell), m.IntegrationPath(tc.shell)} {
				if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("oversized transaction published %s: %v", path, err)
				}
			}
		})
	}
}

func TestUninstallPreservesUserEditsAndLiveState(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			m := installerManager(t)
			paths, err := m.startupPaths(shell)
			testutil.NoError(t, err)
			const original = "# original no final newline"
			writeStartup(t, paths[0], original)
			testutil.NoError(t, m.Install(shell))
			writeStartup(t, paths[0], startupValue(t, paths[0])+"# added after install\n")
			live := filepath.Join(m.StateDir, "sessions", "other-terminal", "request")
			writeStartup(t, live, "1 99 1 127.0.0.1 7890 0\n")
			testutil.NoError(t, m.removeInstallation())
			if got := startupValue(t, paths[0]); got != original+"# added after install\n" {
				// Removing precisely the appended block retains all user bytes.
				t.Fatalf("uninstall changed user bytes: %q", got)
			}
			if got := startupValue(t, live); got != "1 99 1 127.0.0.1 7890 0\n" {
				t.Fatal("uninstall touched another terminal")
			}
			if _, err := os.Lstat(m.IntegrationPath(shell)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("script retained: %v", err)
			}
			if len(paths) > 1 {
				if _, err := os.Lstat(paths[1]); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("installer-created empty login file retained")
				}
			}
			if err := m.removeInstallation(); err != nil {
				t.Fatal("repeated uninstall:", err)
			}
		})
	}
}

func TestUninstallRejectsModifiedOwnedReference(t *testing.T) {
	m := installerManager(t)
	testutil.NoError(t, m.Install("bash"))
	rc := filepath.Join(m.HomeDir, ".bashrc")
	edited := strings.Replace(startupValue(t, rc), "# >>> lazyclash", "# user changed lazyclash", 1)
	writeStartup(t, rc, edited)
	if err := m.removeInstallation(); err == nil {
		t.Fatal("modified reference silently deleted")
	}
	if got := startupValue(t, rc); got != edited {
		t.Fatal("modified reference overwritten")
	}
}

func TestUninstallRecoveryCompletesInterruptedOwnedEdits(t *testing.T) {
	m := installerManager(t)
	rc := filepath.Join(m.HomeDir, ".bashrc")
	const original = "# user configuration\n"
	writeStartup(t, rc, original)
	testutil.NoError(t, m.Install("bash"))
	receipt, _, err := m.readInstallReceipt("bash")
	testutil.NoError(t, err)
	journal, err := m.planUninstall(receipt)
	testutil.NoError(t, err)
	raw, _ := json.Marshal(journal)
	testutil.NoError(t, store.Replace(m.installJournalPath("bash"), raw, nil, 0600))
	first := journal.Changes[0]
	testutil.NoError(t, store.Replace(first.Path, first.After, first.Before, os.FileMode(first.Mode)))
	testutil.NoError(t, m.removeInstallation())
	if got := startupValue(t, rc); got != original {
		t.Fatalf("recovered uninstall lost configuration: %q", got)
	}
	if _, err := os.Lstat(m.IntegrationPath("bash")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("script not removed: %v", err)
	}
	if _, err := os.Lstat(m.installJournalPath("bash")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("completed uninstall journal retained: %v", err)
	}
	if installed, err := m.Installation("bash"); installed || err != nil {
		t.Fatalf("removed integration still installed: %t %v", installed, err)
	}
}

func TestUninstallPreservesRequiredPendingIntegration(t *testing.T) {
	now := time.Now()
	for _, test := range []struct {
		name    string
		enabled bool
		alive   bool
		updated time.Time
		blocks  bool
	}{
		{"live-enabled", true, true, now.Add(-time.Hour), true},
		{"live-disabled", false, true, now.Add(-time.Hour), false},
		{"dead-enabled", true, false, now.Add(-time.Hour), false},
		{"expired-enabled", true, true, now.Add(-pendingTTL - time.Second), false},
		{"invalid-date", true, true, time.Time{}, false},
		{"future-date", true, true, now.Add(time.Hour), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			pending := pendingRecord{Enabled: test.enabled, UpdatedAt: test.updated}
			if got := pendingNeedsIntegration(pending, now, test.alive); got != test.blocks {
				t.Fatalf("blocks=%t, want %t", got, test.blocks)
			}
		})
	}
}

func TestUninstallWaitsForForeignPendingSourceThenRetries(t *testing.T) {
	m := installerManager(t)
	owner := Identity{UID: os.Getuid(), PID: 12345, Start: "321", BootID: "test-boot", TTY: 9, Shell: "bash", PIDNamespace: "test-ns"}
	m.caller = func() (Identity, error) { return owner, nil }
	m.attachCaller = func(string, int) (Identity, error) { return owner, nil }
	m.alive = func(Identity) bool { return true }
	clearSessionMarker(t)
	testutil.NoError(t, m.Install("bash"))
	testutil.NoError(t, m.Set(true, Endpoint{Namespace: "test-instance", Host: "127.0.0.1", Port: 7890}))
	rc := filepath.Join(m.HomeDir, ".bashrc")
	before := startupValue(t, rc)
	if err := m.removeInstallation(); !errors.Is(err, ErrUninstallPending) {
		t.Fatalf("cleanup broke pending terminal or hid deferred reason: %v", err)
	}
	if got := startupValue(t, rc); got != before {
		t.Fatal("deferred uninstall changed initialization files")
	}
	if ok, err := m.Installation("bash"); !ok || err != nil {
		t.Fatalf("pending terminal cannot source installation: %t %v", ok, err)
	}
	attachment, err := m.Attach("bash", owner.PID, "")
	testutil.NoError(t, err)
	request, err := m.readRequest(attachment.SessionID)
	testutil.NoError(t, err)
	ackState(t, m, attachment.SessionID, request, false)
	testutil.NoError(t, m.FinalizeAttach(attachment.SessionID))
	if err := m.removeInstallation(); err != nil {
		t.Fatal("retry after foreign activation failed:", err)
	}
	requestAfter, err := m.readRequest(attachment.SessionID)
	if err != nil || requestAfter != request || !requestAfter.Enabled {
		t.Fatalf("cleanup changed other terminal's active request: %+v %v", requestAfter, err)
	}
}

func TestIntegrationQuoteRoundTripSyntax(t *testing.T) {
	value := "/tmp/a b'c\\d"
	if got := integrationQuote(value, "bash"); got != "'/tmp/a b'\\''c\\d'" {
		t.Fatalf("POSIX quoting: %q", got)
	}
	if got := integrationQuote(value, "fish"); got != "'/tmp/a b\\'c\\\\d'" {
		t.Fatalf("Fish quoting: %q", got)
	}
}

func TestFishInstallUsesResolvedXDGRoots(t *testing.T) {
	for _, custom := range []bool{false, true} {
		t.Run(map[bool]string{false: "relative", true: "absolute"}[custom], func(t *testing.T) {
			home, err := filepath.EvalSymlinks(t.TempDir())
			testutil.NoError(t, err)
			t.Setenv("HOME", home)
			t.Setenv("SUDO_UID", "")
			config, cache := filepath.Join(home, ".config"), filepath.Join(home, ".cache")
			if custom {
				config, cache = filepath.Join(home, "user-config"), filepath.Join(home, "user-cache")
				t.Setenv("XDG_CONFIG_HOME", config)
				t.Setenv("XDG_CACHE_HOME", cache)
			} else {
				t.Setenv("XDG_CONFIG_HOME", "../relative-config")
				t.Setenv("XDG_CACHE_HOME", "relative-cache")
			}
			m, err := New()
			testutil.NoError(t, err)
			if m.ConfigDir != filepath.Join(config, "lazyclash", "shell") || m.StateDir != filepath.Join(cache, "lazyclash", "shell") {
				t.Fatalf("unexpected resolved roots: %q, %q", m.ConfigDir, m.StateDir)
			}
			// Installation must use the constructor's resolved scope, not reload
			// an XDG value from an inherited/since-changed environment.
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "unrelated"))
			testutil.NoError(t, m.Install("fish"))
			script := m.IntegrationPath("fish")
			startup := filepath.Join(config, "fish", "conf.d", "lazyclash.fish")
			if !strings.Contains(startupValue(t, startup), script) {
				t.Fatal("Fish startup does not source the installed script")
			}
			if _, err := os.Stat(filepath.Join(home, "unrelated")); !os.IsNotExist(err) {
				t.Fatalf("touched another config root: %v", err)
			}
		})
	}
}

func TestStablePackageEntry(t *testing.T) {
	prefix, err := filepath.EvalSymlinks(t.TempDir())
	testutil.NoError(t, err)
	entry := filepath.Join(prefix, "bin/lazyclash")
	image := filepath.Join(prefix, "Caskroom/lazyclash/0.1.0/lazyclash")
	for _, path := range []string{entry, image} {
		testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	}
	testutil.NoError(t, os.WriteFile(image, nil, 0755))
	testutil.NoError(t, os.Symlink(image, entry))
	if stableEntry(image) != entry {
		t.Fatal("hook would follow versioned Cask path")
	}
	if stableEntry(filepath.Join(prefix, "Caskroom/lazyclash/other/lazyclash")) == entry {
		t.Fatal("wrong version selected")
	}
}

func TestMissingClientPathOffersHookRepair(t *testing.T) {
	m := installerManager(t)
	testutil.NoError(t, m.prepareInstallDirs())
	j, err := m.planInstall("bash", filepath.Join(m.HomeDir, "Caskroom/lazyclash/old/lazyclash"))
	testutil.NoError(t, err)
	testutil.NoError(t, m.commitInstall(j))
	if state, err := m.installationState("bash"); err != nil || state != "outdated" {
		t.Fatalf("missing path: %s %v", state, err)
	}
	testutil.NoError(t, m.install("bash", true))
	if state, err := m.installationState("bash"); err != nil || state != "installed" {
		t.Fatalf("repair: %s %v", state, err)
	}
}
