package main

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// toastDuration is how long a toast stays on screen.
const toastDuration = 2500 * time.Millisecond

// toaster shows short, self-dismissing messages ("toasts") near the bottom
// of the window, over whatever page is showing. The layer holds only plain
// canvas objects and a label, none of which take taps or keys, so clicks
// and typing still reach the page underneath while a toast is up.
type toaster struct {
	layer *fyne.Container // add on top of the window content
	card  *fyne.Container
	bg    *canvas.Rectangle
	msg   *widget.Label

	gen int // bumped per toast, so an older toast's timer doesn't hide a newer one; only touched on the Fyne goroutine
}

func newToaster() *toaster {
	t := &toaster{}
	t.bg = canvas.NewRectangle(theme.Color(theme.ColorNameOverlayBackground))
	t.bg.CornerRadius = theme.InputRadiusSize() * 2
	t.bg.StrokeColor = theme.Color(theme.ColorNamePrimary)
	t.bg.StrokeWidth = 1
	t.msg = widget.NewLabel("")
	t.msg.Wrapping = fyne.TextWrapOff
	t.msg.Truncation = fyne.TextTruncateEllipsis
	icon := widget.NewIcon(theme.ConfirmIcon())
	t.card = container.NewStack(t.bg, container.NewPadded(
		container.NewBorder(nil, nil, icon, nil, t.msg)))
	t.card.Hide()
	t.layer = container.New(&toastLayout{t: t}, t.card)
	return t
}

// show displays msg for a few seconds, replacing any toast already up.
// Safe to call with a nil toaster (it does nothing). Must be called on the
// Fyne goroutine.
func (t *toaster) show(msg string) {
	if t == nil {
		return
	}
	t.gen++
	gen := t.gen

	// Pick up the current theme's colours (it can change live).
	t.bg.FillColor = theme.Color(theme.ColorNameOverlayBackground)
	t.bg.StrokeColor = theme.Color(theme.ColorNamePrimary)
	t.msg.SetText(msg)
	t.card.Show()
	t.layer.Refresh()

	time.AfterFunc(toastDuration, func() {
		fyne.Do(func() {
			if t.gen == gen {
				t.card.Hide()
			}
		})
	})
}

// toastLayout puts the toast card bottom-centre, sized to its message but
// no wider than the window less some margin.
type toastLayout struct{ t *toaster }

func (*toastLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(0, 0) }

func (l *toastLayout) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	pad := theme.Padding() * 6
	s := l.t.card.MinSize()
	// The label truncates, so its MinSize is tiny: add the full text width.
	s.Width += fyne.MeasureText(l.t.msg.Text, theme.TextSize(), l.t.msg.TextStyle).Width
	if maxW := size.Width - 2*pad; s.Width > maxW {
		s.Width = maxW
	}
	if s.Width < 0 {
		s.Width = 0
	}
	l.t.card.Resize(s)
	l.t.card.Move(fyne.NewPos((size.Width-s.Width)/2, size.Height-s.Height-pad))
}
