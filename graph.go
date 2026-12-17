package main

import (
	"image/color"
	"math"
	"math/rand"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Physics tuning, in world units (1 unit == 1px at zoom 1).
const (
	repulsion   = 9000  // node–node push
	springK     = 0.04  // edge pull strength
	springRest  = 110   // edge natural length
	gravity     = 0.012 // pull towards the origin, keeps islands together
	damping     = 0.82
	maxVelocity = 40
	settleSpeed = 0.08 // mean speed under which the layout counts as settled

	projectRadius   = 26
	componentRadius = 13
)

var unassignedColor = color.NRGBA{0x90, 0xa4, 0xae, 0xff}

type gnode struct {
	id       string
	proj     *Project   // set for project nodes
	comp     *Component // set for component nodes
	x, y     float32
	vx, vy   float32
	r        float32
	dragging bool

	w     *nodeWidget
	label *canvas.Text
}

type gedge struct {
	a, b *gnode
	line *canvas.Line
}

// GraphView is a force-directed view of projects and their components.
// Background drag pans, scroll zooms, nodes can be dragged; double-click a
// component for its actions modal, right-click for a quick menu.
//
// In absolute mode (Settings.GraphAbsolute) there is no physics: every node
// stays where it is put, and its position is saved in the board so it is
// there again after a restart. New nodes are dropped in a free spot near
// their project and pinned there; Re-layout runs the physics once and pins
// the result.
type GraphView struct {
	widget.BaseWidget
	u *ui

	nodes []*gnode
	edges []*gedge
	saved map[string][2]float32 // positions kept across rebuilds
	objs  []fyne.CanvasObject

	size     fyne.Size
	scale    float32
	offset   fyne.Position // pan, in screen px
	userView bool          // user has panned/zoomed: stop auto-fitting
	settled  bool
	laying   bool // absolute mode: a one-off Re-layout is running

	stop    chan struct{}
	OnHover func(text string)
}

func NewGraphView(u *ui) *GraphView {
	g := &GraphView{u: u, saved: map[string][2]float32{}, scale: 1}
	g.ExtendBaseWidget(g)
	return g
}

// Rebuild recreates the nodes from the board, keeping positions of nodes
// that were already on screen.
func (g *GraphView) Rebuild(projects []*Project, comps []*Component) {
	for _, n := range g.nodes {
		g.saved[n.id] = [2]float32{n.x, n.y}
	}
	g.nodes, g.edges = nil, nil
	byProject := map[string]*gnode{}

	abs := g.absolute()
	pinned := false // absolute mode placed a new node: save the board
	place := func(n *gnode, nearX, nearY, spread float32) {
		bp, onBoard := g.u.board.GraphPos[n.id]
		if p, ok := g.saved[n.id]; ok && !abs {
			n.x, n.y = p[0], p[1]
			return
		}
		if onBoard {
			n.x, n.y = bp.X, bp.Y
			return
		}
		if abs {
			n.x, n.y = g.freeSpot(n.r, nearX, nearY, spread)
			g.u.board.SetGraphPos(n.id, n.x, n.y)
			pinned = true
			return
		}
		n.x = nearX + (rand.Float32()-0.5)*spread
		n.y = nearY + (rand.Float32()-0.5)*spread
	}

	for i, p := range projects {
		n := &gnode{id: "p:" + p.ID, proj: p, r: projectRadius}
		a := 2 * math.Pi * float64(i) / float64(max(len(projects), 1))
		place(n, float32(math.Cos(a))*180, float32(math.Sin(a))*180, 20)
		g.addNode(n, parseHex(p.Color), p.Name, true)
		byProject[p.ID] = n
	}
	for _, c := range comps {
		n := &gnode{id: "c:" + c.ID, comp: c, r: componentRadius}
		col := unassignedColor
		hub := byProject[c.ProjectID]
		if hub != nil {
			col = parseHex(hub.proj.Color)
			place(n, hub.x, hub.y, 80)
		} else {
			place(n, 0, 0, 300)
		}
		g.addNode(n, col, c.Name, false)
		if hub != nil {
			l := canvas.NewLine(withAlpha(col, 0xb0))
			l.StrokeWidth = 2
			g.edges = append(g.edges, &gedge{a: hub, b: n, line: l})
		}
	}

	// Draw order: edges, then nodes, then labels on top.
	g.objs = g.objs[:0]
	for _, e := range g.edges {
		g.objs = append(g.objs, e.line)
	}
	for _, n := range g.nodes {
		g.objs = append(g.objs, n.w)
	}
	for _, n := range g.nodes {
		g.objs = append(g.objs, n.label)
	}
	if pinned {
		g.u.save()
	}
	g.Wake()
	if !g.userView {
		g.fit() // absolute mode doesn't tick, so fit here
	}
	g.Refresh()
}

// absolute reports whether nodes are pinned rather than simulated.
func (g *GraphView) absolute() bool { return g.u.board.Settings.GraphAbsolute }

// freeSpot picks a point near (nx, ny) where a node of radius r doesn't
// overlap any node placed so far, widening the search as it goes.
func (g *GraphView) freeSpot(r, nx, ny, spread float32) (float32, float32) {
	x, y := nx, ny
	for try := 0; try < 60; try++ {
		s := spread + float32(try)*r
		x = nx + (rand.Float32()-0.5)*s
		y = ny + (rand.Float32()-0.5)*s
		clear := true
		for _, o := range g.nodes {
			dx, dy := o.x-x, o.y-y
			gap := o.r + r + 24 // room for a label between them
			if dx*dx+dy*dy < gap*gap {
				clear = false
				break
			}
		}
		if clear {
			break
		}
	}
	return x, y
}

// PinAll saves every node's current position, so turning absolute mode on
// keeps the graph looking as it does now.
func (g *GraphView) PinAll() {
	for _, n := range g.nodes {
		g.u.board.SetGraphPos(n.id, n.x, n.y)
	}
}

// SetAbsolute is called after the absolute setting changes.
func (g *GraphView) SetAbsolute(on bool) {
	g.laying = false
	for _, n := range g.nodes {
		n.vx, n.vy = 0, 0
	}
	if on {
		g.PinAll()
	}
	g.Wake()
}

func (g *GraphView) addNode(n *gnode, col color.NRGBA, name string, bold bool) {
	c := canvas.NewCircle(col)
	if n.comp != nil {
		c.FillColor = withAlpha(col, 0x99)
	}
	c.StrokeColor = col
	c.StrokeWidth = 2
	n.w = newNodeWidget(g, n, c)
	n.label = canvas.NewText(name, theme.Color(theme.ColorNameForeground))
	n.label.TextStyle = fyne.TextStyle{Bold: bold}
	g.nodes = append(g.nodes, n)
}

// Wake restarts the simulation after something changed. In absolute mode
// nothing moves by itself, so it only runs during a Re-layout.
func (g *GraphView) Wake() { g.settled = g.absolute() && !g.laying }

// Relayout scatters the nodes and lets them settle again.
func (g *GraphView) Relayout() {
	g.saved = map[string][2]float32{}
	for _, n := range g.nodes {
		n.x = (rand.Float32() - 0.5) * 400
		n.y = (rand.Float32() - 0.5) * 400
		n.vx, n.vy = 0, 0
	}
	g.userView = false
	g.laying = g.absolute()
	g.Wake()
}

// FitView zooms and pans so the whole graph is visible, and resumes
// auto-fitting.
func (g *GraphView) FitView() {
	g.userView = false
	g.fit()
	g.layoutObjects()
}

// Start runs the animation loop; Stop ends it (call when hidden).
func (g *GraphView) Start() {
	if g.stop != nil {
		return
	}
	g.stop = make(chan struct{})
	go func(stop chan struct{}) {
		t := time.NewTicker(16 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				fyne.Do(g.tick)
			}
		}
	}(g.stop)
}

func (g *GraphView) Stop() {
	if g.stop != nil {
		close(g.stop)
		g.stop = nil
	}
}

func (g *GraphView) tick() {
	if g.settled {
		return
	}
	g.step()
	if !g.userView {
		g.fit()
	}
	g.layoutObjects()
	if g.settled && g.laying {
		// Absolute mode's one-off Re-layout is done: pin the result.
		g.laying = false
		g.PinAll()
		g.u.save()
	}
}

// step advances the simulation one frame (Fruchterman–Reingold-ish).
func (g *GraphView) step() {
	for i, a := range g.nodes {
		for _, b := range g.nodes[i+1:] {
			dx, dy := a.x-b.x, a.y-b.y
			d2 := dx*dx + dy*dy
			if d2 < 1 {
				dx, dy, d2 = rand.Float32()-0.5, rand.Float32()-0.5, 1
			}
			d := sqrt(d2)
			// Bigger nodes push harder.
			f := repulsion * (a.r + b.r) / (2 * componentRadius) / d2
			fx, fy := f*dx/d, f*dy/d
			a.vx += fx
			a.vy += fy
			b.vx -= fx
			b.vy -= fy
		}
	}
	for _, e := range g.edges {
		dx, dy := e.b.x-e.a.x, e.b.y-e.a.y
		d := sqrt(dx*dx+dy*dy) + 0.01
		f := springK * (d - springRest)
		fx, fy := f*dx/d, f*dy/d
		e.a.vx += fx
		e.a.vy += fy
		e.b.vx -= fx
		e.b.vy -= fy
	}

	var total float32
	dragging := false
	for _, n := range g.nodes {
		if n.dragging {
			n.vx, n.vy = 0, 0
			dragging = true
			continue
		}
		n.vx = clamp((n.vx-n.x*gravity)*damping, -maxVelocity, maxVelocity)
		n.vy = clamp((n.vy-n.y*gravity)*damping, -maxVelocity, maxVelocity)
		n.x += n.vx
		n.y += n.vy
		total += abs(n.vx) + abs(n.vy)
	}
	if !dragging && (len(g.nodes) == 0 || total/float32(len(g.nodes)) < settleSpeed) {
		g.settled = true
	}
}

func (g *GraphView) center() fyne.Position {
	return fyne.NewPos(g.size.Width/2+g.offset.X, g.size.Height/2+g.offset.Y)
}

func (g *GraphView) toScreen(x, y float32) fyne.Position {
	c := g.center()
	return fyne.NewPos(c.X+x*g.scale, c.Y+y*g.scale)
}

func (g *GraphView) fit() {
	if len(g.nodes) == 0 || g.size.Width <= 0 {
		g.scale, g.offset = 1, fyne.Position{}
		return
	}
	minX, minY := float32(math.MaxFloat32), float32(math.MaxFloat32)
	maxX, maxY := -minX, -minY
	for _, n := range g.nodes {
		minX, maxX = min(minX, n.x-n.r-40), max(maxX, n.x+n.r+40) // room for labels
		minY, maxY = min(minY, n.y-n.r), max(maxY, n.y+n.r+24)
	}
	w, h := maxX-minX, maxY-minY
	s := min(g.size.Width/w, g.size.Height/h) * 0.92
	g.scale = clamp(s, 0.2, 1.4)
	cx, cy := (minX+maxX)/2, (minY+maxY)/2
	g.offset = fyne.NewPos(-cx*g.scale, -cy*g.scale)
}

func (g *GraphView) layoutObjects() {
	fg := theme.Color(theme.ColorNameForeground)
	textSize := theme.CaptionTextSize() * clamp(g.scale, 0.75, 1.3)
	for _, n := range g.nodes {
		p := g.toScreen(n.x, n.y)
		r := n.r * g.scale
		n.w.Resize(fyne.NewSize(2*r, 2*r))
		n.w.Move(fyne.NewPos(p.X-r, p.Y-r))

		n.label.Color = fg
		n.label.TextSize = textSize
		if n.proj != nil {
			n.label.TextSize = textSize * 1.15
		}
		ts := fyne.MeasureText(n.label.Text, n.label.TextSize, n.label.TextStyle)
		n.label.Resize(ts)
		n.label.Move(fyne.NewPos(p.X-ts.Width/2, p.Y+r+2))
		if g.scale < 0.35 && n.comp != nil {
			n.label.Hide()
		} else {
			n.label.Show()
		}
		n.label.Refresh()
		n.w.Refresh()
	}
	for _, e := range g.edges {
		// Stop the line at each circle's edge so it doesn't show through
		// the translucent component fill.
		dx, dy := e.b.x-e.a.x, e.b.y-e.a.y
		d := sqrt(dx*dx + dy*dy)
		if d < e.a.r+e.b.r {
			e.line.Hide()
			continue
		}
		e.line.Show()
		ux, uy := dx/d, dy/d
		e.line.Position1 = g.toScreen(e.a.x+ux*e.a.r, e.a.y+uy*e.a.r)
		e.line.Position2 = g.toScreen(e.b.x-ux*e.b.r, e.b.y-uy*e.b.r)
		e.line.Refresh()
	}
}

// --- background interaction: pan + zoom

func (g *GraphView) Dragged(ev *fyne.DragEvent) {
	g.userView = true
	g.offset = g.offset.Add(ev.Dragged)
	g.layoutObjects()
}

func (g *GraphView) DragEnd() {}

func (g *GraphView) Scrolled(ev *fyne.ScrollEvent) {
	g.userView = true
	factor := float32(math.Exp(float64(ev.Scrolled.DY) * 0.01))
	ns := clamp(g.scale*factor, 0.1, 4)
	// Keep the world point under the cursor fixed.
	c := g.center()
	wx, wy := (ev.Position.X-c.X)/g.scale, (ev.Position.Y-c.Y)/g.scale
	g.scale = ns
	g.offset = fyne.NewPos(
		ev.Position.X-g.size.Width/2-wx*ns,
		ev.Position.Y-g.size.Height/2-wy*ns,
	)
	g.layoutObjects()
}

func (g *GraphView) CreateRenderer() fyne.WidgetRenderer { return &graphRenderer{g: g} }

type graphRenderer struct{ g *GraphView }

func (r *graphRenderer) Layout(size fyne.Size) {
	r.g.size = size
	if !r.g.userView {
		r.g.fit()
	}
	r.g.layoutObjects()
}
func (r *graphRenderer) MinSize() fyne.Size           { return fyne.NewSize(100, 100) }
func (r *graphRenderer) Refresh()                     { r.g.layoutObjects() }
func (r *graphRenderer) Objects() []fyne.CanvasObject { return r.g.objs }
func (r *graphRenderer) Destroy()                     {}

// --- nodes

type nodeWidget struct {
	widget.BaseWidget
	g      *GraphView
	n      *gnode
	circle *canvas.Circle
}

func newNodeWidget(g *GraphView, n *gnode, c *canvas.Circle) *nodeWidget {
	w := &nodeWidget{g: g, n: n, circle: c}
	w.ExtendBaseWidget(w)
	return w
}

func (w *nodeWidget) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(w.circle)
}

func (w *nodeWidget) Dragged(ev *fyne.DragEvent) {
	w.n.dragging = true
	w.n.x += ev.Dragged.DX / w.g.scale
	w.n.y += ev.Dragged.DY / w.g.scale
	w.g.Wake()
	w.g.layoutObjects()
}

func (w *nodeWidget) DragEnd() {
	w.n.dragging = false
	if w.g.absolute() {
		w.g.u.board.SetGraphPos(w.n.id, w.n.x, w.n.y)
		w.g.u.save()
	}
	w.g.Wake()
}

// Double-click: component opens its actions modal; project filters the
// board to it.
func (w *nodeWidget) DoubleTapped(*fyne.PointEvent) {
	u := w.g.u
	if c := w.n.comp; c != nil {
		u.componentActions(c)
		return
	}
	u.selectProject(w.n.proj.ID)
}

func (w *nodeWidget) TappedSecondary(ev *fyne.PointEvent) {
	u := w.g.u
	var menu *fyne.Menu
	if c := w.n.comp; c != nil {
		menu = fyne.NewMenu("",
			fyne.NewMenuItem("Files", func() { u.run(u.board.FilesCmd(c), c) }),
			fyne.NewMenuItem("Terminal", func() { u.run(u.board.TerminalCmd(c), c) }),
			fyne.NewMenuItem(u.board.CustomLabel(c), func() { u.run(u.board.CustomCmd(c), c) }),
			fyne.NewMenuItemSeparator(),
			fyne.NewMenuItem("Edit…", func() { u.componentDialog(c) }),
			fyne.NewMenuItem("Copy path", func() { u.app.Clipboard().SetContent(c.Path) }),
			fyne.NewMenuItem("Remove", func() { u.deleteComponent(c) }),
		)
	} else {
		p := w.n.proj
		menu = fyne.NewMenu("",
			fyne.NewMenuItem("Show only this project", func() { u.selectProject(p.ID) }),
			fyne.NewMenuItem("Edit…", func() { u.projectDialog(p) }),
			fyne.NewMenuItem("Delete", func() { u.deleteProject(p) }),
		)
	}
	widget.ShowPopUpMenuAtPosition(menu, u.win.Canvas(), ev.AbsolutePosition)
}

func (w *nodeWidget) MouseIn(*desktop.MouseEvent) {
	w.circle.StrokeWidth = 4
	w.circle.Refresh()
	if w.g.OnHover == nil {
		return
	}
	if c := w.n.comp; c != nil {
		w.g.OnHover(c.Name + "  —  " + c.Path)
	} else {
		w.g.OnHover("Project: " + w.n.proj.Name)
	}
}

func (w *nodeWidget) MouseMoved(*desktop.MouseEvent) {}

func (w *nodeWidget) MouseOut() {
	w.circle.StrokeWidth = 2
	w.circle.Refresh()
	if w.g.OnHover != nil {
		w.g.OnHover("")
	}
}

func (w *nodeWidget) Cursor() desktop.Cursor { return desktop.PointerCursor }

// --- math helpers

func sqrt(v float32) float32 { return float32(math.Sqrt(float64(v))) }

func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func clamp(v, lo, hi float32) float32 { return max(lo, min(hi, v)) }
