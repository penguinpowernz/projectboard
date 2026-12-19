package main

import (
	"fmt"
	"os"
	"os/exec"
)

// daemonExecArg is the hidden subcommand a daemon is started through: the
// board runs itself with it, and it sets no_new_privs and then execs the
// daemon's binary. The kernel then refuses setuid/setgid bits, file
// capabilities and setuid interpreters (#!/usr/bin/sudo) for the daemon and
// everything it starts. Doing it in the board process itself would carry
// over to the embedded terminals and break sudo there.
const daemonExecArg = "__daemon-exec"

// daemonCommand builds the command that starts spec's resolved binary bin
// in dir, through the board's own executable self where the platform
// supports no_new_privs (Linux), else straight.
func daemonCommand(self, dir, bin string, spec *DaemonSpec) *exec.Cmd {
	var cmd *exec.Cmd
	if noNewPrivsSupported && self != "" {
		args := append([]string{daemonExecArg, spec.Binary, bin}, spec.Args...)
		cmd = exec.Command(self, args...)
	} else {
		cmd = exec.Command(bin, spec.Args...)
		cmd.Args[0] = spec.Binary // argv[0] as set up, not the resolved path
	}
	cmd.Dir = dir
	return cmd
}

// runDaemonExec is the __daemon-exec subcommand: args are argv0, the
// resolved binary and its arguments. It only returns on failure, with the
// exit code.
func runDaemonExec(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "projectboard: usage: __daemon-exec argv0 binary [args...]")
		return 127
	}
	if err := execNoNewPrivs(args[0], args[1], args[2:]); err != nil {
		fmt.Fprintf(os.Stderr, "projectboard: starting %s: %v\n", args[1], err)
	}
	return 127
}
