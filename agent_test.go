package main

import (
	"github.com/penguinpowernz/projectboard/remoteapi"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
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

// TestAgentPickerStartsInOSTerminal opens the picker with a from a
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
	if !top.onRune('a') {
		t.Fatal("a not taken by the grid")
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
	entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) // the task's buttons
	entry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) // send to the agent
	// The start options dialog comes next; Enter starts with none ticked.
	top = modals.top()
	if top == nil || top.onKey == nil || top.onRune == nil {
		t.Fatal("agent options dialog not open after Enter")
	}
	if !top.onKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) {
		t.Fatal("Enter not taken by the options dialog")
	}
	if modals.top() != nil {
		t.Fatal("a modal is still open after starting")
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

// TestAgentKeyOnInfoPage checks that on the component page a opens the
// agent picker once unlocked, while locked it goes to the agent task add
// box.
func TestAgentKeyOnInfoPage(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "thing", Path: "/tmp"}},
	}
	u := newUI(a, b)
	u.showInfoPage(b.Components[0])

	u.info.typedRune('a') // locked: the add box, no picker
	if modals.top() != nil {
		t.Fatal("picker opened while locked")
	}
	found := false
	for i, s := range u.info.sections {
		if s.key == 'a' {
			found = true
			if f := u.win.Canvas().Focused(); f != fyne.Focusable(u.info.adds[i]) {
				t.Fatalf("locked a focused %T, want the agent task add box", f)
			}
		}
	}
	if !found {
		t.Fatal("no agent task section on the page")
	}
	u.win.Canvas().Unfocus()
	u.info.toggleLock()
	u.info.typedRune('a')
	if modals.top() == nil {
		t.Fatal("a didn't open the agent picker once unlocked")
	}
	modals.closeTop()
}

// TestAgentPickerManagesTasks checks that the agent task picker adds a task
// typed into its filter when nothing matches (staying open, the new task
// selected), ticks the selected task with Space, edits it with e, and
// deletes it with d only after "Really?" is confirmed.
func TestAgentPickerManagesTasks(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: t.TempDir()}},
	}
	b.EnsureContext("c:c1").AgentTasks = []*ContextItem{{ID: "t1", Text: "first"}}
	u := newUI(a, b)
	u.agentTaskPicker(b.Components[0])
	defer func() {
		for modals.closeTop() {
		}
	}()
	e, ok := u.win.Canvas().Focused().(*switcherEntry)
	if !ok {
		t.Fatalf("focus on %T, want the picker's filter", u.win.Canvas().Focused())
	}
	tasks := func() []*ContextItem {
		if c := b.ContextFor("c:c1"); c != nil {
			return c.AgentTasks
		}
		return nil // pruned once empty
	}

	// Create: nothing matches, Enter adds it and keeps the picker open.
	e.SetText("zzz new")
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if n := len(tasks()); n != 2 || tasks()[1].Text != "zzz new" {
		t.Fatalf("tasks after create: %d", n)
	}
	if modals.top() == nil || e.Text != "" {
		t.Fatalf("picker closed or filter %q kept after create", e.Text)
	}
	if u.win.Canvas().Focused() != fyne.Focusable(e) {
		t.Fatal("filter lost focus after create")
	}

	// Space ticks the selected (new) task, once Enter has activated the
	// buttons.
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	e.TypedRune(' ')
	if !tasks()[1].Done || tasks()[0].Done || e.Text != "" {
		t.Fatalf("Space: done = %v/%v, text %q", tasks()[0].Done, tasks()[1].Done, e.Text)
	}

	// e edits the selected task (the first row: "first", open ones first).
	// Space locked the buttons again, so unlock them first.
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyUp})
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	e.TypedRune('e')
	ed, ok := u.win.Canvas().Focused().(*escTextArea)
	if !ok {
		t.Fatalf("e focused %T, want the edit box", u.win.Canvas().Focused())
	}
	ed.SetText("renamed")
	ed.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) // Enter is a newline
	if tasks()[0].Text != "first" {
		t.Fatalf("Enter saved the edit: %q", tasks()[0].Text)
	}
	ed.SetText("renamed")
	ed.KeyDown(&fyne.KeyEvent{Name: desktop.KeyControlLeft})
	ed.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) // Ctrl+Enter saves
	ed.KeyUp(&fyne.KeyEvent{Name: desktop.KeyControlLeft})
	if tasks()[0].Text != "renamed" {
		t.Fatalf("edit: %q", tasks()[0].Text)
	}
	if modals.top() == nil {
		t.Fatal("picker closed by the edit")
	}

	// d asks first: Escape cancels (without closing), d d deletes. The edit
	// locked the buttons again, so unlock them.
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	e.TypedRune('d')
	if len(tasks()) != 2 {
		t.Fatal("d deleted without asking")
	}
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if len(tasks()) != 2 || modals.top() == nil {
		t.Fatal("Escape on Really? deleted or closed the picker")
	}
	e.TypedRune('d')
	e.TypedRune('q') // another key cancels
	if len(tasks()) != 2 || e.Text != "" {
		t.Fatalf("q after d: %d tasks, filter %q", len(tasks()), e.Text)
	}
	e.TypedRune('d')
	e.TypedRune('d')
	if n := len(tasks()); n != 1 || tasks()[0].Text != "zzz new" {
		t.Fatalf("after d d: %d tasks", n)
	}
	e.TypedRune('d')
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) // Enter confirms too
	if n := len(tasks()); n != 0 || modals.top() == nil {
		t.Fatalf("after d Enter: %d tasks, open %v", n, modals.top() != nil)
	}
}

// TestAgentTaskItemsIcons checks the agent task picker's row icons: a
// clock for a waiting task, a tick (and dimming) for a done one, and a
// terminal button for one running in the component's terminal, but not
// for one linked to another component's terminal.
func TestAgentTaskItemsIcons(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: t.TempDir()}},
	}
	u := newUI(a, b)
	u.taskTerms = map[string]taskTerm{
		"run":   {compID: "c1", session: "s1"},
		"other": {compID: "c2", session: "s2"},
	}
	tasks := []*ContextItem{
		{ID: "wait", Text: "waiting"},
		{ID: "run", Text: "running"},
		{ID: "other", Text: "elsewhere"},
		{ID: "done", Text: "finished", Done: true},
	}
	items := u.agentTaskItems(b.Components[0], tasks)
	want := []struct {
		icon string
		tap  bool
		dim  bool
	}{
		{"foreground_clock.svg", false, false},
		{"success_computer.svg", true, false},
		{"foreground_clock.svg", false, false},
		{"success_check.svg", false, true},
	}
	for i, w := range want {
		it := items[i]
		if it.icon == nil || it.icon.Name() != w.icon {
			t.Errorf("%s: icon %v, want %s", tasks[i].Text, it.icon, w.icon)
		}
		if (it.iconTap != nil) != w.tap || it.dim != w.dim {
			t.Errorf("%s: tap %v dim %v, want %v %v", tasks[i].Text, it.iconTap != nil, it.dim, w.tap, w.dim)
		}
		if it.label != tasks[i].Text {
			t.Errorf("label %q, want %q", it.label, tasks[i].Text)
		}
	}
}

// TestAgentPickerAtHighlightsCurrent checks that the agent task picker
// opened for a terminal's task lists that task first, highlighted in
// blue, the others keeping their order.
func TestAgentPickerAtHighlightsCurrent(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: t.TempDir()}},
	}
	b.EnsureContext("c:c1").AgentTasks = []*ContextItem{
		{ID: "t1", Text: "first"}, {ID: "t2", Text: "second"}, {ID: "t3", Text: "third"},
	}
	if got := currentFirst(agentTasks(b.ContextFor("c:c1")), "t3"); got[0].ID != "t3" || got[1].ID != "t1" || got[2].ID != "t2" {
		t.Fatalf("currentFirst order: %s %s %s", got[0].ID, got[1].ID, got[2].ID)
	}
	u := newUI(a, b)
	u.agentTaskPickerAt(b.Components[0], "t3")
	defer func() {
		for modals.closeTop() {
		}
	}()
	var labels []string
	var current []string
	walkObjects(t, u.win.Canvas().Overlays().Top(), func(o fyne.CanvasObject) {
		st, ok := o.(*fyne.Container)
		if !ok || len(st.Objects) != 2 {
			return
		}
		bg, ok := st.Objects[0].(*canvas.Rectangle)
		row, ok2 := st.Objects[1].(*fyne.Container)
		if !ok || !ok2 || len(row.Objects) == 0 {
			return
		}
		lbl, ok := row.Objects[0].(*widget.Label)
		if !ok || lbl.Text == "" {
			return
		}
		labels = append(labels, lbl.Text)
		if bg.FillColor == currentRowColor {
			current = append(current, lbl.Text)
		}
	})
	if len(labels) == 0 || labels[0] != "third" || len(current) != 1 || current[0] != "third" {
		t.Fatalf("rows %v, highlighted %v; want third first and highlighted", labels, current)
	}
}

// TestAgentPickerMarkedTasks checks that m marks (and unmarks) tasks and
// that Enter then starts the agent on all the marked ones in one prompt,
// with the subagents instruction when S is ticked.
func TestAgentPickerMarkedTasks(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	dir := t.TempDir()
	b := &Board{
		path:       filepath.Join(dir, "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: dir}},
	}
	b.Settings.AgentInOSTerminal = true
	b.Settings.AgentTerminalCmd = `printf '%s' "$AGENT_TASK" > task.tmp && mv task.tmp task`
	b.EnsureContext("c:c1").AgentTasks = []*ContextItem{
		{ID: "t1", Text: "first"}, {ID: "t2", Text: "second"}, {ID: "t3", Text: "third"}}
	u := newUI(a, b)
	u.agentTaskPicker(b.Components[0])
	defer func() {
		for modals.closeTop() {
		}
	}()
	e, ok := u.win.Canvas().Focused().(*switcherEntry)
	if !ok {
		t.Fatalf("focus on %T, want the picker's filter", u.win.Canvas().Focused())
	}
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) // the buttons
	e.TypedRune('m')                                 // first
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	e.TypedRune('m') // second
	e.TypedRune('m') // second again: unmarked
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	e.TypedRune('m') // third
	if e.Text != "" {
		t.Fatalf("m typed into the filter: %q", e.Text)
	}
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyUp}) // Enter ignores the selection
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	top := modals.top()
	if top == nil || top.onRune == nil {
		t.Fatal("agent options dialog not open after Enter")
	}
	top.onRune('s')
	top.onKey(&fyne.KeyEvent{Name: fyne.KeyReturn})

	var got []byte
	for i := 0; i < 100; i++ {
		var err error
		if got, err = os.ReadFile(filepath.Join(dir, "task")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	want := agentPrompt(agentTasksText([]string{"first", "third"}), remoteapi.Extras{Subagents: true})
	if string(got) != want {
		t.Fatalf("agent got %q, want %q", got, want)
	}
}

// TestAgentPickerEnterGoesToRunningTerminal checks that Enter on a task
// running in one of the component's terminals goes to that terminal (here
// ended, so the stale link is dropped) rather than asking to start the
// agent again.
func TestAgentPickerEnterGoesToRunningTerminal(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: t.TempDir()}},
	}
	b.EnsureContext("c:c1").AgentTasks = []*ContextItem{{ID: "run", Text: "running"}}
	u := newUI(a, b)
	u.taskTerms = map[string]taskTerm{"run": {compID: "c1", session: "pb-test-no-such-session"}}
	u.agentTaskPicker(b.Components[0])
	defer func() {
		for modals.closeTop() {
		}
	}()
	e, ok := u.win.Canvas().Focused().(*switcherEntry)
	if !ok {
		t.Fatalf("focus on %T, want the picker's filter", u.win.Canvas().Focused())
	}
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) // the buttons
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if top := modals.top(); top != nil && top.onRune != nil {
		t.Fatal("Enter on a running task opened the agent options dialog")
	}
	if _, ok := u.taskTerms["run"]; ok {
		t.Fatal("Enter didn't try to go to the task's terminal")
	}
}

func TestAgentTasksDoneMostRecentlyClosedFirst(t *testing.T) {
	ctx := &Context{AgentTasks: []*ContextItem{
		{ID: "old", Text: "old", Done: true, ClosedAt: 100},
		{ID: "legacy", Text: "no time", Done: true},
		{ID: "open", Text: "open"},
		{ID: "new", Text: "new", Done: true, ClosedAt: 200},
	}}
	var ids []string
	for _, it := range agentTasks(ctx) {
		ids = append(ids, it.ID)
	}
	if want := []string{"open", "new", "old", "legacy"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("agentTasks order = %v, want %v", ids, want)
	}
	it := &ContextItem{Text: "x"}
	it.setDone(true)
	if it.ClosedAt == 0 {
		t.Error("setDone(true) did not note the closing time")
	}
	it.setDone(false)
	if it.ClosedAt != 0 || it.Done {
		t.Error("setDone(false) did not reopen the item")
	}
}

// TestAgentPickerLongTextOnlyCreates checks that once the filter text is
// longer than 35 characters the agent task picker stops filtering: an
// existing task the text still matches is no longer offered, and Enter
// adds the text as a new task.
func TestAgentPickerLongTextOnlyCreates(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: t.TempDir()}},
	}
	long := "fix the login page so the session cookie persists"
	b.EnsureContext("c:c1").AgentTasks = []*ContextItem{{ID: "t1", Text: long}}
	u := newUI(a, b)
	u.agentTaskPicker(b.Components[0])
	defer func() {
		for modals.closeTop() {
		}
	}()
	e, ok := u.win.Canvas().Focused().(*switcherEntry)
	if !ok {
		t.Fatalf("focus on %T, want the picker's filter", u.win.Canvas().Focused())
	}
	tasks := func() []*ContextItem { return b.ContextFor("c:c1").AgentTasks }

	// 36 characters of the task's text: it no longer matches, so Enter
	// creates rather than starting the agent on the existing task.
	q := long[:36]
	e.SetText(q)
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if n := len(tasks()); n != 2 || tasks()[1].Text != q {
		t.Fatalf("Enter on %d-char text: %d tasks, want the text added", len(q), n)
	}
	if modals.top() == nil {
		t.Fatal("picker closed after create")
	}

	// The exact text of an existing task isn't offered as a new one.
	e.SetText(long)
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if n := len(tasks()); n != 2 {
		t.Fatalf("Enter on an existing task's text: %d tasks, want 2", n)
	}
}

// TestAgentPickerArmedRowRed checks that while d (delete) or x (kill its
// terminals) asks "Really?" in the agent task picker, the selected row's
// whole background turns red, and goes back once cancelled.
func TestAgentPickerArmedRowRed(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: t.TempDir()}},
	}
	b.EnsureContext("c:c1").AgentTasks = []*ContextItem{{ID: "t1", Text: "first"}, {ID: "t2", Text: "second"}}
	u := newUI(a, b)
	u.agentTaskPicker(b.Components[0])
	defer func() {
		for modals.closeTop() {
		}
	}()
	e, ok := u.win.Canvas().Focused().(*switcherEntry)
	if !ok {
		t.Fatalf("focus on %T, want the picker's filter", u.win.Canvas().Focused())
	}
	red := func() (rows []string) {
		walkObjects(t, u.win.Canvas().Overlays().Top(), func(o fyne.CanvasObject) {
			st, ok := o.(*fyne.Container)
			if !ok || len(st.Objects) != 2 {
				return
			}
			bg, ok := st.Objects[0].(*canvas.Rectangle)
			row, ok2 := st.Objects[1].(*fyne.Container)
			if !ok || !ok2 || len(row.Objects) == 0 {
				return
			}
			if lbl, ok := row.Objects[0].(*widget.Label); ok && lbl.Text != "" && bg.FillColor == armedRowColor {
				rows = append(rows, lbl.Text)
			}
		})
		return rows
	}
	if got := red(); len(got) != 0 {
		t.Fatalf("red rows before arming: %v", got)
	}
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) // the buttons
	for _, r := range []rune{'d', 'x'} {
		e.TypedRune(r)
		if got := red(); len(got) != 1 || !strings.HasPrefix(got[0], armText) || !strings.HasSuffix(got[0], "“first”") {
			t.Fatalf("%c: red rows %v, want just the armed first row", r, got)
		}
		e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
		if got := red(); len(got) != 0 {
			t.Fatalf("%c: red rows after Escape: %v", r, got)
		}
	}
}

func TestDoneLastKeepsBlankItems(t *testing.T) {
	items := []*ContextItem{
		{ID: "old", Done: true, ClosedAt: 100},
		{ID: "blank"},
		{ID: "new", Done: true, ClosedAt: 200},
		{ID: "open", Text: "open"},
	}
	var ids []string
	for _, it := range doneLast(items) {
		ids = append(ids, it.ID)
	}
	if want := []string{"blank", "open", "new", "old"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("doneLast order = %v, want %v", ids, want)
	}
	if items[0].ID != "old" {
		t.Error("doneLast reordered the stored items")
	}
}

// TestAgentPickerButtons checks that typing in the agent task picker
// always filters, the hotkeys' letters included; that Enter on a task
// activates its action buttons, whose keys then act while other letters
// are swallowed; that Escape puts them away so typing goes on (and a
// second Escape closes); and that Enter Enter sends the selected task to
// the agent.
func TestAgentPickerButtons(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	dir := t.TempDir()
	b := &Board{
		path:       filepath.Join(dir, "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: dir}},
	}
	b.Settings.AgentInOSTerminal = true
	b.Settings.AgentTerminalCmd = `printf '%s' "$AGENT_TASK" > task.tmp && mv task.tmp task`
	b.EnsureContext("c:c1").AgentTasks = []*ContextItem{{ID: "t1", Text: "first"}, {ID: "t2", Text: "second"}}
	tasks := func() []*ContextItem { return b.ContextFor("c:c1").AgentTasks }
	u := newUI(a, b)
	defer func() {
		for modals.closeTop() {
		}
	}()
	open := func() *switcherEntry {
		u.agentTaskPicker(b.Components[0])
		e, ok := u.win.Canvas().Focused().(*switcherEntry)
		if !ok {
			t.Fatalf("focus on %T, want the picker's filter", u.win.Canvas().Focused())
		}
		return e
	}
	button := func(text string) *kbButton {
		var found *kbButton
		walkObjects(t, u.win.Canvas().Overlays().Top(), func(o fyne.CanvasObject) {
			if b, ok := o.(*kbButton); ok && b.Text == text {
				found = b
			}
		})
		if found == nil {
			t.Fatalf("no %q button", text)
		}
		return found
	}
	e := open()
	send := button("Send to Claude")
	if !send.Disabled() || !button("Delete").Disabled() {
		t.Fatal("buttons active before Enter")
	}

	// Typing filters, hotkey letters too.
	for _, r := range "dmx e" {
		e.TypedRune(r)
	}
	if e.Text != "dmx e" || len(tasks()) != 2 || tasks()[0].Done || modals.top() == nil {
		t.Fatalf("typing: filter %q, %d tasks, first done %v", e.Text, len(tasks()), tasks()[0].Done)
	}
	e.SetText("")

	// Enter activates the buttons: their keys act, other letters are
	// swallowed.
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if send.Disabled() || button("Delete").Disabled() || modals.top() == nil {
		t.Fatal("Enter didn't activate the buttons")
	}
	e.TypedRune('z')
	e.TypedRune(' ')
	if e.Text != "" || !tasks()[0].Done {
		t.Fatalf("active: filter %q, first done %v", e.Text, tasks()[0].Done)
	}

	// Space locked them again; unlock, then Escape puts them away and typing
	// goes on; a second Escape closes.
	if !send.Disabled() {
		t.Fatal("buttons still active after Space")
	}
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if modals.top() == nil || !send.Disabled() {
		t.Fatal("Escape closed the picker or left the buttons active")
	}
	e.TypedRune(' ')
	e.TypedRune('s')
	if e.Text != " s" {
		t.Fatalf("typing after Escape: %q", e.Text)
	}
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if modals.top() != nil {
		t.Fatal("second Escape didn't close the picker")
	}

	// Enter Enter sends the selected task to the agent.
	e = open()
	e.SetText("sec")
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	top := modals.top()
	if top == nil || top.onKey == nil || top.onRune == nil {
		t.Fatal("agent options dialog not open after Enter Enter")
	}
	top.onKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	var got []byte
	for i := 0; i < 100; i++ {
		var err error
		if got, err = os.ReadFile(filepath.Join(dir, "task")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if want := agentPrompt("second", remoteapi.Extras{}); string(got) != want {
		t.Fatalf("agent got %q, want %q", got, want)
	}
}

// TestAgentPickerRelocksAfterELSpace checks that with the picker's buttons
// unlocked, Done (space) locks them again (so the next key types into the
// filter), while Mark keeps them unlocked.
func TestAgentPickerRelocksAfterELSpace(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	dir := t.TempDir()
	b := &Board{
		path:       filepath.Join(dir, "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: dir}},
	}
	b.EnsureContext("c:c1").AgentTasks = []*ContextItem{{ID: "t1", Text: "first"}}
	u := newUI(a, b)
	u.agentTaskPicker(b.Components[0])
	defer func() {
		for modals.closeTop() {
		}
	}()
	e, ok := u.win.Canvas().Focused().(*switcherEntry)
	if !ok {
		t.Fatalf("focus on %T, want the picker's filter", u.win.Canvas().Focused())
	}
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn}) // unlock
	e.TypedRune('m')
	if e.Text != "" {
		t.Fatalf("m should keep buttons unlocked, filter = %q", e.Text)
	}
	e.TypedRune(' ') // Done: runs, then locks
	e.TypedRune('m') // now typing
	if e.Text != "m" {
		t.Fatalf("buttons still unlocked after space: filter = %q", e.Text)
	}
}
