package release

import (
	"context"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

// LatestURL is the checksum list of the newest release. Rain Core has no
// version.txt, but every asset name in this list carries the release tag.
const LatestURL = "https://github.com/" + Repository + "/releases/latest/download/checksums.txt"

var listedAsset = regexp.MustCompile(`^mihomo-linux-arm64-(v[0-9A-Za-z.-]+)\.gz$`)

// LatestVersion reads the official checksum list through the selected download method.
// It downloads no core assets and keeps no persistent cache.
func (r Resolver) LatestVersion(ctx context.Context, channel mihomo.Channel, cfg download.Config) (string, error) {
	if channel != mihomo.ChannelStable {
		return "", diag.New("diagnostic.update.channel", "Rain Core only publishes stable releases; choose the stable channel")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	client, err := r.client(cfg, 30*time.Second)
	if err != nil {
		return "", err
	}
	if r.HTTP == nil {
		defer client.CloseIdleConnections()
	}
	endpoint, err := cfg.URL(LatestURL)
	if err != nil {
		return "", err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	req.Header.Set("Accept", "text/plain, application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		return "", download.Failure(ctx, "official version query", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", download.HTTPError("official version query", resp.StatusCode)
	}
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if media == "text/html" || media == "application/xhtml+xml" || media == "application/json" || strings.HasSuffix(media, "+json") {
		return "", diag.New("diagnostic.update.contentType", "official version query returned HTML or JSON instead of a version")
	}
	// A release lists a few dozen assets. Bound even invalid responses before
	// reading them into memory, without retaining error bodies.
	const responseLimit = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
	if err != nil {
		return "", download.Failure(ctx, "official version response", err)
	}
	if err := ctx.Err(); err != nil {
		return "", download.Failure(ctx, "official version response", err)
	}
	if len(raw) > responseLimit {
		return "", diag.New("diagnostic.update.responseLimit", "official version response exceeds 64 KiB")
	}
	// Exactly one tag may own the reference asset. Never guess between tags.
	var version string
	for line := range strings.Lines(string(raw)) {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		match := listedAsset.FindStringSubmatch(strings.TrimPrefix(fields[1], "./"))
		if match == nil {
			continue
		}
		if version != "" && version != match[1] || !stableTag.MatchString(match[1]) {
			return "", invalidLatest()
		}
		version = match[1]
	}
	if version == "" {
		return "", invalidLatest()
	}
	return version, nil
}

func invalidLatest() error {
	return diag.New("diagnostic.update.invalidVersion", "official version query returned an invalid Mihomo version")
}
