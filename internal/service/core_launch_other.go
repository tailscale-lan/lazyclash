//go:build !linux

package service

import "errors"

func ExecSupervisedCore(Scope, int, int, string, string, string) error {
	return errors.New("builtin core launching requires Linux")
}
