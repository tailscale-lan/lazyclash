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

// Rain Core publishes no version.txt. Its checksum list names every asset of
// the latest stable release, so one small text file identifies the version.
const stableVersionURL = "https://github.com/Hoxiee/rain-core/releases/latest/download/checksums.txt"

var checksumVersion = regexp.MustCompile(`(?m)^[0-9a-f]{64}  (?:\./)?mihomo-linux-[a-z0-9-]+?-(v[0-9]+\.[0-9][0-9A-Za-z.+-]*)\.gz\r?$`)

// LatestVersion reads the release checksum list through the selected download
// method. It downloads no core assets and keeps no persistent cache.
func (r Resolver) LatestVersion(ctx context.Context, channel mihomo.Channel, cfg download.Config) (string, error) {
	if channel != mihomo.ChannelStable {
		return "", diag.New("diagnostic.update.channel", "Rain Core only publishes a stable channel")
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
	endpoint, err := cfg.URL(stableVersionURL)
	if err != nil {
		return "", err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	req.Header.Set("Accept", "text/plain, application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		return "", download.Failure(ctx, "Rain Core version query", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", download.HTTPError("Rain Core version query", resp.StatusCode)
	}
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if media == "text/html" || media == "application/xhtml+xml" || media == "application/json" || strings.HasSuffix(media, "+json") {
		return "", diag.New("diagnostic.update.contentType", "Rain Core version query returned HTML or JSON instead of a checksum list")
	}
	// Bound even invalid responses before reading them into memory, without
	// retaining error bodies.
	const responseLimit = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
	if err != nil {
		return "", download.Failure(ctx, "Rain Core version response", err)
	}
	if err := ctx.Err(); err != nil {
		return "", download.Failure(ctx, "Rain Core version response", err)
	}
	if len(raw) > responseLimit {
		return "", diag.New("diagnostic.update.responseLimit", "Rain Core version response exceeds 64 KiB")
	}
	version := ""
	for _, match := range checksumVersion.FindAllSubmatch(raw, -1) {
		found := string(match[1])
		if version != "" && found != version {
			version = ""
			break
		}
		version = found
	}
	if !stableTag.MatchString(version) {
		return "", diag.New("diagnostic.update.invalidVersion", "latest release response does not identify one stable Rain Core version")
	}
	return version, nil
}
