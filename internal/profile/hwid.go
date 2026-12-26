package profile

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
)

// Subscription panels accept only this form and ignore anything else.
var validHWID = regexp.MustCompile(`^[A-Za-z0-9=-]{10,64}$`)

func ValidHWID(value string) bool { return validHWID.MatchString(value) }

// MachineHWID identifies this device consistently across users, reinstalls and
// client updates. It is empty if the system has no machine ID.
var MachineHWID = sync.OnceValue(func() string {
	for _, path := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if raw, err := os.ReadFile(path); err == nil {
			if id := deriveHWID(string(raw)); id != "" {
				return id
			}
		}
	}
	return ""
})

// The machine ID is confidential (see machine-id(5)), so only a digest leaves
// the device.
func deriveHWID(machineID string) string {
	machineID = strings.TrimSpace(machineID)
	if raw, err := hex.DecodeString(machineID); err != nil || len(raw) != 16 {
		return ""
	}
	sum := sha256.Sum256([]byte("lazyclash-hwid\x00" + strings.ToLower(machineID)))
	return hex.EncodeToString(sum[:16])
}

var systemVersion = sync.OnceValue(func() string {
	raw, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return ""
	}
	return parseSystemVersion(raw)
})

func parseSystemVersion(raw []byte) string {
	values := make(map[string]string)
	for lines := bufio.NewScanner(bytes.NewReader(raw)); lines.Scan(); {
		if key, value, ok := strings.Cut(lines.Text(), "="); ok {
			values[key] = strings.Trim(value, `"'`)
		}
	}
	version := strings.TrimSpace(values["ID"] + " " + values["VERSION_ID"])
	if len(version) > 64 || strings.ContainsFunc(version, func(r rune) bool { return r < ' ' || r > '~' }) {
		return ""
	}
	return version
}

func setDeviceHeaders(header http.Header, hwid string) {
	if hwid == "" {
		return
	}
	header.Set("X-HWID", hwid)
	header.Set("X-Device-OS", "Linux")
	if version := systemVersion(); version != "" {
		header.Set("X-Ver-OS", version)
	}
}
