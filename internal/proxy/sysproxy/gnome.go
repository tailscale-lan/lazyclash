package sysproxy

import (
	"context"
	_ "embed"
	"os"
	"path/filepath"
	"time"
)

//go:embed gnome.py
var gnomeHelper string

//go:embed deepin.py
var deepinChecks string

// The native control panels of these desktops edit the same GSettings
// schema. They also share its ownership record when the same user logs in.
func gsettingsBackend(desktop string) desktopSettings {
	return desktopSettings{
		database: "gnome", canTakeOver: gsettingsCanTakeOver, target: gsettingsTarget,
		access: func(ctx context.Context, request *change) (snapshot, error) {
			if CurrentDesktop(ctx) != desktop {
				return nil, errUnavailable
			}
			return runGSettings(ctx, request, desktop)
		},
	}
}

func runGSettings(ctx context.Context, request *change, desktop string) (snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// A non-default dconf profile can address a different database. Only
	// manage the session's ordinary, persistent dconf settings.
	if profile := os.Getenv("DCONF_PROFILE"); profile != "" && profile != "user" {
		return nil, errUnavailable
	}
	if backend := os.Getenv("GSETTINGS_BACKEND"); backend != "" && backend != "dconf" {
		return nil, errUnavailable
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	env := []string{"HOME=" + os.Getenv("HOME"), "XDG_RUNTIME_DIR=" + dir,
		"DBUS_SESSION_BUS_ADDRESS=unix:path=" + filepath.Join(dir, "bus")}
	env = append(env, "XDG_CONFIG_HOME="+filepath.Join(os.Getenv("HOME"), ".config"))
	return invokeGio(ctx, env, request, desktop)
}

func invokeGio(ctx context.Context, env []string, request *change, desktop string) (snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	result, err := runSettingsHelper(ctx, deepinChecks+"\n"+gnomeHelper, desktop, env, request, "could not apply the GSettings proxy transaction")
	if err == nil && request == nil && (len(result) < 12 || len(result) > 15) {
		return nil, errUnavailable
	}
	return result, err
}
