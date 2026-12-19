package main

import (
	"strings"
	"testing"
)

func TestParseStateCmd(t *testing.T) {
	st, s, ok := parseStateCmd("state attention pb-ab_2")
	if !ok || st != "attention" || s != "pb-ab_2" {
		t.Fatalf("got %q %q %v", st, s, ok)
	}
	for _, bad := range []string{"", "show", "state bogus pb-ab", "state done", "state done a b"} {
		if _, _, ok := parseStateCmd(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestRunHookUsageAndOutsideTmux(t *testing.T) {
	if runHook(nil, nil) != 2 || runHook([]string{"nope"}, nil) != 2 {
		t.Error("bad args should exit 2")
	}
	t.Setenv("TMUX", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	if c := runHook([]string{"done"}, strings.NewReader(`{"session_id":"x"}`)); c != 0 {
		t.Errorf("outside tmux exit = %d, want 0", c)
	}
}

func TestStateToast(t *testing.T) {
	comps := []*Component{{ID: "ab", Name: "api"}}
	if got := stateToast(comps, stateDone, "pb-ab_2"); got != "Agent in api #2 is done" {
		t.Errorf("got %q", got)
	}
	if got := stateToast(comps, stateAttention, "pb-ab"); got != "Agent in api needs your attention" {
		t.Errorf("got %q", got)
	}
	if stateToast(comps, stateActive, "pb-ab") != "" {
		t.Error("active should not toast")
	}
}

func TestAgentStateLabel(t *testing.T) {
	if l, _ := agentStateLabel(stateAttention); l == "" {
		t.Error("no label")
	}
	if l, _ := agentStateLabel(""); l != "" {
		t.Error("label for no state")
	}
}

func TestRunHookHelp(t *testing.T) {
	for _, a := range []string{"-h", "--help", "help"} {
		if c := runHook([]string{a}, nil); c != 0 {
			t.Errorf("%s exit = %d, want 0", a, c)
		}
	}
	if !strings.Contains(hookUsage, "attention") {
		t.Error("hookUsage missing states")
	}
}
