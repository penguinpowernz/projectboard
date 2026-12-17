package main

import (
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// Graph boxes are named rectangles drawn on the graph to set some nodes
// apart from others. They are purely visual: they don't hold nodes or move
// them, and nodes stay on top of them, so a click on a node inside a box
// still reaches the node. Only a box's title (drag to move, double-click to
// rename, right-click for a menu) and its corner grip (drag to resize) take
// the mouse; a click or drag anywhere else inside a box goes to the graph
// background as usual.
//
// A box is drawn by Shift+dragging on empty space, or by pressing "b" (with
// no node selected) or the Box button and then dragging. Boxes are kept in
// the board, in world units, so they stay where they are across restarts.

const (
	boxStroke     = 4  // px, at any zoom
	boxMinSize    = 40 // world units, smallest box that can be drawn or resized to
	boxGripSize   = 14 // px
	boxMaxNameLen = 200
)

var (
	boxStrokeColor = color.NRGBA{0xff, 0xff, 0xff, 0x90}
	boxTitleColor  = color.NRGBA{0xff, 0xff, 0xff, 0xc0}
)

// gbox is a board GraphBox as shown on the graph.
type gbox struct {
	b     *GraphBox
	rect  *canvas.Rectangle
	title *boxTitle
	grip  *boxGrip
}

// rebuildBoxes recreates the box widgets from the board.
func (g *GraphView) rebuildBoxes() {
	g.boxes = g.boxes[:0]
	for _, b := range g.u.board.GraphBoxes {
		g.boxes = append(g.boxes, g.newGBox(b))
	}
}

func (g *GraphView) newGBox(b *GraphBox) *gbox {
	gb := &gbox{b: b}
	gb.rect = canvas.NewRectangle(color.Transparent)
	gb.rect.StrokeColor = boxStrokeColor
	gb.rect.StrokeWidth = boxStroke
	gb.title = newBoxTitle(g, gb)
	gb.grip = newBoxGrip(g, gb)
	return gb
}

// boxObjs are the boxes' canvas objects, to go under everything else.
func (g *GraphView) boxObjs() []fyne.CanvasObject {
	objs := make([]fyne.CanvasObject, 0, 3*len(g.boxes)+1)
	for _, gb := range g.boxes {
		objs = append(objs, gb.rect, gb.title, gb.grip)
	}
	return append(objs, g.drawRect)
}

// layoutBoxes places every box, and the one being drawn, on screen.
func (g *GraphView) layoutBoxes() {
	for _, gb := range g.boxes {
		b := gb.b
		p := g.toScreen(b.X, b.Y)
		sz := fyne.NewSize(b.W*g.scale, b.H*g.scale)
		gb.rect.Move(p)
		gb.rect.Resize(sz)
		gb.rect.Refresh()

		gb.title.setText(b.Name)
		ts := gb.title.MinSize()
		tw := min(ts.Width, max(0, sz.Width-2*boxStroke))
		gb.title.Resize(fyne.NewSize(tw, ts.Height))
		gb.title.Move(fyne.NewPos(p.X+boxStroke+2, p.Y+boxStroke))

		gb.grip.Resize(fyne.NewSize(boxGripSize, boxGripSize))
		gb.grip.Move(fyne.NewPos(p.X+sz.Width-boxGripSize, p.Y+sz.Height-boxGripSize))
	}
	if g.drawing == nil {
		g.drawRect.Hide()
		return
	}
	x, y, w, h := normRect(g.drawing.X, g.drawing.Y, g.drawing.W, g.drawing.H)
	g.drawRect.Move(g.toScreen(x, y))
	g.drawRect.Resize(fyne.NewSize(w*g.scale, h*g.scale))
	g.drawRect.Show()
	g.drawRect.Refresh()
}

// normRect turns a rectangle with a possibly negative width or height (drawn
// up or left from its start) into one with its top-left corner at (x, y).
func normRect(x, y, w, h float32) (float32, float32, float32, float32) {
	if w < 0 {
		x, w = x+w, -w
	}
	if h < 0 {
		y, h = y+h, -h
	}
	return x, y, w, h
}

// toWorld converts a position on the graph widget to world units.
func (g *GraphView) toWorld(p fyne.Position) (float32, float32) {
	c := g.center()
	return (p.X - c.X) / g.scale, (p.Y - c.Y) / g.scale
}

// shiftHeld reports whether Shift is down right now.
func shiftHeld() bool {
	a := fyne.CurrentApp()
	if a == nil {
		return false
	}
	d, ok := a.Driver().(desktop.Driver)
	return ok && d.CurrentKeyModifiers()&fyne.KeyModifierShift != 0
}

// SetBoxMode arms (or disarms) drawing a box with the next background drag.
func (g *GraphView) SetBoxMode(on bool) {
	g.boxMode = on
	if g.OnHover != nil {
		if on {
			g.OnHover("Drag on the graph to draw a box (Escape cancels)")
		} else {
			g.OnHover("")
		}
	}
}

// startBoxDraw begins drawing a box from the background drag's start.
func (g *GraphView) startBoxDraw(ev *fyne.DragEvent) {
	start := ev.Position.Subtract(ev.Dragged)
	x, y := g.toWorld(start)
	g.drawing = &GraphBox{X: x, Y: y}
	g.Deselect()
	g.SetBoxMode(false)
}

// dragBoxDraw stretches the box being drawn to the pointer.
func (g *GraphView) dragBoxDraw(ev *fyne.DragEvent) {
	x, y := g.toWorld(ev.Position)
	g.drawing.W, g.drawing.H = x-g.drawing.X, y-g.drawing.Y
	g.layoutBoxes()
}

// endBoxDraw finishes the box being drawn: one too small to be meant is
// dropped, otherwise its name is asked for and it is added (Cancel drops it).
func (g *GraphView) endBoxDraw() {
	d := g.drawing
	g.drawing = nil
	g.layoutBoxes()
	if d == nil {
		return
	}
	d.X, d.Y, d.W, d.H = normRect(d.X, d.Y, d.W, d.H)
	if d.W < boxMinSize || d.H < boxMinSize {
		return
	}
	g.u.boxNameDialog("New box", "Create", "", func(name string) {
		d.ID, d.Name = newID(), name
		g.u.board.GraphBoxes = append(g.u.board.GraphBoxes, d)
		g.u.save()
		g.rebuildBoxes()
		g.rebuildObjs()
		g.Refresh()
	})
}

// renameBox asks for a new name for gb.
func (g *GraphView) renameBox(gb *gbox) {
	g.u.boxNameDialog("Rename box", "Save", gb.b.Name, func(name string) {
		gb.b.Name = name
		g.u.save()
		g.layoutBoxes()
		g.Refresh()
	})
}

// removeBox takes gb off the board.
func (g *GraphView) removeBox(gb *gbox) {
	g.u.board.RemoveGraphBox(gb.b.ID)
	g.u.save()
	g.rebuildBoxes()
	g.rebuildObjs()
	g.Refresh()
}

// boxNameDialog asks for a box's name; ok gets it trimmed (it may be empty).
func (u *ui) boxNameDialog(title, confirm, name string, ok func(string)) {
	nameE := newEscEntry()
	nameE.SetText(name)
	nameE.SetPlaceHolder("Optional")
	d := newFormDialog(title, confirm, "Cancel", []*widget.FormItem{
		widget.NewFormItem("Name", newLargeField(u.app, nameE)),
	}, func(confirmed bool) {
		if !confirmed {
			return
		}
		n := strings.TrimSpace(nameE.Text)
		if r := []rune(n); len(r) > boxMaxNameLen {
			n = string(r[:boxMaxNameLen])
		}
		ok(n)
	}, u.win)
	nameE.OnSubmitted = func(string) { d.Submit() }
	d.Resize(fyne.NewSize(420, 0))
	modals.show(d)
	u.win.Canvas().Focus(nameE)
}

// --- the title: drag to move, double-click to rename, right-click for a menu

type boxTitle struct {
	widget.BaseWidget
	g    *GraphView
	gb   *gbox
	text *canvas.Text
}

func newBoxTitle(g *GraphView, gb *gbox) *boxTitle {
	t := &boxTitle{g: g, gb: gb, text: canvas.NewText("", boxTitleColor)}
	t.text.TextStyle = fyne.TextStyle{Bold: true}
	t.ExtendBaseWidget(t)
	return t
}

// setText shows name, or a faint placeholder so an unnamed box still has a
// handle to grab, sized for the zoom.
func (t *boxTitle) setText(name string) {
	t.text.Text, t.text.Color = name, boxTitleColor
	if name == "" {
		t.text.Text, t.text.Color = "box", withAlpha(boxTitleColor, 0x60)
	}
	t.text.TextSize = clamp(14*t.g.scale, 9, 22)
	t.text.Refresh()
}

func (t *boxTitle) MinSize() fyne.Size {
	s := fyne.MeasureText(t.text.Text, t.text.TextSize, t.text.TextStyle)
	return fyne.NewSize(s.Width+8, s.Height+4)
}

func (t *boxTitle) CreateRenderer() fyne.WidgetRenderer {
	return &boxTitleRenderer{t: t}
}

type boxTitleRenderer struct{ t *boxTitle }

func (r *boxTitleRenderer) Layout(size fyne.Size) {
	r.t.text.Move(fyne.NewPos(4, 2))
	r.t.text.Resize(fyne.NewSize(max(0, size.Width-8), max(0, size.Height-4)))
}
func (r *boxTitleRenderer) MinSize() fyne.Size           { return r.t.MinSize() }
func (r *boxTitleRenderer) Refresh()                     { r.Layout(r.t.Size()); r.t.text.Refresh() }
func (r *boxTitleRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.t.text} }
func (r *boxTitleRenderer) Destroy()                     {}

func (t *boxTitle) Dragged(ev *fyne.DragEvent) {
	b := t.gb.b
	b.X += ev.Dragged.DX / t.g.scale
	b.Y += ev.Dragged.DY / t.g.scale
	t.g.layoutBoxes()
}

func (t *boxTitle) DragEnd() { t.g.u.save() }

func (t *boxTitle) DoubleTapped(*fyne.PointEvent) { t.g.renameBox(t.gb) }

func (t *boxTitle) TappedSecondary(ev *fyne.PointEvent) {
	g := t.g
	menu := fyne.NewMenu("",
		fyne.NewMenuItem("Rename…", func() { g.renameBox(t.gb) }),
		fyne.NewMenuItem("Delete box", func() { g.removeBox(t.gb) }),
	)
	widget.ShowPopUpMenuAtPosition(menu, g.u.win.Canvas(), ev.AbsolutePosition)
}

func (t *boxTitle) Cursor() desktop.Cursor { return desktop.PointerCursor }

// --- the corner grip: drag to resize

type boxGrip struct {
	widget.BaseWidget
	g     *GraphView
	gb    *gbox
	shape *canvas.Rectangle
}

func newBoxGrip(g *GraphView, gb *gbox) *boxGrip {
	s := canvas.NewRectangle(boxStrokeColor)
	s.TopLeftCornerRadius = boxGripSize
	k := &boxGrip{g: g, gb: gb, shape: s}
	k.ExtendBaseWidget(k)
	return k
}

func (k *boxGrip) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(k.shape)
}

func (k *boxGrip) Dragged(ev *fyne.DragEvent) {
	b := k.gb.b
	// Follow the pointer rather than summing deltas, so the grip stays
	// under it after being held at the minimum size.
	x, y := k.g.toWorld(k.Position().Add(ev.Position))
	b.W = max(boxMinSize, x-b.X)
	b.H = max(boxMinSize, y-b.Y)
	k.g.layoutBoxes()
}

func (k *boxGrip) DragEnd() { k.g.u.save() }

func (k *boxGrip) Cursor() desktop.Cursor { return desktop.NWSEResizeCursor }
