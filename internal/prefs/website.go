package prefs

import (
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nelvko/lazyclash/internal/diag"
)

type Website struct {
	Name string
	URL  string
}

func DefaultWebsites() []Website {
	return []Website{
		{"GitHub", "https://github.com/"},
		{"Google", "https://www.google.com/"},
		{"Cloudflare", "https://www.cloudflare.com/"},
		{"Bilibili", "https://www.bilibili.com/"},
	}
}

func (p Values) Sites() []Website {
	if p.Websites == nil {
		return DefaultWebsites()
	}
	return slices.Clone(p.Websites)
}

// Normalized returns the name and URL used to identify the saved website.
func (s Website) Normalized() (Website, error) {
	raw := strings.TrimSpace(s.URL)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#") || strings.HasSuffix(u.Host, ":") {
		return Website{}, invalidWebsiteURL()
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	port := u.Port()
	bracketed := strings.HasPrefix(u.Host, "[")
	u.Host = host
	if ip, err := netip.ParseAddr(host); err == nil {
		host = ip.String()
		u.Host = host
		if ip.Is6() {
			u.Host = "[" + host + "]"
		}
	} else if bracketed || !validWebsiteHost(host) {
		return Website{}, invalidWebsiteURL()
	}
	if port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return Website{}, invalidWebsiteURL()
		}
		if !(u.Scheme == "https" && n == 443 || u.Scheme == "http" && n == 80) {
			u.Host += ":" + strconv.FormatUint(n, 10)
		}
	}
	if u.Path == "" {
		u.Path = "/"
	}
	if !utf8.ValidString(s.Name) || strings.IndexFunc(s.Name, unicode.IsControl) >= 0 {
		return Website{}, diag.New("diagnostic.website.name", "Enter a site name without control characters")
	}
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" {
		s.Name = host
	}
	s.URL = u.String()
	return s, nil
}

func invalidWebsiteURL() error {
	return diag.New("diagnostic.website.url", "Enter a hostname or HTTP(S) URL without credentials, query or fragment")
}

func validWebsiteHost(host string) bool {
	for _, label := range strings.Split(host, ".") {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-') {
				return false
			}
		}
	}
	return true
}

func checkUniqueWebsite(sites []Website, site Website) error {
	for _, saved := range sites {
		if strings.EqualFold(saved.Name, site.Name) || saved.URL == site.URL {
			return diag.New("diagnostic.website.duplicate", "A site with this name or address already exists")
		}
	}
	return nil
}
