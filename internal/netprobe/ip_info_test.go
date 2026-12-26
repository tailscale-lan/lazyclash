package netprobe

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLookupIPInfoPrefersIPPure(t *testing.T) {
	var hosts []string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		hosts = append(hosts, r.Host)
		if r.Host != "my.ippure.com" {
			t.Fatalf("unexpected fallback request to %s", r.Host)
		}
		return response(200, `{"ip":"203.0.113.7","asn":64500,"asOrganization":"Example ISP","country":"Japan","region":"Tokyo","city":"Tokyo","fraudScore":25,"isResidential":true,"isBroadcast":false}`), nil
	})}

	info, err := LookupIPInfo(t.Context(), client)
	want := IPInfo{IP: "203.0.113.7", Country: "Japan", City: "Tokyo", Region: "Tokyo", ISP: "Example ISP", ASN: "AS64500",
		RiskScore: 25, RiskScoreKnown: true, Residential: true, ResidentialKnown: true, BroadcastKnown: true}
	if err != nil || info != want || strings.Join(hosts, ",") != "my.ippure.com" {
		t.Fatalf("got %+v, err %v, hosts %v", info, err, hosts)
	}
}

func TestLookupIPInfoFallsBackToIPWho(t *testing.T) {
	var hosts []string
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		hosts = append(hosts, r.Host)
		if r.Host == "my.ippure.com" {
			return response(503, "unavailable"), nil
		}
		if r.Host == "ipwho.is" {
			return response(200, `{"success":true,"ip":"2001:db8::1","country":"Japan","city":"Tokyo","region":"Tokyo","connection":{"asn":64500,"isp":"Example ISP"}}`), nil
		}
		t.Fatalf("unexpected request to %s", r.Host)
		return nil, nil
	})}

	info, err := LookupIPInfo(t.Context(), client)
	want := IPInfo{IP: "2001:db8::1", Country: "Japan", City: "Tokyo", Region: "Tokyo", ISP: "Example ISP", ASN: "AS64500"}
	if err != nil || info != want || strings.Join(hosts, ",") != "my.ippure.com,ipwho.is" {
		t.Fatalf("got %+v, err %v, hosts %v", info, err, hosts)
	}
}

func TestLookupIPInfoValidatesBothResponses(t *testing.T) {
	for _, tc := range []struct {
		name     string
		primary  *http.Response
		fallback *http.Response
	}{
		{name: "invalid IPPure JSON", primary: response(200, `{"ip":"private"}`), fallback: response(200, `{"success":true,"ip":"private"}`)},
		{name: "invalid IPWho JSON", primary: response(503, "private"), fallback: response(200, `{"success":true`)},
		{name: "oversized IPPure response", primary: response(200, `{"ip":"203.0.113.7"}`+strings.Repeat(" ", 16<<10)), fallback: response(200, `{"success":true,"ip":"private"}`)},
		{name: "rate limited both", primary: response(429, "private"), fallback: response(429, "private")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Host == "my.ippure.com" {
					return tc.primary, nil
				}
				return tc.fallback, nil
			})}
			if _, err := LookupIPInfo(t.Context(), client); err == nil {
				t.Fatal("invalid lookup response was accepted")
			}
		})
	}
}

func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
