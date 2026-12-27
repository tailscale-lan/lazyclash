package app

import (
	"context"
	"errors"
	"runtime"
	"sort"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/service/tun"
	"github.com/nelvko/lazyclash/internal/store"
)

type Snapshot struct {
	TUN       bool
	TUNActual *bool // Listener and routing observed together. Nil when unknown.
	TUNError  string

	TUNDiagnostic       error `json:"-"`
	Installed           bool
	Version             string
	RunningVersion      string
	ConfigReady         bool
	HasRun              bool
	GuideDismissed      bool
	UnvalidatedProfiles []string
	ServiceObservedAt   time.Time `json:"-"`
	ServiceName         string    `json:"-"`
	Service             service.Status
	ServiceError        string
	ServiceDiagnostic   error `json:"-"`
	Controller          string
	ControlSocket       string
	MixedPort           int
	RuntimeSettings     RuntimeSettings
	CoreSettings        mihomo.GeneralSettings
	DNSOverride         mihomo.DNSOverride `json:"-"` // Resolver URLs may include private paths or credentials.
	GeoRestartPending   bool
	BypassRules         proxy.BypassRules `json:"-"`
	TerminalBypass      BypassPreview     `json:"-"`
	TerminalDefault     bool
	TerminalPort        int               // Positive only when observed on the owned, running core.
	TerminalPortIssue   TerminalPortIssue `json:"-"`
	TerminalProxy       shellproxy.Status
	SystemProxy         SystemProxyStatus
	ProfilePending      bool
	ProfileEditNotices  int `json:",omitempty"`
	Generation          string
	Applied             string
	AppliedRecipeHash   string `json:"-"`
	AppliedName         string
	Profiles            []string
	ProfileDetails      []ProfileInfo
	Groups              []controller.Group
	Proxies             map[string]controller.Proxy
	ProxyMembers        controller.ProxyMembers `json:"-"`
	Source              ConfigSource            `json:"-"` // Pinned before controller reads. Service may be refreshed separately.
	ClientSettings      prefs.ClientSettings    `json:"-"`
	proxyRevisions      map[proxyScope]proxyRevision
	proxyDelayPartial   bool
	APIError            string
	APIDiagnostic       error `json:"-"`
	Desired             DesiredState
	Operation           OperationState
	Drift               string
	Mode                ModeStatus
	Capabilities        Capabilities

	TerminalAuthRequired      bool
	ReleaseDownloadDiagnostic error `json:"-"`
	ProxyMembersDiagnostic    error `json:"-"`
}

// Snapshot only holds the instance lock for local checks and publication.
// Reinspect after all controller reads, including failures. A change of
// source gets one fresh read. A stopped service needs no further HTTP.
func (a *App) Snapshot(ctx context.Context) (Snapshot, error) {
	var out Snapshot
	var read *snapshotObservation
	var terminalPublicationError error
	for attempts := 0; ; attempts++ {
		var query *snapshotObservation
		var client controller.Client
		phase := snapshotInstance
		err := a.locked(ctx, func() error {
			phase = snapshotService
			out = Snapshot{}
			m, err := a.inspectSnapshotLocked(ctx, &out)
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			phase = snapshotLocal
			if out.Installed && out.ServiceError == "" && out.Service.Active {
				out.Source = processIdentity(m.ID, out.Service).config(out.Generation)
				revision, err := a.controllerRevisionLocked()
				if err != nil {
					return err
				}
				revisions := a.proxyRevisions()
				if !read.matches(out.Source, m, revision, revisions) {
					if attempts >= 2 {
						return runtimeChanged()
					}
					query = &snapshotObservation{
						source: out.Source, configSHA: m.SHA, binarySHA: m.BinarySHA,
						controllerRevision: string(revision), revisions: revisions,
						deferPortDisable: out.startingWithMixedPort(),
					}
					client = a.client(m, out.Service.PID)
					return nil
				}
			} else {
				read = nil
			}
			if err := a.describeSnapshotLocked(&out, m); err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			var observed controller.Configuration
			switch {
			case read != nil:
				read.apply(a, &out)
				controller.OrderGroups(out.Groups, m.groupNames)
				observed = read.config
				if read.deferPortDisable && observed.MixedPort != nil && *observed.MixedPort == 0 {
					// Unknown to endpoint publication only. Zero would revoke
					// shell requests and restore an owned desktop proxy.
					observed.MixedPort = nil
				}
			case out.Installed && out.ServiceError != "":
				out.APIError = "Managed service is unavailable; resolve the service diagnostic first"
			case out.Installed:
				out.APIError = "Start the service to view proxy groups"
			}
			phase = snapshotProxy
			terminalPublicationError, err = a.publishSnapshotLocked(ctx, &out, m, observed, read != nil && read.versionErr == nil)
			return err
		})
		if err != nil {
			return Snapshot{}, snapshotReadError(err, phase)
		}
		if query == nil {
			break
		}
		readCtx, stop := snapshotReadContext(ctx, 2*time.Second)
		query.fetch(readCtx, client)
		if query.configErr == nil && query.config.TUN {
			n, err := a.networkFor(query.source.Installation, "")
			if err == nil {
				query.routed, err = n.Active(readCtx, query.source.PID)
			}
			query.routingErr = err
		}
		stop()
		if err := ctx.Err(); err != nil {
			return Snapshot{}, snapshotReadError(err, snapshotController)
		}
		read = query
	}
	out.TerminalProxy = a.terminalProxyStatus()
	out.TerminalBypass = terminalBypassPreview(out.TerminalBypass.Custom, out.TerminalProxy)
	// Publishing also touches other sessions. Keep the current shell's
	// diagnostic together with the status it explains.
	if terminalPublicationError != nil && out.TerminalProxy.Diagnostic == nil {
		out.TerminalProxy.Detail = terminalPublicationError.Error()
	}
	return out, nil
}

func (a *App) inspectSnapshotLocked(ctx context.Context, out *Snapshot) (manifest, error) {
	m, generation, err := a.load()
	if err != nil && !a.installationAbsent(err) {
		return manifest{}, err
	}
	if err == nil {
		out.TUN = m.TUN
		out.Installed = true
		out.ConfigReady = true
		out.Version = m.Version
		out.ServiceName = m.Service
		out.Controller = m.Controller
		out.ControlSocket = a.controlSocket()
		out.MixedPort = m.Port
		out.RuntimeSettings = manifestSettings(m)
		out.CoreSettings = m.CoreSettings
		out.DNSOverride = m.DNSOverride
		out.Applied = m.selectedProfile()
		out.ProfileEditNotices = m.EditNotices
		if m.Build != nil {
			out.AppliedRecipeHash = m.Build.fingerprint()
		}
		out.Generation = generation
	}
	if a.Service == nil {
		out.Service.State = "unsupported"
		if a.PlatformError != nil {
			out.ServiceError = a.PlatformError.Error()
			out.ServiceDiagnostic = a.PlatformError
		}
	} else {
		s, err := a.Service.Inspect(ctx)
		out.Service = s
		if err != nil {
			out.ServiceError = err.Error()
			out.ServiceDiagnostic = err
		}
	}
	out.ServiceObservedAt = time.Now()
	out.GeoRestartPending = m.GeoScheduleAtStart.pending(out.Service, m.CoreSettings)
	if out.Installed && a.Service != nil && out.ServiceError == "" {
		if err := a.verifyService(ctx); err != nil {
			out.ServiceError = err.Error()
			out.ServiceDiagnostic = err
		}
	}
	return m, nil
}

// Read the library and stop intent only after verifying the controller source.
func (a *App) describeSnapshotLocked(out *Snapshot, m manifest) error {
	out.Capabilities = a.serviceCapabilities()
	if out.Installed && out.Capabilities.TUNScope == "uid" {
		if c, err := a.networkFor(m.ID, ""); err == nil {
			out.Capabilities.TUNAuthorized = c.Authorized()
			out.Capabilities.TUNNeedsInstall = !out.Capabilities.TUNAuthorized && tun.NeedsBootstrap()
		}
	}
	if out.Capabilities.Runtime.Supported {
		out.ReleaseDownloadDiagnostic = release.CheckArchitecture(runtime.GOARCH)
	}
	if out.Installed {
		r, _, err := a.loadRuntimeRecord(m)
		if err != nil {
			return err
		}
		out.Desired, out.Operation = r.Desired, r.Operation
		stopped, err := a.stopIntent()
		if err != nil {
			return err
		}
		if stopped != nil {
			out.Desired.Known, out.Desired.Running = true, false
		}
		out.Mode.Desired = m.Mode
	}
	lib, _, err := a.library().Load()
	if err != nil {
		return err
	}
	out.Profiles = lib.OrderedProfileIDs()
	out.ProfileDetails = make([]ProfileInfo, 0, len(lib.Profiles))
	for _, name := range out.Profiles {
		info, err := a.profileInfo(lib, name, m)
		if err != nil {
			return err
		}
		out.ProfileDetails = append(out.ProfileDetails, info)
		if !info.Validated {
			out.UnvalidatedProfiles = append(out.UnvalidatedProfiles, name)
		}
		if name == out.Applied {
			out.ProfilePending = info.Pending
			out.AppliedName = info.Name
		}
	}
	sort.Strings(out.UnvalidatedProfiles)
	return nil
}

func (a *App) publishSnapshotLocked(ctx context.Context, out *Snapshot, m manifest, observed controller.Configuration, ran bool) (endpointErr, err error) {
	stopped := !out.Service.Active && out.Service.PID == 0 && (out.Service.State == "inactive" || out.Service.State == "failed" || out.Service.State == "not-found")
	out.Drift = runtimeDrift(out.Desired, out.Service, out.APIError, out.Capabilities.Autostart.Supported)
	if out.Drift == "" && out.Mode.Actual != "" && out.Mode.Desired != out.Mode.Actual {
		out.Drift = "The running mode differs from the saved configuration; apply the desired mode again"
	}
	terminalPort, desktopPort, portIssue := out.RuntimeSettings.observedLoopbackPorts(observed)
	out.TerminalPortIssue = portIssue
	var endpoint shellproxy.Endpoint
	var probeErr error
	if terminalPort >= 0 {
		endpoint, probeErr = a.probeTerminalEndpoint(ctx, terminalPort, m.proxyUsers, "")
	} else if !out.Installed || out.ServiceError == "" && stopped {
		desktopPort = 0
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ran {
		// A successful observation also covers starts outside this CLI.
		if err := a.markHasRunLocked(ctx); err != nil {
			return nil, err
		}
	}

	// Other instances can edit the shared preferences while we probe. Pin
	// them across publication, after the first-run update released its lock.
	if terminalPort >= 0 || desktopPort > 0 {
		unlock, err := store.LockFile(ctx, a.SettingsDir, prefs.LockFilename)
		if err != nil {
			return nil, err
		}
		defer unlock()
	}
	saved, _, err := prefs.Read(a.SettingsDir)
	if err != nil {
		return nil, err
	}
	out.ClientSettings = saved.Client
	out.TerminalDefault = saved.TerminalDefault
	out.BypassRules = saved.BypassRules
	out.TerminalBypass.Custom = saved.BypassRules.For(proxy.TerminalBypass)
	out.HasRun = saved.HasRun
	out.GuideDismissed = saved.GuideDismissed
	if terminalPort >= 0 {
		switch {
		case probeErr == nil:
			endpoint.Bypass = out.TerminalBypass.Custom
			out.TerminalPort, out.TerminalAuthRequired = terminalPort, endpoint.AuthHash != ""
			endpointErr = publishTerminalEndpoint(ctx, endpoint)
		case errors.Is(probeErr, errTerminalAuthRequired):
			// A live listener has requested credentials the instance cannot supply.
			out.TerminalPort, out.TerminalAuthRequired = terminalPort, true
			endpointErr = publishTerminalEndpoint(ctx, a.terminalEndpoint(0))
		default:
			out.TerminalPortIssue = TerminalProbeFailed
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	desktopBypass := saved.BypassRules.For(proxy.SystemBypass)
	out.Capabilities.SystemProxy, out.SystemProxy = a.observeSystemProxy(ctx, desktopPort, desktopBypass)
	out.SystemProxy.Bypass.Custom = desktopBypass
	return endpointErr, ctx.Err()
}
