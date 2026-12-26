//go:build !linux

package tun

import "errors"

func canManage() bool { return false }

func networkNamespace() (string, error) {
	return "", errors.New("TUN lifecycle requires root on Linux")
}

func openDevice(string, int) (func() error, func(), error) {
	return nil, nil, errors.New("Linux TUN is unavailable")
}
