//go:build linux

package main

import (
	"os"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

const noNewPrivsSupported = true

// execNoNewPrivs sets no_new_privs on this thread and replaces the process
// with bin. The prctl is per-thread, so the thread is locked and the exec
// happens on it.
func execNoNewPrivs(argv0, bin string, args []string) error {
	runtime.LockOSThread()
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	return syscall.Exec(bin, append([]string{argv0}, args...), os.Environ())
}
