package main

import (
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

// drawerBoard is a board with one project and two components for the
// context drawer tests.
func drawerBoard(t *testing.T) *Board {
	return &Board{
		path:     filepath.Join(t.TempDir(), "board.json"),
		Projects: []*Project{{ID: "p1", Name: "proj"}},
		Components: []*Component{
			{ID: "c1", Name: "one", Path: t.TempDir(), ProjectID: "p1"},
			{ID: "c2", Name: "two", Path: t.TempDir()},
		},
	}
}

// TestContextDrawerStateKept checks that the drawer's open/closed state is
// the user's toggle alone and is kept across restarts.
func TestContextDrawerStateKept(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := drawerBoard(t)

	u := newUI(a, b)
	if u.ctx.pane.Visible() {
		t.Fatal("drawer open on first start")
	}
	u.toggleContextDrawer()
	if !u.ctx.pane.Visible() || !a.Preferences().Bool(contextDrawerPref) {
		t.Fatal("toggle didn't open the drawer and save it")
	}
	if u2 := newUI(a, b); !u2.ctx.pane.Visible() {
		t.Fatal("open drawer not restored on restart")
	}
	u.toggleContextDrawer()
	if u.ctx.pane.Visible() || a.Preferences().Bool(contextDrawerPref) {
		t.Fatal("toggle didn't close the drawer and save it")
	}
	if u2 := newUI(a, b); u2.ctx.pane.Visible() {
		t.Fatal("closed drawer opened on restart")
	}
}

// TestContextDrawerStaysPut checks that picking things, selecting graph
// nodes and changing pages leave the drawer open or closed as it was.
func TestContextDrawerStaysPut(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := drawerBoard(t)
	u := newUI(a, b)

	for _, open := range []bool{false, true} {
		u.setContextDrawer(open)
		u.showContext("c:c1", false)
		u.graphSelected(&gnode{id: "c:c2"})
		u.setView(viewGraph)
		u.setView(viewCards)
		u.showInfoPage(b.Components[0])
		u.hideInfoPage()
		u.showContext("p:p1", false)
		if got := u.ctx.pane.Visible(); got != open {
			t.Fatalf("drawer left open=%v, want %v", got, open)
		}
		if got := a.Preferences().Bool(contextDrawerPref); got != open {
			t.Fatalf("saved drawer state %v, want %v", got, open)
		}
	}
}

// TestContextDrawerHotkeyPeek checks that a context hotkey typed on an
// action grid while the drawer is closed opens it just for the add, closing
// it again after, and never changes the saved state.
func TestContextDrawerHotkeyPeek(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := drawerBoard(t)
	u := newUI(a, b)
	u.setContextDrawer(false)

	task := func() *ctxSection {
		for _, s := range u.ctx.sections {
			if s.noun == "task" {
				return s
			}
		}
		t.Fatal("no task section")
		return nil
	}()

	// Added: closes again.
	if !u.ctxHotkey("c:c1", 'k') {
		t.Fatal("task hotkey not taken")
	}
	if !u.ctx.pane.Visible() {
		t.Fatal("drawer didn't peek out for the hotkey")
	}
	if a.Preferences().Bool(contextDrawerPref) {
		t.Fatal("peek saved as the drawer's state")
	}
	if f := u.win.Canvas().Focused(); f != fyne.Focusable(task.add) {
		t.Fatalf("focus on %T, want the task add box", f)
	}
	task.add.SetText("write tests")
	task.add.OnSubmitted(task.add.Text)
	if u.ctx.pane.Visible() {
		t.Fatal("peeking drawer still open after the add")
	}
	if c := b.ContextFor("c:c1"); c == nil || len(c.Tasks) != 1 {
		t.Fatal("task not added")
	}

	// Escaped: closes again.
	u.ctxHotkey("c:c1", 'k')
	task.add.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if u.ctx.pane.Visible() {
		t.Fatal("peeking drawer still open after Escape")
	}

	// Already open: stays open after the add, and Escape keeps it open.
	u.setContextDrawer(true)
	u.ctxHotkey("c:c1", 'k')
	task.add.SetText("more tests")
	task.add.OnSubmitted(task.add.Text)
	task.add.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if !u.ctx.pane.Visible() || !a.Preferences().Bool(contextDrawerPref) {
		t.Fatal("open drawer closed by a hotkey's add")
	}
}
