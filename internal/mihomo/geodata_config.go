package mihomo

import (
	"crypto/sha256"
	"encoding/hex"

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
