package service

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSystemScopeUsesSystemManagerWithoutLinger(t *testing.T) {
	s, calls := testManager(t)
	s.Scope = System
	s.run = func(_ context.Context, command string, args ...string) ([]byte, error) {
		*calls = append(*calls, command+" "+strings.Join(args, " "))
		if command != "systemctl" || (len(args) > 0 && args[0] == "--user") {
			t.Fatalf("wrong system scope: %s %v", command, args)
		}
		if strings.Contains(strings.Join(args, " "), "--property=SystemState") {
			return []byte("SystemState=running\n"), nil
		}
		return []byte("LoadState=loaded\nActiveState=inactive\nMainPID=0\n"), nil
	}
	testutil.NoError(t, s.CheckPersistent(t.Context()))
	status, err := s.Inspect(t.Context())
	if err != nil || status.Scope != System || status.LingerKnown {
		t.Fatalf("system status: %+v %v", status, err)
	}
}

func TestBothManagersRunUnprivilegedAndKeepFixedLifecycleHooks(t *testing.T) {
	for _, scope := range []Scope{User, System} {
		s, _ := testManager(t)
		s.Scope = scope
		s.Home = "/var/lib/lazyclash/test"
		s.Lifecycle = s.Home + "/installation/lazyclash"
		bin, config, data := "/managed/mihomo", "/managed/current/config.yaml", "/managed/runtime"
		testutil.NoError(t, s.Install(t.Context(), bin, config, data))
		path := filepath.Join(s.UnitDir, s.Name+".service")
		raw, err := os.ReadFile(path)
		testutil.NoError(t, err)
		unit := string(raw)
		prefix := ":"
		if scope == System {
			prefix = "+:"
			if !strings.Contains(unit, "User="+s.Account()) || !strings.Contains(unit, "WantedBy=multi-user.target") || !strings.Contains(unit, "CapabilityBoundingSet=\nAmbientCapabilities=\n") {
				t.Fatal("missing dedicated system account or capability boundary")
			}
		}
		for _, hook := range []string{"ExecStartPre", "ExecStartPost", "ExecStopPost"} {
			if !strings.Contains(unit, hook+"="+prefix) {
				t.Fatalf("bad %s hook scope for %s", hook, scope)
			}
		}
		if strings.Contains(unit, "CAP_NET_") || !strings.Contains(unit, "NoNewPrivileges=true") {
			t.Fatal("Mihomo gained network capabilities")
		}
		s.run = func(context.Context, string, ...string) ([]byte, error) {
			return []byte("FragmentPath=" + path + "\nDropInPaths=\nNeedDaemonReload=no\n"), nil
		}
		testutil.NoError(t, s.Verify(t.Context(), bin, config, data))
		testutil.NoError(t, os.WriteFile(path, append(raw, []byte("AmbientCapabilities=CAP_NET_ADMIN\n")...), 0600))
		if err := s.Verify(t.Context(), bin, config, data); err == nil {
			t.Fatal("accepted privileged unit")
		}
	}
}
