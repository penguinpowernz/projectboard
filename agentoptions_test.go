package main

import (
	"github.com/penguinpowernz/projectboard/remoteapi"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func TestAgentPrompt(t *testing.T) {
	if got := agentPrompt("  fix it ", remoteapi.Extras{}); got != "fix it" {
		t.Errorf("no options: got %q", got)
	}
	if got := agentPrompt("fix it", remoteapi.Extras{Review: true}); got != "fix it\n\n"+agentReviewText {
		t.Errorf("review: got %q", got)
	}
	if got := agentPrompt("fix it", remoteapi.Extras{Commit: true}); got != "fix it\n\n"+agentCommitText {
		t.Errorf("commit: got %q", got)
	}
	got := agentPrompt("fix it", remoteapi.Extras{Review: true, Commit: true})
	r, c := strings.Index(got, "static analysis"), strings.Index(got, "commit all the changes")
	if !strings.HasPrefix(got, "fix it\n\n") || r < 0 || c < r {
		t.Errorf("both: want review then commit, got %q", got)
	}
	if got := agentPrompt("   ", remoteapi.Extras{Review: true, Commit: true}); got != "" {
		t.Errorf("blank task: got %q", got)
	}
	got = agentPrompt("fix it", remoteapi.Extras{Subagents: true, Commit: true})
	if want := "fix it\n\n" + agentSubagentsText + "\n" + agentCommitText; got != want {
		t.Errorf("subagents: got %q, want %q", got, want)
	}
}

func TestAgentPromptContext(t *testing.T) {
	got := agentPrompt("fix it", remoteapi.Extras{Context: "  use the v2 API \n", Commit: true})
	if want := "fix it\n\nAdditional context:\nuse the v2 API\n\n" + agentCommitText; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := agentPrompt("fix it", remoteapi.Extras{Context: "  "}); got != "fix it" {
		t.Errorf("blank context: got %q", got)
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
	u.agentOptions(b.Components[0], "do it", nil, func(p string, _ AgentChoice) { got = append(got, p) })
	top := modals.top()
	if top == nil || top.onRune == nil || top.onKey == nil {
		t.Fatal("options dialog not open")
	}
	if !top.onRune('b') || !top.onRune('C') || !top.onRune('s') {
		t.Fatal("S / B / C not taken")
	}
	top.onKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	top.onKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) // a second Enter starts nothing more
	if want := agentPrompt("do it", remoteapi.Extras{Subagents: true, Review: true, Commit: true}); len(got) != 1 || got[0] != want {
		t.Fatalf("started %q, want [%q]", got, want)
	}
	if modals.top() != nil {
		t.Fatal("dialog still open after Enter")
	}
	if !b.Settings.AgentReview || !b.Settings.AgentCommit || !b.Settings.AgentSubagents {
		t.Error("choices not remembered")
	}

	got = nil
	u.agentOptions(b.Components[0], "again", nil, func(p string, _ AgentChoice) { got = append(got, p) })
	modals.closeTop() // Escape
	if got != nil || modals.top() != nil {
		t.Fatalf("Escape started %q", got)
	}
}

// TestAgentOptionsModelEffort checks that M and the arrow keys pick the
// model and effort, that they go to start and are remembered as the last
// choice, that a task's own choice is the preset over the last one, and
// that an agent with no provider offers nothing.
func TestAgentOptionsModelEffort(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: t.TempDir()}},
	}
	u := newUI(a, b)
	c := b.Components[0]

	var got []AgentChoice
	startFn := func(_ string, ch AgentChoice) { got = append(got, ch) }
	u.agentOptions(c, "do it", nil, startFn)
	top := modals.top()
	if !top.onRune('m') || !top.onRune('m') || !top.onRune('M') { // Default → Sonnet 4.8 → Sonnet 5.5 → Sonnet 4.8
		t.Fatal("M not taken")
	}
	for range 3 { // default → low → medium → high
		top.onKey(&fyne.KeyEvent{Name: fyne.KeyRight})
	}
	top.onKey(&fyne.KeyEvent{Name: fyne.KeyLeft})
	top.onRune('+')
	top.onKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	want := AgentChoice{Model: "claude-sonnet-4-8", Effort: "high"}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("started with %+v, want %+v", got, want)
	}
	if b.Settings.AgentLast["claude"] != want {
		t.Errorf("last choice = %+v, want %+v", b.Settings.AgentLast["claude"], want)
	}

	// The last choice is the preset; the slider stops at the ends.
	got = nil
	u.agentOptions(c, "again", nil, startFn)
	for range 10 {
		modals.top().onKey(&fyne.KeyEvent{Name: fyne.KeyRight})
	}
	modals.top().onKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if want := (AgentChoice{Model: "claude-sonnet-4-8", Effort: "max"}); len(got) != 1 || got[0] != want {
		t.Fatalf("started with %+v, want %+v", got, want)
	}

	// A task's own choice wins over the last one; the model list wraps.
	got = nil
	u.agentOptions(c, "task", &AgentChoice{Model: "claude-opus-5-5"}, startFn)
	modals.top().onRune('m')
	modals.top().onKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if want := (AgentChoice{}); len(got) != 1 || got[0] != want {
		t.Fatalf("started with %+v, want the defaults", got)
	}

	// An agent with no provider entry has nothing to pick.
	b.Settings.AgentCmd = "myagent"
	got = nil
	u.agentOptions(c, "other", nil, startFn)
	if modals.top().onRune('m') {
		t.Error("M taken with no models")
	}
	modals.top().onKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if len(got) != 1 || got[0] != (AgentChoice{}) {
		t.Fatalf("started with %+v, want nothing chosen", got)
	}
	if _, ok := b.Settings.AgentLast["myagent"]; ok {
		t.Error("last choice kept for an agent with no models")
	}
}

func TestAgentOptionsPayloadCollapsed(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{path: filepath.Join(t.TempDir(), "board.json"), Components: []*Component{{ID: "c1", Name: "one"}}}
	u := newUI(a, b)
	defer func() {
		for modals.closeTop() {
		}
	}()
	u.agentOptions(b.Components[0], "do the thing", nil, func(string, AgentChoice) {})
	var acc *widget.Accordion
	walkObjects(t, u.win.Canvas().Overlays().Top(), func(o fyne.CanvasObject) {
		if x, ok := o.(*widget.Accordion); ok {
			acc = x
		}
	})
	if acc == nil {
		t.Fatal("no payload section")
	}
	if acc.Items[0].Open {
		t.Fatal("payload section open by default")
	}
}
