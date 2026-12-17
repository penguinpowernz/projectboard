package main

import (
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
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

	u.info.typedRune('c') // copy path, while locked
	if got := a.Clipboard().Content(); got == c.Path {
		t.Fatal("action ran while locked")
	}
	u.info.toggleLock()
	u.info.typedRune('c')
	if got := a.Clipboard().Content(); got != c.Path {
		t.Fatalf("clipboard %q after unlocked c, want %q", got, c.Path)
	}

	// Running an action locks the page again (task 48).
	if u.info.unlocked {
		t.Fatal("still unlocked after running an action")
	}
	a.Clipboard().SetContent("")
	u.info.typedRune('c')
	if got := a.Clipboard().Content(); got != "" {
		t.Fatal("second action ran without unlocking again")
	}

	// So does an action that opens a dialog (Shift+A, the agent task
	// picker); the dialog then has Esc, and the page stays locked.
	u.info.toggleLock()
	u.info.typedRune('A')
	if u.info.unlocked {
		t.Fatal("still unlocked after Shift+A")
	}
	if modals.top() == nil {
		t.Fatal("Shift+A opened no dialog")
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

	if !u.info.addItem(u.info.sections[0], "do it") {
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
