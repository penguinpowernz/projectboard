package main

import (
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func armTestUI(t *testing.T) (*ui, *Board) {
	t.Helper()
	a := test.NewApp()
	t.Cleanup(a.Quit)
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: "/tmp/a"}, {ID: "c2", Name: "two", Path: "/tmp/b"}},
	}
	u := newUI(a, b)
	u.setView(viewGraph)
	// The test driver runs the animation's ticks on its own goroutine, so
	// stop it: the test drives the graph directly.
	u.graph.Stop()
	u.refresh()
	return u, b
}

func graphNode(t *testing.T, g *GraphView, id string) *gnode {
	t.Helper()
	for _, n := range g.nodes {
		if n.id == id {
			return n
		}
	}
	t.Fatalf("no node %s on the graph", id)
	return nil
}

func hasComponent(b *Board, id string) bool {
	for _, c := range b.Components {
		if c.ID == id {
			return true
		}
	}
	return false
}

func checkArmed(t *testing.T, ab *armButton, want bool, normal string) {
	t.Helper()
	if ab == nil {
		if want {
			t.Fatal("nothing armed")
		}
		return
	}
	if ab.armed != want {
		t.Fatalf("armed = %v, want %v", ab.armed, want)
	}
	if want && (ab.b.Text != armText || ab.b.Importance != widget.DangerImportance) {
		t.Fatalf("armed button shows %q (importance %v), want %q in red", ab.b.Text, ab.b.Importance, armText)
	}
	if !want && (ab.b.Text != normal || ab.b.Importance == widget.DangerImportance) {
		t.Fatalf("disarmed button shows %q (importance %v), want %q", ab.b.Text, ab.b.Importance, normal)
	}
}

// The graph's action bar asks "Really?" in place before removing: Escape
// and Backspace only disarm (the node stays selected), another node resets
// it, and Enter or the key again confirms without any dialog.
func TestGraphRemoveArms(t *testing.T) {
	u, b := armTestUI(t)
	g := u.graph
	n := graphNode(t, g, "c:c1")

	for _, cancel := range []fyne.KeyName{fyne.KeyEscape, fyne.KeyBackspace} {
		g.Select(n)
		g.TypedRune('r')
		ab := g.armed
		checkArmed(t, ab, true, "")
		if modals.top() != nil {
			t.Fatal("a confirm dialog opened")
		}
		g.TypedKey(&fyne.KeyEvent{Name: cancel})
		checkArmed(t, ab, false, "Remove")
		if g.armed != nil || g.sel != n {
			t.Fatalf("%s: armed %v, selection %v; want disarmed with the node still selected", cancel, g.armed, g.sel)
		}
	}

	// Another key disarms rather than confirming.
	g.TypedRune('r')
	ab := g.armed
	g.TypedRune('x')
	checkArmed(t, ab, false, "Remove")

	// Selecting another node drops the arm.
	g.TypedRune('r')
	g.Select(graphNode(t, g, "c:c2"))
	if g.armed != nil {
		t.Fatal("still armed after selecting another node")
	}
	g.Select(n)
	if g.armed != nil {
		t.Fatal("came back armed")
	}

	// Enter confirms.
	g.TypedRune('r')
	g.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if hasComponent(b, "c1") {
		t.Fatal("Enter on Really? didn't remove the component")
	}
	if modals.top() != nil {
		t.Fatal("a dialog is open")
	}

	// The key again confirms too.
	g.Select(graphNode(t, g, "c:c2"))
	g.TypedRune('r')
	g.TypedRune('R') // Caps Lock: still the same key
	if hasComponent(b, "c2") {
		t.Fatal("r on Really? didn't remove the component")
	}
}

// The component actions grid (double-click on the graph) asks in place
// too: Escape disarms without closing the grid, Enter removes.
func TestActionGridRemoveArms(t *testing.T) {
	u, b := armTestUI(t)
	c := b.Components[0]
	u.componentActions(c)
	top := modals.top()
	if top == nil || top.onKey == nil {
		t.Fatal("no actions grid open")
	}
	esc := &fyne.KeyEvent{Name: fyne.KeyEscape}
	if top.onKey(esc) {
		t.Fatal("Escape taken with nothing armed")
	}

	for _, cancel := range []fyne.KeyName{fyne.KeyEscape, fyne.KeyBackspace} {
		if !top.onRune('r') {
			t.Fatal("r not taken by the grid")
		}
		if modals.top() != top {
			t.Fatal("arming changed the open dialogs")
		}
		if !top.onKey(&fyne.KeyEvent{Name: cancel}) {
			t.Fatalf("%s not taken while armed", cancel)
		}
		if modals.top() != top || !hasComponent(b, c.ID) {
			t.Fatalf("%s closed the grid or removed the component", cancel)
		}
	}

	top.onRune('r')
	if !top.onKey(&fyne.KeyEvent{Name: fyne.KeyEnter}) {
		t.Fatal("Enter not taken while armed")
	}
	if hasComponent(b, c.ID) {
		t.Fatal("Enter on Really? didn't remove the component")
	}
	if modals.top() != nil {
		t.Fatal("grid still open after removing")
	}
}
