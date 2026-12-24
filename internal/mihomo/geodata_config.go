package mihomo

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
)

// GeoSources identifies sources without retaining URL credentials in a journal.
// Omitted fields have the same defaults as the managed runtime configuration.
func GeoSources(raw []byte) (map[string]string, error) {
	defaults := geodata.DefaultURLs()
	var cfg struct {
		URLs map[string]string `yaml:"geox-url"`
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, diag.New("diagnostic.geo.sources", "invalid GEO data sources")
	}
	for kind, url := range defaults {
		if selected, ok := cfg.URLs[kind]; ok {
			url = selected
		}
		sum := sha256.Sum256([]byte(kind + "\x00" + url))
		defaults[kind] = hex.EncodeToString(sum[:])
	}
	return defaults, nil
}

// A space after the colon marks a key, such as the download URLs in geox-url.
var (
	geoSiteReference = regexp.MustCompile(`(?i)\bgeosite(,|:\S)`)
	geoIPReference   = regexp.MustCompile(`(?i)\bgeoip(,|:\S|:\s+true\b|-code:)`)
	geoASNReference  = regexp.MustCompile(`(?i)\bip-asn,`)
)

// ReferencedGeo reports the databases that rules or DNS policies may open.
// A name inside a comment or string only adds a file the core can ignore.
func ReferencedGeo(raw []byte) (map[string]bool, error) {
	var cfg struct {
		DAT bool `yaml:"geodata-mode"`
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, diag.New("diagnostic.geo.sources", "invalid GEO data sources")
	}
	ip := geoIPReference.Match(raw)
	return map[string]bool{
		"geosite": geoSiteReference.Match(raw),
		"geoip":   ip && cfg.DAT,
		"mmdb":    ip && !cfg.DAT,
		"asn":     geoASNReference.Match(raw),
	}, nil
}
