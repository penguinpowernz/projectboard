package main

import (
	"testing"

	"fyne.io/fyne/v2"
)

// TestGraphBarTerminalSubMenu checks that t on a component's action bar
// shows the Terminal sub-menu (t embedded, o OS terminal) rather than
// running anything, and that Escape goes back to the component's actions
// with the node still selected.
func TestGraphBarTerminalSubMenu(t *testing.T) {
	u, _ := armTestUI(t)
	g := u.graph
	g.Select(graphNode(t, g, "c:c1"))

	g.TypedRune('t')
	if !g.barSub || g.sel == nil {
		t.Fatalf("t: barSub %v, selected %v; want the sub-menu on c1", g.barSub, g.sel != nil)
	}
	for _, k := range []rune{'t', 'o'} {
		if _, ok := g.barKeys[k]; !ok {
			t.Errorf("sub-menu has no %q", k)
		}
	}
	if _, ok := g.barKeys['f']; ok {
		t.Error("sub-menu still has the component's f (folder)")
	}

	g.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if g.barSub || g.sel == nil || g.sel.id != "c:c1" {
		t.Fatalf("Escape: barSub %v, want c1's own actions back", g.barSub)
	}
	if _, ok := g.barKeys['f']; !ok {
		t.Error("component actions not back after Escape")
	}

	g.TypedRune('t')
	g.TypedRune('t') // embedded terminal: the bar stays until empty space is clicked
	if u.cpage.compID != "c1" {
		t.Fatal("t t did not run the embedded terminal action")
	}
	if g.sel == nil {
		t.Fatal("using an action closed the bar; only a click on empty space should")
	}
}

// TestActionGridTerminalSubMenu checks that t on a component's actions
// grid replaces it with the Terminal sub-menu's grid.
func TestActionGridTerminalSubMenu(t *testing.T) {
	u, b := armTestUI(t)
	closed := 0
	u.showActionGrid("one", "c:c1", NewPathLabel("/tmp/a"), u.componentKeyActions(b.Components[0]), func() { closed++ })
	first := modals.top()
	if first == nil || !first.onRune('t') {
		t.Fatal("t not taken by the actions grid")
	}
	sub := modals.top()
	if sub == nil || sub == first {
		t.Fatal("no sub-menu grid after t")
	}
	if closed != 0 {
		t.Fatalf("onClosed ran %d times opening the sub-menu", closed)
	}
	if sub.onRune('f') {
		t.Error("sub-menu grid took f (folder), a top-level action")
	}
	modals.closeTop()
	if closed != 1 {
		t.Fatalf("onClosed ran %d times closing the sub-menu, want 1", closed)
	}
}
