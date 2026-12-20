package main

import (
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
)

// TestInfoPageLock checks that the component page's action keys do
// nothing until Ctrl+T unlocks them, and that the page closes when its
// component is removed.
func TestInfoPageLock(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "thing", Path: "/tmp/x y"}},
	}
	u := newUI(a, b)
	c := b.Components[0]
	u.showInfoPage(c)
	if !u.info.visible() || u.root.Visible() {
		t.Fatal("page not shown over the board")
	}

	// Copy path isn't among the page's actions: the button by the path
	// copies it (task 63).
	if _, ok := u.info.keys['c']; ok {
		t.Fatal("copy path is still an action on the page")
	}
	u.info.copyPath()
	if got := a.Clipboard().Content(); got != c.Path {
		t.Fatalf("clipboard %q after copy, want %q", got, c.Path)
	}

	u.info.typedRune('e') // edit, while locked
	if modals.top() != nil {
		t.Fatal("action ran while locked")
	}
	u.info.toggleLock()
	u.info.typedRune('e')
	if modals.top() == nil {
		t.Fatal("unlocked e opened no dialog")
	}

	// Running an action locks the page again (task 48).
	if u.info.unlocked {
		t.Fatal("still unlocked after running an action")
	}
	u.info.typedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	u.info.typedRune('e')
	if modals.top() != nil {
		t.Fatal("second action ran without unlocking again")
	}

	// So does an action that opens a dialog (a, the agent task picker);
	// the dialog then has Esc, and the page stays locked.
	u.info.toggleLock()
	u.info.typedRune('a')
	if u.info.unlocked {
		t.Fatal("still unlocked after a")
	}
	if modals.top() == nil {
		t.Fatal("a opened no dialog")
	}
	u.info.typedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if modals.top() != nil || !u.info.visible() {
		t.Fatal("Esc should close the dialog and stay on the page")
	}

	// Esc while unlocked locks rather than going back.
	u.info.toggleLock()
	u.info.typedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if u.info.unlocked || !u.info.visible() {
		t.Fatal("Esc while unlocked should lock and stay on the page")
	}

	// Clicking a button (its press, as the key uses) locks too, here
	// Edit, which opens a dialog.
	u.info.toggleLock()
	u.info.keys['e']()
	if u.info.unlocked {
		t.Fatal("still unlocked after clicking Edit")
	}
	if modals.top() == nil {
		t.Fatal("Edit opened no dialog")
	}
	u.info.typedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})

	// Leaving the page unlocked and coming back shows it locked.
	u.info.toggleLock()
	u.hideInfoPage()
	u.showInfoPage(c)
	if u.info.unlocked {
		t.Fatal("page unlocked on return")
	}

	// The lists are stacked reminders first, then notes (task 64).
	if got := u.info.sections[0].title + "," + u.info.sections[1].title; got != "Reminders,Notes" {
		t.Fatalf("first sections %s, want Reminders,Notes", got)
	}
	var agent *ctxSection
	for _, s := range u.info.sections {
		if s.key == 'a' {
			agent = s
		}
	}
	if !u.info.addItem(agent, "do it") {
		t.Fatal("adding an agent task failed")
	}
	if n := len(b.ContextFor("c:c1").AgentTasks); n != 1 {
		t.Fatalf("%d agent tasks, want 1", n)
	}

	b.RemoveComponent("c1")
	u.refresh()
	if u.info.visible() || !u.root.Visible() {
		t.Fatal("page still shown after its component was removed")
	}
}

// TestReadmeModalKeys checks that p on a component's actions grid
// opens its README in a modal, and that p there opens the component page.
func TestReadmeModalKeys(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	dir := t.TempDir()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: dir}},
	}
	u := newUI(a, b)
	c := b.Components[0]

	u.componentActions(c)
	grid := modals.top()
	if grid == nil || !grid.onRune('p') {
		t.Fatal("p not taken by the actions grid")
	}
	readme := modals.top()
	if readme == nil || readme == grid {
		t.Fatal("no README modal open")
	}
	if !readme.onRune('p') {
		t.Fatal("p not taken by the README modal")
	}
	if modals.top() != nil {
		t.Fatal("README modal still open after p")
	}
	if !u.info.visible() || u.info.compID != c.ID {
		t.Fatal("component page not shown after p")
	}
	u.hideInfoPage()
}

// TestInfoPageTerminals checks that the component page lists the
// component's running terminals in a card heading the third column, and
// hides the card when it has none.
func TestInfoPageTerminals(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path: filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{
			{ID: "c1", Name: "one", Path: t.TempDir()},
			{ID: "c2", Name: "two", Path: t.TempDir()},
		},
	}
	u := newUI(a, b)
	c := b.Components[0]
	u.showInfoPage(c)
	p := u.info
	// Let the page's own ask of tmux (showInfoPage) land first, so it
	// doesn't replace the panes set below with the machine's real ones.
	for i := 0; i < 300 && u.taskTermsBusy; i++ {
		time.Sleep(10 * time.Millisecond)
	}

	p.setTermPanes(nil)
	if p.termCard.Visible() {
		t.Fatal("terminals card shown with no terminals running")
	}

	p.setTermPanes([]tmuxPane{
		{Session: tabSession("c1", 2), PWD: c.Path, Command: "claude", Title: "fix it"},
		{Session: tabSession("c1", 1), PWD: c.Path, Command: "bash"},
		{Session: tabSession("c2", 1), PWD: "/", Command: "vim"},
		{Session: "other", PWD: "/", Command: "top"},
	})
	if !p.termCard.Visible() {
		t.Fatal("terminals card hidden with terminals running")
	}
	var got []string
	for _, o := range p.termList.Objects {
		got = append(got, o.(*kbButton).Text)
	}
	want := []string{"#1  ·  idle (bash)", "#2  ·  fix it  ·  running claude"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("terminals card lists %q, want %q", got, want)
	}

	// The card follows the panes tmux reports, via setTaskTerms.
	u.setTaskTerms([]tmuxPane{{Session: tabSession("c2", 1), Command: "vim"}})
	if p.termCard.Visible() {
		t.Fatal("terminals card still shown once the component's terminals ended")
	}
}

// TestInfoPageCardHeight checks that the third column's context cards are
// half as tall again as their content needs.
func TestInfoPageCardHeight(t *testing.T) {
	r := canvas.NewRectangle(nil)
	r.SetMinSize(fyne.NewSize(40, 100))
	l := &tallLayout{scale: infoCardHeight}
	if got := l.MinSize([]fyne.CanvasObject{r}); got.Height != 150 || got.Width != 40 {
		t.Fatalf("tall card min size %v, want 40x150", got)
	}
}

// TestCollapseLayout checks the list area asks for no space while empty.
func TestCollapseLayout(t *testing.T) {
	r := canvas.NewRectangle(nil)
	r.SetMinSize(fyne.NewSize(40, 100))
	empty := true
	l := &collapseLayout{empty: func() bool { return empty }}
	if got := l.MinSize([]fyne.CanvasObject{r}); got.Height != 0 {
		t.Fatalf("empty min size %v, want zero", got)
	}
	empty = false
	if got := l.MinSize([]fyne.CanvasObject{r}); got.Height != 100 {
		t.Fatalf("filled min size %v, want 100 high", got)
	}
}
