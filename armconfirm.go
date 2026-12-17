package main

import (
	"image/color"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// armText is what an armed button says while it waits for confirmation.
const armText = "Really?"

// armButton confirms an action in place instead of with a dialog (for a
// keyAction with confirm set): the first press arms it, turning it red and
// making it say "Really?"; pressing it again, typing its key again or Enter
// then confirms, and Escape or Backspace disarms it. The graph's action bar
// and the action grid dialog hold at most one armed button at a time and
// route those keys to it.
type armButton struct {
	b     *kbButton
	bg    *canvas.Rectangle // backing drawn behind b (graph bar), or nil
	key   rune
	press func() // arms, or confirms once armed

	armed bool
	text  string
	imp   widget.Importance
	bgCol color.Color
}

func newArmButton(b *kbButton, bg *canvas.Rectangle, key rune) *armButton {
	return &armButton{b: b, bg: bg, key: key}
}

func (a *armButton) arm() {
	if a.armed {
		return
	}
	a.armed = true
	a.text, a.imp = a.b.Text, a.b.Importance
	a.b.Importance = widget.DangerImportance
	a.b.SetText(armText) // refreshes
	if a.bg != nil {
		a.bgCol = a.bg.FillColor
		a.bg.FillColor = theme.Color(theme.ColorNameError)
		a.bg.Refresh()
	}
}

func (a *armButton) disarm() {
	if !a.armed {
		return
	}
	a.armed = false
	a.b.Importance = a.imp
	a.b.SetText(a.text)
	if a.bg != nil {
		a.bg.FillColor = a.bgCol
		a.bg.Refresh()
	}
}

// isKey reports whether typing r presses this button, by the same rule as
// lookupKey over keys (the map its key was recorded in).
func (a *armButton) isKey(keys map[rune]func(), r rune) bool {
	if r == a.key {
		return true
	}
	if _, ok := keys[r]; ok {
		return false
	}
	return unicode.ToLower(r) == a.key
}

// armKey says what key k does to an armed button: confirm it (Enter) or
// cancel it (Escape, Backspace). Other keys do neither.
func armKey(k fyne.KeyName) (confirm, cancel bool) {
	switch k {
	case fyne.KeyReturn, fyne.KeyEnter:
		return true, false
	case fyne.KeyEscape, fyne.KeyBackspace:
		return false, true
	}
	return false, false
}
