package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain points tmux at an empty socket directory for the whole run, so
// the tests neither see nor touch the sessions of the tmux server on the
// machine running them, and has the task-link refresh run inline. It also
// points PROJECTBOARD_FILE into a temp directory, so board.json and
// prompts.log (which live beside it) are fakes and never the user's real
// ones under ~/.config/projectboard.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == daemonExecArg {
		os.Exit(runDaemonExec(os.Args[2:]))
	}
	dir, err := os.MkdirTemp("", "projectboard-test-tmux-")
	if err != nil {
		panic(err)
	}
	os.Setenv("TMUX_TMPDIR", dir)
	os.Unsetenv("TMUX")
	cfg, err := os.MkdirTemp("", "projectboard-test-config-")
	if err != nil {
		panic(err)
	}
	os.Setenv("PROJECTBOARD_FILE", filepath.Join(cfg, "board.json"))
	taskTermsInline = true
	code := m.Run()
	os.RemoveAll(dir)
	os.RemoveAll(cfg)
	os.Exit(code)
}
