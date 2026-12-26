//go:build linux

package shellproxy

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/process"
)

func identity(pid int) (Identity, error) {
	var result Identity
	if pid <= 1 {
		return result, fmt.Errorf("cannot identify an interactive shell")
	}
	base := "/proc/" + strconv.Itoa(pid)
	info, err := os.Stat(base)
	if err != nil {
		return result, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Getuid() {
		return result, fmt.Errorf("shell belongs to another user")
	}
	proc, err := process.ReadStat(pid)
	if err != nil {
		return result, err
	}
	if proc.TTY == 0 {
		return result, fmt.Errorf("shell has no controlling terminal")
	}
	executable, err := os.Readlink(base + "/exe")
	if err != nil {
		return result, err
	}
	shell := filepath.Base(strings.TrimSuffix(executable, " (deleted)"))

	command, err := os.ReadFile(base + "/cmdline")
	if err != nil {
		return result, err
	}
	if !interactiveInvocation(shell, strings.Split(strings.TrimSuffix(string(command), "\x00"), "\x00")) {
		return result, fmt.Errorf("calling shell is not an interactive session")
	}
	input, err := unix.Open(base+"/fd/0", unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return result, fmt.Errorf("cannot inspect calling shell terminal: %w", err)
	}
	isTerminal := term.IsTerminal(uintptr(input))
	_ = unix.Close(input)
	if !isTerminal {
		return result, fmt.Errorf("calling shell standard input is not a terminal")
	}
	if !installerShell(shell) {
		if shell == "dash" || shell == "nu" {
			result.Shell = shell
		}
		return result, fmt.Errorf("%w: %s", errUnsupportedShell, shell)
	}
	boot, err := process.BootID()
	if err != nil {
		return result, err
	}
	namespace, err := process.NamespaceID(pid, process.PIDNamespace)
	if err != nil {
		return result, err
	}
	result = Identity{UID: os.Getuid(), PID: pid, Start: strconv.FormatUint(proc.StartTicks, 10), BootID: boot, TTY: uint64(proc.TTY), Shell: shell, PIDNamespace: namespace}
	return result, nil
}

func interactiveInvocation(shell string, args []string) bool {
	if len(args) == 0 {
		return false
	}
	// Without -i these shells become noninteractive when given a command or a
	// script. A normal login/non-login invocation with terminal stdin is allowed.
	interactive := false
	forceNoninteractive := false
	skip := false
	for index, arg := range args[1:] {
		if skip {
			skip = false
			continue
		}
		if arg == "--interactive" {
			interactive = true
			continue
		}
		if shell == "nu" {
			if arg == "--commands" || strings.HasPrefix(arg, "--commands=") {
				return interactive
			}
			switch arg {
			case "--config", "--env-config", "--config-home", "--plugin-config", "--execute", "-e":
				skip = true
				continue
			}
		}
		if arg == "--rcfile" || arg == "--init-file" || arg == "--init-command" || arg == "-C" || arg == "-o" || arg == "-O" {
			skip = true
			continue
		}
		if arg == "--command" || strings.HasPrefix(arg, "--command=") {
			return interactive
		}
		if strings.HasPrefix(arg, "-") {
			if !strings.HasPrefix(arg, "--") {
				if strings.Contains(strings.TrimPrefix(arg, "-"), "i") {
					interactive = true
				}
				if strings.Contains(strings.TrimPrefix(arg, "-"), "c") {
					return interactive
				}
			}
			if arg == "--" {
				return interactive || index == len(args)-2 && !forceNoninteractive
			}
			continue
		}
		if strings.HasPrefix(arg, "+") {
			if strings.Contains(strings.TrimPrefix(arg, "+"), "i") {
				interactive = false
				forceNoninteractive = true
			}
			continue
		}
		return interactive
	}
	return interactive || !forceNoninteractive
}

func callerIdentity() (Identity, error) { return identity(os.Getppid()) }

func attachIdentity(shell string, pid int) (Identity, error) {
	wanted, err := identity(pid)
	if err != nil {
		return Identity{}, err
	}
	if wanted.Shell != shell {
		return Identity{}, fmt.Errorf("requested shell does not match running shell")
	}
	// A source command may use a command-substitution child. Only its actual
	// ancestor, on the same controlling terminal, may claim the pending request.
	ancestor := os.Getppid()
	for depth := 0; depth < 8 && ancestor > 1; depth++ {
		if ancestor == pid {
			return wanted, nil
		}
		proc, err := process.ReadStat(ancestor)
		if err != nil {
			break
		}
		ancestor = proc.ParentPID
	}
	return Identity{}, fmt.Errorf("shell is not an ancestor of this integration process")
}

func ownerAlive(owner Identity) bool {
	current, err := identity(owner.PID)
	return err == nil && current == owner
}

func owned(info os.FileInfo) bool {
	value, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(value.Uid) == os.Getuid()
}
