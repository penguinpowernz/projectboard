package main

import (
	"os/exec"
	"reflect"
	"testing"
)

func TestTabSessionRoundTrip(t *testing.T) {
	id := "a1b2c3d4"
	if got := tabSession(id, 1); got != "pb-a1b2c3d4" {
		t.Fatalf("tab 1 = %q, want the task 23 session name", got)
	}
	if got := tmuxSession(&Component{ID: id}); got != tabSession(id, 1) {
		t.Fatalf("tmuxSession = %q, want tab 1's name", got)
	}
	for _, n := range []int{1, 2, 10} {
		got, ok := parseTabSession(id, tabSession(id, n))
		if !ok || got != n {
			t.Errorf("parseTabSession(tab %d) = %d, %v", n, got, ok)
		}
	}
}

func TestParseTabSessionRejects(t *testing.T) {
	for _, s := range []string{"pb-a1", "pb-a1b", "pb-ab_", "pb-ab_x", "pb-ab_1", "pb-ab_0", "pb-ab_2x", "main", "pb-ab-2", "pb-ab_-2"} {
		if n, ok := parseTabSession("ab", s); ok {
			t.Errorf("parseTabSession(ab, %q) = %d, want no match", s, n)
		}
	}
}

func TestTmuxPrefixSanitises(t *testing.T) {
	cases := map[string]string{
		"":          "pb-component",
		"a.b:c_d-e": "pb-abcd-e",
		"x;rm -rf":  "pb-xrm-rf",
		"..":        "pb-component",
	}
	for id, want := range cases {
		if got := tmuxPrefix(id); got != want {
			t.Errorf("tmuxPrefix(%q) = %q, want %q", id, got, want)
		}
	}
	// Underscores are dropped from IDs, so one component's tab can't be
	// read as another's.
	if _, ok := parseTabSession("ab", tabSession("ab_2", 1)); ok {
		t.Error("component ab_2's session read as one of ab's")
	}
}

func TestComponentTabNumbers(t *testing.T) {
	got := componentTabNumbers("ab", []string{"pb-ab_3", "other", "pb-ab", "pb-abc", "pb-ab_2", "pb-cd_2"})
	if want := []int{1, 2, 3}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestNextTabNumber(t *testing.T) {
	s := &termSet{compID: "ab", list: []*termTab{{N: 1}, {N: 2}}}
	if n := s.nextTabNumber(nil); n != 3 {
		t.Errorf("next with tabs 1,2 open = %d, want 3", n)
	}
	if n := s.nextTabNumber([]string{"pb-ab_5"}); n != 6 {
		t.Errorf("next with session 5 running = %d, want 6", n)
	}
	if n := (&termSet{compID: "ab"}).nextTabNumber(nil); n != 1 {
		t.Errorf("next with nothing = %d, want 1", n)
	}
}

func TestParseTmuxPanes(t *testing.T) {
	out := "11\tpb-ab\t/home/me/src\tbash\t123\t1700000000\t\t\t\n" +
		"01\tpb-ab\t/tmp\tvim\t124\t1700000000\t\t\t\n" + // inactive window
		"11\tpb-ab_2\t/home/me/src/x\tclaude\t200\t1700000500\tf00d\tclaude\tdone\n" +
		"garbage\n"
	got := parseTmuxPanes(out)
	want := []tmuxPane{
		{Session: "pb-ab", PWD: "/home/me/src", Command: "bash", PID: 123, Activity: 1700000000},
		{Session: "pb-ab_2", PWD: "/home/me/src/x", Command: "claude", PID: 200, Activity: 1700000500,
			Task: "f00d", Title: "claude", State: "done"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestShellJoinQuotes(t *testing.T) {
	argv := []string{"echo", "it's", "$HOME", "a b", "`id`;rm"}
	line := shellJoin(argv)
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	out, err := exec.Command(sh, "-c", `for a in `+line+`; do printf '%s\n' "$a"; done`).Output()
	if err != nil {
		t.Fatal(err)
	}
	want := "echo\nit's\n$HOME\na b\n`id`;rm\n"
	if string(out) != want {
		t.Fatalf("shell saw %q, want %q", out, want)
	}
}
