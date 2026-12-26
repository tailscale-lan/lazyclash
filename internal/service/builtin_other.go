//go:build !linux

package service

import (
	"context"
	"errors"
)

var errBuiltinPlatform = errors.New("builtin services require Linux")

func builtinPlatformCheck() error                          { return errBuiltinPlatform }
func (b *Builtin) Inspect(context.Context) (Status, error) { return Status{}, errBuiltinPlatform }
func (b *Builtin) Action(context.Context, string) error    { return errBuiltinPlatform }
func (b *Builtin) Supervise(context.Context) error         { return errBuiltinPlatform }
func (b *Builtin) recoverLocked(context.Context, builtinRegistration) error {
	return errBuiltinPlatform
}
func AwaitCoreLaunch() error { return errBuiltinPlatform }
