//go:build windows

package main

import (
	"os"
	"os/exec"
)

// execSelf has no exec(2) on Windows: start the new copy and exit this one.
func execSelf(exe string, args, env []string) error {
	cmd := exec.Command(exe, args[1:]...)
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		return err
	}
	os.Exit(0)
	return nil
}
