package service

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemovalPreservesReplacedOrRestartingUnit(t *testing.T) {
	for _, stage := range []string{"verify", "inspect", "disable", "restart", "activating", "pid missing", "unit vanished"} {
		t.Run(stage, func(t *testing.T) {
			s, _ := testManager(t)
			path := filepath.Join(s.UnitDir, s.Name+".service")
			content, err := s.content("/mihomo", "/config", "/data")
			testutil.NoError(t, err)
			testutil.NoError(t, os.WriteFile(path, []byte(content), 0600))
			registration, err := s.Registration()
			testutil.NoError(t, err)
			var disabled, changed bool
			replace := func(at string) {
				if changed || stage != at {
					return
				}
				// Same contents, different registration.
				testutil.NoError(t, os.WriteFile(path+".new", []byte(content), 0600))
				testutil.NoError(t, os.Rename(path+".new", path))
				changed = true
			}
			s.run = func(_ context.Context, cmd string, args ...string) ([]byte, error) {
				query := strings.Join(args, " ")
				switch {
				case strings.Contains(query, "FragmentPath"):
					replace("verify")
					return []byte("FragmentPath=" + path + "\nDropInPaths=\nNeedDaemonReload=no\n"), nil
				case strings.Contains(query, "ActiveState"):
					replace("inspect")
					if disabled {
						switch stage {
						case "restart":
							return []byte("LoadState=loaded\nActiveState=active\nMainPID=42\n"), nil
						case "activating":
							return []byte("LoadState=loaded\nActiveState=activating\nMainPID=0\n"), nil
						case "pid missing":
							return []byte("LoadState=loaded\nActiveState=inactive\n"), nil
						case "unit vanished":
							return []byte("LoadState=not-found\nActiveState=inactive\nMainPID=0\n"), nil
						}
					}
					return []byte("LoadState=loaded\nActiveState=inactive\nMainPID=0\n"), nil
				case strings.Contains(query, "disable "):
					disabled = true
					replace("disable")
				case cmd == "loginctl":
					return []byte("Linger=yes\n"), nil
				default:
					t.Errorf("unexpected manager action: %s %s", cmd, query)
				}
				return nil, nil
			}
			if err := s.RemoveRegistered(t.Context(), "/mihomo", "/config", "/data", registration); err == nil {
				t.Error("removal succeeded despite the concurrent change")
			}
			if want := stage != "verify" && stage != "inspect"; disabled != want {
				t.Errorf("disabled=%v want %v", disabled, want)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != content {
				t.Fatalf("unit removed or overwritten: %v", err)
			}
		})
	}
}

func TestVerifyRemovedRequiresInactiveUnregisteredService(t *testing.T) {
	const inactive = "LoadState=not-found\nActiveState=inactive\nMainPID=0\n"
	for _, tc := range []struct {
		name, response string
		ok             bool
	}{
		{"absent", inactive, true},
		{"failed", "LoadState=not-found\nActiveState=failed\nMainPID=0\nUnitFileState=disabled\n", true},
		{"stale cache", "LoadState=loaded\nActiveState=inactive\nMainPID=0\n", false},
		{"unknown load", "ActiveState=inactive\nMainPID=0\n", false},
		{"unknown state", "LoadState=not-found\nMainPID=0\n", false},
		{"starting", "LoadState=not-found\nActiveState=activating\nMainPID=0\n", false},
		{"stopping", "LoadState=not-found\nActiveState=deactivating\nMainPID=0\n", false},
		{"missing pid", "LoadState=not-found\nActiveState=inactive\n", false},
		{"invalid pid", "LoadState=not-found\nActiveState=inactive\nMainPID=?\n", false},
		{"live pid", "LoadState=not-found\nActiveState=failed\nMainPID=17\n", false},
		{"enabled", inactive + "UnitFileState=enabled\n", false},
		{"enabled runtime", inactive + "UnitFileState=enabled-runtime\n", false},
		{"new unit", inactive, false},
		{"manager unavailable", inactive, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := testManager(t)
			s.run = func(_ context.Context, cmd string, args ...string) ([]byte, error) {
				if cmd != "systemctl" || len(args) < 3 || args[1] != "show" || args[2] != s.Name+".service" {
					t.Fatalf("unexpected manager action: %s %v", cmd, args)
				}
				if tc.name == "new unit" {
					testutil.NoError(t, os.WriteFile(filepath.Join(s.UnitDir, s.Name+".service"), []byte("replacement"), 0600))
				}
				if tc.name == "manager unavailable" {
					return []byte(tc.response), errors.New("manager unavailable")
				}
				return []byte(tc.response), nil
			}
			if err := s.VerifyRemoved(t.Context()); (err == nil) != tc.ok {
				t.Fatalf("VerifyRemoved() = %v, want success %v", err, tc.ok)
			}
		})
	}
}
