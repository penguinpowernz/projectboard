package main

import (
	"reflect"
	"testing"
)

func TestParseEnv(t *testing.T) {
	got, err := parseEnv("# c\nA=1\n\n B = x y \nC=a=b;$(rm -rf /)\nD=\n")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"A=1", "B= x y", "C=a=b;$(rm -rf /)", "D="}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
	for _, bad := range []string{"NOEQUALS", "1A=x", "A B=x", "=x", "A-B=x", "A=\x00"} {
		if _, err := parseEnv(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestEnvPairsSkipsBadLines(t *testing.T) {
	c := &Component{Env: "A=1\nbad line\nB=2"}
	if got := c.EnvPairs(); !reflect.DeepEqual(got, []string{"A=1", "B=2"}) {
		t.Fatalf("got %q", got)
	}
}

func TestTmuxEnvArgs(t *testing.T) {
	got := tmuxEnvArgs([]string{"A=1", "B=$x y"})
	if !reflect.DeepEqual(got, []string{"-e", "A=1", "-e", "B=$x y"}) {
		t.Fatalf("got %q", got)
	}
}

func TestEnvSubMenuKey(t *testing.T) {
	u, b := armTestUI(t)
	for _, a := range u.componentKeyActions(b.Components[0]) {
		if a.key != 't' {
			continue
		}
		for _, s := range a.sub {
			if s.key == 'e' {
				return
			}
		}
	}
	t.Fatal("Terminal sub-menu has no e")
}
