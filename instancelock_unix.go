//go:build !windows

package main

import (
	"errors"
	"os"
	"syscall"
)

// errLockHeld means another instance holds the instance lock.
var errLockHeld = errors.New("another instance holds the lock")

// acquireInstanceLock takes an exclusive, non-blocking flock on path. The
// caller keeps the returned file open for the life of the process; closing
// it (or exiting) releases the lock. Flock locks belong to the open file
// description, so a second acquire on a new fd fails even in one process.
func acquireInstanceLock(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errLockHeld
		}
		return nil, err
	}
	return f, nil
}
