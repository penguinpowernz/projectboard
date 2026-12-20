//go:build !windows

package main

import "syscall"

// execSelf replaces the running process; it returns only on failure.
func execSelf(exe string, args, env []string) error {
	return syscall.Exec(exe, args, env)
}
