//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd

package main

import "errors"

func readPasswordNoEcho(string) (string, error) {
	return "", errors.New("interactive password prompt unsupported on this platform; use -password-stdin")
}
