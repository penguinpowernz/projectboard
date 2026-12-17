package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// runCommand runs cmdline through `sh -c` in the component's directory with
// PWD and COMP_PATH set to the component path. The process is detached into
// its own process group so GUI apps outlive the board. onErr is called (from
// a goroutine) if the command fails to start or exits non-zero.
func runCommand(cmdline, path string, onErr func(error)) {
	runCommandArgs(cmdline, path, nil, nil, onErr)
}

// runCommandArgs is runCommand with args as the shell's positional
// parameters ("$1"…, "$@") and extra environment entries ("NAME=value").
// Values passed this way are never parsed as shell code.
func runCommandArgs(cmdline, path string, args, env []string, onErr func(error)) {
	if strings.TrimSpace(cmdline) == "" {
		onErr(fmt.Errorf("no command configured"))
		return
	}

	cmd := exec.Command("sh", append([]string{"-c", cmdline, "sh"}, args...)...)
	cmd.Env = append(os.Environ(), "PWD="+path, "COMP_PATH="+path)
	cmd.Env = append(cmd.Env, env...)
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		cmd.Dir = path
	}
	stderr := &capped{max: 4096}
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	if err := cmd.Start(); err != nil {
		onErr(err)
		return
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			msg := strings.TrimSpace(stderr.String())
			if msg != "" {
				err = fmt.Errorf("%w\n\n%s", err, msg)
			}
			onErr(fmt.Errorf("%s\n%w", cmdline, err))
		}
	}()
}

// capped keeps at most max bytes of output so long-running programs can't
// grow memory unbounded.
type capped struct {
	bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.Len(); room > 0 {
		if len(p) > room {
			c.Buffer.Write(p[:room])
		} else {
			c.Buffer.Write(p)
		}
	}
	return len(p), nil
}
