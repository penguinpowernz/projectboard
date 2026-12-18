package main

import (
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestAgentPrompt(t *testing.T) {
	if got := agentPrompt("  fix it ", agentExtras{}); got != "fix it" {
		t.Errorf("no options: got %q", got)
	}
	if got := agentPrompt("fix it", agentExtras{review: true}); got != "fix it\n\n"+agentReviewText {
		t.Errorf("review: got %q", got)
	}
	if got := agentPrompt("fix it", agentExtras{commit: true}); got != "fix it\n\n"+agentCommitText {
		t.Errorf("commit: got %q", got)
	}
	got := agentPrompt("fix it", agentExtras{review: true, commit: true})
	r, c := strings.Index(got, "static analysis"), strings.Index(got, "commit all the changes")
	if !strings.HasPrefix(got, "fix it\n\n") || r < 0 || c < r {
		t.Errorf("both: want review then commit, got %q", got)
	}
	if got := agentPrompt("   ", agentExtras{review: true, commit: true}); got != "" {
		t.Errorf("blank task: got %q", got)
	}
	got = agentPrompt("fix it", agentExtras{subagents: true, commit: true})
	if want := "fix it\n\n" + agentSubagentsText + "\n" + agentCommitText; got != want {
		t.Errorf("subagents: got %q, want %q", got, want)
	}
}

func TestAgentTasksText(t *testing.T) {
	if got := agentTasksText([]string{" one ", ""}); got != "one" {
		t.Errorf("single: got %q", got)
	}
	got := agentTasksText([]string{"one", "two\nlines"})
	if want := "Do each of the following 2 tasks.\n\nTask 1:\none\n\nTask 2:\ntwo\nlines"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestAgentOptionsDialog checks that B and C tick the extra instructions,
// that Enter starts with them added to the task, that the choices are kept
// in the settings, and that Escape starts nothing.
func TestAgentOptionsDialog(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: t.TempDir()}},
	}
	u := newUI(a, b)

	var got []string
	u.agentOptions(b.Components[0], "do it", func(p string) { got = append(got, p) })
	top := modals.top()
	if top == nil || top.onRune == nil || top.onKey == nil {
		t.Fatal("options dialog not open")
	}
	if !top.onRune('b') || !top.onRune('C') || !top.onRune('s') {
		t.Fatal("S / B / C not taken")
	}
	top.onKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	top.onKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) // a second Enter starts nothing more
	if want := agentPrompt("do it", agentExtras{subagents: true, review: true, commit: true}); len(got) != 1 || got[0] != want {
		t.Fatalf("started %q, want [%q]", got, want)
	}
	if modals.top() != nil {
		t.Fatal("dialog still open after Enter")
	}
	if !b.Settings.AgentReview || !b.Settings.AgentCommit || !b.Settings.AgentSubagents {
		t.Error("choices not remembered")
	}

	got = nil
	u.agentOptions(b.Components[0], "again", func(p string) { got = append(got, p) })
	modals.closeTop() // Escape
	if got != nil || modals.top() != nil {
		t.Fatalf("Escape started %q", got)
	}
}
