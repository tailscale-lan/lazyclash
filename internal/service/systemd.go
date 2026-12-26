package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/service/internal/syscmd"
	"github.com/nelvko/lazyclash/internal/store"
)

const managedHeader = "# Managed by lazyclash.\n"

// Name excludes the .service suffix. UnitDir is the systemd user unit directory.
type Systemd struct {
	Name             string
	Scope            Scope
	Lifecycle        string
	Home             string
	UnitDir          string
	run              func(context.Context, string, ...string) ([]byte, error)
	installedContent string
}

func NewSystemd(name string) (*Systemd, error) {
	if runtime.GOOS != "linux" {
		return nil, diag.New("diagnostic.service.platform", "core management requires Linux")
	}
	if !ValidName(name) {
		return nil, diag.New("diagnostic.service.name", "service name must match lazyclash-[A-Za-z0-9-]+")
	}
	if CurrentScope() == System {
		return &Systemd{Name: name, Scope: System, UnitDir: "/etc/systemd/system"}, nil
	}
	config := store.XDGBase(os.Getenv("XDG_CONFIG_HOME"), "")
	if config == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, diag.New("diagnostic.service.userConfigDirectory", "find user config directory: %w", err)
		}
		config = filepath.Join(home, ".config")
	}
	if !filepath.IsAbs(config) {
		return nil, diag.New("diagnostic.service.configPath", "XDG_CONFIG_HOME must be an absolute path")
	}
	return &Systemd{Name: name, Scope: User, UnitDir: filepath.Join(config, "systemd", "user")}, nil
}

func (s *Systemd) command(ctx context.Context, command string, args ...string) ([]byte, error) {
	if command == "systemctl" && s.Scope == System && len(args) > 0 && args[0] == "--user" {
		args = args[1:]
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.run != nil {
		return s.run(ctx, command, args...)
	}
	// Never include arbitrary subprocess output in returned errors. A service's
	// output can contain subscription credentials or controller secrets.
	path := command
	if s.Scope == System {
		var err error
		path, err = syscmd.LookPath(command)
		if err != nil {
			return nil, err
		}
	}
	cmd := exec.CommandContext(ctx, path, args...)
	if s.Scope == System {
		cmd.Env = []string{"PATH=/usr/sbin:/sbin:/usr/bin:/bin", "HOME=/", "LANG=C"}
	}
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, diag.New("diagnostic.service.commandFailed", "%s failed: %w", command, err)
	}
	return out, nil
}

func (s *Systemd) unit() (string, error) {
	if !ValidName(s.Name) || !filepath.IsAbs(s.UnitDir) {
		return "", diag.New("diagnostic.service.invalidUnitDirectory", "invalid systemd service name or unit directory")
	}
	return s.Name + ".service", nil
}

func (s *Systemd) Check(ctx context.Context) error {
	if _, err := s.unit(); err != nil {
		return err
	}
	out, err := s.command(ctx, "systemctl", "--user", "show", "--property=SystemState")
	if err == nil && systemdProperty(out, "SystemState") == "" {
		err = diag.New("diagnostic.service.managerState", "systemd did not return a nonempty SystemState property")
	}
	if err != nil {
		if s.Scope == System {
			return diag.New("diagnostic.service.systemManager", "systemd system manager is unavailable: %w", err)
		}
		return diag.New("diagnostic.service.manager", "systemd user manager is unavailable (check your user session and XDG_RUNTIME_DIR): %w", err)
	}
	return nil
}

// Read the named property rather than relying on --value, which older systemd
// tools do not support. Missing or empty values cannot confirm availability.
func systemdProperty(out []byte, name string) string {
	for line := range strings.SplitSeq(string(out), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && key == name {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// CheckPersistent refuses to promise logout independence until logind confirms
// linger. Enabling linger is an explicit administrator/user action, never a
// hidden side effect of opening lazyclash or starting a proxy.
func (s *Systemd) CheckPersistent(ctx context.Context) error {
	if err := s.Check(ctx); err != nil {
		return err
	}
	if s.Scope == System {
		return nil
	}
	known, enabled := s.linger(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if !known || !enabled {
		return diag.New("diagnostic.service.linger", "persistent user service requires linger; run loginctl enable-linger %d (administrator authorization may be required), then retry", os.Getuid())
	}
	return nil
}

// LingerAuthorization prepares an interactive loginctl command only for
// this account. A nil command means another session already enabled linger.
// SetAutostart still checks logind again before recording any new intent.
func (s *Systemd) LingerAuthorization(ctx context.Context) (*exec.Cmd, error) {
	if s.Scope != User || CurrentScope() != User || os.Getuid() != os.Geteuid() {
		return nil, errors.New("linger requires the current user")
	}
	status, err := s.Inspect(ctx)
	if err != nil {
		return nil, err
	}
	if status.EnableState != "disabled" || !status.LingerKnown {
		return nil, errors.New("cannot confirm service or linger state")
	}
	if status.Linger {
		return nil, nil
	}
	path, err := syscmd.LookPath("loginctl")
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, path, "enable-linger", strconv.Itoa(os.Getuid())), nil
}

func (s *Systemd) linger(ctx context.Context) (known, enabled bool) {
	out, err := s.command(ctx, "loginctl", "show-user", strconv.Itoa(os.Getuid()), "--property=Linger")
	if err != nil {
		return false, false
	}
	switch systemdProperty(out, "Linger") {
	case "yes":
		return true, true
	case "no":
		return true, false
	default:
		return false, false
	}
}

// Available rejects units in any user manager search directory, including
// vendor-supplied user units, and local dangling symlinks.
func (s *Systemd) Available(ctx context.Context) error {
	name, err := s.unit()
	if err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(s.UnitDir, name)); err == nil {
		return diag.New("diagnostic.service.exists", "service %s already exists; refusing to overwrite it", name)
	} else if !errors.Is(err, os.ErrNotExist) {
		return diag.New("diagnostic.service.inspectUnit", "inspect unit path: %w", err)
	}
	out, err := s.command(ctx, "systemctl", "--user", "show", name, "--property=LoadState")
	if err != nil {
		return diag.New("diagnostic.service.checkAvailability", "check service availability: %w", err)
	}
	if systemdProperty(out, "LoadState") != "not-found" {
		return diag.New("diagnostic.service.unknownAvailability", "service %s already exists or its availability is unknown", name)
	}
	return nil
}

func (s *Systemd) Inspect(ctx context.Context) (Status, error) {
	status, err := s.InspectProcess(ctx)
	if err != nil {
		return status, err
	}
	// Linger applies only to a user manager.
	if s.Scope != System {
		status.LingerKnown, status.Linger = s.linger(ctx)
	}
	return status, ctx.Err()
}

// InspectProcess observes the unit and its current main process in one
// systemctl query. Inspect also reads the user manager's linger state.
func (s *Systemd) InspectProcess(ctx context.Context) (Status, error) {
	name, err := s.unit()
	if err != nil {
		return Status{}, err
	}
	out, err := s.command(ctx, "systemctl", "--user", "show", name, "--property=LoadState,ActiveState,SubState,MainPID,ExecMainPID,ExecMainStartTimestampMonotonic,Result,ExecMainStatus,NRestarts,UnitFileState")
	if err != nil {
		return Status{}, diag.New("diagnostic.service.inspect", "inspect service: %w", err)
	}
	status := Status{Scope: s.ServiceScope(), State: "unknown"}
	load := ""
	for line := range strings.SplitSeq(string(out), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "LoadState":
			load = value
		case "ActiveState":
			status.State = value
		case "SubState":
			status.SubState = value
		case "Result":
			status.Result = value
		case "ExecMainStatus":
			exit, err := strconv.Atoi(value)
			if err != nil || exit < 0 {
				return Status{}, diag.New("diagnostic.service.invalidExit", "systemd returned an invalid exit status")
			}
			status.ExitCode = exit
		case "NRestarts":
			restarts, err := strconv.ParseUint(value, 10, 64)
			if err != nil {
				return Status{}, diag.New("diagnostic.service.invalidRestarts", "systemd returned an invalid restart count")
			}
			status.Restarts = restarts
		case "UnitFileState":
			status.EnableState = value
			status.Enabled = value == "enabled"
		case "MainPID":
			pid, err := strconv.Atoi(value)
			if err != nil || pid < 0 {
				return Status{}, diag.New("diagnostic.service.invalidPID", "systemd returned an invalid process ID")
			}
			status.PID = pid
		}
	}
	if load == "not-found" {
		status.State = "not-found"
	}
	status.Active = status.State == "active"
	// ExecMain* can describe the last run even after exit. Only associate its
	// timestamp with an active, matching current MainPID.
	mainPID, _ := strconv.Atoi(systemdProperty(out, "ExecMainPID"))
	start, _ := strconv.ParseUint(systemdProperty(out, "ExecMainStartTimestampMonotonic"), 10, 64)
	if status.Active && status.PID > 0 && mainPID == status.PID && start > 0 {
		now, monotonic, err := processClock()
		if err == nil {
			status.StartedAt = processStartedAt(start, now, monotonic)
			if !status.StartedAt.IsZero() {
				status.StartTimestampMonotonic = start
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	return status, nil
}

// quoteArg follows systemd.syntax(7), not shell quoting. Specifier expansion
// also happens inside quotes, so literal percent signs must be doubled.
func quoteArg(path string) (string, error) {
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\x00\n\r") {
		return "", diag.New("diagnostic.service.absolutePaths", "service paths must be absolute and contain no NUL or newline")
	}
	path = strings.ReplaceAll(path, "\\", "\\\\")
	path = strings.ReplaceAll(path, `"`, `\"`)
	path = strings.ReplaceAll(path, "%", "%%")
	// ExecStart expands environment variables unless the executable has the
	// ':' prefix. This unit uses ':' so dollar signs remain literal.
	return `"` + path + `"`, nil
}

func (s *Systemd) ServiceScope() Scope {
	if s.Scope == System {
		return System
	}
	return User
}

func (s *Systemd) BackendName() string { return SystemdBackend }

func (s *Systemd) Account() string { return serviceAccount(s.Name) }

func (s *Systemd) Identity() (int, int, error) { return ServiceIdentity(s.Name) }

func (s *Systemd) PrepareIdentity(ctx context.Context) error {
	if s.Scope != System {
		return nil
	}
	return PrepareServiceIdentity(ctx, s.Name)
}

func (s *Systemd) content(bin, config, data string) (string, error) {
	paths := []string{bin, config, data}
	for i := range paths {
		var err error
		paths[i], err = quoteArg(paths[i])
		if err != nil {
			return "", err
		}
	}
	scope := s.ServiceScope()
	content := managedHeader + "[Unit]\nDescription=lazyclash Mihomo " + string(scope) + " service\nAfter=network.target\nStartLimitIntervalSec=60s\nStartLimitBurst=5\n\n[Service]\nType=exec\nExecStart=:" + paths[0] + " -d " + paths[2] + " -f " + paths[1] + "\nRestart=on-failure\nRestartSec=2s\nTimeoutStopSec=15s\nKillMode=control-group\nStandardOutput=null\nStandardError=null\nUMask=0077\nNoNewPrivileges=true\n"
	// Mihomo's launch environment can otherwise override the generated YAML,
	// including redirecting the authentication-free Unix listener.
	content += "Environment=CLASH_CONFIG_STRING= CLASH_OVERRIDE_EXTERNAL_UI_DIR= CLASH_OVERRIDE_EXTERNAL_CONTROLLER= CLASH_OVERRIDE_EXTERNAL_CONTROLLER_TLS= CLASH_OVERRIDE_EXTERNAL_CONTROLLER_UNIX= CLASH_OVERRIDE_EXTERNAL_CONTROLLER_PIPE= CLASH_OVERRIDE_EXTERNAL_CONTROLLER_ROUTING_MARK= CLASH_OVERRIDE_SECRET=\n"
	target := "default.target"
	if scope == System {
		target = "multi-user.target"
		content += "User=" + s.Account() + "\nGroup=" + s.Account() + "\nProtectSystem=strict\nProtectHome=true\nPrivateTmp=true\nReadWritePaths=" + paths[2] + "\nCapabilityBoundingSet=\nAmbientCapabilities=\n"
	}
	if s.Lifecycle != "" {
		lifecycle, err := quoteArg(s.Lifecycle)
		if err != nil {
			return "", err
		}
		home, err := quoteArg(s.Home)
		if err != nil {
			return "", err
		}
		prefix := ":"
		if scope == System {
			// The hooks verify root-owned installation state. The core itself
			// always runs as the dedicated account, including while TUN is on.
			prefix = "+:"
		}
		for _, hook := range [][2]string{{"ExecStartPre", "prepare"}, {"ExecStartPost", "ready"}, {"ExecStopPost", "cleanup"}} {
			content += hook[0] + "=" + prefix + lifecycle + " __service " + hook[1] + " --home " + home + " --service-name " + s.Name + "\n"
		}
	}
	return content + "\n[Install]\nWantedBy=" + target + "\n", nil
}

// Install publishes a complete unit atomically without replacing any file.
// It deliberately does not enable or start the service.
func (s *Systemd) Install(ctx context.Context, bin, config, data string) error {
	content, err := s.content(bin, config, data)
	if err != nil {
		return err
	}
	if err := s.Available(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.UnitDir, 0700); err != nil {
		return diag.New("diagnostic.service.createDirectory", "create user unit directory: %w", err)
	}
	tmp, err := os.CreateTemp(s.UnitDir, ".lazyclash-unit-*")
	if err != nil {
		return diag.New("diagnostic.service.stageUnit", "stage service unit: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.WriteString(content)
	if writeErr == nil {
		writeErr = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return diag.New("diagnostic.service.writeUnit", "write service unit: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	path := filepath.Join(s.UnitDir, s.Name+".service")
	if err := os.Link(tmp.Name(), path); err != nil {
		return diag.New("diagnostic.service.publishUnit", "publish service unit without overwriting: %w", err)
	}
	s.installedContent = content
	if _, err := s.command(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		removeErr := os.Remove(path)
		if removeErr == nil {
			s.installedContent = ""
		}
		// A reload can fail after the manager read the unit. Invalidate that
		// cache using a fresh context even when the caller cancelled.
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, reloadErr := s.command(cleanupCtx, "systemctl", "--user", "daemon-reload")
		return errors.Join(diag.New("diagnostic.service.reloadDefinitions", "reload user service definitions: %w", err), removeErr, reloadErr)
	}
	return nil
}

// Verify checks that this installation owns the exact unit definition currently
// known to the manager. Drop-ins are rejected because they can change ExecStart.
func (s *Systemd) Verify(ctx context.Context, bin, config, data string) error {
	name, err := s.unit()
	if err != nil {
		return err
	}
	expected, err := s.content(bin, config, data)
	if err != nil {
		return err
	}
	path := filepath.Join(s.UnitDir, name)
	if err := verifyFile(path, expected); err != nil {
		return err
	}

	out, err := s.command(ctx, "systemctl", "--user", "show", name, "--property=FragmentPath,DropInPaths,NeedDaemonReload")
	if err != nil {
		return diag.New("diagnostic.service.verifyLoaded", "verify loaded service ownership: %w", err)
	}
	fragment := ""
	for line := range strings.SplitSeq(string(out), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "FragmentPath":
			fragment = value
		case "NeedDaemonReload":
			if value == "yes" {
				return diag.New("diagnostic.service.changedDefinition", "service definition changed without daemon-reload; refusing to control an unverified loaded unit")
			}
		case "DropInPaths":
			if value != "" {
				return diag.New("diagnostic.service.dropins", "service has additional drop-ins; refusing to control a modified unit")
			}
		}
	}
	if fragment != path {
		return diag.New("diagnostic.service.foreignLoaded", "loaded service belongs to a different installation or is not loaded")
	}
	return nil
}

func verifyFile(path, expected string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return diag.New("diagnostic.service.inspectOwnership", "inspect service ownership: %w", err)
	}
	if !info.Mode().IsRegular() {
		return diag.New("diagnostic.service.regularUnit", "refusing to modify a service unit that is not a regular file")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return diag.New("diagnostic.service.readOwnership", "read service ownership: %w", err)
	}
	if string(content) != expected {
		return diag.New("diagnostic.service.modifiedUnit", "service unit differs from this installation; refusing to modify it")
	}
	return nil
}

// RemoveOwned removes only this installation's unit. It is safe to call after
// an unsuccessful Install which left no unit. No process is stopped.
func (s *Systemd) RemoveOwned(ctx context.Context, bin, config, data string) error {
	registration, err := s.Registration()
	if err != nil || registration.Identity == "" {
		return err
	}
	return s.RemoveRegistered(ctx, bin, config, data, registration)
}

// RemoveRegistered keeps the uninstall transaction's original identity across
// manager queries, even if a new unit with the same contents appears.
func (s *Systemd) RemoveRegistered(ctx context.Context, bin, config, data string, registration Registration) error {
	if err := s.Verify(ctx, bin, config, data); err != nil {
		return err
	}
	expected, err := s.content(bin, config, data)
	if err != nil {
		return err
	}
	return s.remove(ctx, expected, registration)
}

// Remove rolls back only a unit created by Install on this Systemd instance.
// Use RemoveOwned when the installation was created by an earlier process.
func (s *Systemd) Remove(ctx context.Context) error {
	if s.installedContent == "" {
		return diag.New("diagnostic.service.noInstalledUnit", "no service unit was installed by this operation")
	}
	registration, err := s.Registration()
	if err != nil || registration.Identity == "" {
		return err
	}
	return s.remove(ctx, s.installedContent, registration)
}

func (s *Systemd) remove(ctx context.Context, expected string, registration Registration) error {
	name, err := s.unit()
	if err != nil {
		return err
	}
	path := filepath.Join(s.UnitDir, name)
	check := func() error {
		if err := s.checkStoppedForRemoval(ctx, name, "loaded"); err != nil {
			return err
		}
		if err := verifyFile(path, expected); err != nil {
			return err
		}
		return registration.check(s.Registration())
	}
	if err := check(); err != nil {
		return err
	}
	// Remove activation links before deleting the owned definition. Leaving a
	// dangling wants/ link could silently enable a later installation of the
	// same name. disable never stops or starts the already verified service.
	if _, err := s.command(ctx, "systemctl", "--user", "disable", name); err != nil {
		return diag.New("diagnostic.service.disableRemoval", "disable activation before removing service: %w", err)
	}
	// A manual start or replacement during disable must preserve the unit.
	if err := check(); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return diag.New("diagnostic.service.removeUnit", "remove service unit: %w", err)
	}
	s.installedContent = ""
	return s.ReloadRemoved(ctx)
}

func (s *Systemd) Action(ctx context.Context, action string) error {
	name, err := s.unit()
	if err != nil {
		return err
	}
	switch action {
	case "start", "stop", "restart", "try-restart":
	default:
		return diag.New("diagnostic.service.action", "service action must be start, stop, or restart")
	}
	if _, err := s.command(ctx, "systemctl", "--user", action, name); err != nil {
		return diag.New("diagnostic.service.control", "%s service %s: %w", action, name, err)
	}
	if action == "stop" {
		waitCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		for {
			status, err := s.InspectProcess(waitCtx)
			if err != nil {
				return diag.New("diagnostic.service.confirmStop", "confirm service stop: %w", err)
			}
			if status.PID == 0 && (status.State == "inactive" || status.State == "failed" || status.State == "not-found") {
				return nil
			}
			select {
			case <-waitCtx.Done():
				return diag.New("diagnostic.service.notStopped", "service did not stop: %w", waitCtx.Err())
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	return nil
}

// ResetFailedOwned clears the start limit and restart counter on this unit only.
// It is used during rollback and for explicit starts after ownership checks.
func (s *Systemd) ResetFailedOwned(ctx context.Context, bin, config, data string) error {
	if err := s.Verify(ctx, bin, config, data); err != nil {
		return err
	}
	name, err := s.unit()
	if err != nil {
		return err
	}
	if _, err := s.command(ctx, "systemctl", "--user", "reset-failed", name); err != nil {
		return diag.New("diagnostic.service.resetFailed", "reset systemd service failure and start counters: %w", err)
	}
	return nil
}

// SetEnabled changes only boot/login activation; it never starts or stops the
// process. The application verifies installation ownership before calling it.
func (s *Systemd) SetEnabled(ctx context.Context, enabled bool) error {
	name, err := s.unit()
	if err != nil {
		return err
	}
	action := "disable"
	if enabled {
		if err := s.CheckPersistent(ctx); err != nil {
			return err
		}
		action = "enable"
	}
	if _, err := s.command(ctx, "systemctl", "--user", action, name); err != nil {
		return diag.New("diagnostic.service.activation", "%s service activation: %w", action, err)
	}
	status, err := s.InspectProcess(ctx)
	if err != nil {
		return err
	}
	// A separate runtime-only wants link can survive a persistent disable.
	if !enabled && status.EnableState == "enabled-runtime" {
		if _, err := s.command(ctx, "systemctl", "--user", "--runtime", "disable", name); err != nil {
			return diag.New("diagnostic.service.activation", "%s service activation: %w", action, err)
		}
		status, err = s.InspectProcess(ctx)
		if err != nil {
			return err
		}
	}
	if status.Enabled != enabled || status.EnableState == "" || status.EnableState == "enabled-runtime" {
		return diag.New("diagnostic.service.enableConfirm", "systemd did not confirm the requested service activation setting")
	}
	return nil
}
