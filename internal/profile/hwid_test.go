package profile

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func hostFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, name)
		testutil.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
		testutil.NoError(t, os.WriteFile(path, []byte(body), 0600))
	}
	return root
}

func TestDeviceIDIsStableAndHidesTheMachineID(t *testing.T) {
	const machine = "0123456789abcdef0123456789abcdef"
	root := hostFixture(t, map[string]string{
		"etc/machine-id": machine + "\n", "etc/os-release": "ID=x\nPRETTY_NAME=\"Example Linux 9 中\"\n",
		"sys/class/dmi/id/product_name": "Model\tX\n",
	})
	settings := filepath.Join(t.TempDir(), "settings")
	first, err := localDevice("", settings, root)
	testutil.NoError(t, err)
	second, err := localDevice("", settings, root)
	testutil.NoError(t, err)
	if first != second || !validHWID.MatchString(first.HWID) || strings.Contains(first.HWID, machine[:8]) ||
		first.OS != "Linux" || first.Version != "Example Linux 9" || first.Model != "ModelX" {
		t.Fatalf("unexpected device %+v", first)
	}
	if _, err := os.Lstat(settings); !os.IsNotExist(err) {
		t.Fatal("a machine ID should not need a saved value")
	}
}

func TestDeviceIDIsSavedWithoutAMachineID(t *testing.T) {
	root, settings := t.TempDir(), filepath.Join(t.TempDir(), "settings")
	first, err := localDevice("", settings, root)
	testutil.NoError(t, err)
	second, err := localDevice("", settings, root)
	testutil.NoError(t, err)
	if first.HWID != second.HWID || !validHWID.MatchString(first.HWID) {
		t.Fatalf("generated ID was not kept: %+v %+v", first, second)
	}
	if off, err := localDevice(HWIDOff, settings, root); err != nil || off != (Device{}) {
		t.Fatal("off still describes the device", off, err)
	}
	if custom, err := localDevice("my-old-device", settings, root); err != nil || custom.HWID != "my-old-device" {
		t.Fatal("custom ID ignored", custom, err)
	}
	for value, want := range map[string]string{" OFF ": HWIDOff, "": "", "short": "!", "has space in it": "!", "bad\r\nX-Evil: 1": "!", strings.Repeat("a", 65): "!"} {
		got, err := NormalizeHWID(value)
		if (err != nil) != (want == "!") || err == nil && got != want {
			t.Errorf("%q = %q, %v", value, got, err)
		}
	}
}

func TestSubscriptionSendsDeviceAndReportsRefusal(t *testing.T) {
	device := Device{HWID: "device-1234", OS: "Linux", Version: "1", Model: "M"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/short":
			http.Redirect(w, r, "/sub", http.StatusFound)
		case "/limit":
			w.Header().Set("X-Hwid-Max-Devices-Reached", "true")
			_, _ = w.Write([]byte("proxies: []"))
		default:
			if r.Header.Get("X-Hwid") == "" {
				w.Header().Set("X-Hwid-Not-Supported", "true")
				w.WriteHeader(http.StatusNotFound)
				return
			}
			if r.Header.Get("X-Hwid") != device.HWID || r.Header.Get("X-Device-Os") != "Linux" || r.Header.Get("X-Ver-Os") != "1" || r.Header.Get("X-Device-Model") != "M" {
				t.Errorf("unexpected device headers: %v", r.Header)
			}
			w.Header().Set("X-Hwid-Active", "true")
			_, _ = w.Write([]byte("proxies: []"))
		}
	}))
	defer server.Close()
	read := func(path string, d Device) error {
		_, err := ReadSource(t.Context(), server.URL+path, "", d, time.Second, nil)
		return err
	}
	testutil.NoError(t, read("/short", device))
	if err := read("/sub", Device{}); err == nil || !strings.Contains(err.Error(), "requires a device ID") {
		t.Fatal("missing HWID not explained", err)
	}
	if err := read("/limit", device); err == nil || !strings.Contains(err.Error(), "device limit") {
		t.Fatal("placeholder subscription accepted", err)
	}
}
