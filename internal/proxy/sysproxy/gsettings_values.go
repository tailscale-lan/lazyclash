package sysproxy

import (
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/proxy"
)

func gsettingsCanTakeOver(s snapshot) bool {
	if len(s) != 12 || s["mode"].Value != "none" {
		return false
	}
	for _, key := range []string{"use-same-proxy", "http.use-authentication"} {
		if _, ok := s[key].Value.(bool); !ok {
			return false
		}
	}
	// A dormant profile can still contain credentials in a malformed host.
	// Keep URLs and userinfo out of the private recovery record.
	for _, scheme := range []string{"http", "https", "ftp", "socks"} {
		port, ok := s[scheme+".port"].Value.(float64)
		if !ok || port < 0 || port > 65535 || float64(int(port)) != port {
			return false
		}
		host, ok := s[scheme+".host"].Value.(string)
		if !ok || strings.ContainsAny(host, "@/\\\r\n") {
			return false
		}
	}
	hosts, ok := s["ignore-hosts"].Value.([]any)
	if !ok {
		return false
	}
	for _, entry := range hosts {
		host, ok := entry.(string)
		if !ok || strings.Contains(host, "@") || strings.Contains(host, "://") {
			return false
		}
	}
	return true
}

func gsettingsTarget(j *journal, port int) snapshot {
	hosts := slices.Clone(j.Original["ignore-hosts"].Value.([]any))
	for _, host := range j.Bypass {
		if !slices.Contains(hosts, any(host)) {
			hosts = append(hosts, host)
		}
	}
	target := snapshot{"mode": {"manual", true}, "ignore-hosts": {hosts, true},
		"use-same-proxy": {false, true}, "http.use-authentication": {false, true}}
	for _, scheme := range []string{"http", "https", "socks"} {
		target[scheme+".host"] = field{proxy.Host, true}
		target[scheme+".port"] = field{float64(port), true} // encoding/json decodes numbers as float64.
	}
	// GNOME's FTP-specific setting requests an FTP proxy protocol. Mihomo
	// serves HTTP and SOCKS, so let FTP use the SOCKS fallback as well.
	target["ftp.host"], target["ftp.port"] = field{"", true}, field{float64(0), true}
	return target
}
