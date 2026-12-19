//go:build !linux

package main

import "errors"

const noNewPrivsSupported = false

func execNoNewPrivs(argv0, bin string, args []string) error {
	return errors.New("no_new_privs is not available on this platform")
}
