// Package proxy defines local proxy endpoints and bypass rules shared by system and shell clients.
package proxy

const (
	Host   = "127.0.0.1"
	Bypass = "localhost," + Host + ",::1"
)
