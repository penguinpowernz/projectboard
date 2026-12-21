package main

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func sowTestUI(t *testing.T) (*ui, *Component, func()) {
	t.Helper()
	a := test.NewApp()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "thing", Path: t.TempDir()}},
	}
	u := newUI(a, b)
	return u, b.Components[0], func() {
		for modals.closeTop() {
		}
		a.Quit()
	}
}

// openTestSoW makes a statement of work called "Test" on c and opens it.
func openTestSoW(t *testing.T, u *ui, c *Component) *sowView {
	t.Helper()
	v := u.createSoW(c, "Test")
	if v == nil {
		t.Fatal("no statement of work made")
	}
	return v
}

const sowTestJSON = `{"description":"Do it","phases":[
	{"name":"One","tasks":["a1","a2","a3"]},
	{"name":"Two","tasks":["b1"]},
	{"name":"Three"}]}`

// dragRow drags row r so the pointer ends at p, as the user would.
func dragRow(r *sowRow, p fyne.Position) {
	ev := &fyne.DragEvent{PointEvent: fyne.PointEvent{AbsolutePosition: p}, Dragged: fyne.NewDelta(0, 1)}
	r.Dragged(ev)
	r.DragEnd()
}

// TestSoWAction checks s on a component's actions is a sub-menu with
// Create (n) and List (l), and nothing else until there are statements of
// work.
func TestSoWAction(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	var sub []keyAction
	for _, a := range u.componentKeyActions(c) {
		if a.key == 's' {
			sub = a.sub
			if a.run != nil && sub == nil {
				t.Fatal("s runs something instead of opening a sub-menu")
			}
		}
	}
	if len(sub) != 5 || sub[0].key != 'n' || sub[1].key != 'l' || sub[2].key != 'o' || sub[3].key != 'i' || sub[4].key != 'p' {
		t.Fatalf("component actions' s has sub-menu %+v, want n, l, o, i and p", sub)
	}
}

// TestSoWImportAndEdit checks the modal shows an imported statement of
// work, saves it with the board, and lets tasks be ignored and deleted
// and phases added and deleted.
func TestSoWImportAndEdit(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	v := openTestSoW(t, u, c)
	if len(v.cards) != 0 || v.sow() == nil || !v.sow().empty() || v.name.Text != "Test" {
		t.Fatal("a new statement of work isn't empty and named")
	}

	s, err := parseSoW([]byte(sowTestJSON))
	if err != nil {
		t.Fatal(err)
	}
	v.replace(s)
	s = v.sow() // the one shown, which took s's content
	if len(v.cards) != 3 || v.desc.Text != "Do it" || len(v.cards[0].rows) != 3 {
		t.Fatalf("not shown: %d cards, description %q", len(v.cards), v.desc.Text)
	}
	if v.summary.Text != "3 phases · 4 tasks" {
		t.Fatalf("summary %q", v.summary.Text)
	}
	if back, err := loadBoard(u.board.path); err != nil || back.ContextFor("c:c1").SoWs[0].Phases[1].Name != "Two" {
		t.Fatalf("not saved with the board: %v", err)
	}

	// Ignore a task with its eye button, then include it again.
	task := s.Phases[0].Tasks[1]
	test.Tap(findButton(v.cards[0].rows[1].content, 0))
	if !task.Ignored || v.summary.Text != "3 phases · 4 tasks · 1 ignored" {
		t.Fatalf("not ignored: %v %q", task.Ignored, v.summary.Text)
	}
	test.Tap(findButton(v.cards[0].rows[1].content, 0))
	if task.Ignored {
		t.Fatal("still ignored")
	}

	// Add a task by typing it into the phase's box.
	v.cards[2].add.SetText("c1")
	v.cards[2].add.OnSubmitted("c1")
	if got := taskTexts(s.Phases[2]); !reflect.DeepEqual(got, []string{"c1"}) {
		t.Fatalf("typed task: %v", got)
	}
	v.cards[2].add.OnSubmitted("   ") // blank: nothing
	if len(s.Phases[2].Tasks) != 1 {
		t.Fatal("blank task added")
	}

	// Tick a task as done with its tick button, then untick it.
	ticked := s.Phases[0].Tasks[0]
	test.Tap(findButton(v.cards[0].rows[0].content, 1))
	if !ticked.Done {
		t.Fatal("not done")
	}
	test.Tap(findButton(v.cards[0].rows[0].content, 1))
	if ticked.Done {
		t.Fatal("still done")
	}

	// Delete a task.
	test.Tap(findButton(v.cards[0].rows[0].content, 4))
	if got := taskTexts(s.Phases[0]); !reflect.DeepEqual(got, []string{"a2", "a3"}) {
		t.Fatalf("after delete: %v", got)
	}

	// Add a phase by hand, then delete the empty one at once.
	v.addPhase()
	if len(s.Phases) != 4 || s.Phases[3].Name != "Phase 4" {
		t.Fatalf("phases %d", len(s.Phases))
	}
	v.deletePhase(s.Phases[3])
	if len(s.Phases) != 3 {
		t.Fatal("empty phase not deleted")
	}
	// One with tasks asks first.
	v.deletePhase(s.Phases[1])
	if len(s.Phases) != 3 {
		t.Fatal("phase with tasks deleted without asking")
	}
	modals.closeTop()

	// The description is typed into, and saved when the modal closes.
	v.desc.SetText("Changed")
	if v.sow().Description != "Changed" || !v.dirty {
		t.Fatal("description not kept")
	}
	modals.closeTop() // the confirm dialog is already closed
	for modals.closeTop() {
	}
	if u.sow != v {
		t.Fatal("closing dialogs left the page")
	}
	u.hideSoWPage()
	if back, _ := loadBoard(u.board.path); back.ContextFor("c:c1").SoWs[0].Description != "Changed" {
		t.Fatal("typed description not saved on close")
	}
}

// findButton finds the nth (from 0) kbButton in obj, in the order they are
// laid out.
func findButton(obj fyne.CanvasObject, n int) *kbButton {
	var found []*kbButton
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		if b, ok := o.(*kbButton); ok {
			found = append(found, b)
			return
		}
		if c, ok := o.(*fyne.Container); ok {
			for _, ch := range c.Objects {
				walk(ch)
			}
		}
	}
	walk(obj)
	if n >= len(found) {
		return nil
	}
	return found[n]
}

// TestSoWDrag checks dragging a task's row to another phase, within its
// own phase and onto an empty phase moves it, and that dropping it where
// it already is changes nothing.
func TestSoWDrag(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	u.win.Resize(fyne.NewSize(1200, 2400))
	v := openTestSoW(t, u, c)
	v.pane.Resize(fyne.NewSize(900, 2300)) // every card in view: no scrolling by the drag
	s, _ := parseSoW([]byte(sowTestJSON))
	v.replace(s)
	s = v.sow()
	drv := fyne.CurrentApp().Driver()
	if v.cards[1].obj.Size().Height == 0 {
		t.Skip("the test driver didn't lay the modal out")
	}
	// The pointer in the lower half of phase card i's i'th row, or just
	// under the card's tasks when it has none.
	below := func(card *sowCard, row int) fyne.Position {
		if row >= len(card.rows) {
			return drv.AbsolutePositionForObject(card.list).AddXY(5, 1)
		}
		r := card.rows[row]
		return drv.AbsolutePositionForObject(r).AddXY(5, r.Size().Height*0.9)
	}
	above := func(card *sowCard, row int) fyne.Position {
		r := card.rows[row]
		return drv.AbsolutePositionForObject(r).AddXY(5, 1)
	}

	// a1 to the start of phase Two.
	dragRow(v.cards[0].rows[0], above(v.cards[1], 0))
	if a, b := taskTexts(s.Phases[0]), taskTexts(s.Phases[1]); !reflect.DeepEqual(a, []string{"a2", "a3"}) || !reflect.DeepEqual(b, []string{"a1", "b1"}) {
		t.Fatalf("to the start of Two: %v %v", a, b)
	}
	// b1 (now the second of Two) onto the empty phase Three.
	dragRow(v.cards[1].rows[1], below(v.cards[2], 0))
	if got := taskTexts(s.Phases[2]); !reflect.DeepEqual(got, []string{"b1"}) {
		t.Fatalf("to the empty phase: %v", got)
	}
	// a2 down past a3, within its phase.
	dragRow(v.cards[0].rows[0], below(v.cards[0], 1))
	if got := taskTexts(s.Phases[0]); !reflect.DeepEqual(got, []string{"a3", "a2"}) {
		t.Fatalf("within a phase: %v", got)
	}
	// a3 dropped right where it is.
	dragRow(v.cards[0].rows[0], above(v.cards[0], 0))
	if got := taskTexts(s.Phases[0]); !reflect.DeepEqual(got, []string{"a3", "a2"}) {
		t.Fatalf("dropped in place: %v", got)
	}
	if v.source.Visible() || v.marker.Visible() || v.drag.taskID != "" {
		t.Fatal("drag indicators left showing")
	}
	// The moves were saved.
	back, err := loadBoard(u.board.path)
	if err != nil {
		t.Fatal(err)
	}
	if got := taskTexts(back.ContextFor("c:c1").SoWs[0].Phases[2]); !reflect.DeepEqual(got, []string{"b1"}) {
		t.Fatalf("moves not saved: %v", got)
	}
}

// pressOverlayButton presses the button labelled text in the topmost
// overlay (a confirm dialog's Yes).
func pressOverlayButton(t *testing.T, u *ui, text string) {
	t.Helper()
	ov := u.win.Canvas().Overlays().Top()
	var find func(o fyne.CanvasObject) *kbButton
	find = func(o fyne.CanvasObject) *kbButton {
		switch x := o.(type) {
		case *kbButton:
			if x.Text == text {
				return x
			}
			return nil
		case *fyne.Container:
			for _, ch := range x.Objects {
				if b := find(ch); b != nil {
					return b
				}
			}
		case fyne.Widget:
			for _, ch := range test.WidgetRenderer(x).Objects() {
				if b := find(ch); b != nil {
					return b
				}
			}
		}
		return nil
	}
	b := find(ov)
	if b == nil {
		t.Fatalf("no %q button in the top overlay", text)
	}
	test.Tap(b)
}

// TestSoWImportDialog checks that bad JSON leaves the dialog open with the
// problem shown, and that good JSON replaces an existing statement of
// work's content (not its name) only once confirmed.
func TestSoWImportDialog(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	v := openTestSoW(t, u, c)
	open := len(modals.open)

	imp := v.importDialog()
	if len(modals.open) != open+1 {
		t.Fatal("no import dialog")
	}
	imp.text.SetText(`{"phases": [`)
	imp.do()
	if imp.problem.Text == "" || len(modals.open) != open+1 || !v.sow().empty() {
		t.Fatalf("bad JSON: problem %q, %d dialogs, sow %v", imp.problem.Text, len(modals.open), v.sow())
	}
	imp.text.SetText(sowTestJSON) // typing clears the problem
	if imp.problem.Text != "" {
		t.Fatal("problem still shown after the text changed")
	}
	imp.do()
	if len(modals.open) != open || len(v.cards) != 3 || v.desc.Text != "Do it" {
		t.Fatalf("good JSON: %d dialogs, %d cards", len(modals.open), len(v.cards))
	}

	// With one there already, importing asks first.
	imp = v.importDialog()
	imp.text.SetText(`{"description":"Other","phases":[{"name":"Only"}]}`)
	imp.do()
	if len(v.cards) != 3 || len(modals.open) != open+2 {
		t.Fatalf("replaced without asking: %d cards, %d dialogs", len(v.cards), len(modals.open))
	}
	pressOverlayButton(t, u, "No")
	if len(v.cards) != 3 || v.sow().Description != "Do it" {
		t.Fatal("replaced after No")
	}
	imp.do()
	pressOverlayButton(t, u, "Yes")
	if len(v.cards) != 1 || v.desc.Text != "Other" || len(modals.open) != open {
		t.Fatalf("not replaced after Yes: %d cards, %q, %d dialogs", len(v.cards), v.desc.Text, len(modals.open))
	}

	// The name is kept through an import.
	if v.sow().Name != "Test" || v.name.Text != "Test" {
		t.Fatalf("name lost on import: %q", v.sow().Name)
	}
}

// TestSoWAutoScroll checks the list scrolls while a task is dragged by its
// bottom or top edge, and not while the pointer is in the middle.
func TestSoWAutoScroll(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	v := openTestSoW(t, u, c)
	var tasks []string
	for i := 0; i < 40; i++ {
		tasks = append(tasks, "task")
	}
	s := &SoW{}
	p := s.AddPhase("Long")
	for _, x := range tasks {
		p.AddTask(x)
	}
	v.replace(s)
	drv := fyne.CurrentApp().Driver()
	top := drv.AbsolutePositionForObject(v.scroll).Y
	bottom := top + v.scroll.Size().Height
	if v.scroll.Content.MinSize().Height <= v.scroll.Size().Height {
		t.Fatal("list doesn't need scrolling")
	}
	v.autoScroll((top + bottom) / 2)
	if v.scroll.Offset.Y != 0 {
		t.Fatal("scrolled with the pointer in the middle")
	}
	v.autoScroll(bottom - 1)
	down := v.scroll.Offset.Y
	if down <= 0 {
		t.Fatal("didn't scroll down by the bottom edge")
	}
	v.autoScroll(top + 1)
	if v.scroll.Offset.Y >= down {
		t.Fatal("didn't scroll up by the top edge")
	}
	for i := 0; i < 1000; i++ {
		v.autoScroll(top)
	}
	if v.scroll.Offset.Y != 0 {
		t.Fatalf("scrolled past the top: %v", v.scroll.Offset.Y)
	}
}

// TestSoWSaveOnExit checks text typed into an open modal is saved when the
// app exits with it still open, and the paste button refuses a huge
// clipboard.
func TestSoWSaveOnExit(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	v := openTestSoW(t, u, c)
	if u.sow != v {
		t.Fatal("open page not tracked")
	}
	v.desc.SetText("typed, never blurred")
	u.sowSaveOnExit()
	back, err := loadBoard(u.board.path)
	if err != nil || back.ContextFor("c:c1") == nil || back.ContextFor("c:c1").SoWs[0].Description != "typed, never blurred" {
		t.Fatalf("not saved on exit: %v", err)
	}

	imp := v.importDialog()
	u.app.Clipboard().SetContent(strings.Repeat("x", sowMaxJSONBytes+1))
	pressOverlayButton(t, u, "Paste clipboard")
	if imp.text.Text != "" || imp.problem.Text == "" {
		t.Fatalf("huge clipboard loaded: %d bytes, problem %q", len(imp.text.Text), imp.problem.Text)
	}
	u.app.Clipboard().SetContent(sowTestJSON)
	pressOverlayButton(t, u, "Paste clipboard")
	if imp.text.Text != sowTestJSON {
		t.Fatal("clipboard not pasted")
	}

	for modals.closeTop() {
	}
	u.hideSoWPage()
	if u.sow != nil || !u.root.Visible() || u.sowPane.Visible() {
		t.Fatal("left page still tracked or board hidden")
	}
}

// TestSoWPromptDialog checks the sub-menu's AI prompt action shows the
// prompt and copies it.
func TestSoWPromptDialog(t *testing.T) {
	u, _, done := sowTestUI(t)
	defer done()
	open := len(modals.open)
	u.sowPromptDialog()
	if len(modals.open) != open+1 {
		t.Fatalf("prompt dialog not shown: %d dialogs, was %d", len(modals.open), open)
	}
	u.app.Clipboard().SetContent("")
	pressOverlayButton(t, u, "Copy prompt")
	if got := u.app.Clipboard().Content(); got != sowAIPrompt() {
		t.Fatalf("copied %q", got)
	}
	pressOverlayButton(t, u, "Close")
	if len(modals.open) != open {
		t.Fatal("prompt dialog not closed")
	}
	for modals.closeTop() {
	}
}

// TestSoWPageNav checks the SoW page takes the window, Esc goes back to the
// board (also from a focused entry), and switching view leaves it.
func TestSoWPageNav(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	v := openTestSoW(t, u, c)
	if u.root.Visible() || !u.sowPane.Visible() {
		t.Fatal("page not shown full-window")
	}
	v.desc.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if u.sow != nil || !u.root.Visible() || u.sowPane.Visible() {
		t.Fatal("Esc in an entry did not go back")
	}
	openTestSoW(t, u, c)
	u.win.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if u.sow != nil || !u.root.Visible() {
		t.Fatal("Esc did not go back")
	}
	openTestSoW(t, u, c)
	u.setView(viewGraph)
	if u.sow != nil || !u.root.Visible() {
		t.Fatal("switching view left the page open")
	}
}

// TestSoWPauseAndBatchChecks checks "Pause between phases" is ticked by
// default, and that it and a phase's batch tick save when toggled.
func TestSoWPauseAndBatchChecks(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	v := openTestSoW(t, u, c)
	s, err := parseSoW([]byte(sowTestJSON))
	if err != nil {
		t.Fatal(err)
	}
	v.replace(s)
	if !v.pause.Checked {
		t.Fatal("pause between phases isn't ticked by default")
	}
	v.pause.SetChecked(false)
	if !v.sow().NoPhasePause || v.sow().pausesBetween() {
		t.Fatal("unticking pause didn't set NoPhasePause")
	}
	if len(v.cards) != 3 {
		t.Fatalf("%d cards", len(v.cards))
	}
	chk := findCheck(t, v.cards[0].obj, "Send phase as one prompt (uses subagents)")
	if chk == nil || chk.Checked {
		t.Fatal("phase has no unticked batch check")
	}
	chk.SetChecked(true)
	if !v.sow().Phases[0].Batch || v.sow().Phases[1].Batch {
		t.Fatal("ticking batch didn't set only that phase's Batch")
	}
	b2, err := loadBoard(u.board.path)
	if err != nil {
		t.Fatal(err)
	}
	if got := b2.ContextFor(v.key).FindSoW(v.id); got == nil || !got.NoPhasePause || !got.Phases[0].Batch {
		t.Fatal("toggles weren't saved")
	}
	// reopened, the page shows the saved state
	v = u.showSoWPage(c, v.id)
	if v.pause.Checked || !findCheck(t, v.cards[0].obj, "Send phase as one prompt (uses subagents)").Checked {
		t.Fatal("reopened page lost the toggles")
	}
}

func findCheck(t *testing.T, o fyne.CanvasObject, text string) *widget.Check {
	var found *widget.Check
	walkObjects(t, o, func(o fyne.CanvasObject) {
		if c, ok := o.(*widget.Check); ok && c.Text == text {
			found = c
		}
	})
	return found
}

// TestSoWEndPromptAccordion checks the end-of-phase task is collapsed by
// default and saved as typed.
func TestSoWEndPromptAccordion(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	v := openTestSoW(t, u, c)
	if len(v.endAcc.Items) != 1 || v.endAcc.Items[0].Open {
		t.Fatal("end-of-phase accordion isn't collapsed")
	}
	v.endText.SetText("Review the code")
	v.endText.FocusLost()
	if v.sow().EndPrompt != "Review the code" || v.dirty {
		t.Fatalf("end prompt %q, dirty %v", v.sow().EndPrompt, v.dirty)
	}
	v = u.showSoWPage(c, v.id)
	if v.endText.Text != "Review the code" {
		t.Fatal("end prompt not shown on reopening")
	}
}

// TestSoWModelsAndReset checks the SoW and phase pickers store their
// choices and Reset phases copies the SoW's to every phase.
func TestSoWModelsAndReset(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	u.board.Settings.AgentCmd = "claude"
	v := openTestSoW(t, u, c)
	s, _ := parseSoW([]byte(sowTestJSON))
	v.replace(s)
	v = u.showSoWPage(c, v.id) // rebuilt with the agent's models
	if v.picker == nil || v.picker.model == nil || len(v.picker.cfg.Models) < 2 {
		t.Skip("agent offers no models")
	}
	v.picker.model.SetSelectedIndex(1)
	want := v.picker.choice()
	if want.Model == "" || v.sow().Model != want.Model {
		t.Fatalf("SoW model %q, want %q", v.sow().Model, want.Model)
	}
	if v.sow().Phases[0].Model != "" {
		t.Fatal("changing the SoW's model changed a phase")
	}
	var reset *kbButton
	walkObjects(t, v.pane, func(o fyne.CanvasObject) {
		if b, ok := o.(*kbButton); ok && b.Text == "Reset phases" {
			reset = b
		}
	})
	if reset == nil {
		t.Fatal("no Reset phases button")
	}
	v.sow().Phases[1].Model, v.sow().Phases[1].Effort = "other", "high"
	test.Tap(reset)
	for _, p := range v.sow().Phases {
		if p.Model != want.Model || p.Effort != want.Effort {
			t.Fatalf("phase %q has %q/%q after reset, want %q/%q", p.Name, p.Model, p.Effort, want.Model, want.Effort)
		}
	}
}

// TestSoWEditTaskCtrlN checks Ctrl+N in the Task and Details boxes saves
// the task and closes the dialog.
func TestSoWEditTaskCtrlN(t *testing.T) {
	for _, box := range []string{"text", "desc"} {
		t.Run(box, func(t *testing.T) {
			u, c, done := sowTestUI(t)
			defer done()
			v := openTestSoW(t, u, c)
			s, _ := parseSoW([]byte(sowTestJSON))
			v.replace(s)
			task := v.sow().Phases[0].Tasks[0]
			ed := v.editTask(task)
			e := ed.text
			if box == "desc" {
				e = ed.desc
			}
			ed.text.SetText("renamed")
			ed.desc.SetText("more")
			e.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyN, Modifier: fyne.KeyModifierShortcutDefault})
			if modals.top() != nil {
				t.Fatal("dialog still open")
			}
			if task.Text != "renamed" || task.Description != "more" {
				t.Fatalf("task not saved: %q / %q", task.Text, task.Description)
			}
		})
	}
}

// TestSoWPhaseDoneAndPlay checks a phase's Done tick saves and is shown on
// reopening, and its play button is only enabled while there is work left.
func TestSoWPhaseDoneAndPlay(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	v := openTestSoW(t, u, c)
	s, err := parseSoW([]byte(sowTestJSON))
	if err != nil {
		t.Fatal(err)
	}
	v.replace(s)
	if v.cards[0].play.Disabled() || !v.cards[2].play.Disabled() {
		t.Fatalf("play enabled: phase with tasks disabled=%v, empty phase disabled=%v",
			v.cards[0].play.Disabled(), v.cards[2].play.Disabled())
	}
	chk := v.cards[0].done
	if chk == nil || chk.Checked {
		t.Fatal("phase has no unticked Done check")
	}
	chk.SetChecked(true)
	if !v.sow().Phases[0].Done || v.sow().Phases[1].Done {
		t.Fatal("ticking Done didn't set only that phase's Done")
	}
	if v.cards[0].play.Disabled() == v.sow().phasePlayable(v.sow().Phases[0]) {
		t.Fatal("play button out of step with phasePlayable after ticking Done")
	}
	b2, err := loadBoard(u.board.path)
	if err != nil {
		t.Fatal(err)
	}
	if got := b2.ContextFor(v.key).FindSoW(v.id); got == nil || !got.Phases[0].Done {
		t.Fatal("Done wasn't saved")
	}
	v = u.showSoWPage(c, v.id)
	if !v.cards[0].done.Checked || v.cards[1].done.Checked {
		t.Fatal("reopened page lost the Done tick")
	}
}
