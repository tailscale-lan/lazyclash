package app

import (
	"context"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/selfupdate"
	"github.com/nelvko/lazyclash/internal/version"
)

// A client update has no instance transaction or service side effects.
func CheckClientUpdate(ctx context.Context, current string, cfg download.Config) selfupdate.Result {
	return selfupdate.Plan(selfupdate.Check(ctx, current, cfg), current, cfg)
}

func UpgradeClient(ctx context.Context, review selfupdate.Result, cfg download.Config, report func(download.Progress)) error {
	return selfupdate.Install(ctx, version.Current, review, cfg, report)
}
