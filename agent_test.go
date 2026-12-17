package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestAgentArgv(t *testing.T) {
	b := &Board{}
	if got := b.AgentArgv("  fix the bug\nplease "); !reflect.DeepEqual(got, []string{"claude", "fix the bug\nplease"}) {
		t.Errorf("default agent argv = %q", got)
	}
	b.Settings.AgentCmd = "  /usr/bin/claude   --model opus "
	if got := b.AgentArgv("do it"); !reflect.DeepEqual(got, []string{"/usr/bin/claude", "--model", "opus", "do it"}) {
		t.Errorf("agent argv = %q", got)
	}
	if got := b.AgentArgv("--help me"); !reflect.DeepEqual(got, []string{"/usr/bin/claude", "--model", "opus", "--", "--help me"}) {
		t.Errorf("dash task argv = %q, want it after --", got)
	}
	if got := b.AgentArgv(" \n "); got != nil {
		t.Errorf("blank task argv = %q, want nil", got)
	}
	if n := agentName(b); n != "claude" {
		t.Errorf("agentName = %q", n)
	}
	if cmd := b.AgentTerminalCmd(); cmd != defaultAgentTerminalCmd {
		t.Errorf("AgentTerminalCmd = %q, want the default", cmd)
	}
}

func TestAgentTasksOrder(t *testing.T) {
	ctx := &Context{AgentTasks: []*ContextItem{
		{ID: "1", Text: "done one", Done: true},
		{ID: "2", Text: "open one"},
		{ID: "3", Text: "   "},
		nil,
		{ID: "4", Text: "open two"},
	}}
	var ids []string
	for _, it := range agentTasks(ctx) {
		ids = append(ids, it.ID)
	}
	if !reflect.DeepEqual(ids, []string{"2", "4", "1"}) {
		t.Errorf("agentTasks order = %v, want open first, blanks dropped", ids)
	}
	if agentTasks(nil) != nil {
		t.Error("agentTasks(nil) not empty")
	}
}

// TestAgentPickerStartsInOSTerminal opens the picker with Shift+A from a
// component's actions grid, filters and picks a task with Enter, and checks
// that the OS terminal command gets the agent's argv as "$@", with the
// task's text intact and not run as shell code.
func TestAgentPickerStartsInOSTerminal(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	dir := t.TempDir()
	evil := `x $(touch pwned) "q" 'it's' ; touch pwned2`
	b := &Board{
		path:       filepath.Join(dir, "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: dir}},
	}
	b.Settings.AgentCmd = "myagent --flag"
	b.Settings.AgentInOSTerminal = true
	b.Settings.AgentTerminalCmd = `printf '%s\n' "$@" > out.tmp && printf '%s' "$AGENT_TASK" > task.tmp && mv out.tmp out`
	ctx := b.EnsureContext("c:c1")
	ctx.AgentTasks = []*ContextItem{{ID: "t1", Text: "unrelated"}, {ID: "t2", Text: evil}}
	u := newUI(a, b)

	u.componentActions(b.Components[0])
	top := modals.top()
	if top == nil || top.onRune == nil {
		t.Fatal("no actions grid open")
	}
	if !top.onRune('A') {
		t.Fatal("Shift+A not taken by the grid")
	}
	top = modals.top()
	if top == nil || top.onRune != nil {
		t.Fatal("agent picker not open")
	}
	entry, ok := u.win.Canvas().Focused().(*switcherEntry)
	if !ok {
		t.Fatalf("focus on %T, want the picker's filter", u.win.Canvas().Focused())
	}
	entry.SetText("pwned")
	entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if modals.top() != nil {
		t.Fatal("picker still open after Enter")
	}

	var out []byte
	for i := 0; i < 100; i++ {
		var err error
		if out, err = os.ReadFile(filepath.Join(dir, "out")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if want := "myagent\n--flag\n" + evil + "\n"; string(out) != want {
		t.Fatalf("terminal got argv %q, want %q", out, want)
	}
	if task, _ := os.ReadFile(filepath.Join(dir, "task.tmp")); string(task) != evil {
		t.Errorf("$AGENT_TASK = %q", task)
	}
	for _, f := range []string{"pwned", "pwned2"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Errorf("task text ran as shell code (%s exists)", f)
		}
	}
}

// TestAgentKeyOnInfoPage checks that on the component page Shift+A opens
// the agent picker (once unlocked) while plain a still goes to the agent
// task add box.
func TestAgentKeyOnInfoPage(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "thing", Path: "/tmp"}},
	}
	u := newUI(a, b)
	u.showInfoPage(b.Components[0])

	u.info.typedRune('A') // locked: nothing
	if modals.top() != nil {
		t.Fatal("picker opened while locked")
	}
	u.info.toggleLock()
	u.info.typedRune('A')
	if modals.top() == nil {
		t.Fatal("Shift+A didn't open the agent picker")
	}
	modals.closeTop()

	u.info.typedRune('a')
	if modals.top() != nil {
		t.Fatal("plain a opened a modal")
	}
	for i, s := range u.info.sections {
		if s.key == 'a' {
			if f := u.win.Canvas().Focused(); f != fyne.Focusable(u.info.adds[i]) {
				t.Fatalf("plain a focused %T, want the agent task add box", f)
			}
			return
		}
	}
	t.Fatal("no agent task section on the page")
}
