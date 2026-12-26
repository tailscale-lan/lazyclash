package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

const delayProxyFixture = `{"proxies":{
	"MAIN":{"type":"Selector","now":"AUTO","all":["AUTO","HK","DIRECT","LAN","LAN choice","REJECT","DROP","BALANCE","CYCLE"]},
	"AUTO":{"type":"URLTest","now":"HK","all":["HK"]},
	"HK":{"type":"Shadowsocks","udp":true},
	"DIRECT":{"type":"Direct"},"LAN":{"type":"Direct"},"LAN choice":{"type":"Selector","now":"DIRECT","all":["DIRECT"]},
	"REJECT":{"type":"Reject"},"DROP":{"type":"RejectDrop"},
	"BALANCE":{"type":"LoadBalance","all":["HK"]},
	"CYCLE":{"type":"Selector","now":"CYCLE","all":["CYCLE"]}
}}`

func proxyTestResponse(r *http.Request, body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}
}

func proxyObservationResponse(r *http.Request, directory string) *http.Response {
	name, ok := strings.CutPrefix(r.URL.Path, "/proxies/")
	if !ok || strings.HasSuffix(name, "/delay") {
		return nil
	}
	var raw struct{ Proxies map[string]json.RawMessage }
	if json.Unmarshal([]byte(directory), &raw) != nil || raw.Proxies[name] == nil {
		return nil
	}
	return proxyTestResponse(r, string(raw.Proxies[name]))
}

func testProxyDelay(ctx context.Context, a *App, group, node string) (controller.ProxyDelay, error) {
	prepared := a.prepareProxyDelay(ctx, ProxyDelaySource{})
	if prepared.err != nil {
		return controller.ProxyDelay{}, prepared.err
	}
	target, ok := prepared.directory.Target(group, node)
	if !ok {
		return controller.ProxyDelay{}, proxyNodeUnavailable()
	}
	return a.executeProxyDelay(ctx, prepared.client, target)
}

const providerDelayProxyFixture = `{"proxies":{
	"MAIN":{"type":"Selector","now":"AUTO","all":["AUTO","remote / node","ambiguous"]},
	"AUTO":{"type":"URLTest","now":"remote / node","all":["remote / node"]}
}}`

const providerDelayDirectory = `{"providers":{
	"remote / source":{"name":"remote / source","type":"Proxy","vehicleType":"HTTP","proxies":[
		{"name":"remote / node","type":"Shadowsocks","udp":true,"history":[{"time":"2026-01-01T00:00:00Z","delay":67}]},
		{"name":"ambiguous","type":"Shadowsocks"}
	]},
	"inline":{"name":"inline","type":"Proxy","vehicleType":"Inline","proxies":[{"name":"ambiguous","type":"Socks5"}]}
}}`

func TestProxyDelayValidatesLiveMembersAndAutomaticReferences(t *testing.T) {
	a, _ := runningApp(t)
	var delayPath string
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/proxies" {
			return proxyTestResponse(r, delayProxyFixture), nil
		}
		if r.URL.Path == "/providers/proxies" {
			return proxyTestResponse(r, `{"providers":{}}`), nil
		}
		if response := proxyObservationResponse(r, delayProxyFixture); response != nil {
			return response, nil
		}
		delayPath = r.URL.Path
		if r.Method != http.MethodGet {
			t.Errorf("unexpected mutation or request: %s %s", r.Method, r.URL)
		}
		return proxyTestResponse(r, `{"delay":32}`), nil
	})}
	for _, tt := range []struct {
		group, node string
		ok          bool
	}{
		{"MAIN", "HK", true}, {"MAIN", "AUTO", true}, {"AUTO", "HK", true},
		{"missing", "HK", false}, {"AUTO", "DIRECT", false}, {"MAIN", "missing", false},
		{"MAIN", "DIRECT", true}, {"MAIN", "LAN", true}, {"MAIN", "LAN choice", true},
		{"MAIN", "REJECT", false}, {"MAIN", "DROP", false}, {"MAIN", "BALANCE", false}, {"MAIN", "CYCLE", false},
	} {
		t.Run(tt.group+"/"+tt.node, func(t *testing.T) {
			delayPath = ""
			result, err := testProxyDelay(t.Context(), a, tt.group, tt.node)
			if (err == nil) != tt.ok {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			if tt.ok && (result.State != "success" || result.Delay != 32) {
				t.Fatalf("result=%+v", result)
			}
			wantPath := ""
			if tt.ok {
				wantPath = "/proxies/" + tt.node + "/delay"
			}
			if delayPath != wantPath {
				t.Fatalf("delay endpoint = %q, want %q", delayPath, wantPath)
			}
		})
	}
}

func TestProxyDelayRejectsEmptyAndNonmemberSelectedReferences(t *testing.T) {
	for _, selected := range []string{"", "outside"} {
		t.Run("selected="+selected, func(t *testing.T) {
			a, _ := runningApp(t)
			delayCalls := 0
			a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/proxies" {
					return proxyTestResponse(r, `{"proxies":{"MAIN":{"type":"Selector","all":["AUTO"]},"AUTO":{"type":"URLTest","now":"`+selected+`","all":["HK"]},"HK":{"type":"Shadowsocks"},"outside":{"type":"Trojan"}}}`), nil
				}
				if r.URL.Path == "/providers/proxies" {
					return proxyTestResponse(r, `{"providers":{}}`), nil
				}
				delayCalls++
				return proxyTestResponse(r, `{"delay":32}`), nil
			})}
			if _, err := testProxyDelay(t.Context(), a, "MAIN", "AUTO"); err == nil || delayCalls != 0 {
				t.Fatalf("invalid selected reference reached delay endpoint: calls=%d err=%v", delayCalls, err)
			}
		})
	}
}

func TestProxyDelayUsesLiveProviderSourceAndPreservesGroupRoute(t *testing.T) {
	a, _ := runningApp(t)
	directory := providerDelayDirectory
	var tested string
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/proxies":
			return proxyTestResponse(r, providerDelayProxyFixture), nil
		case "/providers/proxies":
			return proxyTestResponse(r, directory), nil
		default:
			if response := proxyObservationResponse(r, providerDelayProxyFixture); response != nil {
				return response, nil
			}
			tested = r.URL.EscapedPath()
			return proxyTestResponse(r, `{"delay":32}`), nil
		}
	})}
	for _, tt := range []struct{ group, node, route string }{
		{"MAIN", "remote / node", "/providers/proxies/remote%20%2F%20source/remote%20%2F%20node/healthcheck"},
		{"MAIN", "AUTO", "/proxies/AUTO/delay"},
		{"AUTO", "ambiguous", ""},
		{"MAIN", "ambiguous", ""},
	} {
		t.Run(tt.group+"/"+tt.node, func(t *testing.T) {
			tested = ""
			result, err := testProxyDelay(t.Context(), a, tt.group, tt.node)
			if tested != tt.route || (err == nil) != (tt.route != "") || (err == nil && result.Delay != 32) {
				t.Fatalf("route=%q result=%+v err=%v", tested, result, err)
			}
		})
	}
	directory = `{"providers":{}}`
	if _, err := testProxyDelay(t.Context(), a, "MAIN", "remote / node"); err == nil || tested != "" {
		t.Fatalf("removed provider node reached delay endpoint: route=%q err=%v", tested, err)
	}
}

type proxyPIDService struct {
	*fakeService
	pid int
}

func (s *proxyPIDService) Inspect(ctx context.Context) (service.Status, error) {
	status, err := s.fakeService.Inspect(ctx)
	status.PID = s.pid
	return status, err
}

func TestProxyDelayReleasesLockAndRejectsChangedCore(t *testing.T) {
	for _, change := range []string{"pid", "configuration", "stop"} {
		t.Run(change, func(t *testing.T) { testProxyDelayChangedCore(t, change) })
	}
}

func testProxyDelayChangedCore(t *testing.T, change string) {
	a, s := runningApp(t)
	owner := &proxyPIDService{fakeService: s, pid: 100}
	a.Service = owner
	started, finish := make(chan struct{}), make(chan struct{})
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/proxies" {
			return proxyTestResponse(r, delayProxyFixture), nil
		}
		if r.URL.Path == "/providers/proxies" {
			return proxyTestResponse(r, `{"providers":{}}`), nil
		}
		close(started)
		select {
		case <-finish:
			return proxyTestResponse(r, `{"delay":42}`), nil
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	})}
	done := make(chan error, 1)
	go func() {
		_, err := testProxyDelay(t.Context(), a, "MAIN", "HK")
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("delay request did not start")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	lockErr := a.locked(ctx, func() error {
		switch change {
		case "pid":
			owner.pid = 200
		case "stop":
			s.active = false
		case "configuration":
			m, old, err := a.load()
			if err != nil {
				return err
			}
			_, config, _ := a.paths()
			next, err := a.writeGeneration(filepath.Join(a.Home, "installation"), m, read(t, config))
			if err != nil {
				return err
			}
			return store.Switch(filepath.Join(a.Home, "installation", "current"), next, old)
		}
		return nil
	})
	close(finish)
	if lockErr != nil {
		t.Fatalf("delay holds application lock: %v", lockErr)
	}
	if err := <-done; err == nil || (change != "stop" && !strings.Contains(err.Error(), "core changed")) {
		t.Fatalf("stale observation published: %v", err)
	}
}

func TestProxyDelayUnavailableOwnershipAndCancellation(t *testing.T) {
	for _, state := range []string{"stopped", "unowned", "cancelled"} {
		t.Run(state, func(t *testing.T) {
			a, s := installedApp(t)
			s.active = state != "stopped"
			if state == "unowned" {
				s.verifyErr = errors.New("not owned")
			}
			calls := 0
			a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Path == "/proxies" {
					return proxyTestResponse(r, delayProxyFixture), nil
				}
				if r.URL.Path == "/providers/proxies" {
					return proxyTestResponse(r, `{"providers":{}}`), nil
				}
				<-r.Context().Done()
				return nil, r.Context().Err()
			})}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
			defer cancel()
			result, err := testProxyDelay(ctx, a, "MAIN", "HK")
			if err == nil || result.State != "" {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			if state != "cancelled" && calls != 0 {
				t.Fatal("unavailable service reached controller")
			}
			if state == "cancelled" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("lost caller deadline: %v", err)
			}
		})
	}
}

func TestSnapshotGroupsAndMetadataShareOneObservation(t *testing.T) {
	a, _ := runningApp(t)
	proxyCalls := 0
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/proxies":
			proxyCalls++
			return proxyTestResponse(r, delayProxyFixture), nil
		case "/configs":
			return proxyTestResponse(r, `{"mode":"rule","tun":{"enable":false}}`), nil
		default:
			return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
		}
	})}
	snapshot, err := a.Snapshot(t.Context())
	if err != nil || snapshot.APIError != "" || proxyCalls != 1 {
		t.Fatalf("snapshot=%+v calls=%d err=%v", snapshot, proxyCalls, err)
	}
	if len(snapshot.Groups) != 5 || len(snapshot.Proxies) != 10 || snapshot.Proxies["HK"].Type != "Shadowsocks" || !snapshot.Proxies["HK"].UDP {
		t.Fatalf("groups=%+v proxies=%+v", snapshot.Groups, snapshot.Proxies)
	}
	if groups := controller.ProxyGroups(snapshot.Proxies); len(groups) != len(snapshot.Groups) {
		t.Fatal("metadata and group observations differ")
	}
}

func TestSnapshotIncludesLiveProviderMembers(t *testing.T) {
	a, _ := runningApp(t)
	directory := providerDelayDirectory
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/proxies":
			return proxyTestResponse(r, providerDelayProxyFixture), nil
		case "/providers/proxies":
			return proxyTestResponse(r, directory), nil
		case "/configs":
			return proxyTestResponse(r, `{"mode":"rule","tun":{"enable":false}}`), nil
		default:
			return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
		}
	})}
	snapshot, err := a.Snapshot(t.Context())
	if err != nil || snapshot.APIError != "" || len(snapshot.Groups) != 2 || len(snapshot.Proxies) != 2 {
		t.Fatalf("API error=%q groups=%+v proxies=%+v err=%v", snapshot.APIError, snapshot.Groups, snapshot.Proxies, err)
	}
	member, ok := snapshot.ProxyMembers.Lookup(snapshot.Proxies, "MAIN", "remote / node")
	if !ok || member.Provider != "remote / source" || member.Proxy.Type != "Shadowsocks" || !member.Proxy.UDP || len(member.Proxy.History) != 1 || member.Proxy.History[0].Delay != 67 {
		t.Fatalf("member=%+v found=%v", member, ok)
	}
	directory = `{"invalid":"provider response"}`
	snapshot, err = a.Snapshot(t.Context())
	if err != nil || snapshot.APIError != "" || len(snapshot.Groups) != 2 || len(snapshot.ProxyMembers) != 0 ||
		snapshot.ProxyMembersDiagnostic == nil || NewProxyDelayDirectory(snapshot).Complete() {
		t.Fatalf("bad provider response disabled the group directory: %+v, err=%v", snapshot, err)
	}
}

func TestSnapshotListsGroupsInConfigurationOrder(t *testing.T) {
	a, svc := installedApp(t)
	source := fixtureFile(t, "order.yaml", []byte("proxy-groups:\n  - {name: Zulu, type: select, proxies: [Mike]}\n  - {name: Mike, type: select, hidden: true, proxies: [DIRECT]}\n  - {name: Alpha, type: select, proxies: [DIRECT]}\nrules: ['MATCH,Zulu']\n"))
	testutil.NoError(t, createTestProfile(t.Context(), a, ProfileDraft{Name: "order", Address: source}))
	testutil.NoError(t, a.Apply(t.Context(), "order"))
	svc.active = true
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/proxies":
			return proxyTestResponse(r, `{"proxies":{"Alpha":{"type":"Selector","all":["DIRECT"],"now":"DIRECT"},"GLOBAL":{"type":"Selector","all":["DIRECT"],"now":"DIRECT"},
				"Mike":{"type":"Selector","all":["DIRECT"],"now":"DIRECT","hidden":true},"Zulu":{"type":"Selector","all":["Mike"],"now":"Mike"},"DIRECT":{"type":"Direct"}}}`), nil
		case "/configs":
			return proxyTestResponse(r, `{"mode":"rule","tun":{"enable":false}}`), nil
		case "/providers/proxies":
			return proxyTestResponse(r, `{"providers":{}}`), nil
		default:
			return proxyTestResponse(r, `{"version":"v1.19.35-rain.2"}`), nil
		}
	})}
	snapshot, err := a.Snapshot(t.Context())
	testutil.NoError(t, err)
	var names []string
	for _, group := range snapshot.Groups {
		names = append(names, group.Name)
	}
	if strings.Join(names, ",") != "Zulu,Mike,Alpha,GLOBAL" || !snapshot.Groups[1].Hidden {
		t.Fatalf("groups=%+v error=%q", snapshot.Groups, snapshot.APIError)
	}
}
