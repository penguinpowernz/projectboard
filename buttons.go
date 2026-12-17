package main

import (
	"unicode"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// kbButton is a widget.Button that the keyboard can press with Enter as
// well as Space once it has focus (e.g. after Tab). Escape on a focused
// button closes the topmost dialog, as it does in the app's entries.
//
// Every button the app makes is one of these, and the dialogs below are
// built with them rather than with Fyne's stock dialogs, whose buttons only
// respond to Space.
type kbButton struct {
	widget.Button
}

func newButton(label string, tapped func()) *kbButton {
	return newIconButton(label, nil, tapped)
}

func newIconButton(label string, icon fyne.Resource, tapped func()) *kbButton {
	b := &kbButton{}
	b.Text, b.Icon, b.OnTapped = label, icon, tapped
	b.ExtendBaseWidget(b)
	return b
}

func (b *kbButton) TypedKey(k *fyne.KeyEvent) {
	switch k.Name {
	case fyne.KeyReturn, fyne.KeyEnter:
		b.Tapped(nil) // does nothing while disabled
	case fyne.KeyEscape:
		modals.closeTop()
	default:
		b.Button.TypedKey(k)
	}
}

// newCustomDialog is dialog.NewCustom with a dismiss button that Enter can
// press.
func newCustomDialog(title, dismiss string, content fyne.CanvasObject, win fyne.Window) *dialog.CustomDialog {
	d := dialog.NewCustomWithoutButtons(title, content, win)
	d.SetButtons([]fyne.CanvasObject{newButton(dismiss, d.Hide)})
	return d
}

// formDialog is dialog.FormDialog with buttons that Enter can press. As with
// Fyne's, the confirm button is disabled while the form fails validation,
// and the callback runs when the dialog closes, true only if confirmed. The
// callback runs at most once, so a quick double Enter can't submit twice.
type formDialog struct {
	*dialog.CustomDialog
	confirm   *kbButton
	confirmed bool
	closed    bool
}

func newFormDialog(title, confirm, dismiss string, items []*widget.FormItem, cb func(bool), win fyne.Window) *formDialog {
	form := widget.NewForm(items...) // no OnSubmit/OnCancel: no buttons of its own
	d := &formDialog{CustomDialog: dialog.NewCustomWithoutButtons(title, form, win)}
	cancel := newIconButton(dismiss, theme.CancelIcon(), d.Hide)
	d.confirm = newIconButton(confirm, theme.ConfirmIcon(), d.Submit)
	d.confirm.Importance = widget.HighImportance
	d.SetButtons([]fyne.CanvasObject{cancel, d.confirm})

	setState := func(err error) {
		if err != nil {
			d.confirm.Disable()
		} else {
			d.confirm.Enable()
		}
	}
	setState(form.Validate())
	form.SetOnValidationChanged(setState)

	d.CustomDialog.SetOnClosed(func() {
		if d.closed {
			return
		}
		d.closed = true
		if cb != nil {
			cb(d.confirmed)
		}
	})
	return d
}

// Submit confirms and closes the dialog, unless the form is invalid.
func (d *formDialog) Submit() {
	if d.closed || d.confirm.Disabled() {
		return
	}
	d.confirmed = true
	d.Hide()
}

// newConfirmDialog is dialog.NewConfirm with buttons that Enter can press.
// cb gets true for Yes; closing it any other way (No, Escape) gives false.
func newConfirmDialog(title, msg string, cb func(bool), win fyne.Window) dialog.Dialog {
	return newMessageDialog(title, msg, theme.QuestionIcon(), win, cb)
}

// newErrorDialog is dialog.NewError with an OK button that Enter can press.
func newErrorDialog(err error, win fyne.Window) dialog.Dialog {
	msg := err.Error()
	if r, n := utf8.DecodeRuneInString(msg); r != utf8.RuneError {
		msg = string(unicode.ToUpper(r)) + msg[n:]
	}
	return newMessageDialog("Error", msg, theme.ErrorIcon(), win, nil)
}

// newMessageDialog shows msg with an icon. With cb it asks Yes/No and calls
// cb once when closed; without, it just has OK.
func newMessageDialog(title, msg string, icon fyne.Resource, win fyne.Window, cb func(bool)) dialog.Dialog {
	label := widget.NewLabel(msg)
	label.Wrapping = fyne.TextWrapWord
	label.Alignment = fyne.TextAlignCenter
	d := dialog.NewCustomWithoutButtons(title, label, win)
	d.SetIcon(icon)
	if cb == nil {
		d.SetButtons([]fyne.CanvasObject{newButton("OK", d.Hide)})
	} else {
		yes, done := false, false
		no := newIconButton("No", theme.CancelIcon(), d.Hide)
		ok := newIconButton("Yes", theme.ConfirmIcon(), func() {
			if !done {
				yes = true
				d.Hide()
			}
		})
		ok.Importance = widget.HighImportance
		d.SetButtons([]fyne.CanvasObject{no, ok})
		d.SetOnClosed(func() {
			if !done {
				done = true
				cb(yes)
			}
		})
	}
	// A wrapping label has no width of its own: size the dialog for the
	// text, up to a readable maximum, as Fyne's message dialogs do.
	w := widget.NewLabel(msg).MinSize().Width + 6*theme.Padding()
	w = min(w, 600*relTextScale()/textZoomDefault)
	if cw := win.Canvas().Size().Width; cw > 0 {
		w = min(w, cw*0.9)
	}
	d.Resize(fyne.NewSize(max(w, 280), 0))
	return d
}
