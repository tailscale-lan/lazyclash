package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
)

func addDownloadFlags(cmd *cobra.Command) *download.Config {
	overrides := &download.Config{}
	cmd.Flags().StringVar(&overrides.Method, "download-method", "", "Download method: direct, accelerated, proxy, or environment")
	cmd.Flags().StringVar(&overrides.Prefix, "acceleration-prefix", "", "HTTP(S) prefix prepended to every complete GitHub URL in accelerated mode")
	cmd.Flags().StringVar(&overrides.ProxyURL, "download-proxy", "", "HTTP(S) or SOCKS5(H) proxy address for proxy mode")
	return overrides
}

func configuredDownload(cmd *cobra.Command, cfg, overrides download.Config) (download.Config, error) {
	if cmd.Flags().Changed("download-method") {
		cfg = cfg.WithMethod(overrides.Method)
	}
	if cmd.Flags().Changed("acceleration-prefix") {
		cfg.Prefix = overrides.Prefix
		if cfg.Method != download.MethodAccelerated {
			return download.Config{}, usageError{diag.New("diagnostic.cli.accelerationMethod", "--acceleration-prefix requires --download-method accelerated or saved accelerated settings")}
		}
	}
	if cmd.Flags().Changed("download-proxy") {
		if cfg.Method != download.MethodProxy {
			return download.Config{}, usageError{diag.New("diagnostic.cli.downloadProxyMethod", "--download-proxy requires --download-method proxy or saved proxy settings")}
		}
		cfg.ProxyURL = overrides.ProxyURL
	}
	cfg = (download.Config{}).WithRoute(cfg)
	if cfg.Method == download.MethodAccelerated && cfg.Prefix == "" {
		return download.Config{}, usageError{diag.New("diagnostic.cli.accelerationPrefixRequired", "provide a trusted mirror URL with --acceleration-prefix")}
	}
	if err := cfg.Validate(); err != nil {
		return download.Config{}, usageError{err}
	}
	return cfg, nil
}

func downloadProgress(cmd *cobra.Command) func(download.Progress) {
	locale := commandLocale(cmd)
	out := cmd.ErrOrStderr()
	return func(p download.Progress) {
		stage, detail := safe(p.Stage), locale.Detail(safe(p.Detail))
		if p.Total > 0 {
			fmt.Fprint(out, locale.T("cli.install.progress", stage, p.Downloaded, p.Total, p.BytesPerSecond, detail))
		} else {
			fmt.Fprint(out, locale.T("cli.install.progress_detail", stage, detail))
		}
	}
}
