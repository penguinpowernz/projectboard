package main

import (
	"os"
	"testing"
)

// TestMain points tmux at an empty socket directory for the whole run, so
// the tests neither see nor touch the sessions of the tmux server on the
// machine running them, and has the task-link refresh run inline.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "projectboard-test-tmux-")
	if err != nil {
		panic(err)
	}
	os.Setenv("TMUX_TMPDIR", dir)
	os.Unsetenv("TMUX")
	taskTermsInline = true
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
