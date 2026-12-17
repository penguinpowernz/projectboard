package main

import (
	"path/filepath"
	"testing"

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
