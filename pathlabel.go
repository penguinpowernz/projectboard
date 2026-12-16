package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// PathLabel displays a path, truncating from the *start* with an ellipsis
// when it doesn't fit, so the most specific part of the path stays visible:
// "…/src/github.com/me/thing".
type PathLabel struct {
	widget.BaseWidget
	path string
}

func NewPathLabel(path string) *PathLabel {
	l := &PathLabel{path: path}
	l.ExtendBaseWidget(l)
	return l
}

func (l *PathLabel) SetPath(p string) {
	l.path = p
	l.Refresh()
}

func (l *PathLabel) CreateRenderer() fyne.WidgetRenderer {
	t := canvas.NewText("", theme.ColorForWidget(theme.ColorNameForeground, l))
	t.TextStyle = fyne.TextStyle{Monospace: true}
	t.TextSize = theme.SizeForWidget(theme.SizeNameCaptionText, l)
	r := &pathLabelRenderer{l: l, text: t}
	r.Refresh()
	return r
}

type pathLabelRenderer struct {
	l    *PathLabel
	text *canvas.Text
	size fyne.Size
}

// pad is the inner padding, honouring any theme override (e.g. large text).
func (r *pathLabelRenderer) pad() float32 {
	return theme.SizeForWidget(theme.SizeNameInnerPadding, r.l)
}

func (r *pathLabelRenderer) measure(s string) float32 {
	return fyne.MeasureText(s, r.text.TextSize, r.text.TextStyle).Width
}

func (r *pathLabelRenderer) fit() {
	full := r.l.path
	avail := r.size.Width - 2*r.pad()
	if avail <= 0 || r.measure(full) <= avail {
		r.text.Text = full
		return
	}
	runes := []rune(full)
	// Binary search for the smallest cut that fits.
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi) / 2
		if r.measure("…"+string(runes[mid:])) <= avail {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	r.text.Text = "…" + string(runes[lo:])
}

func (r *pathLabelRenderer) Layout(size fyne.Size) {
	r.size = size
	r.fit()
	h := fyne.MeasureText("M", r.text.TextSize, r.text.TextStyle).Height
	r.text.Move(fyne.NewPos(r.pad(), (size.Height-h)/2))
	r.text.Resize(fyne.NewSize(size.Width-2*r.pad(), h))
	r.text.Refresh()
}

func (r *pathLabelRenderer) MinSize() fyne.Size {
	h := fyne.MeasureText("M", r.text.TextSize, r.text.TextStyle).Height
	return fyne.NewSize(r.measure("…/x")+2*r.pad(), h+r.pad())
}

func (r *pathLabelRenderer) Refresh() {
	r.text.Color = theme.ColorForWidget(theme.ColorNameForeground, r.l)
	r.text.TextSize = theme.SizeForWidget(theme.SizeNameCaptionText, r.l)
	r.fit()
	r.text.Refresh()
}

func (r *pathLabelRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.text} }
func (r *pathLabelRenderer) Destroy()                     {}
