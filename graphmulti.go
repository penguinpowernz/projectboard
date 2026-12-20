package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
)

// Multi-selection. Ctrl+drag on the background draws a marquee; the nodes
// inside it become the selection, highlighted with rings. Dragging any of
// them moves them all, and in absolute mode the new positions are saved as
// for a single node. A click on empty space (or selecting a node) clears it.
// Plain drag still pans and Shift+drag still draws a named box.

// ctrlHeld reports whether Ctrl or Alt is down right now (either starts a
// marquee; some window managers grab Alt+drag, so Ctrl is the fallback).
func ctrlHeld() bool {
	a := fyne.CurrentApp()
	if a == nil {
		return false
	}
	d, ok := a.Driver().(desktop.Driver)
	return ok && d.CurrentKeyModifiers()&(fyne.KeyModifierControl|fyne.KeyModifierAlt) != 0
}

// nodesInRect returns the nodes whose centre lies inside the rectangle
// (x, y, w, h), which may have a negative width or height.
func nodesInRect(nodes []*gnode, x, y, w, h float32) []*gnode {
	x, y, w, h = normRect(x, y, w, h)
	var out []*gnode
	for _, n := range nodes {
		if n.x >= x && n.x <= x+w && n.y >= y && n.y <= y+h {
			out = append(out, n)
		}
	}
	return out
}

// setMulti replaces the multi-selection; the caller rebuilds the draw list.
func (g *GraphView) setMulti(nodes []*gnode) {
	g.multi = nodes
	g.multiRing = g.multiRing[:0]
	for range nodes {
		c := canvas.NewCircle(theme.Color(theme.ColorNameSelection))
		c.StrokeColor = theme.Color(theme.ColorNameFocus)
		c.StrokeWidth = 3
		g.multiRing = append(g.multiRing, c)
	}
}

func (g *GraphView) isMulti(n *gnode) bool {
	for _, m := range g.multi {
		if m == n {
			return true
		}
	}
	return false
}

// layoutMulti places the highlight rings around the selected nodes.
func (g *GraphView) layoutMulti() {
	for i, n := range g.multi {
		if i >= len(g.multiRing) {
			break
		}
		p := g.toScreen(n.x, n.y)
		r := n.r*g.scale + 6
		g.multiRing[i].Resize(fyne.NewSize(2*r, 2*r))
		g.multiRing[i].Move(fyne.NewPos(p.X-r, p.Y-r))
		g.multiRing[i].Refresh()
	}
	if g.marq == nil {
		return
	}
	x, y, w, h := normRect(g.marq.X, g.marq.Y, g.marq.W, g.marq.H)
	g.drawRect.Move(g.toScreen(x, y))
	g.drawRect.Resize(fyne.NewSize(w*g.scale, h*g.scale))
	g.drawRect.Show()
	g.drawRect.Refresh()
}

func (g *GraphView) startMarquee(ev *fyne.DragEvent) {
	x, y := g.toWorld(ev.Position.Subtract(ev.Dragged))
	g.marq = &GraphBox{X: x, Y: y}
	g.Select(nil)
}

func (g *GraphView) dragMarquee(ev *fyne.DragEvent) {
	x, y := g.toWorld(ev.Position)
	g.marq.W, g.marq.H = x-g.marq.X, y-g.marq.Y
	g.layoutBoxes()
	g.layoutMulti()
}

// endMarquee selects the nodes inside the marquee, if one was being drawn.
func (g *GraphView) endMarquee() {
	m := g.marq
	g.marq = nil
	if m == nil {
		return
	}
	g.setMulti(nodesInRect(g.nodes, m.X, m.Y, m.W, m.H))
	g.rebuildObjs()
	g.layoutBoxes()
	g.layoutObjects()
	g.TakeKeyboard()
	g.Refresh()
}

// dragMulti moves every selected node by a screen-space delta.
func (g *GraphView) dragMulti(dx, dy float32) {
	hideReadmeHover()
	g.follow = nil
	for _, n := range g.multi {
		n.dragging = true
		n.x += dx / g.scale
		n.y += dy / g.scale
	}
	g.Wake()
	g.layoutObjects()
}

// endDragMulti drops the selected nodes where they are; in absolute mode
// their positions are saved.
func (g *GraphView) endDragMulti() {
	for _, n := range g.multi {
		n.dragging = false
	}
	if g.absolute() {
		for _, n := range g.multi {
			g.u.board.SetGraphPos(n.id, n.x, n.y)
		}
		g.u.save()
	}
	g.Wake()
}
