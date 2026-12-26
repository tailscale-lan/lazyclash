package app

import (
	"errors"
	"net/http"
	"testing"
)

func TestSnapshotTUNRoutingFailureLeavesActualUnknown(t *testing.T) {
	a, svc := runningApp(t)
	attachTUN(t, a, svc)
	failure := errors.New("route query failed")
	a.tunNetwork = func(_, _ string) (tunControl, error) { return nil, failure }
	serveConfigReadback(a, `{"mode":"rule","tun":{"enable":true}}`)
	s, err := a.Snapshot(t.Context())
	if err != nil || s.Mode.Actual != "rule" || s.TUNActual != nil || !errors.Is(s.TUNDiagnostic, failure) || s.TUNError == "" {
		t.Fatalf("route error became a known state: actual=%v diagnostic=%v err=%v", s.TUNActual, s.TUNDiagnostic, err)
	}
}

func TestSnapshotTUNRequiresConfigsAndRouting(t *testing.T) {
	for _, tc := range []struct {
		name, fail, configs string
		observed, on        bool
	}{
		{"ready", "", `{"mode":"rule","tun":{"enable":false}}`, true, false},
		{"version unavailable", "/version", `{"mode":"rule","tun":{"enable":true}}`, true, true},
		{"proxies unavailable", "/proxies", `{"mode":"rule","tun":{"enable":false}}`, true, false},
		{"orphaned listener", "", `{"mode":"rule","tun":{"enable":true}}`, true, false},
		{"configs unavailable", "/configs", "", false, false},
		{"tun absent", "", `{"mode":"rule"}`, false, false},
		{"tun invalid", "", `{"mode":"rule","tun":{"enable":"no"}}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, svc := runningApp(t)
			network := attachTUN(t, a, svc)
			network.policy = tc.on
			reads := 0
			a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/configs" {
					reads++
				}
				if r.URL.Path == tc.fail {
					return nil, errors.New("unavailable")
				}
				switch r.URL.Path {
				case "/version":
					return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
				case "/proxies":
					return proxyTestResponse(r, `{"proxies":{}}`), nil
				case "/configs":
					return proxyTestResponse(r, tc.configs), nil
				default:
					t.Fatalf("unexpected request: %s", r.URL.Path)
					return nil, nil
				}
			})}
			s, err := a.Snapshot(t.Context())
			if err != nil || reads != 1 || (s.TUNActual != nil) != tc.observed || tc.observed && *s.TUNActual != tc.on {
				t.Fatalf("reads=%d actual=%v err=%v", reads, s.TUNActual, err)
			}
			wantAPIError := tc.fail == "/version" || tc.fail == "/proxies"
			if (s.APIError != "") != wantAPIError || (s.Mode.Error == "") != tc.observed || (s.TUNError != "") != (tc.observed && tc.on != s.TUN || tc.name == "orphaned listener") {
				t.Fatalf("diagnostics: api=%q mode=%q tun=%q", s.APIError, s.Mode.Error, s.TUNError)
			}
		})
	}
}
