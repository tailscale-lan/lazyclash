package profile

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDerivedHWIDIsStableValidAndHidesTheMachineID(t *testing.T) {
	const machine = "0123456789abcdef0123456789abcdef"
	id := deriveHWID(machine + "\n")
	if !ValidHWID(id) || id != deriveHWID(strings.ToUpper(machine)) || strings.Contains(id, machine[:8]) {
		t.Fatalf("unusable device identifier %q", id)
	}
	if id == deriveHWID("1123456789abcdef0123456789abcdef") {
		t.Fatal("two machines share an identifier")
	}
	for _, raw := range []string{"", "uninitialized\n", "0123", machine + "00"} {
		if got := deriveHWID(raw); got != "" {
			t.Errorf("derived %q from invalid machine ID %q", got, raw)
		}
	}
}

func TestSystemVersionUsesOSRelease(t *testing.T) {
	for raw, want := range map[string]string{
		"NAME=\"Ubuntu\"\nID=ubuntu\nVERSION_ID=\"24.04\"\n": "ubuntu 24.04",
		"ID=arch\n":                "arch",
		"ID=bad\x01\n":             "",
		"":                         "",
		"VERSION_ID='41'\nID=fed#": "fed# 41",
	} {
		if got := parseSystemVersion([]byte(raw)); got != want {
			t.Errorf("version from %q = %q, want %q", raw, got, want)
		}
	}
}

func TestReadSourceSendsHWIDOnlyWhenSetAndKeepsItAcrossRedirects(t *testing.T) {
	const hwid = "fixture-device-1"
	want := hwid
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-hwid") != want || (r.Header.Get("x-device-os") != "") != (want != "") {
			t.Errorf("device headers = %v, want HWID %q", r.Header, want)
		}
		_, _ = w.Write([]byte("fixture"))
	}))
	defer target.Close()
	source := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	defer source.Close()
	for _, want = range []string{hwid, ""} {
		if _, err := ReadSource(t.Context(), source.URL, "", want, time.Second, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadSourceExplainsDeviceLimitResponses(t *testing.T) {
	for _, tc := range []struct {
		name, header string
		status       int
		want         string
	}{
		{"limit", "X-HWID-Max-Devices-Reached", 404, "device limit"},
		{"placeholder", "X-HWID-Limit", 200, "device limit"},
		{"required", "X-HWID-Not-Supported", 404, "requires a device ID"},
		{"optional", "X-HWID-Not-Supported", 200, ""},
		{"plain-404", "X-Unrelated", 404, "HTTP 404"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(tc.header, "true")
				w.WriteHeader(tc.status)
			}))
			defer server.Close()
			_, err := ReadSource(t.Context(), server.URL, "", "", time.Second, nil)
			if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
