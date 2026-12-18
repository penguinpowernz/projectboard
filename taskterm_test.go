package main

import (
	"reflect"
	"testing"
)

func TestTaskTermsFrom(t *testing.T) {
	comps := []*Component{{ID: "ab"}, {ID: "cd"}}
	panes := []tmuxPane{
		{Session: "pb-ab", Task: ""},                    // plain shell
		{Session: "pb-ab_2", Task: "t1", Activity: 100}, // t1 run once...
		{Session: "pb-ab_3", Task: "t1", Activity: 200}, // ...and again, more recently
		{Session: "pb-cd_2", Task: "t2", Activity: 50},  //
		{Session: "other", Task: "t3", Activity: 300},   // not a board session
		{Session: "pb-ab_4", Task: "t1", Activity: 150}, // older than _3
	}
	tabs := []*termTab{
		{CompID: "cd", Session: "pb-cd_5", Task: "t4"}, // just started, not listed yet
		{CompID: "cd", Session: "pb-cd_6", Task: "t2"}, // tmux's answer stands
	}
	got := taskTermsFrom(panes, comps, tabs)
	want := map[string]taskTerm{
		"t1": {compID: "ab", session: "pb-ab_3"},
		"t2": {compID: "cd", session: "pb-cd_2"},
		"t4": {compID: "cd", session: "pb-cd_5"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestTmuxTagArgs(t *testing.T) {
	if a := tmuxTagArgs("pb-ab_2", "", ""); a != nil {
		t.Errorf("no title or task: %q, want none", a)
	}
	got := tmuxTagArgs("pb-ab_2", "claude", "f00d")
	want := []string{";", "set-option", "-t", "=pb-ab_2:", "@pb_title", "claude",
		";", "set-option", "-t", "=pb-ab_2:", "@pb_task", "f00d"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestClip(t *testing.T) {
	if s := clip("short", 10); s != "short" {
		t.Errorf("clip short = %q", s)
	}
	if s := clip("abcdef ghij", 8); s != "abcdef…" {
		t.Errorf("clip long = %q", s)
	}
}
