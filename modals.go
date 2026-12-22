package main

import (
	"strings"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// modalStack tracks the app's open dialogs, newest last, so that Escape can
// close the topmost one and single-key shortcuts reach only the topmost.
//
// Fyne sends a key to the focused widget if there is one and to the canvas
// otherwise, so Escape is caught in two places: the canvas handlers installed
// by install (nothing focused), and the esc* widgets below (an entry or
// select inside the dialog has focus). The app has a single window, so the
// stack is package-level.
type modalStack struct {
	open []*modal
}

type modal struct {
	d      dialog.Dialog
	onRune func(r rune) bool           // optional; true if the rune was used
	onKey  func(k *fyne.KeyEvent) bool // optional; true if the key was used
	ctxKey string                      // optional; whose actions an action grid shows ("c:<id>")
}

var modals modalStack

// install hooks the window's canvas key handlers, keeping any already set.
func (m *modalStack) install(win fyne.Window) {
	cv := win.Canvas()
	prevKey := cv.OnTypedKey()
	cv.SetOnTypedKey(func(k *fyne.KeyEvent) {
		if top := m.top(); top != nil && top.onKey != nil && top.onKey(k) {
			return
		}
		if k.Name == fyne.KeyEscape && m.closeTop() {
			return
		}
		if prevKey != nil {
			prevKey(k)
		}
	})
	prevRune := cv.OnTypedRune()
	cv.SetOnTypedRune(func(r rune) {
		if top := m.top(); top != nil && top.onRune != nil && top.onRune(r) {
			return
		}
		if prevRune != nil {
			prevRune(r)
		}
	})
}

// show tracks d and shows it.
func (m *modalStack) show(d dialog.Dialog) { m.showWithRunes(d, nil) }

// showWithRunes tracks d, sends it the runes typed while it is on top and
// nothing in it has focus, and shows it.
func (m *modalStack) showWithRunes(d dialog.Dialog, onRune func(rune) bool) {
	m.showWithKeys(d, onRune, nil)
}

// showWithKeys is showWithRunes that also sends d the keys typed while it
// is on top and nothing in it has focus, before Escape closes it.
func (m *modalStack) showWithKeys(d dialog.Dialog, onRune func(rune) bool, onKey func(*fyne.KeyEvent) bool) {
	e := &modal{d: d, onRune: onRune, onKey: onKey}
	m.open = append(m.open, e)
	d.SetOnClosed(func() { m.remove(e) }) // chains with any existing callback
	d.Show()
}

func (m *modalStack) remove(e *modal) {
	for i, o := range m.open {
		if o == e {
			m.open = append(m.open[:i], m.open[i+1:]...)
			return
		}
	}
}

func (m *modalStack) top() *modal {
	if len(m.open) == 0 {
		return nil
	}
	return m.open[len(m.open)-1]
}

// closeTop hides the topmost dialog, reporting whether there was one.
func (m *modalStack) closeTop() bool {
	top := m.top()
	if top == nil {
		return false
	}
	m.remove(top) // in case Hide doesn't call back (e.g. already hidden)
	top.d.Hide()
	return true
}

// showErr and showConfirm are dialog.ShowError and dialog.ShowConfirm with
// buttons that Enter can press (buttons.go),
// tracked so Escape closes them.
func showErr(err error, win fyne.Window) { modals.show(newErrorDialog(err, win)) }

func showConfirm(title, msg string, cb func(bool), win fyne.Window) {
	modals.show(newConfirmDialog(title, msg, cb, win))
}

// escEntry is a widget.Entry on which Escape closes the topmost dialog.
type escEntry struct {
	widget.Entry
}

func newEscEntry() *escEntry {
	e := &escEntry{}
	e.Wrapping = fyne.TextWrap(fyne.TextTruncateClip) // as widget.NewEntry
	e.ExtendBaseWidget(e)
	return e
}

func (e *escEntry) TypedKey(k *fyne.KeyEvent) {
	if k.Name == fyne.KeyEscape && modals.closeTop() {
		return
	}
	e.Entry.TypedKey(k)
}

// escTextArea is a multi-line widget.Entry on which Escape closes the
// topmost dialog and Ctrl+Enter calls onSubmit (Enter inserts a newline).
type escTextArea struct {
	widget.Entry
	ctrl     bool
	onSubmit func()
}

func newEscTextArea(rows int) *escTextArea {
	e := &escTextArea{}
	e.MultiLine = true
	e.Wrapping = fyne.TextWrapWord
	e.SetMinRowsVisible(rows)
	e.ExtendBaseWidget(e)
	return e
}

func (e *escTextArea) KeyDown(k *fyne.KeyEvent) {
	if k.Name == desktop.KeyControlLeft || k.Name == desktop.KeyControlRight {
		e.ctrl = true
	}
	e.Entry.KeyDown(k)
}

func (e *escTextArea) KeyUp(k *fyne.KeyEvent) {
	if k.Name == desktop.KeyControlLeft || k.Name == desktop.KeyControlRight {
		e.ctrl = false
	}
	e.Entry.KeyUp(k)
}

func (e *escTextArea) TypedKey(k *fyne.KeyEvent) {
	switch k.Name {
	case fyne.KeyEscape:
		if modals.closeTop() {
			return
		}
	case fyne.KeyReturn, fyne.KeyEnter:
		if e.ctrl && e.onSubmit != nil {
			e.onSubmit()
			return
		}
	}
	e.Entry.TypedKey(k)
}

// TypedShortcut handles Ctrl+Enter, which Fyne delivers as a shortcut (not a
// key) to a focused widget that can take shortcuts.
func (e *escTextArea) TypedShortcut(s fyne.Shortcut) {
	if cs, ok := s.(*desktop.CustomShortcut); ok && e.onSubmit != nil &&
		(cs.KeyName == fyne.KeyReturn || cs.KeyName == fyne.KeyEnter) &&
		cs.Modifier == fyne.KeyModifierShortcutDefault {
		e.onSubmit()
		return
	}
	e.Entry.TypedShortcut(s)
}

// escSelect is a widget.Select on which Escape closes the topmost dialog.
type escSelect struct {
	widget.Select
}

func newEscSelect(options []string) *escSelect {
	s := &escSelect{}
	s.Options = options
	s.PlaceHolder = "(Select one)"
	s.ExtendBaseWidget(s)
	return s
}

func (s *escSelect) TypedKey(k *fyne.KeyEvent) {
	if k.Name == fyne.KeyEscape && modals.closeTop() {
		return
	}
	s.Select.TypedKey(k)
}

// escSlider is a widget.Slider on which Escape closes the topmost dialog.
// (A slider takes focus when tapped.)
type escSlider struct {
	widget.Slider
}

func newEscSlider(min, max float64) *escSlider {
	s := &escSlider{}
	s.Min, s.Max, s.Step = min, max, 1
	s.Orientation = widget.Horizontal
	s.ExtendBaseWidget(s)
	return s
}

func (s *escSlider) TypedKey(k *fyne.KeyEvent) {
	if k.Name == fyne.KeyEscape && modals.closeTop() {
		return
	}
	s.Slider.TypedKey(k)
}

// ------------------------------------------------------------ action grid

// keyAction is one button of an action grid, triggered by tapping it or by
// typing its key. A lowercase key is pressed by its letter in either case
// (so Caps Lock doesn't matter) unless an uppercase key for the same letter
// exists, in which case the uppercase one is Shift plus the letter.
type keyAction struct {
	key       rune // lowercase for the plain letter, uppercase for Shift+letter
	label     string
	short     string // compact label, for the graph's action bar; optional
	icon      fyne.Resource
	run       func()
	disabled  bool
	important bool
	text      string // replaces label when disabled, e.g. why; optional
	// confirm, if set, is the action without its own confirm dialog: the
	// graph's action bar and the action grid run it after confirming in
	// place (armButton) instead of running run, which asks with a dialog
	// for the places that can't.
	confirm func()
	// sub, if set, makes the action a sub-menu: pressing it shows these
	// actions in place of the current ones (their keys then apply), rather
	// than running run. Escape goes back (graph bar) or closes (grid).
	sub []keyAction
}

// showActionGrid opens a dialog with a grid of large buttons. Each shows its
// key in small muted text in its corner; typing the key (while nothing in
// the dialog has focus) presses the button. Pressing one closes the dialog
// before running its action. onClosed, if set, runs whenever it closes.
//
// The context drawer's add hotkeys (ctxSections) work here too: typing one
// closes the dialog and puts the cursor in the drawer's add box for that
// section, for ctxKey's context ("p:<id>" or "c:<id>"; "" keeps whatever
// the drawer shows). See ctxHotkey.
func (u *ui) showActionGrid(title, ctxKey string, header fyne.CanvasObject, actions []keyAction, onClosed func()) {
	var d *dialog.CustomDialog
	var armed *armButton // the button waiting for "Really?", if any
	toSub := false       // closing to open a sub-menu (keyAction.sub)
	byKey := map[rune]func(){}
	cells := make([]fyne.CanvasObject, 0, len(actions))
	k := relTextScale() / textZoomDefault
	for _, a := range actions {
		run := a.run
		press := func() {
			d.Hide()
			run()
		}
		if a.sub != nil {
			sub, subTitle := a.sub, title+" › "+strings.TrimSuffix(a.short, "…")
			press = func() {
				toSub = true // the sub-menu's grid takes over onClosed
				d.Hide()
				u.showActionGrid(subTitle, ctxKey, header, sub, onClosed)
			}
		}
		var ab *armButton
		if a.confirm != nil && !a.disabled {
			confirm := a.confirm
			press = func() {
				if !ab.armed {
					if armed != nil {
						armed.disarm()
					}
					ab.arm()
					armed = ab
					// Keys must reach the dialog's handlers (Enter,
					// Escape, Backspace), not a button that took focus.
					u.win.Canvas().Unfocus()
					return
				}
				d.Hide()
				confirm()
			}
		}
		b := newIconButton(a.label, a.icon, press)
		if a.confirm != nil && !a.disabled {
			ab = newArmButton(b, nil, a.key)
			ab.press = press
		}
		if a.important {
			b.Importance = widget.HighImportance
		}
		if a.disabled {
			if a.text != "" {
				b.SetText(a.text)
			}
			b.Disable()
		}
		setKey(byKey, a, press)

		letter := canvas.NewText(keyLabel(a.key), theme.Color(theme.ColorNameDisabled))
		letter.TextSize = theme.CaptionTextSize()
		letter.TextStyle = fyne.TextStyle{Monospace: true}
		corner := container.NewVBox(container.NewHBox(layout.NewSpacer(), container.NewPadded(letter)))

		sizer := canvas.NewRectangle(nil)
		sizer.SetMinSize(fyne.NewSize(180*k, 72*k))
		// The letter is plain canvas text, so taps fall through to the button.
		cells = append(cells, container.NewStack(sizer, b, corner))
	}
	cols := min(3, max(1, len(cells)))
	grid := container.NewGridWithColumns(cols, cells...)

	hint := widget.NewLabel("Press a button's letter to use it · Esc to close")
	hint.Importance = widget.LowImportance
	ctxHint := widget.NewLabel("Context: " + ctxHotkeyHint())
	ctxHint.Importance = widget.LowImportance
	ctxHint.Wrapping = fyne.TextWrapWord
	content := container.NewVBox(header, grid, hint, ctxHint)

	d = newCustomDialog(title, "Close", content, u.win)
	if onClosed != nil {
		d.SetOnClosed(func() {
			if !toSub {
				onClosed()
			}
		})
	}
	d.Resize(u.bigDialogSize(fyne.NewSize(640, 0)))
	modals.showWithKeys(d, func(r rune) bool {
		if armed != nil && !armed.isKey(byKey, r) {
			armed.disarm() // another key: not confirmed
			armed = nil
		}
		if f := lookupKey(byKey, r); f != nil {
			f()
			return true
		}
		if isCtxHotkey(r) {
			d.Hide()
			return u.ctxHotkey(ctxKey, r)
		}
		return false
	}, func(k *fyne.KeyEvent) bool {
		if armed == nil {
			return false
		}
		confirm, cancel := armKey(k.Name)
		switch {
		case confirm:
			armed.press()
		case cancel: // Escape only disarms; it doesn't close the grid
			armed.disarm()
			armed = nil
		default:
			return false
		}
		return true
	})
	if top := modals.top(); top != nil {
		top.ctxKey = ctxKey // for Ctrl+R (research.go)
	}
}

// setKey records press as what typing a's key does, or reserves the key
// with a nil entry if a is disabled, so a disabled Shift+letter action
// doesn't fall through to the plain letter's.
func setKey(keys map[rune]func(), a keyAction, press func()) {
	if a.disabled {
		press = nil
	}
	keys[a.key] = press
}

// lookupKey finds what typing r does in a map filled by setKey: the action
// with exactly that key, else (for an uppercase r with no Shift action of
// its own, e.g. under Caps Lock) the lowercase letter's. It gives nil if
// there is none or it is disabled.
func lookupKey(keys map[rune]func(), r rune) func() {
	if f, ok := keys[r]; ok {
		return f
	}
	return keys[unicode.ToLower(r)]
}

// keyLabel is how a key is shown on its button: "A" for 'a', "⇧A" for 'A'.
func keyLabel(key rune) string {
	if unicode.IsUpper(key) {
		return "⇧" + string(key)
	}
	return string(unicode.ToUpper(key))
}
