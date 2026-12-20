package main

import (
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"github.com/fyne-io/terminal"
)

// termPageTestUI makes a board with one component and puts a two-tab
// terminal set for it on the page, without starting tmux.
func termPageTestUI(t *testing.T) (*ui, *Component, *termSet) {
	t.Helper()
	a := test.NewApp()
	t.Cleanup(a.Quit)
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: t.TempDir()}},
	}
	u := newUI(a, b)
	c := b.Components[0]
	set := &termSet{compID: c.ID, tabs: container.NewDocTabs()}
	for n := 1; n <= 2; n++ {
		tab := &termTab{CompID: c.ID, N: n, Session: tabSession(c.ID, n), Term: terminal.New()}
		tab.item = container.NewTabItem("tab", tab.Term)
		u.addTerminalShortcuts(tab.Term)
		set.list = append(set.list, tab)
		set.tabs.Append(tab.item)
	}
	set.tabs.OnSelected = func(*container.TabItem) { u.refocusTerminalPage() }
	set.tabs.SelectIndex(0)
	u.cpage.sets[c.ID] = set
	return u, c, set
}

// TestTerminalPageFocus checks that opening the terminal page hands the
// keyboard to the shown terminal, Ctrl+Shift+B gives it to the page, Tab
// gives it back and switching tabs keeps whichever has it (task 54).
func TestTerminalPageFocus(t *testing.T) {
	u, c, set := termPageTestUI(t)
	cv := u.win.Canvas()
	u.showTermSet(c, set)
	if !u.cpage.pane.Visible() || u.root.Visible() {
		t.Fatal("terminal page not shown")
	}
	if cv.Focused() != fyne.Focusable(set.list[0].Term) {
		t.Fatalf("focused %T on opening, want tab 1's terminal", cv.Focused())
	}

	// Switching tabs while typing into a terminal moves to the new one.
	u.switchTerminalTab(1)
	if cv.Focused() != fyne.Focusable(set.list[1].Term) {
		t.Fatalf("focused %T after switching tab, want tab 2's terminal", cv.Focused())
	}

	// Ctrl+Shift+B in the terminal gives the keyboard to the page.
	set.list[1].Term.TypedShortcut(terminalUnfocusShortcut)
	if cv.Focused() != fyne.Focusable(u.cpage.focus) {
		t.Fatalf("focused %T after Ctrl+Shift+B, want the page", cv.Focused())
	}

	// Switching tabs while the page has the keyboard leaves it there.
	u.switchTerminalTab(1)
	if cv.Focused() != fyne.Focusable(u.cpage.focus) {
		t.Fatalf("focused %T after switching tab, want the page", cv.Focused())
	}

	// Tab on the page gives the shown terminal the keyboard again.
	u.cpage.focus.TypedKey(&fyne.KeyEvent{Name: fyne.KeyTab})
	if cv.Focused() != fyne.Focusable(set.list[0].Term) {
		t.Fatalf("focused %T after Tab, want tab 1's terminal", cv.Focused())
	}
	set.list[0].Term.TypedShortcut(terminalUnfocusShortcut)

	// Other keys on the page do nothing.
	u.cpage.focus.TypedRune('x')
	if !u.cpage.pane.Visible() {
		t.Fatal("x left the page")
	}
}

// TestTerminalPageBack checks that b on the terminal page goes back to
// where it was opened from: the board's view or the component page.
func TestTerminalPageBack(t *testing.T) {
	u, c, set := termPageTestUI(t)
	u.setView(viewProjects)
	u.showTermSet(c, set)
	u.cpage.focus.TypedRune('b')
	if u.cpage.pane.Visible() || !u.root.Visible() || u.view != viewProjects {
		t.Fatalf("b went to view %q (root shown %v), want the projects view", u.view, u.root.Visible())
	}
	if u.cpage.sets[c.ID] != set {
		t.Fatal("going back dropped the terminals")
	}

	u.showInfoPage(c)
	u.showTermSet(c, set)
	if u.info.visible() {
		t.Fatal("component page still shown under the terminals")
	}
	u.cpage.typedRune(u, 'b') // with nothing focused, via the canvas
	if !u.info.visible() || u.info.compID != c.ID || u.cpage.pane.Visible() {
		t.Fatal("b didn't go back to the component page")
	}

	// b typed into a focused terminal is the terminal's.
	u.showTermSet(c, set)
	u.focusTerminalTab()
	set.list[0].Term.TypedRune('b')
	if !u.cpage.pane.Visible() {
		t.Fatal("b in a focused terminal left the page")
	}
}

// TestTerminalPageAgentTasks checks that a on the terminal page, before a
// terminal has the keyboard, opens the component's agent task picker, and
// that a typed into a focused terminal is the terminal's.
func TestTerminalPageAgentTasks(t *testing.T) {
	u, c, set := termPageTestUI(t)
	u.showTermSet(c, set)
	u.cpage.focus.TypedRune('a')
	if modals.top() == nil {
		t.Fatal("a didn't open the agent task picker")
	}
	modals.closeTop()

	u.focusTerminalTab()
	set.list[0].Term.TypedRune('a')
	if modals.top() != nil {
		t.Fatal("a in a focused terminal opened a dialog")
	}
}

// TestTerminalPageViewSwitch checks that choosing a view (Ctrl+Shift+P)
// from the terminal page leaves it for that view.
func TestTerminalPageViewSwitch(t *testing.T) {
	u, c, set := termPageTestUI(t)
	u.showTermSet(c, set)
	u.setView(viewCards)
	if u.cpage.pane.Visible() || u.cpage.compID != "" || !u.root.Visible() || u.view != viewCards {
		t.Fatal("choosing a view didn't leave the terminal page")
	}
}

// TestTerminalPageLeavesSoWPage checks that showing the terminals while a
// statement of work page is open takes the SoW page off the window.
func TestTerminalPageLeavesSoWPage(t *testing.T) {
	u, c, set := termPageTestUI(t)
	openTestSoW(t, u, c)
	if u.sow == nil || !u.sowPane.Visible() {
		t.Fatal("SoW page not shown")
	}
	u.showTermSet(c, set)
	if u.sow != nil || u.sowPane.Visible() {
		t.Fatal("SoW page still shown behind the terminal page")
	}
	if !u.cpage.pane.Visible() || u.root.Visible() {
		t.Fatal("terminal page not shown")
	}
}
