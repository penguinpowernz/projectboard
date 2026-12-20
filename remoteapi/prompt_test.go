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
