package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Tab keys on the terminal page. While the page itself has the keyboard
// (Ctrl+Shift+B, or before a terminal is focused) the plain keys work:
// PageUp/PageDown and Left/Right switch tabs, n opens a new tab and x kills
// the shown one. x asks first, in place (armButton): the header's Kill
// button turns red and says "Really?", and x again, Enter or a click kills
// the tab's tmux session; Escape, Backspace or any other key cancels.
//
// Ctrl+PageUp/Ctrl+PageDown switch tabs from anywhere on the page, even
// from inside a terminal, where the plain keys are the program's.

// termTabSwitchShortcuts are Ctrl+PageUp (previous tab) and Ctrl+PageDown
// (next tab).
var (
	termPrevTabShortcut = &desktop.CustomShortcut{KeyName: fyne.KeyPageUp, Modifier: fyne.KeyModifierShortcutDefault}
	termNextTabShortcut = &desktop.CustomShortcut{KeyName: fyne.KeyPageDown, Modifier: fyne.KeyModifierShortcutDefault}
)

// termTabDelta says which way a plain key typed on the terminal page moves
// along the tabs: -1 for PageUp and Left, 1 for PageDown and Right, 0 for
// any other key.
func termTabDelta(k fyne.KeyName) int {
	switch k {
	case fyne.KeyPageUp, fyne.KeyLeft:
		return -1
	case fyne.KeyPageDown, fyne.KeyRight:
		return 1
	}
	return 0
}

// swallowTerminalCtrlKey stops a Ctrl+key shortcut the page takes from
// reaching the program in the terminal too. The embedded terminal runs its
// shortcuts and then, for any Ctrl+key, writes the control code of the key
// name's first letter (so Ctrl+PageUp would send ^P to the shell); it reads
// the key name again after the shortcut has run, so blanking it here
// leaves nothing to write. The driver makes a new shortcut for every key
// press, so nothing else sees the change; the page's own shortcut values
// are never changed.
func swallowTerminalCtrlKey(s fyne.Shortcut) {
	ds, ok := s.(*desktop.CustomShortcut)
	if !ok || ds.Modifier != fyne.KeyModifierControl {
		return
	}
	for _, sc := range []*desktop.CustomShortcut{termPrevTabShortcut, termNextTabShortcut} {
		if ds == sc {
			return
		}
	}
	ds.KeyName = ""
}

// newTermKillButton makes the terminal page header's Kill button, which
// kills the shown tab once confirmed.
func (u *ui) newTermKillButton() *armButton {
	b := newIconButton("Kill", theme.DeleteIcon(), nil)
	b.Importance = widget.LowImportance
	a := newArmButton(b, nil, 'x')
	a.press = u.pressTermKill
	b.OnTapped = a.press
	return a
}

// pressTermKill (x, or the Kill button) arms the Kill button, or kills the
// shown tab if it is armed already.
func (u *ui) pressTermKill() {
	k := u.cpage.kill
	if !k.armed {
		if set := u.cpage.sets[u.cpage.compID]; set != nil && set.selected() != nil {
			k.arm()
		}
		return
	}
	k.disarm()
	if set := u.cpage.sets[u.cpage.compID]; set != nil {
		if t := set.selected(); t != nil {
			u.killTerminal(t.Session)
		}
	}
}

// disarmTermKill cancels a kill waiting for confirmation.
func (cp *componentPage) disarmTermKill() {
	if cp.kill != nil {
		cp.kill.disarm()
	}
}

// termTabRune handles the tab keys among the runes typed on the terminal
// page while no terminal has the keyboard, reporting whether r was one.
// Any key but x cancels a kill waiting for confirmation.
func (u *ui) termTabRune(r rune) bool {
	if r != 'x' {
		u.cpage.disarmTermKill()
	}
	switch r {
	case 'x':
		u.pressTermKill()
	case 'n':
		u.newTerminalTabHere()
	default:
		return false
	}
	return true
}

// termTabKey handles the tab keys among the keys typed on the terminal
// page while no terminal has the keyboard, reporting whether k was one.
// With a kill waiting for confirmation, Enter confirms it, Escape and
// Backspace cancel it and any other key cancels it too.
func (u *ui) termTabKey(k fyne.KeyName) bool {
	if u.cpage.kill != nil && u.cpage.kill.armed {
		switch confirm, cancel := armKey(k); {
		case confirm:
			u.pressTermKill()
			return true
		case cancel:
			u.cpage.disarmTermKill()
			return true
		}
		u.cpage.disarmTermKill()
	}
	if d := termTabDelta(k); d != 0 {
		u.switchTerminalTab(d)
		return true
	}
	return false
}
