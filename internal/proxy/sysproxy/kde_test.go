package sysproxy

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"bufio"
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func plasmaDefaults() snapshot {
	base := snapshot{plasmaLayout: {"absent", false}}
	for _, key := range plasmaKeys {
		base[key] = field{"", false}
	}
	base["ProxyType"], base["ReversedException"] = field{"0", false}, field{"false", false}
	return base
}

func TestPlasmaProtectsExistingSettings(t *testing.T) {
	base := plasmaDefaults()
	base["httpProxy"] = field{"http://dormant.invalid 3128", true}
	base["NoProxyFor"] = field{"office.invalid", true}
	if !plasmaCanTakeOver(base) {
		t.Fatal("inactive proxy with a safe dormant endpoint rejected")
	}
	for key, value := range map[string]string{"ProxyType": "2", "httpProxy": "http://token@proxy.invalid",
		"socksProxy": "socks://proxy.invalid/secret", "NoProxyFor": "https://private.invalid/token"} {
		unsafe := maps.Clone(base)
		unsafe[key] = field{value, true}
		if plasmaCanTakeOver(unsafe) {
			t.Fatalf("unowned value accepted for %s", key)
		}
	}
	j := journal{Original: base, Bypass: []string{"localhost", "127.0.0.1", "::1"}}
	want := "office.invalid,localhost,127.0.0.1,::1"
	if got := plasmaTarget(&j, 3000)["NoProxyFor"].Value; got != want {
		t.Fatalf("missing original exclusions: %s", got)
	}
	j.Original["ReversedException"] = field{"true", true}
	if got := plasmaTarget(&j, 3000)["NoProxyFor"].Value; got != "localhost,127.0.0.1,::1" {
		t.Fatalf("inverted former allowlist: %s", got)
	}
}

func TestPlasmaConfigDirs(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires the Linux system configuration directories")
	}
	home := t.TempDir()
	defaults := filepath.Join(home, ".config", "kdedefaults")
	for _, value := range []string{"", "/etc/xdg", "/etc/xdg/xdg-plasma:/etc/xdg", defaults + ":/etc/xdg"} {
		if !plasmaConfigDirs(home, value) {
			t.Fatalf("rejected distribution path %q", value)
		}
	}
	for _, value := range []string{home, "/etc/xdg/xdg-plasma", home + ":/etc/xdg", "relative:/etc/xdg"} {
		if plasmaConfigDirs(home, value) {
			t.Fatalf("accepted substituted search path %q", value)
		}
	}
	testutil.NoError(t, os.MkdirAll(defaults, 0700))
	testutil.NoError(t, os.WriteFile(filepath.Join(defaults, "kioslaverc"), []byte("[Proxy Settings]\nProxyType=1\n"), 0600))
	if plasmaConfigDirs(home, "/etc/xdg") || !plasmaConfigDirs(home, defaults+":/etc/xdg") {
		t.Fatal("a shell could omit Plasma's actual default proxy layer")
	}
}

func TestPlasmaKConfigTransaction(t *testing.T) {
	mode := os.Getenv("LAZYCLASH_TEST_DESKTOP_PROXY")
	if runtime.GOOS != "linux" || (mode != "plasma5" && mode != "plasma6") {
		t.Skip("requires an explicitly selected Plasma test environment")
	}
	version := strings.TrimPrefix(mode, "plasma")
	unbound := exec.CommandContext(t.Context(), "/usr/bin/python3", "-I", "-S", "-c", kdeHelper, version)
	unbound.Stdin = strings.NewReader("null")
	var exit *exec.ExitError
	if err := unbound.Run(); !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Fatalf("missing Qt lock binding was not rejected: %v", err)
	}
	home, defaults := t.TempDir(), t.TempDir()
	env := []string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "XDG_CONFIG_DIRS=" + defaults,
		"PATH=/usr/bin:/bin", "LC_ALL=C.UTF-8"}
	local := filepath.Join(home, "kioslaverc")
	system := filepath.Join(defaults, "kioslaverc")
	initial := []byte("# user note\n[Other]\nSecret=keep-this-unrelated-value\n\n[Proxy Settings]\nNoProxyFor=office.invalid\n")
	global := []byte("[Proxy Settings]\nhttpProxy=http://old.invalid 3128\n")
	write := func(path string, value []byte) {
		t.Helper()
		testutil.NoError(t, os.WriteFile(path, value, 0600))
	}
	write(local, initial)
	write(system, global)
	inspect := func() snapshot {
		t.Helper()
		observed, err := invokeKConfig(t.Context(), version, env, nil)
		testutil.NoError(t, err)
		return observed
	}
	old := inspect()
	if old["httpProxy"] != (field{"http://old.invalid 3128", false}) || old["NoProxyFor"] != (field{"office.invalid", true}) {
		t.Fatal("did not distinguish inherited KConfig fields from user overrides")
	}
	target := plasmaTarget(&journal{Original: old, Bypass: []string{"localhost"}}, 18001)
	// A native Qt writer owns the same lock as KConfigIniBackend. Refuse
	// the entire transaction while another process is working on the file.
	const holdLock = `
import importlib, sys
for name in (("PyQt5","PySide2") if sys.argv[1] == "5" else ("PyQt6","PySide6")):
    try:
        lock = importlib.import_module(name + ".QtCore").QLockFile(sys.argv[2])
        break
    except ImportError:
        pass
assert lock.tryLock()
print("locked", flush=True)
input()
lock.unlock()
`
	locker := exec.CommandContext(t.Context(), "/usr/bin/python3", "-I", "-c", holdLock, version, local+".lock")
	locker.Env = env
	in, err := locker.StdinPipe()
	testutil.NoError(t, err)
	out, err := locker.StdoutPipe()
	testutil.NoError(t, err)
	testutil.NoError(t, locker.Start())
	defer in.Close()
	scan := bufio.NewScanner(out)
	if !scan.Scan() || scan.Text() != "locked" {
		t.Fatal("native Qt writer failed to acquire the fixture lock")
	}
	if _, err := invokeKConfig(t.Context(), version, env, &change{old, target}); err == nil {
		t.Fatal("overwrote a locked KConfig transaction")
	}
	if _, err := in.Write([]byte("\n")); err != nil {
		t.Fatal(err)
	}
	testutil.NoError(t, locker.Wait())
	if !reflect.DeepEqual(old, inspect()) {
		t.Fatal("native lock contention changed the desktop")
	}
	if _, err := invokeKConfig(t.Context(), version, env, &change{old, target}); err != nil {
		t.Fatal(err)
	}
	if got := inspect(); !reflect.DeepEqual(target, got) {
		t.Fatal("KConfig readback differed from the staged transaction")
	}
	appliedFile, err := os.Stat(local)
	testutil.NoError(t, err)
	if _, err := invokeKConfig(t.Context(), version, env, &change{old, target}); !errors.Is(err, errChanged) {
		t.Fatalf("accepted obsolete snapshot: %v", err)
	}
	if _, err := invokeKConfig(t.Context(), version, env, &change{target, old}); err != nil {
		t.Fatal(err)
	}
	restoredFile, err := os.Stat(local)
	if err != nil || restoredFile.ModTime().Unix() == appliedFile.ModTime().Unix() {
		t.Fatal("a long-running libproxy 0.4 factory could retain its cached port")
	}
	restored, err := os.ReadFile(local)
	if err != nil || !bytes.Equal(initial, restored) || !reflect.DeepEqual(old, inspect()) {
		t.Fatal("did not restore inherited values and unrelated content")
	}
	for _, group := range []string{"Proxy Settings", `Proxy\sSettings`, `Proxy\x20Settings`} {
		write(system, []byte("["+group+"]\nProxyType[$i]=0\n"))
		if _, err := invokeKConfig(t.Context(), version, env, nil); !errors.Is(err, errUnavailable) {
			t.Fatalf("advertised immutable group %q: %v", group, err)
		}
	}
	write(system, global)
	write(local, []byte("[Proxy\\x20Settings]\nProxyType=1\n"))
	if _, err := invokeKConfig(t.Context(), version, env, nil); !errors.Is(err, errUnavailable) {
		t.Fatalf("accepted a user proxy in an escaped group: %v", err)
	}
	write(local, initial)
	testutil.NoError(t, os.Link(local, filepath.Join(home, "linked-kioslaverc")))
	if _, err := invokeKConfig(t.Context(), version, env, nil); !errors.Is(err, errUnavailable) {
		t.Fatalf("accepted a linked configuration file: %v", err)
	}
}

func TestPlasmaConcurrentEditor(t *testing.T) {
	mode := os.Getenv("LAZYCLASH_TEST_DESKTOP_PROXY")
	if runtime.GOOS != "linux" || mode != "plasma5" && mode != "plasma6" {
		t.Skip("requires an explicitly selected Plasma test environment")
	}
	version := strings.TrimPrefix(mode, "plasma")
	// An audit hook models a non-KConfig editor saving during the last
	// native read. Keeping the real subprocesses removes timing assumptions.
	const editDuringRead = `
import os, sys
from pathlib import Path
remaining = int(os.environ["EDIT_AT"])
def editor(event, args):
    global remaining
    if event != "subprocess.Popen" or args[0] != "/usr/bin/kreadconfig" + sys.argv[1]:
        return
    remaining -= 1
    if remaining == 0:
        path = Path(os.environ["EDIT_FILE"])
        raw = path.read_bytes() if path.exists() else b""
        new = path.with_suffix(".external")
        new.write_bytes(raw + os.environ["EDIT_TEXT"].encode())
        new.replace(path)
sys.addaudithook(editor)
`
	for _, which := range []string{"read", "inherited", "replace", "identical replacement", "unlink"} {
		t.Run(which, func(t *testing.T) {
			home, defaults := t.TempDir(), t.TempDir()
			env := []string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "XDG_CONFIG_DIRS=" + defaults, "PATH=/usr/bin:/bin"}
			path := filepath.Join(home, "kioslaverc")
			if which != "unlink" {
				testutil.NoError(t, os.WriteFile(path, []byte("[Proxy Settings]\nProxyType=0\n"), 0600))
			}
			old, err := invokeKConfig(t.Context(), version, env, nil)
			testutil.NoError(t, err)
			target := plasmaTarget(&journal{Original: old, Bypass: []string{"localhost"}}, 18133)
			var c *change
			at := len(plasmaKeys)
			edit := "[Unrelated]\nNote=preserve\n"
			switch which {
			case "inherited":
				path = filepath.Join(defaults, "kioslaverc")
				edit = "[Proxy Settings]\nProxyType[$i]=0\n"
			case "replace", "identical replacement":
				c = &change{old, target}
				at *= 2 // commit-time read, after staging
				if which == "identical replacement" {
					edit = ""
				}
			case "unlink":
				if _, err := invokeKConfig(t.Context(), version, env, &change{old, target}); err != nil {
					t.Fatal(err)
				}
				c = &change{target, old}
				at *= 2
			}
			raw, err := os.ReadFile(path)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			env = append(env, "EDIT_AT="+strconv.Itoa(at), "EDIT_FILE="+path, "EDIT_TEXT="+edit)
			_, err = runSettingsHelper(t.Context(), editDuringRead+kdeHelper, version, env, c, "commit failed")
			if !errors.Is(err, errChanged) {
				t.Fatalf("concurrent edit did not invalidate the operation: %v", err)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != string(raw)+edit {
				t.Fatal("concurrent editor's file was replaced or removed")
			}
		})
	}
}

func TestPlasmaFileRestoration(t *testing.T) {
	mode := os.Getenv("LAZYCLASH_TEST_DESKTOP_PROXY")
	if runtime.GOOS != "linux" || mode != "plasma5" && mode != "plasma6" {
		t.Skip("requires an explicitly selected Plasma test environment")
	}
	version := strings.TrimPrefix(mode, "plasma")
	for _, tc := range []struct {
		name, initial, appendText, want string
		exists, reformat, remove        bool
	}{
		{name: "originally absent", remove: true},
		{name: "external group", appendText: "[Other]\nKey=value\n", want: "[Other]\nKey=value\n"},
		{name: "external group member", appendText: "OtherKey=mine\n", want: "[Proxy Settings]\nOtherKey=mine\n"},
		{name: "externally reformatted", reformat: true},
		{name: "originally empty", exists: true},
		{name: "originally unrelated", exists: true, initial: "# hi\n[Other]\nkey=1\n", want: "# hi\n[Other]\nkey=1\n"},
		{name: "missing newline", exists: true, initial: "# keep", want: "# keep"},
		{name: "unterminated group", exists: true, initial: "[Proxy Settings]", want: "[Proxy Settings]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			file := filepath.Join(home, "kioslaverc")
			env := []string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "XDG_CONFIG_DIRS=" + t.TempDir(), "PATH=/usr/bin:/bin"}
			if tc.exists {
				testutil.NoError(t, os.WriteFile(file, []byte(tc.initial), 0600))
			}
			m := manager{dir: t.TempDir(), desktopSettings: desktopSettings{database: "kioslaverc", canTakeOver: plasmaCanTakeOver,
				target: plasmaTarget, access: func(ctx context.Context, c *change) (snapshot, error) {
					return invokeKConfig(ctx, version, env, c)
				}}}
			testutil.NoError(t, m.update(t.Context(), "fixture", 18327, []string{"localhost"}, false))
			raw, err := os.ReadFile(file)
			testutil.NoError(t, err)
			if tc.reformat || tc.appendText != "" {
				if tc.reformat {
					raw = bytes.Replace(raw, []byte("ProxyType=1"), []byte("ProxyType =1"), 1)
				}
				testutil.NoError(t, os.WriteFile(file, append(raw, tc.appendText...), 0600))
			}
			testutil.NoError(t, m.update(t.Context(), "fixture", 0, nil, false))
			raw, err = os.ReadFile(file)
			if tc.remove && errors.Is(err, os.ErrNotExist) {
				return
			}
			if tc.remove || err != nil || string(raw) != tc.want {
				t.Fatalf("restored file exists=%t content=%q, want exists=%t content=%q", err == nil, raw, !tc.remove, tc.want)
			}
		})
	}
}
