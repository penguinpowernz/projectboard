//go:build windows

package main

import (
	"errors"
	"os"
)

var errLockHeld = errors.New("another instance holds the lock")

// acquireInstanceLock: no flock on Windows; the lock is not enforced there.
func acquireInstanceLock(string) (*os.File, error) { return nil, nil }
