package sysproxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
)

// Both native settings helpers use the same private JSON protocol. Avoid
// exposing helper output in diagnostics because it can contain desktop values.
func runSettingsHelper(ctx context.Context, source, argument string, env []string, request *change, writeError string) (snapshot, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/python3", "-I", "-c", source, argument)
	cmd.Env, cmd.Stdin = env, bytes.NewReader(body)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			switch exit.ExitCode() {
			case 2:
				return nil, errUnavailable
			case 3:
				return nil, errChanged
			}
		}
		if request == nil {
			return nil, errUnavailable
		}
		return nil, errors.New(writeError)
	}
	if request != nil {
		return nil, nil
	}
	var result snapshot
	if json.Unmarshal(out, &result) != nil {
		return nil, errUnavailable
	}
	return result, nil
}
