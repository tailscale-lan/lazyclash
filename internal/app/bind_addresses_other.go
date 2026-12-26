//go:build !linux

package app

import "context"

// Automatic suggestions need a verified local core in our network namespace.
func (a *App) BindAddressOptions(context.Context) []BindAddressOption { return nil }
