package tui

import (
	"context"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
)

// Backend provides the use cases consumed by the terminal program.
type Backend interface {
	downloads.Backend
	Snapshot(context.Context) (app.Snapshot, error)
	LookupIPInfo(context.Context) (netprobe.IPInfo, error)
	TestWebsite(context.Context, prefs.Website) (netprobe.WebsiteResult, error)
	ReadPreferences(context.Context) (prefs.Values, error)
	SetGuideDismissed(context.Context, bool) error
	SaveNetworkPreferences(context.Context, download.Config) error
	SaveBypassRules(context.Context, proxy.BypassRules, proxy.BypassRules) error
	SaveLanguagePreference(context.Context, string) error
	SaveStartPagePreference(context.Context, string) error
	SaveThemePreference(context.Context, string) error
	SaveIconStylePreference(context.Context, string) error
	SaveEditorPreference(context.Context, string) error
	SaveClientSettings(context.Context, ...prefs.ClientEdit) (prefs.ClientSettings, error)
	SaveKeyHintsPreference(context.Context, bool) error
	SetAutostart(context.Context, bool) error
	RemoveInstalledCore(context.Context, app.RuntimeSettings) error
	SetCoreSetting(context.Context, string, string) error
	SaveCoreSettings(context.Context, app.CoreSettingsEdit, *app.CoreRestartConfirmation) (*app.CoreRestartConfirmation, error)
	UpdateActiveGeo(context.Context) error
	PrepareDefaultGeo(context.Context, download.Config, func(download.Progress)) (app.GeoPreparation, error)
	SetMode(context.Context, string) error
	ReapplySavedMode(context.Context) error
	SetObservedTUN(context.Context, bool, app.TUNReview) error
	UpgradeCore(context.Context, app.CoreUpdateCheck, download.Config, func(download.Progress)) (app.CoreUpgradeResult, error)
	PrepareInstall(context.Context, release.Info, string, bool) (app.InstallPlan, error)
	InstallCore(context.Context, app.InstallPlan, download.Config, func(download.Progress)) (app.InstallResult, error)
	SaveProfile(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error)
	CompleteProfileImport(context.Context, app.ProfileSaveResult) error
	ValidateSavedProfile(context.Context, string) error
	GetProfileDocument(context.Context, string, app.ProfileDocumentKind) (app.ProfileDocument, error)
	ReadRuntimeConfig(context.Context) ([]byte, error)
	SaveProfileDocument(context.Context, app.ProfileDocument, []byte) error
	WriteProfileDocument(context.Context, app.ProfileDocument, []byte) error
	GetProfileSettings(context.Context, string) (app.ProfileSettings, error)
	SaveProfileSettings(context.Context, app.ProfileSettings) error
	RelocateProfile(context.Context, string, string, bool) error
	RefreshProfile(context.Context, string) (app.ProfileRefreshResult, error)
	RefreshAllProfiles(context.Context) (app.ProfileRefreshSummary, error)
	DeleteProfileWithReplacement(context.Context, string, string) error
	Apply(context.Context, string) error
	Control(context.Context, string) error
	StartWithPort(context.Context, *app.StartPortConflict, int) error
	SelectObserved(context.Context, app.ProxySelection) error
	StreamRuntime(context.Context, func(app.RuntimeEvent)) error
	CloseObservedConnection(context.Context, string, time.Time, app.ConfigSource) error
	CloseAllConnections(context.Context, app.ConfigSource) error
	Rules(context.Context) (app.RuleSnapshot, error)
	GetRuntimeSettings(context.Context) (app.RuntimeSettings, error)
	GetControllerAddress(context.Context, app.RuntimeSettings, bool) (string, error)
	GetControllerSecret(context.Context, app.RuntimeSettings, string) (string, error)
	BindAddressOptions(context.Context) []app.BindAddressOption
	GetProxyAuth(context.Context) (app.ProxyAuthSettings, error)
	GetProxyAuthEditor(context.Context, app.RuntimeSettings, string) (app.ProxyAuthSettings, map[string]string, error)
	PrepareProxyAuthRules(context.Context, app.ProxyAuthSettings, []app.ProxyAuthUser, string) (app.RuntimeSettingsPlan, error)
	GetProxyAddress(context.Context, app.ProxyAuthSettings, string) (string, error)
	GetTerminalProxyAddress(context.Context, app.ProxyAuthSettings, string, int) (string, error)
	PrepareRuntimeSettingsEdit(context.Context, app.RuntimeSettings, app.RuntimeSettings) (app.RuntimeSettingsPlan, error)
	ApplyTerminalSettings(context.Context, app.RuntimeSettingsPlan, app.TerminalPreferences, app.TerminalPreferences) (app.RuntimeSettingsResult, error)
	ApplyRuntimeSettings(context.Context, app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error)
}

// websiteStore edits the instance preferences used by the Overview target list.
type websiteStore interface {
	Add(context.Context, prefs.Website) ([]prefs.Website, error)
	Update(context.Context, prefs.Website, prefs.Website) ([]prefs.Website, error)
	Relocate(context.Context, prefs.Website, prefs.Website, bool) ([]prefs.Website, error)
	Remove(context.Context, prefs.Website) ([]prefs.Website, error)
}
