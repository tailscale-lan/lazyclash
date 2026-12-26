// Package tui presents shared application use cases in a terminal.
package tui

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"strings"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/terminal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/about"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/panels/providers"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type parentCanceledMsg struct{}

// Bubble Tea receives a Model value at each update boundary. Internal helpers
// use pointer receivers to avoid copying all the page and input states again.
type Model struct {
	locale                i18n.Localizer
	languageOverride      string
	savedLanguage         string
	startPage             string
	initialPreferencesErr error
	editorPreference      string
	theme                 string
	iconStyle             string
	iconOverride          string
	iconPreviewFocus      string
	terminalLight         bool
	ctx                   context.Context
	backend               Backend
	websites              websiteStore
	snapshot              app.Snapshot
	snapshotReady         bool
	snapshotReadError     error
	inlineVersionCtx      context.Context
	inlineVersionCancel   context.CancelFunc
	snapshotStale         bool // A mutation finished without a new full observation.
	busy, quitting        bool
	ctrlQuit              ctrlCState
	id                    uint64
	cancel                context.CancelFunc
	opCtx                 context.Context
	job, message, failure string
	notification          notificationState
	messageTransient      bool
	messageInformational  bool
	page, focus, hover    string
	pagePointer           widget.PointerFocus
	dialogPointer         widget.PointerFocus
	// dialogBounds is the screen area of the dialogs drawn in this frame.
	// The notification layer is placed beside or above it.
	dialogBounds     layout.Region
	tooltip          tooltipState
	scroll, total    int
	arrival          installArrival
	blurred          bool
	about            *about.Model
	sidebarOpen      bool
	sidebar          sidebarState
	keyHints         keyHintsState
	pageViews        map[string]pageViewState
	form, name       string
	inputFocus       string // The dialog owns focus while its page keeps the opener.
	overview         overview.Model
	websiteMenu      prefs.Website
	websiteEditor    websiteEditorState
	websiteList      *websiteListState
	lingerFocus      string
	terminalPrompt   terminalPrompt
	exitResult       ExitResult
	tunFocus         string
	tunConfirm       tunConfirmation
	settings         settings.Model
	numberSave       *pendingNumberSave
	clientSetting    clientPreferenceDraft
	clientUpdate     clientUpdateState
	profilesUI       profiles.Model
	profileDialogs   profileDialogs
	proxies          proxies.Model
	menu             widget.Menu
	routeMembers     *routeMemberMenu
	input            textinput.Model
	paths            profiles.Completion
	spinner          spinner.Model
	probeSpinner     spinner.Model
	width, height    int
	targets          []layout.Region
	screen           string
	colorProfile     colorprofile.Profile
	noColor          bool
	switchGlyphs     switchGlyphs
	switchGraphics   switchGraphics
	switchMotion     switchMotion
	statusGeneration uint64
	statusCancel     context.CancelFunc
	wizard           core.Model
	downloads        downloads.Model
	mirrorGuideFocus string
	completedInstall *core.Model
	runtime          runtimeState
	connections      connections.Model
	rules            rules.Model
	ruleOrigin       *ruleOrigin
	providersOpen    bool
	providers        providers.Model
	providerBatch    providerBatch
	logs             logs.Model
	network          network.Model
}

func New(ctx context.Context, backend Backend, websites websiteStore, languages ...string) Model {
	if ctx == nil {
		ctx = context.Background()
	}
	input := textinput.New()
	input.CharLimit = 8192
	widget.StyleInput(&input, theme.InputBackground, false)
	spin := spinner.New()
	spin.Spinner = spinner.Dot
	opCtx, cancel := context.WithCancel(ctx)
	m := Model{ctx: ctx, backend: backend, websites: websites, busy: true, id: 1, cancel: cancel, opCtx: opCtx, job: "refresh", input: input, spinner: spin, width: 80, height: 24, wizard: core.New(), downloads: downloads.New(), proxies: proxies.New()}
	m.probeSpinner = spinner.New(spinner.WithSpinner(spinner.MiniDot))
	if len(languages) > 0 {
		m.languageOverride = languages[0]
	}
	// Read the small, atomically published preference file before rendering.
	// The first frame can show the selected page while the service snapshot loads.
	saved, err := backend.ReadPreferences(ctx)
	if err != nil {
		m.initialPreferencesErr = err
		saved = prefs.Values{}
	}
	m.snapshot.ClientSettings = saved.Client
	m.overview.SetSites(saved.Sites())
	m.startPage = cmp.Or(saved.StartPage, prefs.StartPageOverview)
	m.page = m.startPage
	if m.page == prefs.StartPageOverview {
		m.focus = "core.install"
	}
	m.savedLanguage, _ = i18n.Normalize(saved.Language)
	m.savedLanguage = cmp.Or(m.savedLanguage, i18n.Auto)
	m.locale = i18n.New(i18n.Resolve(m.languageOverride, m.savedLanguage, os.Getenv))
	m.theme = cmp.Or(saved.Theme, prefs.ThemeDark)
	m.iconStyle = cmp.Or(saved.IconStyle, prefs.IconsBasic)
	if override := os.Getenv("LAZYCLASH_ICONS"); prefs.ValidIconStyle(override) {
		m.iconOverride = override
	}
	m.editorPreference = saved.Editor
	m.keyHints.hidden = saved.HideKeyHints
	m.downloads.Saved = saved.Network.Normalized()
	m.downloads.FirstInstallMirror = saved.FirstInstallMirror
	m.downloads.Draft = m.downloads.Saved
	m.profilesUI = profiles.New(m.locale)
	m.message = m.tr("model.loading")
	m.connections = connections.New(m.locale)
	m.rules = rules.New(m.locale)
	m.providers = providers.New()
	m.logs = logs.New(m.locale)
	env := theme.ColorEnvironment(os.Environ())
	m.colorProfile = theme.Profile(env, colorprofile.Env(env))
	m.noColor = env.Getenv("NO_COLOR") != ""
	if m.page == "overview" && !m.noColor && err == nil && !saved.HasRun {
		m.arrival = installArrival{phase: arrivalPending}
	}
	m.prepareNotification("refresh", "")
	m.syncNotification()
	m.layout()
	return m
}

type ExitResult struct {
	// ActivationToPaste is the command sent to the terminal on Copy and quit.
	// The terminal may ignore the clipboard request.
	ActivationToPaste string
}

func Run(ctx context.Context, backend Backend, websites websiteStore, languages ...string) error {
	_, err := RunWithResult(ctx, backend, websites, languages...)
	return err
}

func RunWithResult(ctx context.Context, backend Backend, websites websiteStore, languages ...string) (ExitResult, error) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	last, err := terminal.NewProgram(New(runCtx, backend, websites, languages...), os.Stdout,
		tea.WithEnvironment(theme.ColorEnvironment(os.Environ())), tea.WithFilter(filterImageSize),
		tea.WithFPS(switchImageFPS), tea.WithoutSignalHandler()).Run()
	cancel()
	if m, ok := last.(Model); ok {
		m.proxies.WaitForTests()
		if m.profileDialogs.editor.tempDir != "" {
			fmt.Fprintln(os.Stderr, m.tr("profile_editor.recovery_file", layout.Clean(m.profileDialogs.editor.path)))
		}
		return m.exitResult, err
	}
	return ExitResult{}, err
}

func (m Model) Init() tea.Cmd {
	ctx := m.ctx
	var background tea.Cmd
	if m.theme == prefs.ThemeAuto {
		background = tea.RequestBackgroundColor
	}
	return tea.Batch(m.snapshotCmd(m.id, m.opCtx, true), background, m.spinner.Tick, func() tea.Msg { <-ctx.Done(); return parentCanceledMsg{} })
}

// Bubble Tea 2.1.2 probes named terminals and Windows Terminal over SSH, but
// skips generic TERM values such as xterm-256color. Query the remote PTY once
// at startup so Bubble Tea can enable synchronized output on a positive reply.
func querySSHSynchronizedOutput(env tea.EnvMsg) tea.Cmd {
	if env.Getenv("SSH_TTY") == "" {
		return nil
	}
	termType := env.Getenv("TERM")
	if termType == "" || termType == "dumb" {
		return nil
	}
	if _, ok := env.LookupEnv("WT_SESSION"); ok {
		return nil
	}
	for _, name := range []string{"ghostty", "wezterm", "alacritty", "kitty", "rio"} {
		if strings.Contains(termType, name) {
			return nil
		}
	}
	return tea.Raw(ansi.RequestModeSynchronizedOutput)
}

func (m *Model) probeSpinnerVisible() bool {
	return m.page == "proxies" && !m.quitting && m.proxies.TestsRunning() || m.page == "overview" && !m.quitting &&
		m.snapshotReady && !m.snapshotStale && overview.ProxyAvailable(m.snapshot) && m.overview.ProbesPending()
}
