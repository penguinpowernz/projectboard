package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestResearchPrompt(t *testing.T) {
	both := researchOutputs{markdown: true, slides: true}
	const want = "Do a research task. compare tmux and zellij. Provide the results in a markdown file and in a dark mode PDF slideshow."
	if got := researchPrompt(nil, "", "  compare tmux and zellij \n", both); got != want {
		t.Errorf("both = %q", got)
	}
	if got := researchPrompt(nil, "", "Is Go fast?", researchOutputs{markdown: true}); got != "Do a research task. Is Go fast? Provide the results in a markdown file." {
		t.Errorf("markdown only = %q", got)
	}
	if got := researchPrompt(nil, "", "Look at X.", researchOutputs{slides: true}); got != "Do a research task. Look at X. Provide the results in a dark mode PDF slideshow." {
		t.Errorf("slides only = %q", got)
	}
	if got := researchPrompt(nil, "", "plain", researchOutputs{}); got != "Do a research task. plain." {
		t.Errorf("neither = %q", got)
	}
	if got := researchPrompt(nil, "", " \n ", both); got != "" {
		t.Errorf("blank task = %q, want empty", got)
	}

	c := &Component{Name: "board", Path: "/home/me/src/board"}
	got := researchPrompt(c, "Tools", "compare tmux and zellij", both)
	if !strings.HasPrefix(got, want+"\n\n") {
		t.Fatalf("with context = %q, want it to start with the required text", got)
	}
	for _, s := range []string{"“board”", "“Tools”", "/home/me/src/board", "working directory"} {
		if !strings.Contains(got, s) {
			t.Errorf("context %q lacks %q", got, s)
		}
	}
}

// researchTestUI makes a board whose one component has research tasks, with
// the agent set to start in an "OS terminal" that writes its argv to the
// file out in the component's folder.
func researchTestUI(t *testing.T, tasks ...string) (*ui, *Component, string) {
	t.Helper()
	a := test.NewApp()
	t.Cleanup(a.Quit)
	dir := t.TempDir()
	b := &Board{
		path:       filepath.Join(dir, "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: dir}},
	}
	b.Settings.AgentCmd = "myagent"
	b.Settings.AgentInOSTerminal = true
	b.Settings.AgentTerminalCmd = `printf '%s\n' "$@" > out.tmp && mv out.tmp out`
	ctx := b.EnsureContext("c:c1")
	for i, text := range tasks {
		ctx.Research = append(ctx.Research, &ContextItem{ID: string(rune('a' + i)), Text: text})
	}
	t.Cleanup(func() {
		for modals.closeTop() {
		}
	})
	return newUI(a, b), b.Components[0], dir
}

// pickResearch filters the open research picker by filter and presses Enter.
func pickResearch(t *testing.T, u *ui, filter string) {
	t.Helper()
	entry, ok := u.win.Canvas().Focused().(*switcherEntry)
	if !ok {
		t.Fatalf("focus on %T, want the research picker's filter", u.win.Canvas().Focused())
	}
	entry.SetText(filter)
	entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
}

// researchChecks finds the pre-run dialog's checkboxes and its Run button.
func researchChecks(t *testing.T, u *ui) (md, pdf *kbCheck, run *kbButton) {
	t.Helper()
	var checks []*kbCheck
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		switch w := o.(type) {
		case *kbCheck:
			checks = append(checks, w)
		case *fyne.Container:
			for _, c := range w.Objects {
				walk(c)
			}
		case fyne.Widget:
			r := test.TempWidgetRenderer(t, w)
			for _, c := range r.Objects() {
				walk(c)
			}
		}
	}
	walk(u.win.Canvas().Overlays().Top())
	if len(checks) != 2 {
		t.Fatalf("found %d checkboxes in the pre-run dialog, want 2", len(checks))
	}
	run, ok := u.win.Canvas().Focused().(*kbButton)
	if !ok || run.Text != "Run" {
		t.Fatalf("focus on %T, want the Run button", u.win.Canvas().Focused())
	}
	return checks[0], checks[1], run
}

func waitFile(t *testing.T, path string) string {
	t.Helper()
	for i := 0; i < 100; i++ {
		if out, err := os.ReadFile(path); err == nil {
			return string(out)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s never written", path)
	return ""
}

// TestResearchFromActionsGrid opens the picker with Ctrl+R over a
// component's actions grid, picks a task, unticks the slideshow and runs
// it, and checks the agent gets the prompt as one argument, not run as
// shell code.
func TestResearchFromActionsGrid(t *testing.T) {
	evil := `x $(touch pwned) "q" 'it's' ; touch pwned2`
	u, c, dir := researchTestUI(t, "other", evil)
	u.componentActions(c)
	u.researchKey()
	if top := modals.top(); top == nil || top.ctxKey != "" {
		t.Fatal("Ctrl+R over the actions grid didn't swap it for the research picker")
	}
	pickResearch(t, u, "pwned")
	md, pdf, run := researchChecks(t, u)
	if !md.Checked || !pdf.Checked {
		t.Fatal("the outputs aren't both ticked at first")
	}
	pdf.SetChecked(false)
	run.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if modals.top() != nil {
		t.Fatal("pre-run dialog still open after Enter")
	}
	out := waitFile(t, filepath.Join(dir, "out"))
	want := "myagent\n" + researchPrompt(c, "", evil, researchOutputs{markdown: true}) + "\n"
	if out != want {
		t.Fatalf("agent argv %q, want %q", out, want)
	}
	if !strings.Contains(out, "Provide the results in a markdown file.") || strings.Contains(out, "slideshow") {
		t.Errorf("prompt %q doesn't match the ticked outputs", out)
	}
	for _, f := range []string{"pwned", "pwned2"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Errorf("task text ran as shell code (%s exists)", f)
		}
	}
}

// TestResearchDialogNeedsAnOutput checks that Run is disabled, and Enter
// does nothing, while neither box is ticked, and that Escape cancels.
func TestResearchDialogNeedsAnOutput(t *testing.T) {
	u, c, dir := researchTestUI(t, "look into it")
	u.showInfoPage(c)
	u.researchKey()
	pickResearch(t, u, "")
	md, pdf, run := researchChecks(t, u)
	md.SetChecked(false)
	pdf.SetChecked(false)
	if !run.Disabled() {
		t.Fatal("Run enabled with no output ticked")
	}
	run.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	md.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if modals.top() == nil {
		t.Fatal("Enter closed the dialog with no output ticked")
	}
	pdf.SetChecked(true)
	if run.Disabled() {
		t.Fatal("Run still disabled with an output ticked")
	}
	md.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if modals.top() != nil {
		t.Fatal("Escape didn't close the pre-run dialog")
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "out")); err == nil {
		t.Fatal("the agent started although the dialog was cancelled")
	}
}

// TestResearchKeyTargets checks which component Ctrl+R is for: the
// terminal page's, none on the cards page, and nothing over another dialog.
func TestResearchKeyTargets(t *testing.T) {
	u, c, _ := researchTestUI(t, "t")
	u.setView(viewCards)
	u.researchKey()
	if modals.top() != nil {
		t.Fatal("Ctrl+R with no component in hand opened a modal")
	}

	u.cpage.compID = c.ID // the terminal page, no terminal focused
	if got, ok := u.researchTarget(); !ok || got != c {
		t.Fatalf("terminal page target = %v, %v", got, ok)
	}
	u.cpage.compID = ""

	showErr(os.ErrNotExist, u.win)
	if _, ok := u.researchTarget(); ok {
		t.Fatal("Ctrl+R over an unrelated dialog wasn't ignored")
	}
	if modals.top() == nil {
		t.Fatal("Ctrl+R closed an unrelated dialog")
	}
}

// TestResearchKeyOnGraph checks that Ctrl+R is for the component selected
// on the graph.
func TestResearchKeyOnGraph(t *testing.T) {
	u, _ := armTestUI(t)
	u.researchKey()
	if modals.top() != nil {
		t.Fatal("Ctrl+R with nothing selected opened a modal")
	}
	u.graph.Select(graphNode(t, u.graph, "c:c2"))
	if got, ok := u.researchTarget(); !ok || got == nil || got.ID != "c2" {
		t.Fatalf("graph target = %v, %v, want c2", got, ok)
	}
	u.researchKey()
	if modals.top() == nil {
		t.Fatal("Ctrl+R didn't open the research picker for the selected node")
	}
	modals.closeTop()
}
