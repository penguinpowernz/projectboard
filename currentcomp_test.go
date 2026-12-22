package main

import (
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

// glassTop is the glass modal on top of the modal stack, or nil.
func glassTop() *glassModal {
	if top := modals.top(); top != nil {
		g, _ := top.d.(*glassModal)
		return g
	}
	return nil
}

func closeAllModals(t *testing.T) {
	t.Cleanup(func() {
		for modals.closeTop() {
		}
	})
}

// TestCurrentComponentFollowsSelection checks that the current component
// is the last one selected, wherever: on the graph, as a context (card,
// sidebar), or by opening its page; selecting a project leaves it be.
func TestCurrentComponentFollowsSelection(t *testing.T) {
	u, b := armTestUI(t)
	if u.currentComponent() != nil {
		t.Fatal("a current component before anything was selected")
	}
	u.graph.Select(graphNode(t, u.graph, "c:c1"))
	if c := u.currentComponent(); c == nil || c.ID != "c1" {
		t.Fatalf("after selecting c1 on the graph: current %v", c)
	}
	u.showContext("c:c2", false) // e.g. a card clicked
	if c := u.currentComponent(); c == nil || c.ID != "c2" {
		t.Fatalf("after c2's context: current %v", c)
	}
	b.Projects = append(b.Projects, &Project{ID: "p1", Name: "Proj"})
	u.showContext("p:p1", false)
	if c := u.currentComponent(); c == nil || c.ID != "c2" {
		t.Fatalf("a project's context changed the current component to %v", c)
	}
	u.showInfoPage(b.Components[0])
	if c := u.currentComponent(); c == nil || c.ID != "c1" {
		t.Fatalf("after opening c1's page: current %v", c)
	}
	b.Components = b.Components[1:] // c1 removed
	if c := u.currentComponent(); c != nil {
		t.Fatalf("removed component still current: %v", c.ID)
	}
}

// TestCtrlGShowsCurrentActions checks that Ctrl+G shows the current
// component's actions in the glass modal, whose keys work as on the graph
// bar (t opens the Terminal sub-menu, Escape goes back, p opens the page),
// that Ctrl+G again closes it, and that it does nothing with no current
// component.
func TestCtrlGShowsCurrentActions(t *testing.T) {
	u, b := armTestUI(t)
	closeAllModals(t)
	u.currentComponentActions()
	if modals.top() != nil {
		t.Fatal("Ctrl+G opened something with no current component")
	}

	u.showContext("c:c1", false)
	u.currentComponentActions()
	g := glassTop()
	if g == nil {
		t.Fatal("Ctrl+G did not open the glass modal")
	}
	if u.win.Canvas().Overlays().Top() != fyne.CanvasObject(g.pane) {
		t.Fatal("glass modal not on the window's overlays")
	}
	top := modals.top()
	if top.ctxKey != "c:c1" {
		t.Errorf("ctxKey %q, want c:c1", top.ctxKey)
	}

	u.currentComponentActions() // Ctrl+G again closes it
	if modals.top() != nil || g.shown {
		t.Fatal("Ctrl+G again did not close the glass modal")
	}

	u.currentComponentActions()
	top = modals.top()
	if !top.onRune('t') || glassTop() == nil {
		t.Fatal("t closed the modal rather than opening the Terminal sub-menu")
	}
	if top.onRune('f') {
		t.Error("sub-menu took f (folder), a top-level action")
	}
	if !top.onKey(&fyne.KeyEvent{Name: fyne.KeyEscape}) || glassTop() == nil {
		t.Fatal("Escape in the sub-menu did not go back")
	}
	if !top.onRune('p') {
		t.Fatal("p not taken")
	}
	readme := modals.top()
	if readme == nil || !readme.onRune('p') {
		t.Fatal("p did not open the README modal, or p again was not taken")
	}
	if !u.info.visible() || u.info.compID != b.Components[0].ID {
		t.Fatal("p, p did not open c1's page")
	}
}

// TestCtrlGHeader checks that the glass modal's header shows the
// component's name (not its project's) in big letters.
func TestCtrlGHeader(t *testing.T) {
	a := test.NewApp()
	t.Cleanup(a.Quit)
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Projects:   []*Project{{ID: "p1", Name: "Big Project"}},
		Components: []*Component{{ID: "c1", Name: "one", Path: "/tmp/a", ProjectID: "p1"}},
	}
	u := newUI(a, b)
	closeAllModals(t)
	u.showContext("c:c1", false)
	u.currentComponentActions()
	if glassTop() == nil {
		t.Fatal("no glass modal")
	}
	found := false
	walkObjects(t, u.win.Canvas().Overlays().Top(), func(o fyne.CanvasObject) {
		if txt, ok := o.(*canvas.Text); ok && txt.Text == "one" && txt.TextSize > theme.TextHeadingSize() {
			found = true
		}
	})
	if !found {
		t.Fatal("component name not shown in big letters")
	}
}

// TestCtrlGInTerminal checks that Ctrl+G works from inside a terminal,
// which takes all keys while focused.
func TestCtrlGInTerminal(t *testing.T) {
	u, c, set := termPageTestUI(t)
	closeAllModals(t)
	u.showTermSet(c, set)
	set.list[0].Term.TypedShortcut(currentComponentShortcut)
	if glassTop() == nil {
		t.Fatal("Ctrl+G in a terminal did not show the current component's actions")
	}
}

func TestTopAnchorY(t *testing.T) {
	if y := topAnchorY(1000, 200); y != 120 {
		t.Fatalf("got %v want 120", y)
	}
	if y := topAnchorY(1000, 950); y != 50 {
		t.Fatalf("clamp: got %v want 50", y)
	}
	if y := topAnchorY(500, 900); y != 0 {
		t.Fatalf("tall: got %v want 0", y)
	}
}
