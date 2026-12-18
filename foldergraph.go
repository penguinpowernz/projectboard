package main

import (
	"errors"
	"fmt"
	"image/color"
	"io"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const (
	// folderGraphMax caps the nodes drawn, so a folder with tens of
	// thousands of sub-folders doesn't bury the UI in canvas objects.
	folderGraphMax = 2000
	// folderGraphMaxTicks stops the simulation of a huge graph that never
	// quite settles, so it doesn't burn CPU forever.
	folderGraphMaxTicks = 900

	folderCentreR = 30
	folderChildR  = 14

	// folderSlot is the arc length each sub-folder gets on its orbit, room
	// for its circle and most of a label; folderOrbitGap is the least space
	// between orbits. folderHomeK is how hard a node is pulled back to its
	// place; folderRepel pushes close nodes apart so the orbits look a
	// little loose rather than ruled. Repulsion is skipped past
	// folderRepelMax nodes, where its O(n²) cost would show.
	folderSlot     = folderChildR * 5
	folderOrbitGap = folderChildR * 6
	folderHomeK    = 0.04
	folderRepel    = 900
	folderRepelMax = 600
)

type dirChild struct {
	name    string
	link    bool      // symlink to a directory
	modTime time.Time // when the folder itself last changed
}

// ageBand is one orbit of the folder graph: sub-folders last changed
// within maxAge (and not within the band before it).
type ageBand struct {
	name   string
	maxAge time.Duration // 0: no limit
}

const (
	ageDay      = 24 * time.Hour
	ageYear     = 365 * ageDay
	ageHalfYear = ageYear / 2
)

// ageBands run from today out to three years back, in six month steps
// after the first year; anything older shares the outermost orbit.
var ageBands = []ageBand{
	{"Today", ageDay},
	{"Past week", 7 * ageDay},
	{"Past month", 31 * ageDay},
	{"Past year", ageYear},
	{"1–1½ years ago", ageYear + ageHalfYear},
	{"1½–2 years ago", 2 * ageYear},
	{"2–2½ years ago", 2*ageYear + ageHalfYear},
	{"2½–3 years ago", 3 * ageYear},
	{"Over 3 years ago", 0},
}

// bandOf returns the index into ageBands for a modification time.
func bandOf(now, t time.Time) int {
	age := now.Sub(t)
	for i, b := range ageBands {
		if b.maxAge == 0 || age < b.maxAge {
			return i
		}
	}
	return len(ageBands) - 1
}

// ago says roughly how long ago t was.
func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%d days ago", int(d.Hours()/24))
	case d < 2*365*24*time.Hour:
		return fmt.Sprintf("%d months ago", int(d.Hours()/24/30))
	}
	return fmt.Sprintf("%d years ago", int(d.Hours()/24/365))
}

// FolderGraph browses the filesystem as a graph: the current folder is
// pinned in the middle with its sub-folders linked to it on orbits by age,
// the most recently changed innermost (see ageBands), each orbit in
// alphabetical order clockwise from the top.
// Click a sub-folder to step into it; click the centre, or press Backspace,
// to go up. Right-click a node (or press Enter for the centre) to act on
// that folder. Background drag pans, scroll zooms, nodes can be dragged
// and spring back to their place on the ring when let go.
type FolderGraph struct {
	widget.BaseWidget

	OnAction  func(path string) // the user asked for actions on a folder
	OnChanged func(path string) // the centre folder changed

	win fyne.Window

	dir        string
	showHidden bool
	children   []dirChild
	total      int   // sub-folders found, may be more than shown
	truncated  bool  // listing stopped early, folder is huge
	readErr    error // couldn't list dir
	loading    bool
	gen        int

	view    *folderCanvas
	crumb   *PathLabel
	status  *widget.Label
	upBtn   *kbButton
	content fyne.CanvasObject
}

func NewFolderGraph(win fyne.Window, start string) *FolderGraph {
	g := &FolderGraph{win: win}
	g.ExtendBaseWidget(g)

	g.view = newFolderCanvas(g)
	g.crumb = NewPathLabel("")
	g.status = widget.NewLabel("")
	g.status.Importance = widget.LowImportance
	g.status.Truncation = fyne.TextTruncateEllipsis

	g.upBtn = newIconButton("Up", theme.MoveUpIcon(), g.Up)
	g.upBtn.Importance = widget.LowImportance
	home := newIconButton("", theme.HomeIcon(), func() {
		if h, err := os.UserHomeDir(); err == nil {
			g.Navigate(h)
		}
	})
	home.Importance = widget.LowImportance
	hidden := widget.NewCheck("Hidden", func(b bool) {
		g.showHidden = b
		g.Navigate(g.dir)
	})
	fit := newIconButton("Fit", theme.ZoomFitIcon(), g.view.FitView)
	fit.Importance = widget.LowImportance
	shake := newIconButton("Re-layout", theme.ViewRefreshIcon(), g.view.Relayout)
	shake.Importance = widget.LowImportance
	actions := newIconButton("Actions…", theme.MoreHorizontalIcon(), func() { g.action(g.dir) })

	g.content = container.NewBorder(
		container.NewBorder(nil, nil, container.NewHBox(g.upBtn, home), hidden, g.crumb),
		container.NewBorder(nil, nil, nil, container.NewHBox(fit, shake, actions), g.status),
		nil, nil,
		g.view,
	)

	if start == "" {
		start, _ = os.UserHomeDir()
	}
	if start == "" {
		start = string(filepath.Separator)
	}
	g.Navigate(start)
	return g
}

func (g *FolderGraph) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(g.content)
}

// Focusable returns the part of the graph that takes keyboard input.
func (g *FolderGraph) Focusable() fyne.Focusable { return g.view }

// Start runs the animation loop; Stop ends it (call when hidden).
func (g *FolderGraph) Start() { g.view.Start() }
func (g *FolderGraph) Stop()  { g.view.Stop() }

func (g *FolderGraph) action(path string) {
	if path != "" && g.OnAction != nil {
		g.OnAction(path)
	}
}

// Up moves to the parent folder.
func (g *FolderGraph) Up() {
	if p := filepath.Dir(g.dir); p != g.dir {
		g.Navigate(p)
	}
}

// Navigate makes dir the centre node and lists its sub-folders in the
// background (a slow or hung mount mustn't freeze the UI).
func (g *FolderGraph) Navigate(dir string) {
	dir = filepath.Clean(dir)
	if !filepath.IsAbs(dir) {
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
	}
	changed := dir != g.dir
	g.gen++
	gen := g.gen
	g.dir = dir
	g.loading = true
	g.children, g.readErr, g.truncated, g.total = nil, nil, false, 0
	g.update()
	if changed && g.OnChanged != nil {
		g.OnChanged(dir)
	}

	hidden := g.showHidden
	go func() {
		kids, trunc, err := readSubdirs(dir, hidden)
		fyne.Do(func() {
			if gen != g.gen {
				return
			}
			g.loading = false
			g.total, g.truncated, g.readErr = len(kids), trunc, err
			if len(kids) > folderGraphMax {
				kids = kids[:folderGraphMax]
			}
			g.children = kids
			g.update()
		})
	}()
}

// update refreshes the toolbar, status and nodes from the current state.
func (g *FolderGraph) update() {
	g.crumb.SetPath(tildePath(g.dir))
	setEnabled(g.upBtn, filepath.Dir(g.dir) != g.dir)
	g.setStatus("")
	g.view.rebuild()
}

// setStatus shows hover text, or a summary of the current folder.
func (g *FolderGraph) setStatus(hover string) {
	if hover != "" {
		g.status.SetText(hover)
		return
	}
	var msg string
	switch {
	case g.loading:
		msg = "Reading…"
	case g.readErr != nil:
		msg = "Can't read this folder: " + errReason(g.readErr)
	case g.total == 0:
		msg = "No sub-folders here"
	default:
		msg = fmt.Sprintf("%d folder%s", g.total, plural(g.total))
		if len(g.children) < g.total {
			msg += fmt.Sprintf(" (showing the first %d)", len(g.children))
		}
		if g.truncated {
			msg += " (listing cut short, folder is huge)"
		}
	}
	g.status.SetText(msg + "  ·  click a folder to open it · click the centre or Backspace to go up · right-click for actions")
}

// readSubdirs lists the immediate sub-folders of dir (and symlinks to
// folders), sorted case-insensitively.
func readSubdirs(dir string, hidden bool) ([]dirChild, bool, error) {
	const readMax = 20000 // directory entries read before giving up
	f, err := os.Open(dir)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	ents, err := f.ReadDir(readMax)
	if err != nil && !errors.Is(err, io.EOF) && len(ents) == 0 {
		return nil, false, err
	}
	truncated := len(ents) == readMax

	var out []dirChild
	for _, e := range ents {
		name := e.Name()
		if !hidden && strings.HasPrefix(name, ".") {
			continue
		}
		switch {
		case e.IsDir():
			ch := dirChild{name: name}
			if info, err := e.Info(); err == nil {
				ch.modTime = info.ModTime()
			}
			out = append(out, ch)
		case e.Type()&os.ModeSymlink != 0:
			// Follow the link only to see whether it's a folder; the path
			// we hand out keeps the link name, like the fuzzy finder does.
			if st, err := os.Stat(filepath.Join(dir, name)); err == nil && st.IsDir() {
				out = append(out, dirChild{name: name, link: true, modTime: st.ModTime()})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].name), strings.ToLower(out[j].name)
		if a != b {
			return a < b
		}
		return out[i].name < out[j].name
	})
	return out, truncated, nil
}

func errReason(err error) string {
	switch {
	case errors.Is(err, os.ErrPermission):
		return "permission denied"
	case errors.Is(err, os.ErrNotExist):
		return "it no longer exists"
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func setEnabled(b *kbButton, on bool) {
	if on {
		b.Enable()
	} else {
		b.Disable()
	}
}

// ------------------------------------------------------------ the canvas

type fnodeKind int

const (
	fnodeChild fnodeKind = iota
	fnodeCentre
)

type fnode struct {
	kind     fnodeKind
	path     string
	name     string
	x, y     float32
	vx, vy   float32
	hx, hy   float32 // home: its place on its orbit
	modTime  time.Time
	r        float32
	dragging bool

	w     *fnodeWidget
	label *canvas.Text
}

// forbit is the faint guide circle of one age band, named at 12 o'clock
// where its orbit leaves a gap.
type forbit struct {
	r      float32
	circle *canvas.Circle
	label  *canvas.Text
}

type fedge struct {
	a, b *fnode
	line *canvas.Line
}

// folderCanvas is the force-directed drawing; it also takes keyboard input.
type folderCanvas struct {
	widget.BaseWidget
	g *FolderGraph

	nodes  []*fnode
	edges  []*fedge
	orbits []*forbit
	objs   []fyne.CanvasObject

	size     fyne.Size
	scale    float32
	offset   fyne.Position // pan, in screen px
	userView bool          // user has panned/zoomed: stop auto-fitting
	settled  bool
	ticks    int
	maxV     float32 // speed limit, grows with the ring so big rings settle quickly

	focused   bool
	focusRing *canvas.Rectangle

	stop chan struct{}
}

func newFolderCanvas(g *FolderGraph) *folderCanvas {
	c := &folderCanvas{g: g, scale: 1}
	c.focusRing = canvas.NewRectangle(color.Transparent)
	c.focusRing.StrokeWidth = 2
	c.focusRing.CornerRadius = 6
	c.ExtendBaseWidget(c)
	return c
}

func displayName(path string) string {
	if tildePath(path) == "~" {
		return "~"
	}
	return filepath.Base(path)
}

// rebuild recreates the nodes for the current folder. The centre sits at
// the origin; the sub-folders are grouped into age bands, one orbit each,
// newest innermost, empty bands skipped. On an orbit the folders are spaced
// evenly in alphabetical order clockwise from 12 o'clock, leaving one empty
// slot at the top for the band's name. Each node's home is nudged a little
// off the perfect circle, and the nodes start part way out and spring home.
func (c *folderCanvas) rebuild() {
	g := c.g
	c.nodes, c.edges, c.orbits = nil, nil, nil

	centre := &fnode{kind: fnodeCentre, path: g.dir, name: displayName(g.dir), r: folderCentreR}
	c.addNode(centre, toNRGBA(theme.Color(theme.ColorNamePrimary)), false)

	now := time.Now()
	bands := make([][]dirChild, len(ageBands))
	for _, ch := range g.children { // already alphabetical
		b := bandOf(now, ch.modTime)
		bands[b] = append(bands[b], ch)
	}

	guide := withAlpha(toNRGBA(theme.Color(theme.ColorNameForeground)), 0x30)
	ring := float32(springRest*1.3) - folderOrbitGap
	i := 0 // colour index, runs across orbits
	for b, kids := range bands {
		if len(kids) == 0 {
			continue
		}
		slots := len(kids) + 1 // the gap at the top holds the band name
		ring = max(ring+folderOrbitGap, float32(slots)*folderSlot/(2*math.Pi))
		c.addOrbit(ring, ageBands[b].name, guide)
		for k, ch := range kids {
			col := parseHex(palette[i%len(palette)])
			i++
			a := -math.Pi/2 + 2*math.Pi*float64(k+1)/float64(slots)
			rr := ring + (rand.Float32()-0.5)*folderChildR*1.2
			hx, hy := rr*float32(math.Cos(a)), rr*float32(math.Sin(a))
			nd := &fnode{kind: fnodeChild, path: filepath.Join(g.dir, ch.name), name: ch.name, r: folderChildR,
				hx: hx, hy: hy, modTime: ch.modTime,
				x: hx*0.4 + (rand.Float32()-0.5)*4,
				y: hy*0.4 + (rand.Float32()-0.5)*4}
			c.addNode(nd, col, ch.link)
			c.addEdge(centre, nd, col)
		}
	}
	c.maxV = max(float32(maxVelocity), ring/15)

	// Draw order: focus ring, edges, then nodes, then labels on top.
	c.objs = []fyne.CanvasObject{c.focusRing}
	for _, o := range c.orbits {
		c.objs = append(c.objs, o.circle, o.label)
	}
	for _, e := range c.edges {
		c.objs = append(c.objs, e.line)
	}
	for _, n := range c.nodes {
		c.objs = append(c.objs, n.w)
	}
	for _, n := range c.nodes {
		c.objs = append(c.objs, n.label)
	}
	c.userView = false
	c.Wake()
	c.fit()
	c.layoutObjects()
	c.Refresh()
}

func (c *folderCanvas) addNode(n *fnode, col color.NRGBA, link bool) {
	circ := canvas.NewCircle(withAlpha(col, 0x99))
	if n.kind == fnodeCentre {
		circ.FillColor = withAlpha(col, 0xc0)
	}
	circ.StrokeColor = col
	circ.StrokeWidth = 2
	n.w = newFnodeWidget(c, n, circ)
	n.label = canvas.NewText(n.name, theme.Color(theme.ColorNameForeground))
	n.label.TextStyle = fyne.TextStyle{Bold: n.kind == fnodeCentre, Italic: link}
	c.nodes = append(c.nodes, n)
}

func (c *folderCanvas) addOrbit(r float32, name string, col color.NRGBA) {
	circ := canvas.NewCircle(color.Transparent)
	circ.StrokeColor = col
	circ.StrokeWidth = 1
	l := canvas.NewText(name, withAlpha(col, 0xa0))
	l.TextStyle = fyne.TextStyle{Italic: true}
	c.orbits = append(c.orbits, &forbit{r: r, circle: circ, label: l})
}

func (c *folderCanvas) addEdge(a, b *fnode, col color.NRGBA) {
	l := canvas.NewLine(withAlpha(col, 0xb0))
	l.StrokeWidth = 2
	c.edges = append(c.edges, &fedge{a: a, b: b, line: l})
}

// Wake restarts the simulation after something changed.
func (c *folderCanvas) Wake() {
	c.settled = false
	c.ticks = 0
}

// Relayout scatters the nodes and lets them settle again.
func (c *folderCanvas) Relayout() {
	spread := 400 + 20*sqrt(float32(len(c.nodes)))
	for _, n := range c.nodes {
		if n.kind == fnodeCentre {
			n.x, n.y = 0, 0
		} else {
			n.x = (rand.Float32() - 0.5) * spread
			n.y = (rand.Float32() - 0.5) * spread
		}
		n.vx, n.vy = 0, 0
	}
	c.userView = false
	c.Wake()
}

// FitView zooms and pans so the whole graph is visible, and resumes
// auto-fitting.
func (c *folderCanvas) FitView() {
	c.userView = false
	c.fit()
	c.layoutObjects()
}

func (c *folderCanvas) Start() {
	if c.stop != nil {
		return
	}
	c.stop = make(chan struct{})
	go func(stop chan struct{}) {
		t := time.NewTicker(16 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				fyne.Do(c.tick)
			}
		}
	}(c.stop)
}

func (c *folderCanvas) Stop() {
	if c.stop != nil {
		close(c.stop)
		c.stop = nil
	}
}

func (c *folderCanvas) tick() {
	if c.settled {
		return
	}
	c.step()
	if !c.userView {
		c.fit()
	}
	c.layoutObjects()
}

// step advances the simulation one frame: each sub-folder is pulled by a
// spring towards its home on its orbit, so the order always comes back
// however the nodes are dragged, and close nodes push each other apart a
// little. The centre stays where it is.
func (c *folderCanvas) step() {
	if len(c.nodes) <= folderRepelMax {
		const reach = folderSlot * 2
		for i, a := range c.nodes {
			for _, b := range c.nodes[i+1:] {
				dx, dy := a.x-b.x, a.y-b.y
				if abs(dx) > reach || abs(dy) > reach {
					continue
				}
				d2 := dx*dx + dy*dy
				if d2 < 1 {
					dx, dy, d2 = rand.Float32()-0.5, rand.Float32()-0.5, 1
				}
				d := sqrt(d2)
				f := min(folderRepel/d2, 3)
				fx, fy := f*dx/d, f*dy/d
				a.vx += fx
				a.vy += fy
				b.vx -= fx
				b.vy -= fy
			}
		}
	}
	for _, n := range c.nodes {
		n.vx += folderHomeK * (n.hx - n.x)
		n.vy += folderHomeK * (n.hy - n.y)
	}

	var total float32
	moving, dragging := 0, false
	for _, n := range c.nodes {
		if n.dragging || n.kind == fnodeCentre {
			n.vx, n.vy = 0, 0
			dragging = dragging || n.dragging
			continue
		}
		n.vx = clamp(n.vx*damping, -c.maxV, c.maxV)
		n.vy = clamp(n.vy*damping, -c.maxV, c.maxV)
		n.x += n.vx
		n.y += n.vy
		total += abs(n.vx) + abs(n.vy)
		moving++
	}
	c.ticks++
	if dragging {
		c.ticks = 0
		return
	}
	if moving == 0 || total/float32(moving) < settleSpeed || c.ticks > folderGraphMaxTicks {
		c.settled = true
	}
}

func (c *folderCanvas) center() fyne.Position {
	return fyne.NewPos(c.size.Width/2+c.offset.X, c.size.Height/2+c.offset.Y)
}

func (c *folderCanvas) toScreen(x, y float32) fyne.Position {
	o := c.center()
	return fyne.NewPos(o.X+x*c.scale, o.Y+y*c.scale)
}

func (c *folderCanvas) fit() {
	if len(c.nodes) == 0 || c.size.Width <= 0 {
		c.scale, c.offset = 1, fyne.Position{}
		return
	}
	minX, minY := float32(math.MaxFloat32), float32(math.MaxFloat32)
	maxX, maxY := -minX, -minY
	for _, n := range c.nodes {
		minX, maxX = min(minX, n.x-n.r-40), max(maxX, n.x+n.r+40) // room for labels
		minY, maxY = min(minY, n.y-n.r), max(maxY, n.y+n.r+24)
	}
	w, h := maxX-minX, maxY-minY
	s := min(c.size.Width/w, c.size.Height/h) * 0.92
	c.scale = clamp(s, 0.01, 1.6)
	cx, cy := (minX+maxX)/2, (minY+maxY)/2
	c.offset = fyne.NewPos(-cx*c.scale, -cy*c.scale)
}

func (c *folderCanvas) layoutObjects() {
	c.focusRing.Resize(c.size)
	c.focusRing.Move(fyne.Position{})
	if c.focused {
		c.focusRing.StrokeColor = theme.Color(theme.ColorNameFocus)
	} else {
		c.focusRing.StrokeColor = color.Transparent
	}
	c.focusRing.Refresh()

	fg := theme.Color(theme.ColorNameForeground)
	textSize := theme.CaptionTextSize() * clamp(c.scale, 0.75, 1.3)
	for _, o := range c.orbits {
		p := c.toScreen(0, 0)
		r := o.r * c.scale
		o.circle.Resize(fyne.NewSize(2*r, 2*r))
		o.circle.Move(fyne.NewPos(p.X-r, p.Y-r))
		o.circle.Refresh()
		o.label.TextSize = textSize
		ts := fyne.MeasureText(o.label.Text, o.label.TextSize, o.label.TextStyle)
		o.label.Resize(ts)
		o.label.Move(fyne.NewPos(p.X-ts.Width/2, p.Y-r-ts.Height/2))
		o.label.Refresh()
	}
	for _, n := range c.nodes {
		p := c.toScreen(n.x, n.y)
		r := n.r * c.scale
		n.w.Resize(fyne.NewSize(2*r, 2*r))
		n.w.Move(fyne.NewPos(p.X-r, p.Y-r))

		n.label.Color = fg
		n.label.TextSize = textSize
		if n.kind != fnodeChild {
			n.label.TextSize = textSize * 1.25
		}
		ts := fyne.MeasureText(n.label.Text, n.label.TextSize, n.label.TextStyle)
		n.label.Resize(ts)
		n.label.Move(fyne.NewPos(p.X-ts.Width/2, p.Y+r+2))
		// Too small to read: hover a node to see its name instead.
		if c.scale < 0.35 && n.kind == fnodeChild {
			n.label.Hide()
		} else {
			n.label.Show()
		}
		n.label.Refresh()
		n.w.Refresh()
	}
	for _, e := range c.edges {
		// Stop the line at each circle's edge so it doesn't show through
		// the translucent fill.
		dx, dy := e.b.x-e.a.x, e.b.y-e.a.y
		d := sqrt(dx*dx + dy*dy)
		if d < e.a.r+e.b.r {
			e.line.Hide()
			continue
		}
		e.line.Show()
		ux, uy := dx/d, dy/d
		e.line.Position1 = c.toScreen(e.a.x+ux*e.a.r, e.a.y+uy*e.a.r)
		e.line.Position2 = c.toScreen(e.b.x-ux*e.b.r, e.b.y-uy*e.b.r)
		e.line.Refresh()
	}
}

// --- background interaction: focus, pan, zoom, keys

func (c *folderCanvas) focus() {
	if c.g.win != nil {
		c.g.win.Canvas().Focus(c)
	}
}

func (c *folderCanvas) Tapped(*fyne.PointEvent) { c.focus() }

func (c *folderCanvas) Dragged(ev *fyne.DragEvent) {
	c.userView = true
	c.offset = c.offset.Add(ev.Dragged)
	c.layoutObjects()
}

func (c *folderCanvas) DragEnd() {}

func (c *folderCanvas) Scrolled(ev *fyne.ScrollEvent) {
	c.userView = true
	factor := float32(math.Exp(float64(ev.Scrolled.DY) * scrollZoomRate))
	ns := clamp(c.scale*factor, 0.01, 4)
	// Keep the world point under the cursor fixed.
	o := c.center()
	wx, wy := (ev.Position.X-o.X)/c.scale, (ev.Position.Y-o.Y)/c.scale
	c.scale = ns
	c.offset = fyne.NewPos(
		ev.Position.X-c.size.Width/2-wx*ns,
		ev.Position.Y-c.size.Height/2-wy*ns,
	)
	c.layoutObjects()
}

func (c *folderCanvas) FocusGained()   { c.focused = true; c.layoutObjects() }
func (c *folderCanvas) FocusLost()     { c.focused = false; c.layoutObjects() }
func (c *folderCanvas) TypedRune(rune) {}

func (c *folderCanvas) TypedKey(k *fyne.KeyEvent) {
	switch k.Name {
	case fyne.KeyReturn, fyne.KeyEnter:
		c.g.action(c.g.dir)
	case fyne.KeyBackspace, fyne.KeyUp:
		c.g.Up()
	}
}

func (c *folderCanvas) CreateRenderer() fyne.WidgetRenderer { return &folderCanvasRenderer{c: c} }

type folderCanvasRenderer struct{ c *folderCanvas }

func (r *folderCanvasRenderer) Layout(size fyne.Size) {
	r.c.size = size
	if !r.c.userView {
		r.c.fit()
	}
	r.c.layoutObjects()
}
func (r *folderCanvasRenderer) MinSize() fyne.Size           { return fyne.NewSize(100, 100) }
func (r *folderCanvasRenderer) Refresh()                     { r.c.layoutObjects() }
func (r *folderCanvasRenderer) Objects() []fyne.CanvasObject { return r.c.objs }
func (r *folderCanvasRenderer) Destroy()                     {}

// --- nodes

type fnodeWidget struct {
	widget.BaseWidget
	c      *folderCanvas
	n      *fnode
	circle *canvas.Circle
}

func newFnodeWidget(c *folderCanvas, n *fnode, circ *canvas.Circle) *fnodeWidget {
	w := &fnodeWidget{c: c, n: n, circle: circ}
	w.ExtendBaseWidget(w)
	return w
}

func (w *fnodeWidget) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(w.circle)
}

func (w *fnodeWidget) Dragged(ev *fyne.DragEvent) {
	w.n.dragging = true
	w.n.x += ev.Dragged.DX / w.c.scale
	w.n.y += ev.Dragged.DY / w.c.scale
	w.c.Wake()
	w.c.layoutObjects()
}

func (w *fnodeWidget) DragEnd() {
	w.n.dragging = false
	w.c.Wake()
}

// Click: a sub-folder opens it; the centre goes up.
func (w *fnodeWidget) Tapped(*fyne.PointEvent) {
	g := w.c.g
	w.c.focus()
	if w.n.kind == fnodeChild {
		g.Navigate(w.n.path)
	} else {
		g.Up()
	}
}

// Right-click offers actions on the node's folder.
func (w *fnodeWidget) TappedSecondary(*fyne.PointEvent) {
	w.c.focus()
	w.c.g.action(w.n.path)
}

func (w *fnodeWidget) MouseIn(*desktop.MouseEvent) {
	w.circle.StrokeWidth = 4
	w.circle.Refresh()
	var hint string
	switch w.n.kind {
	case fnodeChild:
		hint = "Open " + tildePath(w.n.path)
		if !w.n.modTime.IsZero() {
			hint += "  ·  changed " + ago(time.Now(), w.n.modTime)
		}
	case fnodeCentre:
		hint = tildePath(w.n.path)
		if p := filepath.Dir(w.n.path); p != w.n.path {
			hint += "  ·  click to go up to " + tildePath(p)
		}
	}
	w.c.g.setStatus(hint)
}

func (w *fnodeWidget) MouseMoved(*desktop.MouseEvent) {}

func (w *fnodeWidget) MouseOut() {
	w.circle.StrokeWidth = 2
	w.circle.Refresh()
	w.c.g.setStatus("")
}

func (w *fnodeWidget) Cursor() desktop.Cursor { return desktop.PointerCursor }

func toNRGBA(c color.Color) color.NRGBA {
	return color.NRGBAModel.Convert(c).(color.NRGBA)
}
