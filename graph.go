package main

import (
	"image/color"
	"math"
	"math/rand"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// scrollZoomRate is the zoom per scrolled pixel, applied as
// exp(DY*rate). It was 0.01; a third of that makes three scroll steps
// zoom as far as one used to, for finer control.
const scrollZoomRate = 0.01 / 3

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

	// haloPad is how far (world units) a project's drop halo reaches past
	// its circle while a node is being dragged.
	haloPad = 44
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
	fromX    float32 // where the current drag started, world units
	fromY    float32

	w     *nodeWidget
	label *canvas.Text
	halo  *canvas.Circle // project nodes: drop target shown while dragging
	col   color.NRGBA

	hintBg   *canvas.Rectangle // key hint badge, while hints show (graphhints.go)
	hintText *canvas.Text
	hintCode string // keys that select this node while hints show

	branch *canvas.Text // current git branch beside the node, while shown (graphbranch.go)
}

type gedge struct {
	a, b *gnode
	line *canvas.Line
}

// GraphView is a force-directed view of projects and their components.
// Background drag pans, scroll zooms, nodes can be dragged (right-drag a
// project to move it with all its sub-projects and components); double-click a
// component for its actions modal, right-click for a quick menu.
//
// Clicking a node once selects it: a ring marks it and a bar of action
// buttons floats above it. Each button shows a key; while the graph has the
// keyboard, typing that key does the same as clicking the button. Escape,
// or clicking empty space, deselects. Double-clicking a project node shows
// only that project; double-clicking empty space shows all projects again.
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

	sel     *gnode            // selected node, or nil
	selRing *canvas.Circle    // drawn around the selected node
	bar     fyne.CanvasObject // floating action buttons for sel
	barKeys map[rune]func()   // key -> action, for the bar
	barSub  bool              // the bar shows a sub-menu (keyAction.sub)
	armed   *armButton        // the bar's button waiting for "Really?", if any
	follow  *gnode            // kept centred while the layout settles

	dragNode   *gnode // node being dragged, or nil
	haloTarget *gnode // project whose halo the dragged node is in, or nil

	// Right-button drag of a project node moves it with its whole subtree
	// (sub-projects and all their components). Fyne only reports drags for
	// the primary button, so this is tracked from mouse down/move/up.
	rdrag      *gnode        // project node pressed with the right button, or nil
	rdragGroup []*gnode      // the nodes that move with it, rdrag included
	rdragStart fyne.Position // absolute position of the press
	rdragLast  fyne.Position // absolute position of the last move
	rdragMoved bool          // it moved: the release is not a right-click

	hints    bool              // key hints showing (Space toggles; graphhints.go)
	hintBuf  string            // hint keys typed so far
	hintKeys map[string]*gnode // hint code -> node

	lastTap    time.Time     // last background click, for double-click detection
	lastTapPos fyne.Position // where it was

	boxes    []*gbox           // named boxes drawn on the graph (graphboxes.go)
	boxMode  bool              // the next background drag draws a box
	drawing  *GraphBox         // box being drawn, not yet on the board, or nil
	drawRect *canvas.Rectangle // shows drawing
	bgDrag   bool              // a background drag is under way
	panning  bool              // ... and it pans (rather than draws a box)

	// Multi-selection (graphmulti.go): Ctrl+drag on the background draws a
	// marquee; dragging any selected node moves them all.
	multi     []*gnode
	multiRing []*canvas.Circle
	marq      *GraphBox // marquee being drawn, world units, or nil

	// Running terminals, as dots beside their components (graphterms.go).
	terms     map[string][]graphTerm // by component ID, as tmux last said
	termNodes []*termNode
	termAnim  *fyne.Animation // the dots' pulse, nil while stopped
	termsBusy bool            // tmux is being asked

	showBranches bool              // Ctrl+B: show git branches beside components
	branches     map[string]string // by component ID, as git last said

	stop    chan struct{}
	OnHover func(text string)
}

func NewGraphView(u *ui) *GraphView {
	g := &GraphView{u: u, saved: map[string][2]float32{}, scale: 1}
	g.selRing = canvas.NewCircle(color.Transparent)
	g.selRing.StrokeWidth = 3
	g.selRing.Hide()
	g.drawRect = canvas.NewRectangle(color.Transparent)
	g.drawRect.StrokeColor = boxStrokeColor
	g.drawRect.StrokeWidth = boxStroke
	g.drawRect.Hide()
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
	hideReadmeHover()
	g.follow = nil // its node is about to be replaced
	g.dragNode, g.haloTarget = nil, nil
	g.endRightDrag() // its nodes are about to be replaced
	g.setMulti(nil)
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
		// A new node should appear where the user is looking. While the
		// view is auto-fitting everything is visible anyway.
		vis, haveVis := g.visibleWorld(n.r + 24)
		haveVis = haveVis && g.userView
		if haveVis {
			nearX, nearY = nearInView(vis, nearX, nearY)
		}
		if abs {
			n.x, n.y = g.freeSpot(n.r, nearX, nearY, spread)
		} else {
			n.x = nearX + (rand.Float32()-0.5)*spread
			n.y = nearY + (rand.Float32()-0.5)*spread
		}
		if haveVis {
			n.x, n.y = clampToRect(vis, n.x, n.y)
		}
		if abs {
			g.u.board.SetGraphPos(n.id, n.x, n.y)
			pinned = true
		}
	}

	for i, p := range projects {
		n := &gnode{id: "p:" + p.ID, proj: p, r: projectRadius}
		a := 2 * math.Pi * float64(i) / float64(max(len(projects), 1))
		place(n, float32(math.Cos(a))*180, float32(math.Sin(a))*180, 20)
		g.addNode(n, parseHex(p.Color), p.Name, true)
		byProject[p.ID] = n
	}
	// Link each shown sub-project to its shown parent project. Only the
	// direct parent: a grandparent is reached through the parent's own link.
	for _, p := range projects {
		child, parent := byProject[p.ID], byProject[p.ParentID]
		if child == nil || parent == nil || child == parent {
			continue
		}
		l := canvas.NewLine(withAlpha(parseHex(p.Color), 0xd0))
		l.StrokeWidth = 4
		g.edges = append(g.edges, &gedge{a: parent, b: child, line: l})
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

	// Keep the selection if its node is still there; its project or
	// component may be a new value, so rebuild the bar for it.
	var sel *gnode
	if g.sel != nil {
		for _, n := range g.nodes {
			if n.id == g.sel.id {
				sel = n
				break
			}
		}
	}
	g.sel = nil
	g.setSelection(sel)
	g.hintBuf = ""
	g.assignHints() // the old nodes' hints went with them
	g.rebuildBoxes()
	g.rebuildTerms() // the old nodes' terminal dots went with them
	if g.showBranches {
		g.pollBranches()
	}
	g.rebuildObjs()
	if pinned {
		g.u.save()
	}
	g.Wake()
	if !g.userView {
		g.fit() // absolute mode doesn't tick, so fit here
	}
	g.Refresh()
}

// rebuildObjs sets the draw order: boxes (so nodes are on top of them, and
// get the clicks), drop halos, edges, the selection ring, nodes,
// labels, key hints, then the action bar on top of everything.
func (g *GraphView) rebuildObjs() {
	g.objs = append(g.objs[:0], g.boxObjs()...)
	for _, n := range g.nodes {
		if n.halo != nil {
			g.objs = append(g.objs, n.halo)
		}
	}
	for _, e := range g.edges {
		g.objs = append(g.objs, e.line)
	}
	termsUnder, termsOver := g.termObjs()
	g.objs = append(g.objs, termsUnder...)
	g.objs = append(g.objs, g.selRing)
	for _, c := range g.multiRing {
		g.objs = append(g.objs, c)
	}
	for _, n := range g.nodes {
		g.objs = append(g.objs, n.w)
	}
	g.objs = append(g.objs, termsOver...)
	for _, n := range g.nodes {
		g.objs = append(g.objs, n.label)
		if n.branch != nil {
			g.objs = append(g.objs, n.branch)
		}
	}
	for _, n := range g.nodes {
		if n.hintBg != nil {
			g.objs = append(g.objs, n.hintBg, n.hintText)
		}
	}
	if g.bar != nil {
		g.objs = append(g.objs, g.bar)
	}
}

// Select selects n (nil deselects), showing its floating action bar, and
// takes the keyboard so the bar's keys work.
func (g *GraphView) Select(n *gnode) {
	hideReadmeHover()
	g.setMulti(nil)
	g.setSelection(n)
	g.rebuildObjs()
	if n != nil && g.Visible() {
		g.u.win.Canvas().Focus(g)
		g.u.graphSelected(n) // the context drawer follows
	}
	g.Refresh()
}

// FocusNode selects the node with the given id ("c:<component id>" or
// "p:<project id>") and pans the view to centre it, keeping the current
// zoom. While the layout is still moving the node stays centred until it
// settles or the user pans or zooms. It reports false if no such node is
// shown (e.g. the sidebar filter hides it).
func (g *GraphView) FocusNode(id string) bool {
	for _, n := range g.nodes {
		if n.id != id {
			continue
		}
		g.userView = true // don't let auto-fit pan away from it
		g.follow = n
		g.centreOn(n)
		g.Select(n)
		g.layoutObjects()
		return true
	}
	return false
}

// centreOn pans so world point (n.x, n.y) is in the middle of the view.
func (g *GraphView) centreOn(n *gnode) {
	g.offset = fyne.NewPos(-n.x*g.scale, -n.y*g.scale)
}

// Deselect clears the selection, if any.
func (g *GraphView) Deselect() {
	if g.sel != nil {
		g.Select(nil)
	} else if len(g.multi) > 0 {
		g.setMulti(nil)
		g.rebuildObjs()
		g.Refresh()
	}
}

// setSelection records n as selected and builds its action bar, without
// touching the draw list.
func (g *GraphView) setSelection(n *gnode) {
	g.sel, g.bar, g.barKeys, g.armed, g.barSub = n, nil, nil, nil, false
	if n == nil {
		g.selRing.Hide()
		return
	}
	var actions []keyAction
	if n.comp != nil {
		actions = g.u.componentKeyActions(n.comp)
	} else {
		actions = g.u.projectKeyActions(n.proj)
	}
	g.bar, g.barKeys = g.actionBar(actions)
	g.selRing.StrokeColor = theme.Color(theme.ColorNameFocus)
	g.selRing.Show()
}

// actionBar builds the floating grid of buttons for actions (rows of at
// most 3) and the key -> action map. The grid has
// no background of its own, so the buttons, each with a drop shadow, look
// like they hover over the graph. Each button has a small light key cell on
// its left showing the letter that presses it. Using an action leaves the
// bar open: only a click on empty space (Tapped) or Escape closes it. If the
// action removes the node, the next rebuild drops the selection. A muted line below lists the context drawer's add hotkeys,
// which also work while the bar has the keyboard (TypedRune).
//
// An action with confirm set asks in place (armButton): its first press
// turns the button red and says "Really?", and only a second press, its
// key again or Enter removes; Escape or Backspace (TypedKey), or any other
// key, puts it back.
func (g *GraphView) actionBar(actions []keyAction) (fyne.CanvasObject, map[rune]func()) {
	return keyBar(actions, func() {}, g.showSubBar, &g.armed, g.TakeKeyboard)
}

// keyBar builds a floating grid of action buttons (rows of at most 3, in
// the graph bar's style: see GraphView.actionBar) and the key -> action map,
// for the graph's action bar and the current component's actions (Ctrl+G,
// currentcomp.go). done runs before an action does, to close whatever shows
// the bar; sub shows a sub-menu's actions in its place; armed holds the
// button waiting for "Really?", if any; takeKeys gives the keyboard back to
// whatever handles the keys after a click may have taken it.
func keyBar(actions []keyAction, done func(), sub func([]keyAction), armed **armButton, takeKeys func()) (fyne.CanvasObject, map[rune]func()) {
	keys := map[rune]func(){}
	cells := make([]fyne.CanvasObject, 0, len(actions))
	for _, a := range actions {
		run := a.run
		press := func() {
			done()
			run()
		}
		if a.sub != nil {
			actions := a.sub
			press = func() { sub(actions) }
		}
		var ab *armButton
		if a.confirm != nil && !a.disabled {
			confirm := a.confirm
			press = func() {
				if !ab.armed {
					if *armed != nil {
						(*armed).disarm()
					}
					ab.arm()
					*armed = ab
					takeKeys() // a clicked button may have taken it
					return
				}
				done()
				confirm()
			}
		}
		setKey(keys, a, press)
		cell, b, bg := keyButtonParts(a, press)
		if a.confirm != nil && !a.disabled {
			ab = newArmButton(b, bg, a.key)
			ab.press = press
		}
		cells = append(cells, container.NewPadded(cell))
	}
	cols := max(1, min(3, len(cells)))
	hint := widget.NewLabel("Context: " + ctxHotkeyHint())
	hint.Importance = widget.LowImportance
	return container.NewVBox(container.NewGridWithColumns(cols, cells...), hint), keys
}

// showSubBar swaps the selected node's action bar for a sub-menu's
// actions; Escape (TypedKey) brings the node's own actions back.
func (g *GraphView) showSubBar(actions []keyAction) {
	if g.sel == nil {
		return
	}
	g.disarm()
	g.bar, g.barKeys = g.actionBar(actions)
	g.barSub = true
	g.rebuildObjs()
	g.layoutObjects()
	g.TakeKeyboard() // a clicked button may have taken it
	g.Refresh()
}

var barShadowColor = color.NRGBA{0, 0, 0, 0x70}

// keyColors are the key cell's fill and its letter's colour (dimmed for a
// disabled action), from the theme: a muted key cap in the theme's text
// colour with the letter in its background colour, rather than a fixed
// light grey that glares on the dark themes.
func keyColors(disabled bool) (cell, letter color.Color) {
	letterCol := toNRGBA(theme.Color(theme.ColorNameBackground))
	letterCol.A = 0xff // a translucent background would wash the letter out
	if disabled {
		letterCol = withAlpha(letterCol, 0x80)
	}
	return withAlpha(toNRGBA(theme.Color(theme.ColorNameForeground)), 0xb0), letterCol
}

// keyButton is one action in the graph's action bar: a small key cell with
// the action's letter on the left, and a flat button with the action's icon
// and label on the right, over a rounded, shadowed background.
func keyButton(a keyAction, press func()) fyne.CanvasObject {
	o, _, _ := keyButtonParts(a, press)
	return o
}

// keyButtonParts is keyButton that also gives its button and the
// background behind it, so they can be restyled (armButton).
func keyButtonParts(a keyAction, press func()) (fyne.CanvasObject, *kbButton, *canvas.Rectangle) {
	label := a.short
	if label == "" {
		label = a.label
	}
	b := newIconButton(label, a.icon, press)
	b.Importance = widget.LowImportance // the background below is the button's
	b.Alignment = widget.ButtonAlignLeading
	if a.disabled {
		b.Disable()
	}

	radius := theme.InputRadiusSize()
	bg := canvas.NewRectangle(theme.Color(theme.ColorNameButton))
	if bc := toNRGBA(bg.FillColor); bc.A < 0xff {
		// Translucent theme buttons (the dimmer themes) would show the
		// graph's edges through the bar: lay them over the background.
		bg.FillColor = over(bc, toNRGBA(theme.Color(theme.ColorNameBackground)))
	}
	bg.CornerRadius = radius
	bg.Shadow = canvas.Shadow{
		Color:      barShadowColor,
		BlurRadius: 6,
		Offset:     fyne.NewPos(0, 2),
		Variant:    canvas.DropShadow,
	}

	cellCol, letterCol := keyColors(a.disabled)
	letter := canvas.NewText(keyLabel(a.key), letterCol)
	letter.TextStyle = fyne.TextStyle{Monospace: true, Bold: true}
	letter.TextSize = theme.TextSize()
	cell := canvas.NewRectangle(cellCol)
	cell.TopLeftCornerRadius, cell.BottomLeftCornerRadius = radius, radius
	cell.SetMinSize(fyne.NewSize(letter.MinSize().Width+3*theme.Padding(), 0))
	key := container.NewStack(cell, container.NewCenter(letter))

	row := container.New(keyButtonLayout{}, key, b)
	return container.NewStack(bg, row), b, bg
}

// keyButtonLayout puts objects[0] (the key cell) at its minimum width on the
// left and stretches objects[1] (the button) over the rest, with no gap.
type keyButtonLayout struct{}

func (keyButtonLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	kw := objs[0].MinSize().Width
	objs[0].Move(fyne.NewPos(0, 0))
	objs[0].Resize(fyne.NewSize(kw, size.Height))
	objs[1].Move(fyne.NewPos(kw, 0))
	objs[1].Resize(fyne.NewSize(max(0, size.Width-kw), size.Height))
}

func (keyButtonLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	k, b := objs[0].MinSize(), objs[1].MinSize()
	return fyne.NewSize(k.Width+b.Width, max(k.Height, b.Height))
}

// --- keyboard, for the selection's action bar

func (g *GraphView) FocusGained() {}
func (g *GraphView) FocusLost()   {}

// TypedRune: Space toggles the key hints; while they show, keys pick a
// node by its hint. Otherwise keys press the selected node's action bar,
// or add to its context in the drawer (ctxHotkey).
func (g *GraphView) TypedRune(r rune) {
	if !g.Visible() || modals.top() != nil {
		return
	}
	if g.armed != nil && !g.armed.isKey(g.barKeys, r) {
		g.disarm() // another key: not confirmed
	}
	if r == 'b' && g.sel == nil && !g.hints {
		g.SetBoxMode(!g.boxMode)
		return
	}
	if r == ' ' {
		g.SetHints(!g.hints)
		return
	}
	if g.hints {
		g.hintRune(r)
		return
	}
	if g.sel == nil {
		return
	}
	if f := lookupKey(g.barKeys, r); f != nil {
		f()
		return
	}
	g.u.ctxHotkey(g.sel.id, r)
}

func (g *GraphView) TypedKey(k *fyne.KeyEvent) {
	if g.armed != nil && modals.top() == nil {
		// An armed button takes Enter, Escape and Backspace: Escape only
		// disarms it, leaving the node selected and the bar open.
		switch confirm, cancel := armKey(k.Name); {
		case confirm:
			g.armed.press()
			return
		case cancel:
			g.disarm()
			return
		}
	}
	if k.Name == fyne.KeyEscape {
		if modals.closeTop() {
			return
		}
		if g.boxMode {
			g.SetBoxMode(false)
			return
		}
		if g.hints {
			g.SetHints(false)
			return
		}
		if g.barSub { // back from a sub-menu to the node's actions
			g.Select(g.sel)
			return
		}
		g.Deselect()
	}
}

// disarm puts the bar's armed button, if any, back to normal.
func (g *GraphView) disarm() {
	if g.armed != nil {
		g.armed.disarm()
		g.armed = nil
	}
}

// Tapped on empty space deselects; a second click soon after, close to the
// first, is a double-click and shows all projects again (undoing a project
// node's double-click filter).
//
// The double-click is detected here by timing rather than by implementing
// fyne.DoubleTappable: Fyne would then hold every background Tapped back for
// the double-tap delay, making deselect feel slow. Fyne only sends Tapped for
// a press and release on the background without a drag, so panning never
// counts as a click.
func (g *GraphView) Tapped(ev *fyne.PointEvent) {
	g.Deselect()
	g.SetHints(false)
	g.TakeKeyboard()
	now := time.Now()
	d := ev.AbsolutePosition.Subtract(g.lastTapPos)
	if !g.lastTap.IsZero() && now.Sub(g.lastTap) <= doubleTapDelay() &&
		abs(d.X) <= doubleTapSlop && abs(d.Y) <= doubleTapSlop {
		g.lastTap = time.Time{} // a third click starts afresh
		g.u.showAllProjects()
		return
	}
	g.lastTap, g.lastTapPos = now, ev.AbsolutePosition
}

// doubleTapSlop is how far (px) the second click of a double-click may be
// from the first.
const doubleTapSlop = 6

// doubleTapDelay is the platform's double-click interval.
func doubleTapDelay() time.Duration {
	if a := fyne.CurrentApp(); a != nil {
		if d := a.Driver().DoubleTapDelay(); d > 0 {
			return d
		}
	}
	return 300 * time.Millisecond
}

// TakeKeyboard focuses the graph, so Space and the hint keys reach it.
func (g *GraphView) TakeKeyboard() {
	if g.Visible() && modals.top() == nil {
		g.u.win.Canvas().Focus(g)
	}
}

// absolute reports whether nodes are pinned rather than simulated.
func (g *GraphView) absolute() bool { return g.u.board.Settings.GraphAbsolute }

// worldRect is a rectangle in graph world units.
type worldRect struct{ minX, minY, maxX, maxY float32 }

func (r worldRect) contains(x, y float32) bool {
	return x >= r.minX && x <= r.maxX && y >= r.minY && y <= r.maxY
}

// clampToRect pulls (x, y) to the nearest point inside r.
func clampToRect(r worldRect, x, y float32) (float32, float32) {
	return clamp(x, r.minX, r.maxX), clamp(y, r.minY, r.maxY)
}

// nearInView returns (x, y) if it lies inside r, else the centre of r.
func nearInView(r worldRect, x, y float32) (float32, float32) {
	if r.contains(x, y) {
		return x, y
	}
	return (r.minX + r.maxX) / 2, (r.minY + r.maxY) / 2
}

// visibleWorld is the part of the world currently on screen, shrunk by
// margin world units on every side (so a node of that size fits fully). It
// reports false if the view has no size yet.
func (g *GraphView) visibleWorld(margin float32) (worldRect, bool) {
	if g.scale <= 0 || g.size.Width <= 0 || g.size.Height <= 0 {
		return worldRect{}, false
	}
	c := g.center()
	r := worldRect{
		minX: (0-c.X)/g.scale + margin, minY: (0-c.Y)/g.scale + margin,
		maxX: (g.size.Width-c.X)/g.scale - margin, maxY: (g.size.Height-c.Y)/g.scale - margin,
	}
	if r.maxX < r.minX || r.maxY < r.minY { // view smaller than the node
		cx, cy := (r.minX+r.maxX)/2, (r.minY+r.maxY)/2
		r = worldRect{cx, cy, cx, cy}
	}
	return r, true
}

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
	n.col = col
	if n.proj != nil {
		n.halo = canvas.NewCircle(color.Transparent)
		n.halo.Hide()
	}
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
	g.userView, g.follow = false, nil
	g.laying = g.absolute()
	g.Wake()
}

// FitView zooms and pans so the whole graph is visible, and resumes
// auto-fitting.
func (g *GraphView) FitView() {
	g.userView, g.follow = false, nil
	g.fit()
	g.layoutObjects()
}

// Start runs the animation loop; Stop ends it (call when hidden).
func (g *GraphView) Start() {
	if g.stop != nil {
		return
	}
	g.stop = make(chan struct{})
	g.updateTermPulse()
	g.pollTerms()
	go func(stop chan struct{}) {
		t := time.NewTicker(16 * time.Millisecond)
		defer t.Stop()
		terms := time.NewTicker(graphTermsRefresh)
		defer terms.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				fyne.Do(g.tick)
			case <-terms.C:
				fyne.Do(g.pollTerms)
			}
		}
	}(g.stop)
}

func (g *GraphView) Stop() {
	if g.stop != nil {
		close(g.stop)
		g.stop = nil
	}
	g.updateTermPulse() // stops the terminal dots' pulse
}

func (g *GraphView) tick() {
	if g.settled {
		return
	}
	g.step()
	if g.follow != nil {
		g.centreOn(g.follow)
	} else if !g.userView {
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
	if len(g.nodes)+len(g.boxes) == 0 || g.size.Width <= 0 {
		g.scale, g.offset = 1, fyne.Position{}
		return
	}
	minX, minY := float32(math.MaxFloat32), float32(math.MaxFloat32)
	maxX, maxY := -minX, -minY
	for _, n := range g.nodes {
		minX, maxX = min(minX, n.x-n.r-40), max(maxX, n.x+n.r+40) // room for labels
		minY, maxY = min(minY, n.y-n.r), max(maxY, n.y+n.r+24)
	}
	for _, b := range g.boxes {
		minX, maxX = min(minX, b.b.X), max(maxX, b.b.X+b.b.W)
		minY, maxY = min(minY, b.b.Y), max(maxY, b.b.Y+b.b.H)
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
	g.layoutBoxes()
	g.layoutTerms()
	g.layoutBranches()
	g.layoutSelection()
	g.layoutMulti()
	g.layoutHalos()
	g.layoutHints()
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

// layoutSelection places the selection ring around the selected node and
// its action bar just above it (below its label if there's no room above),
// kept inside the view.
func (g *GraphView) layoutSelection() {
	n := g.sel
	if n == nil {
		return
	}
	p := g.toScreen(n.x, n.y)
	r := n.r*g.scale + 6
	g.selRing.Resize(fyne.NewSize(2*r, 2*r))
	g.selRing.Move(fyne.NewPos(p.X-r, p.Y-r))
	g.selRing.Refresh()
	if g.bar == nil {
		return
	}
	sz := g.bar.MinSize()
	x := p.X - sz.Width/2
	x = max(0, min(x, g.size.Width-sz.Width))
	y := p.Y - r - sz.Height - 6
	if y < 0 {
		y = n.label.Position().Y + n.label.Size().Height + 6
	}
	g.bar.Resize(sz)
	g.bar.Move(fyne.NewPos(x, y))
}

// --- drop halos: drag a node onto a project to (re)assign it

// haloFor reports whether project node p offers a drop halo for the node
// being dragged: not for itself, and not for a project under a dragged
// project (that would make the dragged project its own ancestor).
func (g *GraphView) haloFor(p *gnode) bool {
	d := g.dragNode
	if d == nil || p.proj == nil || p == d {
		return false
	}
	if d.proj != nil && !g.u.board.CanSetParent(d.proj.ID, p.proj.ID) {
		return false
	}
	return true
}

// updateHaloTarget picks the project whose halo the dragged node's centre is
// in, the nearest if halos overlap.
func (g *GraphView) updateHaloTarget() {
	g.haloTarget = nil
	d := g.dragNode
	if d == nil {
		return
	}
	best := float32(math.MaxFloat32)
	for _, p := range g.nodes {
		if !g.haloFor(p) {
			continue
		}
		dx, dy := p.x-d.x, p.y-d.y
		d2 := dx*dx + dy*dy
		hr := p.r + haloPad
		if d2 <= hr*hr && d2 < best {
			best, g.haloTarget = d2, p
		}
	}
}

// layoutHalos shows a translucent circle in the project's colour around
// every project node the dragged node may be dropped on, the one it is over
// drawn stronger; with no drag they are hidden.
func (g *GraphView) layoutHalos() {
	for _, n := range g.nodes {
		h := n.halo
		if h == nil {
			continue
		}
		if !g.haloFor(n) {
			if h.Visible() {
				h.Hide()
			}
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
		r := (n.r + haloPad) * g.scale
		h.Resize(fyne.NewSize(2*r, 2*r))
		h.Move(fyne.NewPos(p.X-r, p.Y-r))
		h.Show()
		h.Refresh()
	}
}

// dropOnHalo (re)assigns the dropped node to project node target: a
// component moves to that project, a project becomes its sub-project. It
// reports whether anything changed.
func (g *GraphView) dropOnHalo(n, target *gnode) bool {
	if n == nil || target == nil || target.proj == nil {
		return false
	}
	b := g.u.board
	// Use the board's current values: the nodes may predate an edit.
	tp := b.Project(target.proj.ID)
	if tp == nil {
		return false
	}
	switch {
	case n.comp != nil:
		for _, c := range b.Components {
			if c.ID == n.comp.ID {
				if c.ProjectID == tp.ID {
					return false
				}
				c.ProjectID = tp.ID
				return true
			}
		}
	case n.proj != nil:
		p := b.Project(n.proj.ID)
		if p == nil || p.ParentID == tp.ID || !b.CanSetParent(p.ID, tp.ID) {
			return false
		}
		p.ParentID = tp.ID
		return true
	}
	return false
}

// --- right-drag: move a project with everything under it

// rightDragThreshold is how far (px) the mouse must move with the right
// button down before it counts as a drag rather than a right-click.
const rightDragThreshold = 4

// beginRightDrag starts tracking a right-button press on node n. Only
// project nodes drag; the press on any node clears the last drag's
// "moved" mark so its right-click menu works again.
func (g *GraphView) beginRightDrag(n *gnode, at fyne.Position) {
	g.endRightDrag()
	g.rdragMoved = false
	if n.proj == nil {
		return
	}
	g.rdrag, g.rdragStart, g.rdragLast = n, at, at
}

// moveRightDrag moves the dragged project's group with the mouse. Any widget
// of the graph the pointer is over passes its moves here. If the right
// button is no longer down (released outside the graph, where no MouseUp
// reaches us) the drag ends instead.
func (g *GraphView) moveRightDrag(ev *desktop.MouseEvent) {
	if g.rdrag == nil {
		return
	}
	if ev.Button&desktop.MouseButtonSecondary == 0 {
		g.endRightDrag()
		return
	}
	if !g.rdragMoved {
		t := ev.AbsolutePosition.Subtract(g.rdragStart)
		if abs(t.X) < rightDragThreshold && abs(t.Y) < rightDragThreshold {
			return
		}
		g.rdragMoved = true
		g.Deselect()
		g.follow = nil
		g.rdragGroup = g.subtreeNodes(g.rdrag)
		for _, n := range g.rdragGroup {
			n.dragging = true // the physics leaves them be
		}
	}
	d := ev.AbsolutePosition.Subtract(g.rdragLast)
	g.rdragLast = ev.AbsolutePosition
	for _, n := range g.rdragGroup {
		n.x += d.X / g.scale
		n.y += d.Y / g.scale
	}
	g.Wake()
	g.layoutObjects()
}

// endRightDrag drops the group, if one is being dragged; in absolute mode
// the new positions are saved. rdragMoved stays set so the release that
// ended a drag doesn't also open the right-click menu.
func (g *GraphView) endRightDrag() {
	if g.rdrag == nil {
		return
	}
	group := g.rdragGroup
	g.rdrag, g.rdragGroup = nil, nil
	for _, n := range group {
		n.dragging = false
	}
	if len(group) > 0 && g.absolute() {
		for _, n := range group {
			g.u.board.SetGraphPos(n.id, n.x, n.y)
		}
		g.u.save()
	}
	if len(group) > 0 {
		g.Wake()
	}
}

// subtreeNodes returns project node p with the shown nodes of its
// sub-projects (at any depth) and of all their components.
func (g *GraphView) subtreeNodes(p *gnode) []*gnode {
	b := g.u.board
	var out []*gnode
	for _, n := range g.nodes {
		var pid string
		switch {
		case n.proj != nil:
			pid = n.proj.ID
		case n.comp != nil:
			pid = n.comp.ProjectID
		}
		if n == p || (pid != "" && b.IsAncestor(p.proj.ID, pid)) {
			out = append(out, n)
		}
	}
	return out
}

// The graph itself is Hoverable and Mouseable only so a right-drag keeps
// following the mouse, and ends, when the pointer leaves the node.
func (g *GraphView) MouseIn(*desktop.MouseEvent)       {}
func (g *GraphView) MouseMoved(ev *desktop.MouseEvent) { g.moveRightDrag(ev) }
func (g *GraphView) MouseOut()                         {}
func (g *GraphView) MouseDown(*desktop.MouseEvent)     {}
func (g *GraphView) MouseUp(ev *desktop.MouseEvent) {
	if ev.Button == desktop.MouseButtonSecondary {
		g.endRightDrag()
	}
}

// --- background interaction: pan + zoom, or draw a box

// Dragged pans the view, unless the drag began with Shift held or box mode
// armed: then it draws a box (graphboxes.go).
func (g *GraphView) Dragged(ev *fyne.DragEvent) {
	if !g.bgDrag {
		g.bgDrag = true
		g.panning = !(g.boxMode || shiftHeld() || ctrlHeld())
		if !g.panning && !g.boxMode && !shiftHeld() {
			g.startMarquee(ev)
		} else if !g.panning {
			g.startBoxDraw(ev)
		}
	}
	if g.marq != nil {
		g.dragMarquee(ev)
		return
	}
	if g.drawing != nil {
		g.dragBoxDraw(ev)
		return
	}
	if !g.panning {
		return // a rebuild or view change dropped the box being drawn
	}
	g.userView = true
	g.follow = nil
	g.offset = g.offset.Add(ev.Dragged)
	g.layoutObjects()
}

func (g *GraphView) DragEnd() {
	g.bgDrag, g.panning = false, false
	g.endMarquee()
	g.endBoxDraw()
}

// Cursor is a crosshair while a box is waiting to be drawn.
func (g *GraphView) Cursor() desktop.Cursor {
	if g.boxMode || g.drawing != nil {
		return desktop.CrosshairCursor
	}
	return desktop.DefaultCursor
}

func (g *GraphView) Scrolled(ev *fyne.ScrollEvent) {
	g.userView = true
	g.follow = nil
	factor := float32(math.Exp(float64(ev.Scrolled.DY) * scrollZoomRate))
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
	moved  bool // dragged since the last mouse-down: not a click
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
	if w.g.isMulti(w.n) {
		w.moved = true
		w.g.dragMulti(ev.Dragged.DX, ev.Dragged.DY)
		return
	}
	if !w.n.dragging {
		w.n.fromX, w.n.fromY = w.n.x, w.n.y
	}
	w.n.dragging = true
	w.moved = true
	hideReadmeHover()
	w.g.follow = nil // stop re-centring while a node is moved
	w.g.dragNode = w.n
	w.n.x += ev.Dragged.DX / w.g.scale
	w.n.y += ev.Dragged.DY / w.g.scale
	w.g.updateHaloTarget()
	w.g.Wake()
	w.g.layoutObjects()
}

// DragEnd drops the node; if it is in a project's halo it is (re)assigned
// to that project. In absolute mode a project dropped into another's halo
// goes back to where it was dragged from: the drop only adds the link.
func (w *nodeWidget) DragEnd() {
	g := w.g
	if g.isMulti(w.n) {
		g.endDragMulti()
		return
	}
	w.n.dragging = false
	var target *gnode
	if g.dragNode == w.n { // not if a rebuild replaced the node mid-drag
		target = g.haloTarget
	}
	g.dragNode, g.haloTarget = nil, nil
	g.layoutHalos()
	changed := g.dropOnHalo(w.n, target)
	if changed && g.absolute() && w.n.proj != nil {
		w.n.x, w.n.y = w.n.fromX, w.n.fromY
	}
	if g.absolute() {
		g.u.board.SetGraphPos(w.n.id, w.n.x, w.n.y)
	}
	if changed || g.absolute() {
		g.u.save()
	}
	g.Wake()
	if changed {
		g.u.refresh() // rebuilds the graph and sidebar
	}
}

// A single click selects the node, showing its action bar. It's done on
// mouse release rather than in Tapped: because the node is also
// DoubleTappable, Fyne holds Tapped back for the double-tap delay (~300ms)
// to see whether a second click follows, which made the bar feel slow. A
// double-click still works: the first click selects, and DoubleTapped
// deselects before doing its thing.
func (w *nodeWidget) MouseDown(ev *desktop.MouseEvent) {
	w.moved = false
	if ev.Button == desktop.MouseButtonSecondary {
		w.g.beginRightDrag(w.n, ev.AbsolutePosition)
	}
}

func (w *nodeWidget) MouseUp(ev *desktop.MouseEvent) {
	if ev.Button == desktop.MouseButtonSecondary {
		w.g.endRightDrag()
		return
	}
	if ev.Button != desktop.MouseButtonPrimary || w.moved {
		return
	}
	if w.g.sel != w.n {
		w.g.Select(w.n)
	}
}

// Tapped arrives after the double-tap delay; the node was already selected
// on release, so just make sure the graph still has the keyboard for the
// bar's keys.
func (w *nodeWidget) Tapped(*fyne.PointEvent) {
	if w.g.sel == w.n && w.g.Visible() {
		w.g.u.win.Canvas().Focus(w.g)
	}
}

// Double-click: component opens its actions modal; project filters the
// board to it.
func (w *nodeWidget) DoubleTapped(*fyne.PointEvent) {
	u := w.g.u
	w.g.Deselect()
	if c := w.n.comp; c != nil {
		u.componentActions(c)
		return
	}
	u.selectProject(w.n.proj.ID)
}

// TappedSecondary opens the node's quick menu, unless the right button
// was dragging a project around rather than clicking.
func (w *nodeWidget) TappedSecondary(ev *fyne.PointEvent) {
	if w.g.rdragMoved {
		w.g.rdragMoved = false
		return
	}
	u := w.g.u
	w.g.Deselect()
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
	if !w.n.dragging {
		showReadmeHover(w)
	}
	if w.g.OnHover == nil {
		return
	}
	if c := w.n.comp; c != nil {
		w.g.OnHover(c.Name + "  —  " + c.Path)
	} else {
		w.g.OnHover("Project: " + w.n.proj.Name)
	}
}

func (w *nodeWidget) MouseMoved(ev *desktop.MouseEvent) { w.g.moveRightDrag(ev) }

func (w *nodeWidget) MouseOut() {
	w.circle.StrokeWidth = 2
	w.circle.Refresh()
	hideReadmeHover()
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
