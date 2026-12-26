package tui

import (
	"context"
	"os"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/selfupdate"
	"github.com/nelvko/lazyclash/internal/tui/internal/terminal"
)

// Opt-in preview of the real dialog, without GitHub, services or file writes.
func TestClientUpgradePTY(t *testing.T) {
	source := os.Getenv("LAZYCLASH_CLIENT_PREVIEW")
	if source == "" {
		t.Skip("requires a preview source and PTY")
	}
	m := clientUpdateTestModel(t, 80, 24)
	m.openAbout()
	m.clientUpdate.check = func(context.Context, string, download.Config) selfupdate.Result {
		r := selfupdate.Result{Source: source, Status: selfupdate.Newer, Latest: "v0.2.0", Notes: "支持手动升级客户端。\n修复 Homebrew 升级后终端代理可能失效的问题。"}
		switch source {
		case selfupdate.Homebrew:
			r.Command = "brew upgrade --cask nelvko/tap/lazyclash"
		case selfupdate.NPM:
			r.Command = "npm install -g lazyclash@latest"
		default:
			r.CanInstall = true
		}
		return r
	}
	m.clientUpdate.install = func(ctx context.Context, _ selfupdate.Result, _ download.Config, report func(download.Progress)) error {
		report(download.Progress{Stage: "download", Downloaded: 4 << 20})
		<-ctx.Done()
		return ctx.Err()
	}
	if _, err := terminal.NewProgram(m, os.Stdout).Run(); err != nil {
		t.Fatal(err)
	}
}
