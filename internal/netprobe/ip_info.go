package netprobe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
)

type IPInfo struct {
	IP, Country, Region, City string
	ISP, ASN                  string
	RiskScore                 int
	RiskScoreKnown            bool
	Residential               bool
	ResidentialKnown          bool
	Broadcast                 bool
	BroadcastKnown            bool
}

const (
	ipPureEndpoint = "https://my.ippure.com/v1/info"
	ipWhoEndpoint  = "https://ipwho.is/?fields=success,ip,country,region,city,connection.isp,connection.asn"
)

// LookupIPInfo decodes the exit address and network information from IPPure.
// When IPPure is unavailable or returns an invalid response, it falls back to
// ipwho.is so basic IP and location information remains available.
func LookupIPInfo(ctx context.Context, client *http.Client) (IPInfo, error) {
	info, primaryErr := lookupIPPure(ctx, client)
	if primaryErr == nil {
		return info, nil
	}
	if ctx.Err() != nil {
		return IPInfo{}, ctx.Err()
	}
	info, fallbackErr := lookupIPWho(ctx, client)
	if fallbackErr == nil {
		return info, nil
	}
	return IPInfo{}, fmt.Errorf("IPPure lookup failed: %v; ipwho.is fallback failed: %w", primaryErr, fallbackErr)
}

func lookupIPPure(ctx context.Context, client *http.Client) (IPInfo, error) {
	raw, err := fetchJSON(ctx, client, ipPureEndpoint)
	if err != nil {
		return IPInfo{}, err
	}
	var result struct {
		IP             string `json:"ip"`
		ASN            uint32 `json:"asn"`
		ASOrganization string `json:"asOrganization"`
		Country        string `json:"country"`
		Region         string `json:"region"`
		City           string `json:"city"`
		FraudScore     *int   `json:"fraudScore"`
		IsResidential  *bool  `json:"isResidential"`
		IsBroadcast    *bool  `json:"isBroadcast"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return IPInfo{}, errors.New("invalid IPPure response")
	}
	ip, err := parseIP(result.IP)
	if err != nil {
		return IPInfo{}, err
	}
	info := IPInfo{IP: ip.String(), Country: cleanField(result.Country), Region: cleanField(result.Region), City: cleanField(result.City),
		ISP: cleanField(result.ASOrganization)}
	if result.ASN > 0 {
		info.ASN = "AS" + strconv.FormatUint(uint64(result.ASN), 10)
	}
	if result.FraudScore != nil && *result.FraudScore >= 0 && *result.FraudScore <= 100 {
		info.RiskScore, info.RiskScoreKnown = *result.FraudScore, true
	}
	if result.IsResidential != nil {
		info.Residential, info.ResidentialKnown = *result.IsResidential, true
	}
	if result.IsBroadcast != nil {
		info.Broadcast, info.BroadcastKnown = *result.IsBroadcast, true
	}
	return info, nil
}

func lookupIPWho(ctx context.Context, client *http.Client) (IPInfo, error) {
	raw, err := fetchJSON(ctx, client, ipWhoEndpoint)
	if err != nil {
		return IPInfo{}, err
	}
	var result struct {
		Success                   bool
		IP, Country, Region, City string
		Connection                struct {
			ASN uint32
			ISP string
		}
	}
	if json.Unmarshal(raw, &result) != nil || !result.Success {
		return IPInfo{}, errors.New("invalid ipwho.is response")
	}
	ip, err := parseIP(result.IP)
	if err != nil {
		return IPInfo{}, err
	}
	info := IPInfo{IP: ip.String(), Country: cleanField(result.Country), Region: cleanField(result.Region), City: cleanField(result.City),
		ISP: cleanField(result.Connection.ISP)}
	if result.Connection.ASN > 0 {
		info.ASN = "AS" + strconv.FormatUint(uint64(result.Connection.ASN), 10)
	}
	return info, nil
}

func fetchJSON(ctx context.Context, client *http.Client, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("IP lookup through Mihomo failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("IP lookup service unavailable")
	}
	const limit = 16 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || len(raw) > limit {
		return nil, errors.New("invalid IP lookup response")
	}
	return raw, nil
}

func parseIP(value string) (netip.Addr, error) {
	ip, err := netip.ParseAddr(cleanField(value))
	if err != nil || ip.Zone() != "" {
		return netip.Addr{}, errors.New("invalid IP lookup address")
	}
	return ip, nil
}

func cleanField(value string) string {
	if strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return ""
	}
	return strings.TrimSpace(value)
}
