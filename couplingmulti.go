package main

import (
	"fmt"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
)

// Group moves on the Service Coupling graph.
//
// Right-drag a component: it moves together with every component linked to
// it, directly or through other links (links are undirected, so the
// "children" of a component are the cluster hanging off it).
// Ctrl+drag or Alt+drag on empty space draws a selection rectangle; dragging
// any selected component then moves them all; a click on empty space clears
// the selection.

// linkedCluster returns the ids reachable from id through links (id first).
func linkedCluster(links []Coupling, id string) []string {
	out := []string{id}
	seen := map[string]bool{id: true}
	for i := 0; i < len(out); i++ {
		for _, l := range links {
			var other string
			switch out[i] {
			case l.A:
				other = l.B
			case l.B:
				other = l.A
			default:
				continue
			}
			if !seen[other] {
				seen[other] = true
				out = append(out, other)
			}
		}
	}
	return out
}

// cnodesByID picks the nodes with the given ids.
func cnodesByID(nodes []*cnode, ids []string) []*cnode {
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	var out []*cnode
	for _, n := range nodes {
		if want[n.comp.ID] {
			out = append(out, n)
		}
	}
	return out
}

// cnodesInRect returns the nodes whose centre is inside the rectangle
// (x, y, w, h), which may have a negative width or height.
func cnodesInRect(nodes []*cnode, x, y, w, h float32) []*cnode {
	x, y, w, h = normRect(x, y, w, h)
	var out []*cnode
	for _, n := range nodes {
		if n.x >= x && n.x <= x+w && n.y >= y && n.y <= y+h {
			out = append(out, n)
		}
	}
	return out
}

// moveCnodes shifts nodes by a screen-space delta at the given zoom.
func moveCnodes(nodes []*cnode, dx, dy, scale float32) {
	for _, n := range nodes {
		n.x += dx / scale
		n.y += dy / scale
	}
}

func hasCnode(nodes []*cnode, n *cnode) bool {
	for _, m := range nodes {
		if m == n {
			return true
		}
	}
	return false
}

// setSelection replaces the selection and rebuilds the highlight rings.
func (g *CouplingGraph) setSelection(nodes []*cnode) {
	g.sel = nodes
	g.rings = g.rings[:0]
	for range nodes {
		c := canvas.NewCircle(theme.Color(theme.ColorNameSelection))
		c.StrokeColor = theme.Color(theme.ColorNameFocus)
		c.StrokeWidth = 3
		g.rings = append(g.rings, c)
	}
	g.buildObjs()
}

func (g *CouplingGraph) clearSelection() {
	if len(g.sel) > 0 {
		g.setSelection(nil)
		g.Refresh()
	}
}

func (g *CouplingGraph) layoutSelection() {
	for i, n := range g.sel {
		if i >= len(g.rings) {
			break
		}
		p := g.toScreen(n.x, n.y)
		r := couplingR*g.scale + 6
		g.rings[i].Resize(fyne.NewSize(2*r, 2*r))
		g.rings[i].Move(fyne.NewPos(p.X-r, p.Y-r))
		g.rings[i].Refresh()
	}
	if g.marq == nil {
		g.marqRect.Hide()
		return
	}
	x, y, w, h := normRect(g.marq.X, g.marq.Y, g.marq.W, g.marq.H)
	g.marqRect.Move(g.toScreen(x, y))
	g.marqRect.Resize(fyne.NewSize(w*g.scale, h*g.scale))
	g.marqRect.Show()
	g.marqRect.Refresh()
}

func (g *CouplingGraph) toWorld(p fyne.Position) (float32, float32) {
	c := g.center()
	return (p.X - c.X) / g.scale, (p.Y - c.Y) / g.scale
}

// saveNodes stores the nodes' positions and writes the board in the
// background (the fsync used to freeze the UI).
func (g *CouplingGraph) saveNodes(nodes []*cnode) {
	b := g.u.board
	for _, n := range nodes {
		b.SetGraphPos(n.id, n.x, n.y)
	}
	b.SaveAsync(func(err error) {
		if err != nil {
			fyne.Do(func() { showErr(fmt.Errorf("saving board: %w", err), g.u.win) })
		}
	})
}

// --- right-drag: a node with everything linked to it

const couplingRightDragThreshold = 4

func (g *CouplingGraph) beginRightDrag(n *cnode, at fyne.Position) {
	g.endRightDrag()
	g.rdrag, g.rdragLast, g.rdragStart, g.rdragMoved = n, at, at, false
}

func (g *CouplingGraph) moveRightDrag(ev *desktop.MouseEvent) {
	if g.rdrag == nil {
		return
	}
	if ev.Button&desktop.MouseButtonSecondary == 0 {
		g.endRightDrag()
		return
	}
	if !g.rdragMoved {
		t := ev.AbsolutePosition.Subtract(g.rdragStart)
		if abs(t.X) < couplingRightDragThreshold && abs(t.Y) < couplingRightDragThreshold {
			return
		}
		g.rdragMoved = true
		g.rdragGroup = cnodesByID(g.nodes, linkedCluster(g.u.board.Couplings, g.rdrag.comp.ID))
	}
	d := ev.AbsolutePosition.Subtract(g.rdragLast)
	g.rdragLast = ev.AbsolutePosition
	moveCnodes(g.rdragGroup, d.X, d.Y, g.scale)
	g.layoutObjects()
}

func (g *CouplingGraph) endRightDrag() {
	if g.rdrag == nil {
		return
	}
	group := g.rdragGroup
	g.rdrag, g.rdragGroup = nil, nil
	if len(group) > 0 {
		g.saveNodes(group)
	}
}

// --- background: marquee and click-to-clear

func (g *CouplingGraph) startMarquee(ev *fyne.DragEvent) {
	x, y := g.toWorld(ev.Position.Subtract(ev.Dragged))
	g.marq = &GraphBox{X: x, Y: y}
	g.setSelection(nil)
}

func (g *CouplingGraph) dragMarquee(ev *fyne.DragEvent) {
	x, y := g.toWorld(ev.Position)
	g.marq.W, g.marq.H = x-g.marq.X, y-g.marq.Y
	g.layoutSelection()
}

func (g *CouplingGraph) endMarquee() {
	m := g.marq
	g.marq = nil
	if m == nil {
		return
	}
	g.setSelection(cnodesInRect(g.nodes, m.X, m.Y, m.W, m.H))
	g.Refresh()
}

// Tapped (a click on empty space) clears the selection.
func (g *CouplingGraph) Tapped(*fyne.PointEvent) { g.clearSelection() }

func (g *CouplingGraph) MouseIn(*desktop.MouseEvent)       {}
func (g *CouplingGraph) MouseMoved(ev *desktop.MouseEvent) { g.moveRightDrag(ev) }
func (g *CouplingGraph) MouseOut()                         {}
func (g *CouplingGraph) MouseDown(*desktop.MouseEvent)     {}
func (g *CouplingGraph) MouseUp(ev *desktop.MouseEvent) {
	if ev.Button == desktop.MouseButtonSecondary {
		g.endRightDrag()
	}
}

func (w *couplingNodeWidget) MouseDown(ev *desktop.MouseEvent) {
	if ev.Button == desktop.MouseButtonSecondary {
		w.g.beginRightDrag(w.n, ev.AbsolutePosition)
	}
}

func (w *couplingNodeWidget) MouseUp(ev *desktop.MouseEvent) {
	if ev.Button == desktop.MouseButtonSecondary {
		w.g.endRightDrag()
	}
}
