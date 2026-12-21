package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// tooltip wraps a widget and shows text in a small popup near the cursor
// while the mouse hovers over it.
type tooltip struct {
	widget.BaseWidget
	content fyne.CanvasObject
	text    string
	pop     *widget.PopUp
}

var _ desktop.Hoverable = (*tooltip)(nil)

func newTooltip(content fyne.CanvasObject, text string) *tooltip {
	t := &tooltip{content: content, text: text}
	t.ExtendBaseWidget(t)
	return t
}

func (t *tooltip) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(t.content)
}

func (t *tooltip) MouseIn(e *desktop.MouseEvent) { t.show(e) }

func (t *tooltip) MouseMoved(e *desktop.MouseEvent) {
	if t.pop != nil {
		t.pop.ShowAtPosition(t.popPos(e))
		return
	}
	t.show(e)
}

func (t *tooltip) MouseOut() { t.hide() }

// Hide also closes the popup, so it never outlives its widget.
func (t *tooltip) Hide() {
	t.hide()
	t.BaseWidget.Hide()
}

func (t *tooltip) popPos(e *desktop.MouseEvent) fyne.Position {
	return e.AbsolutePosition.Add(fyne.NewPos(8, 16))
}

func (t *tooltip) show(e *desktop.MouseEvent) {
	if t.text == "" || !t.Visible() {
		return
	}
	c := fyne.CurrentApp().Driver().CanvasForObject(t)
	if c == nil {
		return
	}
	if t.pop == nil {
		t.pop = widget.NewPopUp(widget.NewLabel(t.text), c)
	}
	t.pop.ShowAtPosition(t.popPos(e))
}

func (t *tooltip) hide() {
	if t.pop != nil {
		t.pop.Hide()
		t.pop = nil
	}
}
