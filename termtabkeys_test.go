package main

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
)

func TestTermTabDelta(t *testing.T) {
	for k, want := range map[fyne.KeyName]int{
		fyne.KeyPageUp: -1, fyne.KeyLeft: -1, fyne.KeyPageDown: 1, fyne.KeyRight: 1,
		fyne.KeyUp: 0, fyne.KeyTab: 0, fyne.KeyReturn: 0,
	} {
		if got := termTabDelta(k); got != want {
			t.Errorf("termTabDelta(%s) = %d, want %d", k, got, want)
		}
	}
}

// TestSwallowTerminalCtrlKey checks that a Ctrl+key shortcut is blanked so
// the terminal doesn't also send its control code, and that other
// shortcuts and the page's own shortcut values are left alone.
func TestSwallowTerminalCtrlKey(t *testing.T) {
	ctrl := &desktop.CustomShortcut{KeyName: fyne.KeyPageUp, Modifier: fyne.KeyModifierControl}
	swallowTerminalCtrlKey(ctrl)
	if ctrl.KeyName != "" {
		t.Errorf("Ctrl+PageUp kept key name %q", ctrl.KeyName)
	}
	shifted := &desktop.CustomShortcut{KeyName: fyne.KeyT, Modifier: fyne.KeyModifierControl | fyne.KeyModifierShift}
	swallowTerminalCtrlKey(shifted)
	if shifted.KeyName != fyne.KeyT {
		t.Errorf("Ctrl+Shift+T changed to %q", shifted.KeyName)
	}
	swallowTerminalCtrlKey(termPrevTabShortcut)
	swallowTerminalCtrlKey(termNextTabShortcut)
	if termPrevTabShortcut.KeyName != fyne.KeyPageUp || termNextTabShortcut.KeyName != fyne.KeyPageDown {
		t.Error("the page's own shortcuts were changed")
	}
	swallowTerminalCtrlKey(&fyne.ShortcutCopy{}) // not a custom shortcut: no panic
}

// TestTerminalPagePlainTabKeys checks that PageUp/PageDown and Left/Right
// switch tabs, wrapping around, while the page has the keyboard.
func TestTerminalPagePlainTabKeys(t *testing.T) {
	u, c, set := termPageTestUI(t)
	u.showTermSet(c, set)
	u.focusTerminalPage()
	for i, s := range []struct {
		key  fyne.KeyName
		want int
	}{
		{fyne.KeyRight, 1}, {fyne.KeyRight, 0}, {fyne.KeyLeft, 1},
		{fyne.KeyPageUp, 0}, {fyne.KeyPageDown, 1}, {fyne.KeyPageDown, 0},
	} {
		u.cpage.focus.TypedKey(&fyne.KeyEvent{Name: s.key})
		if got := set.tabs.SelectedIndex(); got != s.want {
			t.Fatalf("step %d: %s selected tab %d, want %d", i, s.key, got, s.want)
		}
		if u.win.Canvas().Focused() != fyne.Focusable(u.cpage.focus) {
			t.Fatalf("step %d: %s moved the keyboard off the page", i, s.key)
		}
	}
}

// TestTerminalPageCtrlPageInTerminal checks that Ctrl+PageDown/PageUp
// typed in a terminal switch tabs, keep the keyboard in the (new) terminal
// and are kept from the program in it.
func TestTerminalPageCtrlPageInTerminal(t *testing.T) {
	u, c, set := termPageTestUI(t)
	u.showTermSet(c, set)
	cv := u.win.Canvas()

	down := &desktop.CustomShortcut{KeyName: fyne.KeyPageDown, Modifier: fyne.KeyModifierShortcutDefault}
	set.list[0].Term.TypedShortcut(down)
	if set.tabs.SelectedIndex() != 1 || cv.Focused() != fyne.Focusable(set.list[1].Term) {
		t.Fatalf("Ctrl+PageDown: tab %d, focused %T; want tab 2's terminal", set.tabs.SelectedIndex(), cv.Focused())
	}
	if down.Modifier == fyne.KeyModifierControl && down.KeyName != "" {
		t.Error("Ctrl+PageDown would reach the program as ^P")
	}

	up := &desktop.CustomShortcut{KeyName: fyne.KeyPageUp, Modifier: fyne.KeyModifierShortcutDefault}
	set.list[1].Term.TypedShortcut(up)
	if set.tabs.SelectedIndex() != 0 || cv.Focused() != fyne.Focusable(set.list[0].Term) {
		t.Fatalf("Ctrl+PageUp: tab %d, focused %T; want tab 1's terminal", set.tabs.SelectedIndex(), cv.Focused())
	}
}

// TestTerminalPageKill checks that x on the page arms the Kill button,
// Escape and other keys cancel it, and x (or Enter) again kills the shown
// tab.
func TestTerminalPageKill(t *testing.T) {
	u, c, set := termPageTestUI(t)
	u.showTermSet(c, set)
	u.focusTerminalPage()
	k := u.cpage.kill

	u.cpage.focus.TypedRune('x')
	if !k.armed || k.b.Text != armText {
		t.Fatal("x didn't ask for confirmation")
	}
	u.cpage.focus.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if k.armed || k.b.Text != "Kill" || len(set.list) != 2 {
		t.Fatal("Escape didn't cancel the kill")
	}

	// Another key cancels and does its own thing.
	u.cpage.focus.TypedRune('x')
	u.cpage.focus.TypedKey(&fyne.KeyEvent{Name: fyne.KeyRight})
	if k.armed || len(set.list) != 2 || set.tabs.SelectedIndex() != 1 {
		t.Fatal("Right didn't cancel the kill and switch tab")
	}

	// Switching tabs from inside a terminal cancels it too.
	u.cpage.focus.TypedRune('x')
	u.focusTerminalTab()
	if k.armed {
		t.Fatal("focusing the terminal left the kill armed")
	}
	u.focusTerminalPage()

	// x twice kills the shown tab (2).
	shown := set.selected()
	u.cpage.focus.TypedRune('x')
	u.cpage.focus.TypedRune('x')
	if k.armed || len(set.list) != 1 || set.list[0] == shown {
		t.Fatalf("x x left %d tabs, want tab 1 only", len(set.list))
	}
	if !u.cpage.pane.Visible() {
		t.Fatal("killing a tab left the page")
	}

	// x then Enter kills the last one, which leaves the page.
	u.cpage.focus.TypedRune('x')
	u.cpage.focus.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if u.cpage.sets[c.ID] != nil || u.cpage.pane.Visible() {
		t.Fatal("x Enter didn't kill the last tab and leave the page")
	}
}

// TestTerminalPageTabKeysInTerminal checks that the plain tab keys typed
// into a focused terminal are the terminal's.
func TestTerminalPageTabKeysInTerminal(t *testing.T) {
	u, c, set := termPageTestUI(t)
	u.showTermSet(c, set)
	set.list[0].Term.TypedRune('x')
	set.list[0].Term.TypedKey(&fyne.KeyEvent{Name: fyne.KeyRight})
	if u.cpage.kill.armed || set.tabs.SelectedIndex() != 0 {
		t.Fatal("x or Right in a focused terminal acted on the tabs")
	}
}
