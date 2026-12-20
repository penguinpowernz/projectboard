package remoteapi

import "testing"

func TestPrompt(t *testing.T) {
	if got := Prompt("  fix it ", Extras{}); got != "fix it" {
		t.Errorf("plain: %q", got)
	}
	if got := Prompt("fix it", Extras{Commit: true}); got != "fix it\n\n"+CommitText {
		t.Errorf("commit: %q", got)
	}
	if got := Prompt("   ", Extras{Review: true, Commit: true}); got != "" {
		t.Errorf("empty: %q", got)
	}
	got := Prompt("fix it", Extras{Subagents: true, Review: true, Commit: true, Context: " ctx "})
	want := "fix it\n\nAdditional context:\nctx\n\n" + SubagentsText + "\n" + ReviewText + "\nAfter that, commit all the changes, fixes included, to the repository with a relevant commit message."
	if got != want {
		t.Errorf("all: %q", got)
	}
}

func TestTasksText(t *testing.T) {
	if got := TasksText([]string{" one ", ""}); got != "one" {
		t.Errorf("single: got %q", got)
	}
	got := TasksText([]string{"one", "two\nlines"})
	if want := "Do each of the following 2 tasks.\n\nTask 1:\none\n\nTask 2:\ntwo\nlines"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestWithExtraContext(t *testing.T) {
	if got := WithExtraContext("do it", " "); got != "do it" {
		t.Errorf("no extra: %q", got)
	}
	if got := WithExtraContext(" ", "x"); got != " " {
		t.Errorf("no prompt: %q", got)
	}
	if got, want := WithExtraContext("do it\n", " never npm "), "do it\n\nExtra context:\nnever npm"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
}
