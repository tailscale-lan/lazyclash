package profile

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/store"
)

// HWIDOff disables every device header of a subscription request.
const HWIDOff = "off"

const hwidFile = "hwid"

// The accepted format is the one panels such as Remnawave enforce. They treat
// any other value as missing and reject the request.
var validHWID = regexp.MustCompile(`^[A-Za-z0-9=-]{10,64}$`)

// Device identifies this machine to subscription panels with a device limit.
// The zero value sends nothing.
type Device struct{ HWID, OS, Version, Model string }

func NormalizeHWID(value string) (string, error) {
	value = strings.Trim(value, " \t")
	if strings.EqualFold(value, HWIDOff) {
		return HWIDOff, nil
	}
	if value != "" && !validHWID.MatchString(value) {
		return "", diag.New("diagnostic.source.hwid", "HWID must be off or 10 to 64 letters, digits, = or -")
	}
	return value, nil
}

// LocalDevice resolves the saved HWID setting. A blank setting uses a stable
// value for this machine. dir keeps a generated value when there is no machine ID.
func LocalDevice(setting, dir string) (Device, error) {
	return localDevice(setting, dir, "/")
}

func localDevice(setting, dir, root string) (Device, error) {
	if setting == HWIDOff {
		return Device{}, nil
	}
	if setting == "" {
		var err error
		if setting, err = deviceHWID(dir, root); err != nil {
			return Device{}, err
		}
	}
	d := Device{HWID: setting, OS: "Linux", Model: headerText(readLine(root, "sys/class/dmi/id/product_name"))}
	if d.Model == "" {
		d.Model = headerText(strings.TrimRight(readLine(root, "proc/device-tree/model"), "\x00"))
	}
	if d.Model == "" {
		d.Model = "Linux " + runtime.GOARCH
	}
	raw, _ := os.ReadFile(filepath.Join(root, "etc/os-release"))
	lines := bufio.NewScanner(bytes.NewReader(raw))
	for lines.Scan() {
		if name, ok := strings.CutPrefix(lines.Text(), "PRETTY_NAME="); ok {
			d.Version = headerText(strings.Trim(name, `"'`))
		}
	}
	return d, nil
}

// The machine ID is confidential and must never leave the host unhashed.
func deviceHWID(dir, root string) (string, error) {
	for _, path := range []string{"etc/machine-id", "var/lib/dbus/machine-id"} {
		if id := readLine(root, path); len(id) == 32 {
			if _, err := hex.DecodeString(id); err == nil {
				return hashHWID(id), nil
			}
		}
	}
	path := filepath.Join(dir, hwidFile)
	raw, err := store.Read(path)
	if err == nil {
		if id := strings.TrimSpace(string(raw)); validHWID.MatchString(id) {
			return id, nil
		}
		return "", diag.New("diagnostic.source.hwidFile", "the saved device ID is invalid; set HWID in advanced settings")
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	id := hashHWID(rand.Text())
	if err := store.Dir(dir); err != nil {
		return "", err
	}
	return id, store.Replace(path, []byte(id+"\n"), nil, 0600)
}

func hashHWID(id string) string {
	sum := sha256.Sum256([]byte("lazyclash subscription hwid\x00" + id))
	return hex.EncodeToString(sum[:16])
}

func readLine(root, path string) string {
	raw, err := os.ReadFile(filepath.Join(root, path))
	if err != nil || len(raw) > 4096 {
		return ""
	}
	line, _, _ := strings.Cut(string(raw), "\n")
	return strings.TrimSpace(line)
}

// Header values stay printable ASCII and short enough for panel databases.
func headerText(value string) string {
	value = strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return -1
		}
		return r
	}, value)
	return strings.TrimSpace(value[:min(len(value), 64)])
}

func (d Device) apply(h http.Header) {
	for name, value := range map[string]string{"x-hwid": d.HWID, "x-device-os": d.OS, "x-ver-os": d.Version, "x-device-model": d.Model} {
		if d.HWID != "" && value != "" {
			h.Set(name, value)
		}
	}
}

// A panel can answer a refused device with status 200 and placeholder nodes.
// Never store those over a working subscription.
func deviceRefusal(h http.Header) error {
	refused := func(name string) bool { return strings.EqualFold(strings.TrimSpace(h.Get(name)), "true") }
	switch {
	case refused("x-hwid-not-supported"):
		return diag.New("diagnostic.source.hwidRequired", "this subscription requires a device ID; enable HWID in advanced settings")
	case refused("x-hwid-max-devices-reached"), refused("x-hwid-limit"):
		return diag.New("diagnostic.source.hwidLimit", "this subscription reached its device limit; remove an old device from the provider's panel")
	}
	return nil
}
