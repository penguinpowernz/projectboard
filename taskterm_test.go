package main

import (
	"fyne.io/fyne/v2/test"
	"path/filepath"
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

func TestSplitJoinTasks(t *testing.T) {
	if got := splitTasks("a, b,,a"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("split: %q", got)
	}
	if got := splitTasks("f00d"); !reflect.DeepEqual(got, []string{"f00d"}) {
		t.Errorf("old single ID: %q", got)
	}
	if got := splitTasks(""); got != nil {
		t.Errorf("empty: %q", got)
	}
	if got := addTask("a", "b"); got != "a,b" {
		t.Errorf("addTask: %q", got)
	}
	if got := addTask("a,b", "a"); got != "a,b" {
		t.Errorf("addTask repeat: %q", got)
	}
	if !hasTask("a,b", "b") || hasTask("a,b", "c") || hasTask("", "") {
		t.Error("hasTask wrong")
	}
}

func TestTaskTermsFromMultipleTasks(t *testing.T) {
	comps := []*Component{{ID: "ab"}}
	panes := []tmuxPane{{Session: "pb-ab_2", Task: "t1,t2", Activity: 10}, {Session: "pb-ab_3", Task: "t2", Activity: 20}}
	tabs := []*termTab{{CompID: "ab", Session: "pb-ab_4", Task: "t3,t1"}}
	got := taskTermsFrom(panes, comps, tabs)
	want := map[string]taskTerm{
		"t1": {compID: "ab", session: "pb-ab_2"},
		"t2": {compID: "ab", session: "pb-ab_3"},
		"t3": {compID: "ab", session: "pb-ab_4"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if a := tmuxTagArgs("pb-ab_2", "", joinTasks("t1", "t2")); a[len(a)-1] != "t1,t2" {
		t.Errorf("tag args: %q", a)
	}
}

func TestTieTaskToTerminalKeepsTasks(t *testing.T) {
	a := test.NewApp()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: t.TempDir()}},
	}
	u := newUI(a, b)
	tab := &termTab{CompID: "c1", N: 1, Session: "pb-c1", Task: "t1"}
	u.cpage.sets = map[string]*termSet{"c1": {compID: "c1", list: []*termTab{tab}}}
	u.tieTaskToTerminal("c1", "pb-c1", "t2")
	if tab.Task != "t1,t2" {
		t.Fatalf("tab tasks: %q", tab.Task)
	}
	for _, id := range []string{"t1", "t2"} {
		if l := u.taskTerms[id]; id == "t2" && l.session != "pb-c1" {
			t.Errorf("t2 not linked: %+v", l)
		}
	}
	u.tieTaskToTerminal("c1", "pb-c1", "t2")
	if tab.Task != "t1,t2" {
		t.Fatalf("tying twice: %q", tab.Task)
	}
}
