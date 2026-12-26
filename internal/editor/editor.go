// Package editor resolves a user's terminal editor and passes the document as
// one literal argument. The editor runs on the host where lazyclash runs.
package editor

import (
	"context"
	"os"
	"os/exec"
	"strings"

	"github.com/google/shlex"
	"github.com/nelvko/lazyclash/internal/diag"
)

func arguments(setting string) ([]string, error) {
	// An executable path containing spaces can also be entered directly.
	if path, err := exec.LookPath(setting); err == nil {
		return []string{path}, nil
	}
	args, err := shlex.Split(setting)
	if err != nil || len(args) == 0 {
		return nil, diag.New("editor.invalid", "Enter an executable name or path with optional arguments.")
	}
	path, err := exec.LookPath(args[0])
	if err != nil {
		return nil, diag.New("editor.unavailable", "Editor executable was not found on this host.")
	}
	args[0] = path
	return args, nil
}

func Validate(setting string) error {
	if setting == "" {
		return nil
	}
	_, err := arguments(setting)
	return err
}

// resolve returns the parsed command and the spelling that selected it. The
// latter is useful when presenting automatic selection to the user. Keep the
// spelling from the environment instead of exposing the absolute path used to
// start the process.
func resolve(preference string) (string, []string, error) {
	if preference != "" {
		args, err := arguments(preference)
		return strings.TrimSpace(preference), args, err
	}
	for _, candidate := range []string{os.Getenv("VISUAL"), os.Getenv("EDITOR"), "nano", "vi", "nvim", "vim"} {
		option := strings.TrimSpace(candidate)
		if option == "" {
			continue
		}
		if args, err := arguments(option); err == nil {
			return option, args, nil
		}
	}
	return "", nil, diag.New("editor.none", "No editor found. Set a command in Settings → General → External Editor.")
}

// Effective returns the command spelling that will be used for an editor
// preference. An empty preference follows VISUAL, EDITOR, nano, vi, nvim and
// vim.
func Effective(preference string) (string, error) {
	command, _, err := resolve(preference)
	return command, err
}

// Command does not run a shell, expand variables or interpret operators.
func Command(ctx context.Context, preference, path string) (*exec.Cmd, error) {
	_, args, err := resolve(preference)
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, args[0], append(args[1:], path)...), nil
}
