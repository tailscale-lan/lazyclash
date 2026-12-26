package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

// NewControllerSecret encodes 192 random bits as 32 URL-safe Base64 characters.
func NewControllerSecret() string {
	var key [24]byte
	if _, err := rand.Read(key[:]); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(key[:])
}

// GetControllerAddress returns a client URL for the selected saved listener.
// Wildcard listeners use the matching IPv4 or IPv6 loopback address.
func (a *App) GetControllerAddress(ctx context.Context, original RuntimeSettings, https bool) (string, error) {
	m, err := a.savedAccess(ctx, original, nil)
	if err != nil {
		return "", err
	}
	scheme, address := "http", m.Controller
	if https {
		scheme, address = "https", m.Listeners.HTTPSAddress
	}
	target, err := mihomo.ControllerTarget(address)
	if err != nil {
		return "", err
	}
	return scheme + "://" + target, nil
}

// GetControllerSecret returns the API key for the controller editor at the observed generation.
func (a *App) GetControllerSecret(ctx context.Context, original RuntimeSettings, generation string) (string, error) {
	m, err := a.savedAccess(ctx, original, &generation)
	if err != nil {
		return "", err
	}
	return m.Secret, nil
}

func (a *App) savedAccess(ctx context.Context, original RuntimeSettings, generation *string) (manifest, error) {
	var saved manifest
	err := a.locked(ctx, func() error {
		m, target, err := a.load()
		if err != nil {
			return err
		}
		if original != manifestSettings(m) || generation != nil && *generation != target {
			return diag.New("diagnostic.settings.editChanged", "listener settings changed while editing; reopen the editor")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		saved = m
		return nil
	})
	return saved, err
}
