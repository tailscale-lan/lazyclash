package app

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestObservedSelectionPinsProviderMember(t *testing.T) {
	for _, phase := range []string{
		"unchanged", "updated", "updating", "during discovery", "during write",
		"external replacement", "without adapter ID", "unrelated update",
		"other client completed", "other client in flight",
		"ambiguous", "unavailable metadata", "new duplicate",
	} {
		t.Run(phase, func(t *testing.T) {
			a, svc := installedApp(t)
			status := service.Status{State: "active", Active: true, PID: 42, StartTimestampMonotonic: 500}
			a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) { return status, ctx.Err() }}
			id, updated, selected := "adapter-1", "2026-11-06T00:00:00Z", "DIRECT"
			if phase == "without adapter ID" {
				id = ""
			}
			peer := func() *App {
				other, _ := testApp(t)
				other.Home, other.SettingsDir, other.Service = a.Home, a.SettingsDir, a.Service
				return other
			}
			original := a.HTTP.Transport
			writes, reads := 0, 0
			replacing := false
			duplicate, metadataFailed := phase == "ambiguous", phase == "unavailable metadata"
			a.HTTP.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
				reads++
				switch r.Method + " " + r.URL.Path {
				case "GET /proxies":
					if replacing {
						a.beginProxyChange(proxyScope{"provider", "remote"})()
						replacing = false
					}
					members := `"DIRECT","Same"`
					if duplicate {
						members += `,"Same"`
					}
					return proxyTestResponse(r, fmt.Sprintf(`{"proxies":{"Choice":{"type":"Selector","now":"%s","all":[%s]},"DIRECT":{"type":"Direct"}}}`, selected, members)), nil
				case "GET /providers/proxies":
					if metadataFailed {
						return nil, fmt.Errorf("provider metadata unavailable")
					}
					other := ""
					if duplicate {
						other = `{"name":"Same","type":"Socks5","id":"other-adapter"}`
					}
					return proxyTestResponse(r, fmt.Sprintf(`{"providers":{"remote":{"type":"Proxy","name":"remote","vehicleType":"HTTP","updatedAt":"%s","proxies":[{"name":"Same","type":"Socks5","id":"%s"}]},"other":{"type":"Proxy","name":"other","vehicleType":"File","proxies":[%s]}}}`, updated, id, other)), nil
				case "GET /providers/proxies/remote/Same":
					observed := id
					if phase == "other client completed" && id == "adapter-1" {
						// The member response is already on its way when another
						// client replaces the adapter without switching generations.
						other := peer()
						other.HTTP = a.HTTP
						testutil.NoError(t, other.updateProxyProvider(t.Context(), "remote", nil))
					}
					return proxyTestResponse(r, fmt.Sprintf(`{"type":"Socks5","id":"%s","name":"Same"}`, observed)), nil
				case "GET /providers/proxies/remote":
					return proxyTestResponse(r, fmt.Sprintf(`{"name":"remote","updatedAt":"%s"}`, updated)), nil
				case "PUT /providers/proxies/remote", "PUT /providers/proxies/other":
					if phase == "other client completed" {
						id = "adapter-2"
					}
					return proxyTestResponse(r, ""), nil
				case "PUT /proxies/Choice":
					writes++
					if phase == "during write" {
						a.beginProxyChange(proxyScope{"provider", "remote"})()
					}
					selected = "Same"
					return proxyTestResponse(r, ""), nil
				default:
					return original.RoundTrip(r)
				}
			})
			snapshot, err := a.Snapshot(t.Context())
			member, ok := snapshot.ProxyMembers.Lookup(snapshot.Proxies, "Choice", "Same")
			testutil.NoError(t, err)
			if duplicate || metadataFailed {
				if ok || metadataFailed != (snapshot.ProxyMembersDiagnostic != nil) {
					t.Fatal("fixture unexpectedly resolved a member")
				}
			} else if !ok || member.Provider != "remote" || member.Proxy.ID != id || member.ProviderUpdatedAt.IsZero() {
				t.Fatalf("fixture did not resolve the proxy member: %v, %v", err, snapshot.ProxyMembersDiagnostic)
			}
			var finish func()
			switch phase {
			case "other client in flight":
				finish = pendingProxyProviderUpdate(t, peer())
			case "updating":
				finish = a.beginProxyChange(proxyScope{"provider", "remote"})
			case "updated", "unrelated update", "ambiguous", "unavailable metadata", "new duplicate":
				metadataFailed = false
				target := "remote"
				if phase == "unrelated update" || phase == "new duplicate" {
					target = "other"
				}
				testutil.NoError(t, a.UpdateObservedProxyProvider(t.Context(), target, snapshot.Source))
				duplicate = duplicate || phase == "new duplicate"
			case "during discovery":
				replacing = true
			case "external replacement":
				id = "adapter-2"
			case "without adapter ID":
				updated = "2026-11-06T00:01:00Z"
			}
			reads = 0
			err = a.SelectObserved(t.Context(), snapshot.ProxySelection("Choice", "Same"))
			if finish != nil {
				finish()
			}
			if phase == "during write" {
				if writes != 1 || !diag.RequiresAttention(err) {
					t.Fatalf("replacement after dispatch lost an unconfirmed change: %v, PUT=%d", err, writes)
				}
				return
			}
			if phase == "unchanged" || phase == "unrelated update" {
				if err != nil || writes != 1 {
					t.Fatalf("unrelated change affected a valid selection: %v, PUT=%d", err, writes)
				}
				return
			}
			if err == nil || writes != 0 || (phase == "updated" || phase == "updating" || phase == "ambiguous" || phase == "unavailable metadata") && reads != 0 {
				t.Fatalf("stale member reached the controller: %v, requests=%d, PUT=%d", err, reads, writes)
			}
			next, err := a.Snapshot(t.Context())
			if err != nil || next.Source != snapshot.Source {
				t.Fatalf("expected the same process and configuration: %v", err)
			}
			if err := a.SelectObserved(t.Context(), next.ProxySelection("Choice", "Same")); err != nil || writes != 1 {
				t.Fatalf("fresh member unavailable: %v, PUT=%d", err, writes)
			}
		})
	}
}
