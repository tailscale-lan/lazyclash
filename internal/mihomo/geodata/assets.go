package geodata

const geoRelease = "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/"

type Asset struct {
	Kind, Filename string
	upstream       string
}

// Defaults lists the runtime filenames and their official assets in install display order.
func Defaults() []Asset {
	return []Asset{
		{"mmdb", "geoip.metadb", "geoip.metadb"},
		{"geosite", "GeoSite.dat", "geosite.dat"},
		{"geoip", "GeoIP.dat", "geoip.dat"},
		{"asn", "ASN.mmdb", "GeoLite2-ASN.mmdb"},
	}
}

func defaultAsset(kind string) (Asset, bool) {
	for _, asset := range Defaults() {
		if asset.Kind == kind {
			return asset, true
		}
	}
	return Asset{}, false
}

func DefaultURLs() map[string]string {
	urls := make(map[string]string)
	for _, asset := range Defaults() {
		urls[asset.Kind] = geoRelease + asset.upstream
	}
	return urls
}
