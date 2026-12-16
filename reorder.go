package main

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// ReorderGrid is a wrapping grid of cards that can be rearranged by dragging
// a card onto another card's place. It only reports the move through
// OnReorder; the owner updates its data and calls SetItems again. Any card
// grid (components, projects, ...) can use it.
type ReorderGrid struct {
	widget.BaseWidget

	// OnReorder is called when a card dragged from index from is dropped on
	// index to (indices into the last SetItems slice, from != to).
	OnReorder func(from, to int)

	grid    *fyne.Container
	overlay *fyne.Container
	source  *canvas.Rectangle // dims the card being dragged
	marker  *canvas.Rectangle // outlines where it will land
	ghost   *canvas.Rectangle // follows the pointer

	gen      int // bumped by SetItems so stale drags are ignored
	dragFrom int
	dragTo   int
	grab     fyne.Position // pointer offset inside the dragged card
}

func NewReorderGrid(cell fyne.Size) *ReorderGrid {
	g := &ReorderGrid{grid: container.NewGridWrap(cell), dragFrom: -1, dragTo: -1}
	accent := theme.Color(theme.ColorNamePrimary)
	g.source = canvas.NewRectangle(withAlpha(color.NRGBAModel.Convert(theme.Color(theme.ColorNameBackground)).(color.NRGBA), 0xaa))
	g.source.CornerRadius = 10
	g.marker = canvas.NewRectangle(color.Transparent)
	g.marker.StrokeColor = accent
	g.marker.StrokeWidth = 3
	g.marker.CornerRadius = 10
	g.ghost = canvas.NewRectangle(withAlpha(color.NRGBAModel.Convert(accent).(color.NRGBA), 0x40))
	g.ghost.StrokeColor = accent
	g.ghost.StrokeWidth = 1
	g.ghost.CornerRadius = 10
	g.overlay = container.NewWithoutLayout(g.source, g.marker, g.ghost)
	g.hideIndicators()
	g.ExtendBaseWidget(g)
	return g
}

func (g *ReorderGrid) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(g.grid, g.overlay))
}

// SetCellSize changes the size of every grid cell.
func (g *ReorderGrid) SetCellSize(s fyne.Size) {
	g.grid.Layout = layout.NewGridWrapLayout(s)
	g.grid.Refresh()
}

// SetItems replaces the cards shown, in order.
func (g *ReorderGrid) SetItems(objs []fyne.CanvasObject) {
	g.gen++
	g.endDrag()
	items := make([]fyne.CanvasObject, len(objs))
	for i, o := range objs {
		items[i] = newReorderItem(g, i, o)
	}
	g.grid.Objects = items
	g.grid.Refresh()
}

func (g *ReorderGrid) hideIndicators() {
	g.source.Hide()
	g.marker.Hide()
	g.ghost.Hide()
}

func (g *ReorderGrid) endDrag() {
	g.dragFrom, g.dragTo = -1, -1
	g.hideIndicators()
	g.overlay.Refresh()
}

// indexAt returns the cell nearest to p (relative to the grid), or -1.
func (g *ReorderGrid) indexAt(p fyne.Position) int {
	best, bestD := -1, float32(0)
	for i, o := range g.grid.Objects {
		pos, sz := o.Position(), o.Size()
		if p.X >= pos.X && p.X < pos.X+sz.Width && p.Y >= pos.Y && p.Y < pos.Y+sz.Height {
			return i
		}
		dx := p.X - (pos.X + sz.Width/2)
		dy := p.Y - (pos.Y + sz.Height/2)
		if d := dx*dx + dy*dy; best < 0 || d < bestD {
			best, bestD = i, d
		}
	}
	return best
}

func (g *ReorderGrid) dragged(it *reorderItem, ev *fyne.DragEvent) {
	if it.gen != g.gen || it.index >= len(g.grid.Objects) {
		return
	}
	if g.dragFrom != it.index {
		g.dragFrom = it.index
		g.grab = ev.Position.Subtract(ev.Dragged)
		g.source.Move(it.Position())
		g.source.Resize(it.Size())
		g.source.Show()
		g.ghost.Resize(it.Size())
		g.ghost.Show()
	}
	origin := fyne.CurrentApp().Driver().AbsolutePositionForObject(g.grid)
	p := ev.AbsolutePosition.Subtract(origin)
	g.ghost.Move(p.Subtract(g.grab))

	g.dragTo = g.indexAt(p)
	if g.dragTo >= 0 && g.dragTo != g.dragFrom {
		t := g.grid.Objects[g.dragTo]
		g.marker.Move(t.Position())
		g.marker.Resize(t.Size())
		g.marker.Show()
	} else {
		g.marker.Hide()
	}
	g.overlay.Refresh()
}

func (g *ReorderGrid) dragEnd(it *reorderItem) {
	if it.gen != g.gen {
		return
	}
	from, to := g.dragFrom, g.dragTo
	g.endDrag()
	if from >= 0 && to >= 0 && from != to && g.OnReorder != nil {
		g.OnReorder(from, to)
	}
}

// reorderItem wraps one card to make it draggable. Buttons inside the card
// still get their taps; a drag starting anywhere on the card moves it.
type reorderItem struct {
	widget.BaseWidget
	g       *ReorderGrid
	gen     int
	index   int
	content fyne.CanvasObject
}

func newReorderItem(g *ReorderGrid, index int, content fyne.CanvasObject) *reorderItem {
	it := &reorderItem{g: g, gen: g.gen, index: index, content: content}
	it.ExtendBaseWidget(it)
	return it
}

func (it *reorderItem) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(it.content)
}

func (it *reorderItem) MinSize() fyne.Size { return it.content.MinSize() }

func (it *reorderItem) Dragged(ev *fyne.DragEvent) { it.g.dragged(it, ev) }
func (it *reorderItem) DragEnd()                   { it.g.dragEnd(it) }

// moveIndex moves s[from] to position to, shifting the items in between.
func moveIndex[T any](s []T, from, to int) {
	if from < 0 || to < 0 || from >= len(s) || to >= len(s) || from == to {
		return
	}
	v := s[from]
	if from < to {
		copy(s[from:to], s[from+1:to+1])
	} else {
		copy(s[to+1:from+1], s[to:from])
	}
	s[to] = v
}
