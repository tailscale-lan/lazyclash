//go:build !linux

package tun

import (
	"context"
	"errors"
	"os/exec"
)

var unavailable = errors.New("managed TUN is unavailable on this platform")

func (Client) Authorized() bool { return false }
func NeedsBootstrap() bool      { return false }
func (Client) AuthorizationCommand(context.Context, bool, bool) (*exec.Cmd, error) {
	return nil, unavailable
}
func (Client) Check(context.Context) error               { return unavailable }
func (Client) Prepare(context.Context) error             { return unavailable }
func (Client) Commit(context.Context, int) error         { return unavailable }
func (Client) Active(context.Context, int) (bool, error) { return false, unavailable }
func (Client) Withdraw(context.Context) error            { return unavailable }
func (Client) Release(context.Context) error             { return unavailable }
func (Client) Cleanup(context.Context) error             { return nil }
func Run(context.Context, []string) error                { return unavailable }
