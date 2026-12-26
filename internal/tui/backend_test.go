package tui

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/proxy"
)

type fakeBackend struct {
	getDocument  func(context.Context, string, app.ProfileDocumentKind) (app.ProfileDocument, error)
	saveDocument func(context.Context, app.ProfileDocument, []byte) error
	updateGeo    func(context.Context) error
	prepareGeo   func(context.Context, download.Config, func(download.Progress)) (app.GeoPreparation, error)

	deleteAndSwitch     func(context.Context, string, string) error
	checkUpdate         func(context.Context, mihomo.Channel, download.Config) (app.CoreUpdateCheck, error)
	upgradeCore         func(context.Context, app.CoreUpdateCheck, download.Config, func(download.Progress)) (app.CoreUpgradeResult, error)
	snapshot            app.Snapshot
	snapshotErr         error
	lookupIPInfo        func(context.Context) (netprobe.IPInfo, error)
	addWebsite          func(context.Context, prefs.Website) ([]prefs.Website, error)
	updateWebsite       func(context.Context, prefs.Website, prefs.Website) ([]prefs.Website, error)
	relocateWebsite     func(context.Context, prefs.Website, prefs.Website, bool) ([]prefs.Website, error)
	removeWebsite       func(context.Context, prefs.Website) ([]prefs.Website, error)
	testWebsite         func(context.Context, prefs.Website) (netprobe.WebsiteResult, error)
	prefs               prefs.Values
	prefsErr            error
	saveLanguage        func(context.Context, string) error
	saveStartPage       func(context.Context, string) error
	saveTheme           func(context.Context, string) error
	saveIconStyle       func(context.Context, string) error
	resolve             func(context.Context, string, download.Config) (release.Info, error)
	testFile            func(context.Context, release.Info, download.Config) error
	prepare             func(context.Context, release.Info, string, bool) (app.InstallPlan, error)
	install             func(context.Context, app.InstallPlan, download.Config, func(download.Progress)) (app.InstallResult, error)
	save                func(context.Context, download.Config) error
	add                 func(context.Context, string, string) error
	createProfile       func(context.Context, app.ProfileDraft) error
	saveProfile         func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error)
	completeImport      func(context.Context, app.ProfileSaveResult) error
	validateSaved       func(context.Context, string) error
	getProfileSettings  func(context.Context, string) (app.ProfileSettings, error)
	saveProfileSettings func(context.Context, app.ProfileSettings) error
	refresh             func(context.Context, string) error
	refreshProfile      func(context.Context, string) (app.ProfileRefreshResult, error)
	refreshAllProfiles  func(context.Context) (app.ProfileRefreshSummary, error)
	deleteProfile       func(context.Context, string) error
	control             func(context.Context, string) error
	startWithPort       func(context.Context, *app.StartPortConflict, int) error
	autostart           func(context.Context, bool) error
	setCoreSetting      func(context.Context, string, string) error
	mode                func(context.Context, string) error
	reapplyMode         func(context.Context) error
	tun                 func(context.Context, bool) error
	runtime             func(context.Context) (app.RuntimeSnapshot, error)
	streamRuntime       func(context.Context, func(app.RuntimeEvent)) error
	rules               func(context.Context) (app.RuleSnapshot, error)
	streamLogs          func(context.Context, func(controller.LogEntry)) error
	closeConnection     func(context.Context, string, time.Time) error
	closeAllConnections func(context.Context) error
	getSettings         func(context.Context) (app.RuntimeSettings, error)
	getControlAddress   func(context.Context, app.RuntimeSettings, bool) (string, error)
	getControlSecret    func(context.Context, app.RuntimeSettings) (string, error)
	bindAddresses       []app.BindAddressOption
	getProxyAuth        func(context.Context) (app.ProxyAuthSettings, error)
	getTerminalAddress  func(context.Context, app.ProxyAuthSettings, string, int) (string, error)
	getProxyAddress     func(context.Context, app.ProxyAuthSettings, string) (string, error)
	getAuthEditor       func(context.Context, app.RuntimeSettings, string) (app.ProxyAuthSettings, map[string]string, error)
	prepareProxyAuth    func(context.Context, app.ProxyAuthSettings, []app.ProxyAuthUser, string) (app.RuntimeSettingsPlan, error)
	prepareSettings     func(context.Context, app.RuntimeSettings) (app.RuntimeSettingsPlan, error)
	applySettings       func(context.Context, app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error)
}

func (f *fakeBackend) BindAddressOptions(context.Context) []app.BindAddressOption {
	return f.bindAddresses
}

func (f *fakeBackend) UpdateActiveGeo(ctx context.Context) error {
	if f.updateGeo != nil {
		return f.updateGeo(ctx)
	}
	return ctx.Err()
}

func (f *fakeBackend) PrepareDefaultGeo(ctx context.Context, cfg download.Config, p func(download.Progress)) (app.GeoPreparation, error) {
	if f.prepareGeo != nil {
		return f.prepareGeo(ctx, cfg, p)
	}
	return app.GeoPreparation{}, ctx.Err()
}

func (f *fakeBackend) GetRuntimeSettings(ctx context.Context) (app.RuntimeSettings, error) {
	if f.getSettings != nil {
		return f.getSettings(ctx)
	}
	return app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}, ctx.Err()
}
func (f *fakeBackend) GetControllerAddress(ctx context.Context, saved app.RuntimeSettings, https bool) (string, error) {
	if f.getControlAddress == nil {
		return "", errors.New("unexpected controller address read")
	}
	return f.getControlAddress(ctx, saved, https)
}
func (f *fakeBackend) GetControllerSecret(ctx context.Context, saved app.RuntimeSettings, _ string) (string, error) {
	if f.getControlSecret == nil {
		return "example-api-key", ctx.Err()
	}
	return f.getControlSecret(ctx, saved)
}
func (f *fakeBackend) GetProxyAuth(ctx context.Context) (app.ProxyAuthSettings, error) {
	if f.getProxyAuth != nil {
		return f.getProxyAuth(ctx)
	}
	return app.ProxyAuthSettings{}, ctx.Err()
}
func (f *fakeBackend) GetProxyAuthEditor(ctx context.Context, saved app.RuntimeSettings, generation string) (app.ProxyAuthSettings, map[string]string, error) {
	if f.getAuthEditor != nil {
		return f.getAuthEditor(ctx, saved, generation)
	}
	users, err := f.GetProxyAuth(ctx)
	passwords := make(map[string]string)
	for _, name := range users.Usernames {
		passwords[name] = "fixture-password"
	}
	return users, passwords, err
}
func (f *fakeBackend) GetTerminalProxyAddress(ctx context.Context, original app.ProxyAuthSettings, username string, port int) (string, error) {
	if f.getTerminalAddress != nil {
		return f.getTerminalAddress(ctx, original, username, port)
	}
	return "", ctx.Err()
}
func (f *fakeBackend) GetProxyAddress(ctx context.Context, original app.ProxyAuthSettings, username string) (string, error) {
	if f.getProxyAddress != nil {
		return f.getProxyAddress(ctx, original, username)
	}
	return "", errors.New("missing proxy address fixture")
}
func (f *fakeBackend) PrepareProxyAuthRules(ctx context.Context, original app.ProxyAuthSettings, users []app.ProxyAuthUser, prefixes string) (app.RuntimeSettingsPlan, error) {
	if f.prepareProxyAuth != nil {
		return f.prepareProxyAuth(ctx, original, users, prefixes)
	}
	current := f.snapshot.RuntimeSettings
	next := current
	next.ProxyUserCount = len(users)
	next.SkipAuthPrefixes = prefixes
	return app.RuntimeSettingsPlan{Current: current, Proposed: next, Changed: true, Active: f.snapshot.Service.Active}, ctx.Err()
}
func (f *fakeBackend) PrepareRuntimeSettingsEdit(ctx context.Context, current, settings app.RuntimeSettings) (app.RuntimeSettingsPlan, error) {
	if f.prepareSettings != nil {
		return f.prepareSettings(ctx, settings)
	}
	host, _, _ := net.SplitHostPort(settings.HTTPControllerAddress())
	active := f.snapshot.Service.Active
	restart := active && (current.HTTPControllerAddress() != settings.HTTPControllerAddress() || settings.NewSecret != "")
	return app.RuntimeSettingsPlan{Current: current, Proposed: settings, ControllerHost: host, Active: active, Changed: current != settings, RestartRequired: restart, AppliedProfile: f.snapshot.Applied}, ctx.Err()
}
func (f *fakeBackend) SaveBypassRules(_ context.Context, original, custom proxy.BypassRules) error {
	if f.snapshot.BypassRules != original {
		return errors.New("changed bypass list")
	}
	f.snapshot.BypassRules = custom
	f.snapshot.TerminalBypass.Custom = custom.For(proxy.TerminalBypass)
	f.snapshot.SystemProxy.Bypass.Custom = custom.For(proxy.SystemBypass)
	return nil
}

func (f *fakeBackend) ApplyTerminalSettings(ctx context.Context, plan app.RuntimeSettingsPlan, original, next app.TerminalPreferences) (app.RuntimeSettingsResult, error) {
	result, err := f.ApplyRuntimeSettings(ctx, plan)
	if err == nil {
		if original.DefaultEnabled != next.DefaultEnabled {
			f.snapshot.TerminalDefault = next.DefaultEnabled
		}
		result.Changed = result.Changed || original != next
	}
	return result, err
}

func (f *fakeBackend) ApplyRuntimeSettings(ctx context.Context, plan app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
	if f.applySettings != nil {
		return f.applySettings(ctx, plan)
	}
	return app.RuntimeSettingsResult{Settings: plan.Proposed, Controller: plan.Proposed.HTTPControllerAddress(), Changed: plan.Changed, Restarted: plan.RestartRequired, HotApplied: plan.Active && plan.Changed && !plan.RestartRequired}, ctx.Err()
}

func (f *fakeBackend) StreamLogs(ctx context.Context, emit func(controller.LogEntry)) error {
	if f.streamLogs != nil {
		return f.streamLogs(ctx, emit)
	}
	<-ctx.Done()
	return ctx.Err()
}

func (f *fakeBackend) Snapshot(context.Context) (app.Snapshot, error) {
	return f.snapshot, f.snapshotErr
}
func (f *fakeBackend) LookupIPInfo(ctx context.Context) (netprobe.IPInfo, error) {
	if f.lookupIPInfo != nil {
		return f.lookupIPInfo(ctx)
	}
	return netprobe.IPInfo{}, errors.New("missing IP info fixture")
}
func (f *fakeBackend) Add(ctx context.Context, site prefs.Website) ([]prefs.Website, error) {
	if f.addWebsite != nil {
		return f.addWebsite(ctx, site)
	}
	return nil, errors.New("missing add website fixture")
}
func (f *fakeBackend) Remove(ctx context.Context, site prefs.Website) ([]prefs.Website, error) {
	if f.removeWebsite != nil {
		return f.removeWebsite(ctx, site)
	}
	return nil, errors.New("missing remove website fixture")
}
func (f *fakeBackend) Update(ctx context.Context, original, replacement prefs.Website) ([]prefs.Website, error) {
	if f.updateWebsite != nil {
		return f.updateWebsite(ctx, original, replacement)
	}
	return nil, errors.New("missing update website fixture")
}
func (f *fakeBackend) Relocate(ctx context.Context, site, neighbor prefs.Website, after bool) ([]prefs.Website, error) {
	if f.relocateWebsite != nil {
		return f.relocateWebsite(ctx, site, neighbor, after)
	}
	return nil, errors.New("missing relocate website fixture")
}
func (f *fakeBackend) RelocateProfile(context.Context, string, string, bool) error {
	return errors.New("missing relocate profile fixture")
}
func (f *fakeBackend) TestWebsite(ctx context.Context, site prefs.Website) (netprobe.WebsiteResult, error) {
	if f.testWebsite != nil {
		return f.testWebsite(ctx, site)
	}
	return netprobe.WebsiteResult{}, errors.New("missing website test fixture")
}
func (f *fakeBackend) ReadPreferences(context.Context) (prefs.Values, error) {
	return f.prefs, f.prefsErr
}
func (f *fakeBackend) SetGuideDismissed(context.Context, bool) error { return nil }
func (f *fakeBackend) SaveKeyHintsPreference(_ context.Context, hidden bool) error {
	f.prefs.HideKeyHints = hidden
	return nil
}
func (f *fakeBackend) SaveClientSettings(ctx context.Context, edits ...prefs.ClientEdit) (prefs.ClientSettings, error) {
	if err := ctx.Err(); err != nil {
		return prefs.ClientSettings{}, err
	}
	next, _, err := f.snapshot.ClientSettings.Apply(edits...)
	if err == nil {
		f.snapshot.ClientSettings = next
	}
	return next, err
}

func (f *fakeBackend) SaveEditorPreference(_ context.Context, value string) error {
	f.prefs.Editor = value
	return nil
}
func (f *fakeBackend) SaveLanguagePreference(ctx context.Context, language string) error {
	if f.saveLanguage != nil {
		return f.saveLanguage(ctx, language)
	}
	f.prefs.Language = language
	return ctx.Err()
}
func (f *fakeBackend) SaveThemePreference(ctx context.Context, theme string) error {
	if f.saveTheme != nil {
		return f.saveTheme(ctx, theme)
	}
	f.prefs.Theme = theme
	return ctx.Err()
}
func (f *fakeBackend) SaveIconStylePreference(ctx context.Context, style string) error {
	if f.saveIconStyle != nil {
		return f.saveIconStyle(ctx, style)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	f.prefs.IconStyle = style
	return nil
}
func (f *fakeBackend) SaveStartPagePreference(ctx context.Context, page string) error {
	if f.saveStartPage != nil {
		return f.saveStartPage(ctx, page)
	}
	f.prefs.StartPage = page
	return ctx.Err()
}
func (f *fakeBackend) SaveNetworkPreferences(ctx context.Context, cfg download.Config) error {
	if f.save != nil {
		return f.save(ctx, cfg)
	}
	return nil
}
func (f *fakeBackend) SetAutostart(ctx context.Context, enabled bool) error {
	if f.autostart != nil {
		return f.autostart(ctx, enabled)
	}
	return ctx.Err()
}
func (f *fakeBackend) SetCoreSetting(ctx context.Context, key, value string) error {
	if f.setCoreSetting != nil {
		return f.setCoreSetting(ctx, key, value)
	}
	return ctx.Err()
}
func (f *fakeBackend) SetMode(ctx context.Context, mode string) error {
	if f.mode != nil {
		return f.mode(ctx, mode)
	}
	return ctx.Err()
}
func (f *fakeBackend) ReapplySavedMode(ctx context.Context) error {
	if f.reapplyMode != nil {
		return f.reapplyMode(ctx)
	}
	return ctx.Err()
}
func (f *fakeBackend) SetObservedTUN(ctx context.Context, enabled bool, _ app.TUNReview) error {
	if f.tun != nil {
		return f.tun(ctx, enabled)
	}
	return ctx.Err()
}
func (f *fakeBackend) ResolveRelease(ctx context.Context, selection string, cfg download.Config) (release.Info, error) {
	if f.resolve != nil {
		return f.resolve(ctx, selection, cfg)
	}
	return testRelease(), nil
}
func (f *fakeBackend) TestReleaseFile(ctx context.Context, r release.Info, cfg download.Config) error {
	if f.testFile != nil {
		return f.testFile(ctx, r, cfg)
	}
	return nil
}
func (f *fakeBackend) PrepareInstall(ctx context.Context, r release.Info, local string, reinstall bool) (app.InstallPlan, error) {
	if f.prepare != nil {
		return f.prepare(ctx, r, local, reinstall)
	}
	return app.InstallPlan{Release: r, Local: local, ActualPath: "/tmp/lazyclash/installation/mihomo", Operation: "install", DiskKnown: true, FreeBytes: 1 << 30}, nil
}
func (f *fakeBackend) InstallCore(ctx context.Context, p app.InstallPlan, cfg download.Config, progress func(download.Progress)) (app.InstallResult, error) {
	if f.install != nil {
		return f.install(ctx, p, cfg, progress)
	}
	return app.InstallResult{InstalledVersion: p.Release.Version, ActualPath: p.ActualPath, Operation: p.Operation}, nil
}
func (f *fakeBackend) SaveProfile(ctx context.Context, draft app.ProfileDraft) (app.ProfileSaveResult, error) {
	if f.saveProfile != nil {
		return f.saveProfile(ctx, draft)
	}
	name := draft.Name
	if name == "" {
		name = "Imported profile"
	}
	err := ctx.Err()
	switch {
	case f.createProfile != nil:
		err = f.createProfile(ctx, draft)
	case f.add != nil:
		err = f.add(ctx, draft.Name, draft.Address)
	}
	if err != nil {
		return app.ProfileSaveResult{}, err
	}
	return app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "new-profile", Name: name}}, nil
}

func (f *fakeBackend) CompleteProfileImport(ctx context.Context, saved app.ProfileSaveResult) error {
	if f.completeImport != nil {
		return f.completeImport(ctx, saved)
	}
	return ctx.Err()
}

func (f *fakeBackend) ValidateSavedProfile(ctx context.Context, id string) error {
	if f.validateSaved != nil {
		return f.validateSaved(ctx, id)
	}
	return ctx.Err()
}

func (f *fakeBackend) GetProfileDocument(ctx context.Context, id string, k app.ProfileDocumentKind) (app.ProfileDocument, error) {
	if f.getDocument != nil {
		return f.getDocument(ctx, id, k)
	}
	return app.ProfileDocument{ID: id, Kind: k}, ctx.Err()
}
func (f *fakeBackend) ReadRuntimeConfig(ctx context.Context) ([]byte, error) {
	return []byte("mode: rule\n" + strings.Repeat("  - MATCH,DIRECT\n", 40) + "ipv6: true\n"), ctx.Err()
}
func (f *fakeBackend) SaveProfileDocument(ctx context.Context, d app.ProfileDocument, b []byte) error {
	if f.saveDocument != nil {
		return f.saveDocument(ctx, d, b)
	}
	return ctx.Err()
}

func (f *fakeBackend) WriteProfileDocument(ctx context.Context, d app.ProfileDocument, b []byte) error {
	return f.SaveProfileDocument(ctx, d, b)
}

func (f *fakeBackend) GetProfileSettings(ctx context.Context, id string) (app.ProfileSettings, error) {
	if f.getProfileSettings != nil {
		return f.getProfileSettings(ctx, id)
	}
	for _, entry := range f.snapshot.ProfileDetails {
		if entry.ID == id {
			return app.ProfileSettings{ID: id, Name: entry.Name, Description: entry.Description}, nil
		}
	}
	return app.ProfileSettings{}, errors.New("profile does not exist")
}
func (f *fakeBackend) SaveProfileSettings(ctx context.Context, s app.ProfileSettings) error {
	if f.saveProfileSettings != nil {
		return f.saveProfileSettings(ctx, s)
	}
	return ctx.Err()
}
func (f *fakeBackend) RefreshProfile(ctx context.Context, name string) (app.ProfileRefreshResult, error) {
	if f.refreshProfile != nil {
		return f.refreshProfile(ctx, name)
	}
	if f.refresh != nil {
		return app.ProfileRefreshResult{}, f.refresh(ctx, name)
	}
	return app.ProfileRefreshResult{}, ctx.Err()
}
func (f *fakeBackend) RefreshAllProfiles(ctx context.Context) (app.ProfileRefreshSummary, error) {
	if f.refreshAllProfiles != nil {
		return f.refreshAllProfiles(ctx)
	}
	return app.ProfileRefreshSummary{}, ctx.Err()
}

func (f *fakeBackend) DeleteProfileWithReplacement(ctx context.Context, name, replacement string) error {
	if f.deleteAndSwitch != nil {
		return f.deleteAndSwitch(ctx, name, replacement)
	}
	if f.deleteProfile != nil {
		return f.deleteProfile(ctx, name)
	}
	return ctx.Err()
}
func (f *fakeBackend) Apply(context.Context, string) error { return nil }
func (f *fakeBackend) Control(ctx context.Context, action string) error {
	if f.control != nil {
		return f.control(ctx, action)
	}
	return nil
}
func (f *fakeBackend) SelectObserved(context.Context, app.ProxySelection) error {
	return nil
}

// Fixture backends generate source events through the same public session seam
// as production. Polling here is only a test data generator, never TUI behavior.
func (f *fakeBackend) StreamRuntime(ctx context.Context, emit func(app.RuntimeEvent)) error {
	if f.streamRuntime != nil {
		return f.streamRuntime(ctx, emit)
	}
	return streamRuntimeFixture(ctx, f, emit)
}

func (f *fakeBackend) Runtime(ctx context.Context) (app.RuntimeSnapshot, error) {
	if f.runtime != nil {
		return f.runtime(ctx)
	}
	return app.RuntimeSnapshot{State: "stopped"}, ctx.Err()
}
func (f *fakeBackend) Rules(ctx context.Context) (app.RuleSnapshot, error) {
	if f.rules != nil {
		return f.rules(ctx)
	}
	return app.RuleSnapshot{State: "stopped"}, ctx.Err()
}
func (f *fakeBackend) CloseObservedConnection(ctx context.Context, id string, start time.Time, _ app.ConfigSource) error {
	if f.closeConnection != nil {
		return f.closeConnection(ctx, id, start)
	}
	return ctx.Err()
}

func (f *fakeBackend) CloseAllConnections(ctx context.Context, _ app.ConfigSource) error {
	if f.closeAllConnections != nil {
		return f.closeAllConnections(ctx)
	}
	return ctx.Err()
}

func (f *fakeBackend) CheckUpdate(ctx context.Context, channel mihomo.Channel, cfg download.Config) (app.CoreUpdateCheck, error) {
	if f.checkUpdate != nil {
		return f.checkUpdate(ctx, channel, cfg)
	}
	check := app.CoreUpdateCheck{LatestVersion: "v1.19.33", Channel: mihomo.ChannelStable, Status: mihomo.UpdateNotInstalled, CheckedAt: time.Now()}
	if f.snapshot.Installed {
		check.InstalledVersion, check.Status = f.snapshot.Version, mihomo.UpdateAvailable
	}
	return check, ctx.Err()
}
func (f *fakeBackend) UpgradeCore(ctx context.Context, check app.CoreUpdateCheck, cfg download.Config, progress func(download.Progress)) (app.CoreUpgradeResult, error) {
	if f.upgradeCore != nil {
		return f.upgradeCore(ctx, check, cfg, progress)
	}
	return app.CoreUpgradeResult{InstalledVersion: check.LatestVersion, PreviousVersion: check.InstalledVersion}, ctx.Err()
}
