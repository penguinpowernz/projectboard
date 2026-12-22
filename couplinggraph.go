package main

import (
	"fmt"
	"image/color"
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The Service Coupling graph shows components only, each in its project's
// colour, to map which components talk to each other at the service level.
// Drag a component onto another's halo to link them; drag it onto the halo
// of a component it is already linked to, to unlink them. A node that was
// used to link or unlink springs back to where the drag began, so the
// layout only changes when a node is dropped on empty space. Background
// drag pans, scroll zooms. Positions are saved in the board under "k:<id>",
// links in Board.Couplings.

const couplingR = 18

type cnode struct {
	id    string
	comp  *Component
	x, y  float32
	fromX float32
	fromY float32
	col   color.NRGBA

	w     *couplingNodeWidget
	label *canvas.Text
	halo  *canvas.Circle
}

type cedge struct {
	a, b *cnode
	line *canvas.Line
}

type CouplingGraph struct {
	widget.BaseWidget
	u *ui

	nodes []*cnode
	edges []*cedge
	objs  []fyne.CanvasObject

	size     fyne.Size
	scale    float32
	offset   fyne.Position
	userView bool

	dragNode   *cnode
	haloTarget *cnode

	// Group moves (couplingmulti.go).
	sel        []*cnode          // selected by the marquee
	rings      []*canvas.Circle  // highlight round each selected node
	marq       *GraphBox         // marquee being drawn, world units
	marqRect   *canvas.Rectangle // its on-screen rectangle
	bgDrag     bool              // a background drag is under way
	panning    bool              // ...and it pans
	groupDrag  bool              // a selected node's drag is moving the group
	rdrag      *cnode            // node pressed with the right button
	rdragGroup []*cnode
	rdragStart fyne.Position
	rdragLast  fyne.Position
	rdragMoved bool
}

func NewCouplingGraph(u *ui) *CouplingGraph {
	g := &CouplingGraph{u: u, scale: 1}
	g.marqRect = canvas.NewRectangle(withAlpha(color.NRGBA{R: 0x60, G: 0xa0, B: 0xff, A: 0xff}, 0x30))
	g.marqRect.StrokeColor = color.NRGBA{R: 0x60, G: 0xa0, B: 0xff, A: 0xff}
	g.marqRect.StrokeWidth = 1.5
	g.marqRect.Hide()
	g.ExtendBaseWidget(g)
	return g
}

// Rebuild recreates the nodes for comps. Nodes without a saved position are
// placed on a circle, grouped by project.
func (g *CouplingGraph) Rebuild(comps []*Component) {
	b := g.u.board
	g.nodes, g.edges = nil, nil
	g.dragNode, g.haloTarget = nil, nil
	g.sel, g.rings, g.marq, g.rdrag, g.rdragGroup = nil, nil, nil, nil, nil
	byID := map[string]*cnode{}

	// Group by project so the default layout keeps projects together.
	ordered := make([]*Component, 0, len(comps))
	seen := map[string]bool{}
	var projOrder []string
	byProj := map[string][]*Component{}
	for _, c := range comps {
		if seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		if _, ok := byProj[c.ProjectID]; !ok {
			projOrder = append(projOrder, c.ProjectID)
		}
		byProj[c.ProjectID] = append(byProj[c.ProjectID], c)
	}
	for _, p := range projOrder {
		ordered = append(ordered, byProj[p]...)
	}
	radius := float32(math.Max(160, float64(len(ordered))*couplingR*1.6/(2*math.Pi)))
	placed := false
	for i, c := range ordered {
		col := unassignedColor
		if p := b.Project(c.ProjectID); p != nil {
			col = parseHex(p.Color)
		}
		n := &cnode{id: "k:" + c.ID, comp: c, col: col}
		if pos, ok := b.GraphPos[n.id]; ok {
			n.x, n.y = pos.X, pos.Y
		} else {
			a := 2 * math.Pi * float64(i) / float64(len(ordered))
			n.x, n.y = float32(math.Cos(a))*radius, float32(math.Sin(a))*radius
			b.SetGraphPos(n.id, n.x, n.y)
			placed = true
		}
		circle := canvas.NewCircle(withAlpha(col, 0xcc))
		circle.StrokeColor = col
		circle.StrokeWidth = 2
		n.w = &couplingNodeWidget{g: g, n: n, circle: circle}
		n.w.ExtendBaseWidget(n.w)
		n.label = canvas.NewText(c.Name, theme.Color(theme.ColorNameForeground))
		n.label.TextSize = theme.TextSize() * 0.85
		n.halo = canvas.NewCircle(color.Transparent)
		n.halo.Hide()
		g.nodes = append(g.nodes, n)
		byID[c.ID] = n
	}
	g.edges = g.buildEdges(byID)
	if placed {
		g.u.save()
	}

	g.buildObjs()
	if !g.userView {
		g.fit()
	}
	g.Refresh()
}

// buildObjs rebuilds the draw list, bottom to top.
func (g *CouplingGraph) buildObjs() {
	g.objs = g.objs[:0]
	for _, n := range g.nodes {
		g.objs = append(g.objs, n.halo)
	}
	for _, e := range g.edges {
		g.objs = append(g.objs, e.line)
	}
	for _, r := range g.rings {
		g.objs = append(g.objs, r)
	}
	for _, n := range g.nodes {
		g.objs = append(g.objs, n.w)
	}
	for _, n := range g.nodes {
		g.objs = append(g.objs, n.label)
	}
	g.objs = append(g.objs, g.marqRect)
}

// buildEdges makes a line for every coupling whose ends are both on the graph.
func (g *CouplingGraph) buildEdges(byID map[string]*cnode) []*cedge {
	var out []*cedge
	for _, cp := range g.u.board.Couplings {
		na, nb := byID[cp.A], byID[cp.B]
		if na == nil || nb == nil {
			continue
		}
		l := canvas.NewLine(withAlpha(na.col, 0xd0))
		l.StrokeWidth = 3
		out = append(out, &cedge{a: na, b: nb, line: l})
	}
	return out
}

// refreshEdges redraws the links after a coupling changed, leaving the node
// widgets alone (a full Rebuild recreates every one of them).
func (g *CouplingGraph) refreshEdges() {
	byID := make(map[string]*cnode, len(g.nodes))
	for _, n := range g.nodes {
		byID[n.comp.ID] = n
	}
	g.edges = g.buildEdges(byID)
	g.buildObjs()
	g.Refresh()
}

func (g *CouplingGraph) center() fyne.Position {
	return fyne.NewPos(g.size.Width/2+g.offset.X, g.size.Height/2+g.offset.Y)
}

func (g *CouplingGraph) toScreen(x, y float32) fyne.Position {
	c := g.center()
	return fyne.NewPos(c.X+x*g.scale, c.Y+y*g.scale)
}

// fit zooms and pans so every node is in view.
func (g *CouplingGraph) fit() {
	if len(g.nodes) == 0 || g.size.Width <= 0 || g.size.Height <= 0 {
		return
	}
	minX, minY := float32(math.MaxFloat32), float32(math.MaxFloat32)
	maxX, maxY := -minX, -minY
	for _, n := range g.nodes {
		minX, maxX = min(minX, n.x), max(maxX, n.x)
		minY, maxY = min(minY, n.y), max(maxY, n.y)
	}
	const pad = couplingR + couplingHalo + 40
	w, h := maxX-minX+2*pad, maxY-minY+2*pad
	g.scale = clamp(min(g.size.Width/w, g.size.Height/h), 0.1, 1.5)
	g.offset = fyne.NewPos(-(minX+maxX)/2*g.scale, -(minY+maxY)/2*g.scale)
}

// FitView zooms to show every node.
func (g *CouplingGraph) FitView() {
	g.userView = false
	g.fit()
	g.layoutObjects()
}

const couplingHalo = 30

// nodeAt is the node, other than skip, whose halo covers world point (x, y),
// the nearest if several do.
func (g *CouplingGraph) nodeAt(x, y float32, skip *cnode) *cnode {
	var best *cnode
	bestD := float32(math.MaxFloat32)
	hr := float32(couplingR + couplingHalo)
	for _, n := range g.nodes {
		if n == skip {
			continue
		}
		dx, dy := n.x-x, n.y-y
		if d := dx*dx + dy*dy; d <= hr*hr && d < bestD {
			best, bestD = n, d
		}
	}
	return best
}

func (g *CouplingGraph) layoutObjects() {
	r := couplingR * g.scale
	for _, n := range g.nodes {
		p := g.toScreen(n.x, n.y)
		n.w.Resize(fyne.NewSize(2*r, 2*r))
		n.w.Move(fyne.NewPos(p.X-r, p.Y-r))
		ls := n.label.MinSize()
		n.label.Move(fyne.NewPos(p.X-ls.Width/2, p.Y+r+2))
		n.label.Refresh()
	}
	for _, e := range g.edges {
		e.line.Position1 = g.toScreen(e.a.x, e.a.y)
		e.line.Position2 = g.toScreen(e.b.x, e.b.y)
		e.line.Refresh()
	}
	g.layoutHalos()
	g.layoutSelection()
}

// layoutHalos shows a drop ring round every node but the one being dragged;
// the one the drag is over is drawn stronger.
func (g *CouplingGraph) layoutHalos() {
	for _, n := range g.nodes {
		h := n.halo
		if g.dragNode == nil || n == g.dragNode {
			h.Hide()
			continue
		}
		fill, stroke, width := uint8(0x28), uint8(0x70), float32(1.5)
		if n == g.haloTarget {
			fill, stroke, width = 0x60, 0xff, 3
		}
		h.FillColor = withAlpha(n.col, fill)
		h.StrokeColor = withAlpha(n.col, stroke)
		h.StrokeWidth = width
		p := g.toScreen(n.x, n.y)
		r := (couplingR + couplingHalo) * g.scale
		h.Resize(fyne.NewSize(2*r, 2*r))
		h.Move(fyne.NewPos(p.X-r, p.Y-r))
		h.Show()
		h.Refresh()
	}
}

// --- background: pan and zoom

func (g *CouplingGraph) Dragged(ev *fyne.DragEvent) {
	if !g.bgDrag {
		g.bgDrag = true
		g.panning = !ctrlHeld()
		if !g.panning {
			g.startMarquee(ev)
		}
	}
	if g.marq != nil {
		g.dragMarquee(ev)
		return
	}
	if !g.panning {
		return
	}
	g.userView = true
	g.offset = g.offset.Add(ev.Dragged)
	g.layoutObjects()
}

func (g *CouplingGraph) DragEnd() {
	g.bgDrag, g.panning = false, false
	g.endMarquee()
}

func (g *CouplingGraph) Scrolled(ev *fyne.ScrollEvent) {
	g.userView = true
	factor := float32(math.Exp(float64(ev.Scrolled.DY) * scrollZoomRate))
	ns := clamp(g.scale*factor, 0.1, 4)
	c := g.center()
	wx, wy := (ev.Position.X-c.X)/g.scale, (ev.Position.Y-c.Y)/g.scale
	g.scale = ns
	g.offset = fyne.NewPos(
		ev.Position.X-g.size.Width/2-wx*ns,
		ev.Position.Y-g.size.Height/2-wy*ns,
	)
	g.layoutObjects()
}

func (g *CouplingGraph) CreateRenderer() fyne.WidgetRenderer { return &couplingRenderer{g: g} }

type couplingRenderer struct{ g *CouplingGraph }

func (r *couplingRenderer) Layout(size fyne.Size) {
	r.g.size = size
	if !r.g.userView {
		r.g.fit()
	}
	r.g.layoutObjects()
}
func (r *couplingRenderer) MinSize() fyne.Size           { return fyne.NewSize(100, 100) }
func (r *couplingRenderer) Refresh()                     { r.g.layoutObjects() }
func (r *couplingRenderer) Objects() []fyne.CanvasObject { return r.g.objs }
func (r *couplingRenderer) Destroy()                     {}

// --- nodes

type couplingNodeWidget struct {
	widget.BaseWidget
	g      *CouplingGraph
	n      *cnode
	circle *canvas.Circle
}

func (w *couplingNodeWidget) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(w.circle)
}

func (w *couplingNodeWidget) Dragged(ev *fyne.DragEvent) {
	g := w.g
	if hasCnode(g.sel, w.n) {
		g.groupDrag = true
		moveCnodes(g.sel, ev.Dragged.DX, ev.Dragged.DY, g.scale)
		g.layoutObjects()
		return
	}
	g.clearSelection()
	if g.dragNode != w.n {
		w.n.fromX, w.n.fromY = w.n.x, w.n.y
		g.dragNode = w.n
	}
	w.n.x += ev.Dragged.DX / g.scale
	w.n.y += ev.Dragged.DY / g.scale
	g.haloTarget = g.nodeAt(w.n.x, w.n.y, w.n)
	g.layoutObjects()
}

// DragEnd links the dragged node to the node whose halo it was dropped in,
// or unlinks them if they were linked, and puts it back where it started.
// Dropped anywhere else, the node stays where it is.
func (w *couplingNodeWidget) DragEnd() {
	g := w.g
	if g.groupDrag {
		g.groupDrag = false
		g.saveNodes(g.sel)
		return
	}
	var target *cnode
	if g.dragNode == w.n {
		target = g.haloTarget
	}
	g.dragNode, g.haloTarget = nil, nil
	b := g.u.board
	if target != nil {
		w.n.x, w.n.y = w.n.fromX, w.n.fromY
		linked := b.ToggleCoupling(w.n.comp.ID, target.comp.ID)
		verb := "Unlinked "
		if linked {
			verb = "Linked "
		}
		if g.u.graph != nil && g.u.graph.OnHover != nil {
			g.u.graph.OnHover(verb + w.n.comp.Name + " ↔ " + target.comp.Name)
		}
	}
	b.SetGraphPos(w.n.id, w.n.x, w.n.y)
	// Write in the background: the fsync used to freeze the UI after a link.
	b.SaveAsync(func(err error) {
		if err != nil {
			fyne.Do(func() { showErr(fmt.Errorf("saving board: %w", err), g.u.win) })
		}
	})
	if target != nil {
		g.refreshEdges()
	}
	g.layoutObjects()
}

func (g *CouplingGraph) comps() []*Component {
	out := make([]*Component, len(g.nodes))
	for i, n := range g.nodes {
		out[i] = n.comp
	}
	return out
}

func (w *couplingNodeWidget) MouseIn(*desktop.MouseEvent) {
	w.circle.StrokeWidth = 4
	w.circle.Refresh()
}
func (w *couplingNodeWidget) MouseMoved(ev *desktop.MouseEvent) { w.g.moveRightDrag(ev) }
func (w *couplingNodeWidget) MouseOut() {
	w.circle.StrokeWidth = 2
	w.circle.Refresh()
}
func (w *couplingNodeWidget) Cursor() desktop.Cursor { return desktop.PointerCursor }

// buildCouplingPane wraps the graph with a one-line help bar and a Fit button.
func (u *ui) buildCouplingPane() fyne.CanvasObject {
	help := widget.NewLabel("Service Coupling · drag a component onto another's halo to link them, onto a linked one to unlink · drag background to pan · Ctrl/Alt+drag to select several · right-drag to move a node with its links · scroll to zoom")
	help.Importance = widget.LowImportance
	help.Truncation = fyne.TextTruncateEllipsis
	fit := newIconButton("Fit", theme.ZoomFitIcon(), u.coupling.FitView)
	fit.Importance = widget.LowImportance
	return container.NewBorder(nil, container.NewBorder(nil, nil, nil, fit, help), nil, nil, u.coupling)
}
