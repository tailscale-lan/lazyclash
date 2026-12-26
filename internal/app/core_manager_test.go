package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestCoreManagerSelectionKeepsInstalledBackendDuringOutages(t *testing.T) {
	dir := t.TempDir()
	installation := filepath.Join(dir, "installation")
	bootMarker := filepath.Join(dir, "systemd")
	check := func(want string) {
		t.Helper()
		got, err := coreManagerName(installation, bootMarker)
		if err != nil || got != want {
			t.Fatalf("manager = %q, %v; want %q", got, err, want)
		}
	}
	check(service.BuiltinBackend)
	testutil.NoError(t, os.Mkdir(bootMarker, 0700))
	check(service.SystemdBackend)
	testutil.NoError(t, os.Mkdir(installation, 0700))
	path := filepath.Join(installation, service.InstanceFile)
	for _, invalid := range []string{"", `{"id":"0123456789abcdef01234567"}`} {
		testutil.NoError(t, os.WriteFile(path, []byte(invalid), 0600))
		if _, err := coreManagerName(installation, bootMarker); err == nil {
			t.Fatal("damaged installation selected a new manager")
		}
	}
	write(t, path, []byte(`{"id":"0123456789abcdef01234567","backend":"builtin"}`))
	check(service.BuiltinBackend)
	testutil.NoError(t, os.Remove(bootMarker))
	write(t, path, []byte(`{"id":"0123456789abcdef01234567","backend":"systemd"}`))
	check(service.SystemdBackend)
}
