package main

import (
	"errors"
	"fmt"
	"image/color"
	"io"
	"math"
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
	dirGraphPage    = 12    // child nodes shown at once around the centre
	dirGraphReadMax = 20000 // directory entries read before giving up
	dirNodeMaxR     = 48    // child node radius when there's room
	dirNodeMinR     = 24
	dirParentR      = 32
)

type dirChild struct {
	name string
	link bool // symlink to a directory
}

// DirGraph browses the filesystem one level at a time: the current folder
// is a big node in the middle with its immediate sub-folders in a ring
// around it. Click a ring node to step into it, click the centre (or the
// parent node in the corner) to go back up. Enter or "Use this folder"
// chooses the folder in the middle.
type DirGraph struct {
	widget.BaseWidget

	OnSubmit  func(path string) // the user chose the centre folder
	OnChanged func(path string) // the centre folder changed

	win fyne.Window

	dir        string
	showHidden bool
	children   []dirChild
	truncated  bool  // more entries than dirGraphReadMax
	readErr    error // couldn't list dir
	loading    bool
	page       int
	gen        int

	view    *dirCanvas
	crumb   *PathLabel
	status  *widget.Label
	pageLbl *widget.Label
	upBtn   *widget.Button
	prevBtn *widget.Button
	nextBtn *widget.Button
	content fyne.CanvasObject
}

var _ fyne.Validatable = (*DirGraph)(nil)

func NewDirGraph(win fyne.Window, start string) *DirGraph {
	g := &DirGraph{win: win}
	g.ExtendBaseWidget(g)

	g.view = newDirCanvas(g)
	g.crumb = NewPathLabel("")
	g.status = widget.NewLabel("")
	g.status.Importance = widget.LowImportance
	g.status.Truncation = fyne.TextTruncateEllipsis
	g.pageLbl = widget.NewLabel("")

	g.upBtn = widget.NewButtonWithIcon("Up", theme.MoveUpIcon(), g.Up)
	g.upBtn.Importance = widget.LowImportance
	home := widget.NewButtonWithIcon("", theme.HomeIcon(), func() {
		if h, err := os.UserHomeDir(); err == nil {
			g.Navigate(h)
		}
	})
	home.Importance = widget.LowImportance
	hidden := widget.NewCheck("Hidden", func(b bool) {
		g.showHidden = b
		g.Navigate(g.dir)
	})
	g.prevBtn = widget.NewButtonWithIcon("", theme.NavigateBackIcon(), func() { g.turnPage(-1) })
	g.prevBtn.Importance = widget.LowImportance
	g.nextBtn = widget.NewButtonWithIcon("", theme.NavigateNextIcon(), func() { g.turnPage(1) })
	g.nextBtn.Importance = widget.LowImportance
	use := widget.NewButtonWithIcon("Use this folder", theme.ConfirmIcon(), g.submit)
	use.Importance = widget.HighImportance

	sizer := canvas.NewRectangle(color.Transparent)
	sizer.SetMinSize(fyne.NewSize(640, 380))
	g.content = container.NewBorder(
		container.NewBorder(nil, nil, container.NewHBox(g.upBtn, home), hidden, g.crumb),
		container.NewBorder(nil, nil, nil,
			container.NewHBox(g.prevBtn, g.pageLbl, g.nextBtn, use), g.status),
		nil, nil,
		container.NewStack(sizer, g.view),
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

func (g *DirGraph) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(g.content)
}

// Focusable returns the part of the graph that takes keyboard input.
func (g *DirGraph) Focusable() fyne.Focusable { return g.view }

// Path returns the folder in the middle of the graph.
func (g *DirGraph) Path() string { return g.dir }

func (g *DirGraph) Validate() error {
	if g.dir == "" {
		return errors.New("choose a folder")
	}
	st, err := os.Stat(g.dir)
	if err != nil {
		return errors.New("path does not exist")
	}
	if !st.IsDir() {
		return errors.New("not a folder")
	}
	return nil
}

// SetOnValidationChanged is a no-op: the enclosing chooser revalidates
// through OnChanged. It's here so DirGraph satisfies fyne.Validatable.
func (g *DirGraph) SetOnValidationChanged(func(error)) {}

func (g *DirGraph) submit() {
	if g.Validate() == nil && g.OnSubmit != nil {
		g.OnSubmit(g.dir)
	}
}

// Up moves to the parent folder.
func (g *DirGraph) Up() {
	if p := filepath.Dir(g.dir); p != g.dir {
		g.Navigate(p)
	}
}

// Navigate makes dir the centre node and lists its sub-folders in the
// background (a slow or hung mount mustn't freeze the UI).
func (g *DirGraph) Navigate(dir string) {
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
	g.page = 0
	g.loading = true
	g.children, g.readErr, g.truncated = nil, nil, false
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
			g.children, g.truncated, g.readErr = kids, trunc, err
			g.update()
		})
	}()
}

func (g *DirGraph) pages() int {
	return max(1, (len(g.children)+dirGraphPage-1)/dirGraphPage)
}

func (g *DirGraph) turnPage(delta int) {
	p := max(0, min(g.pages()-1, g.page+delta))
	if p != g.page {
		g.page = p
		g.update()
	}
}

// visible returns the children on the current page.
func (g *DirGraph) visible() []dirChild {
	lo := g.page * dirGraphPage
	if lo >= len(g.children) {
		return nil
	}
	return g.children[lo:min(len(g.children), lo+dirGraphPage)]
}

// update refreshes the toolbar, status and nodes from the current state.
func (g *DirGraph) update() {
	g.crumb.SetPath(tildePath(g.dir))
	if filepath.Dir(g.dir) == g.dir {
		g.upBtn.Disable()
	} else {
		g.upBtn.Enable()
	}

	n := g.pages()
	g.pageLbl.SetText(fmt.Sprintf("%d / %d", g.page+1, n))
	if n > 1 {
		g.pageLbl.Show()
		g.prevBtn.Show()
		g.nextBtn.Show()
	} else {
		g.pageLbl.Hide()
		g.prevBtn.Hide()
		g.nextBtn.Hide()
	}
	setEnabled(g.prevBtn, g.page > 0)
	setEnabled(g.nextBtn, g.page < n-1)

	g.setStatus("")
	g.view.rebuild()
}

// setStatus shows hover text, or a summary of the current folder.
func (g *DirGraph) setStatus(hover string) {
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
	case len(g.children) == 0:
		msg = "No sub-folders here"
	default:
		msg = fmt.Sprintf("%d folder%s", len(g.children), plural(len(g.children)))
		if g.truncated {
			msg += " (listing cut short, folder is huge)"
		}
	}
	g.status.SetText(msg + "  ·  click a folder to open it, the centre to go up · Enter to choose")
}

// readSubdirs lists the immediate sub-folders of dir (and symlinks to
// folders), sorted case-insensitively.
func readSubdirs(dir string, hidden bool) ([]dirChild, bool, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	ents, err := f.ReadDir(dirGraphReadMax)
	if err != nil && !errors.Is(err, io.EOF) && len(ents) == 0 {
		return nil, false, err
	}
	truncated := len(ents) == dirGraphReadMax

	var out []dirChild
	for _, e := range ents {
		name := e.Name()
		if !hidden && strings.HasPrefix(name, ".") {
			continue
		}
		switch {
		case e.IsDir():
			out = append(out, dirChild{name: name})
		case e.Type()&os.ModeSymlink != 0:
			// Follow the link only to see whether it's a folder; the path
			// we hand out keeps the link name, like the fuzzy finder does.
			if st, err := os.Stat(filepath.Join(dir, name)); err == nil && st.IsDir() {
				out = append(out, dirChild{name: name, link: true})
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

func setEnabled(b *widget.Button, on bool) {
	if on {
		b.Enable()
	} else {
		b.Disable()
	}
}

// ------------------------------------------------------------ the canvas

type dirNodeKind int

const (
	dirNodeChild dirNodeKind = iota
	dirNodeCentre
	dirNodeParent
)

// dirCanvas draws the nodes and takes keyboard input for the graph.
type dirCanvas struct {
	widget.BaseWidget
	g *DirGraph

	centre *dirNode
	parent *dirNode // nil at the filesystem root
	kids   []*dirNode
	lines  []*canvas.Line
	objs   []fyne.CanvasObject

	size      fyne.Size
	focused   bool
	focusRing *canvas.Rectangle
	lastWheel time.Time
}

func newDirCanvas(g *DirGraph) *dirCanvas {
	c := &dirCanvas{g: g}
	c.focusRing = canvas.NewRectangle(color.Transparent)
	c.focusRing.StrokeWidth = 2
	c.focusRing.CornerRadius = 6
	c.ExtendBaseWidget(c)
	return c
}

func (c *dirCanvas) rebuild() {
	g := c.g
	accent := theme.Color(theme.ColorNamePrimary)

	centreSub := ""
	switch {
	case g.loading:
		centreSub = "reading…"
	case g.readErr != nil:
		centreSub = "can't read"
	default:
		centreSub = fmt.Sprintf("%d folder%s", len(g.children), plural(len(g.children)))
	}
	name := filepath.Base(g.dir)
	if tildePath(g.dir) == "~" {
		name = "~"
	}
	c.centre = newDirNode(c, dirNodeCentre, g.dir, name, centreSub, toNRGBA(accent), false)

	c.parent = nil
	if p := filepath.Dir(g.dir); p != g.dir {
		pname := filepath.Base(p)
		if tildePath(p) == "~" {
			pname = "~"
		}
		c.parent = newDirNode(c, dirNodeParent, p, "↑ "+pname, "", unassignedColor, false)
	}

	c.kids = c.kids[:0]
	c.lines = c.lines[:0]
	for i, ch := range g.visible() {
		col := parseHex(palette[(g.page*dirGraphPage+i)%len(palette)])
		c.kids = append(c.kids, newDirNode(c, dirNodeChild, filepath.Join(g.dir, ch.name), ch.name, "", col, ch.link))
		l := canvas.NewLine(withAlpha(col, 0xa0))
		l.StrokeWidth = 2
		c.lines = append(c.lines, l)
	}

	c.objs = []fyne.CanvasObject{c.focusRing}
	var parentLine *canvas.Line
	if c.parent != nil {
		parentLine = canvas.NewLine(withAlpha(unassignedColor, 0x80))
		parentLine.StrokeWidth = 2
		c.objs = append(c.objs, parentLine)
	}
	for _, l := range c.lines {
		c.objs = append(c.objs, l)
	}
	if c.parent != nil {
		c.parent.line = parentLine
		c.objs = append(c.objs, c.parent)
	}
	c.objs = append(c.objs, c.centre)
	for _, k := range c.kids {
		c.objs = append(c.objs, k)
	}
	c.layout()
	c.Refresh()
}

// layout places the centre in the middle, the children on an ellipse around
// it (shrinking them only when they'd overlap) and the parent in the corner.
func (c *dirCanvas) layout() {
	w, h := c.size.Width, c.size.Height
	if w <= 0 || h <= 0 || c.centre == nil {
		return
	}
	c.focusRing.Resize(c.size)
	c.focusRing.Move(fyne.Position{})
	if c.focused {
		c.focusRing.StrokeColor = withAlpha(toNRGBA(theme.Color(theme.ColorNameFocus)), 0xff)
	} else {
		c.focusRing.StrokeColor = color.Transparent
	}
	c.focusRing.Refresh()

	const margin = 10
	cx, cy := w/2, h/2
	// Nodes grow with the text zoom so their labels still fit, but never
	// beyond what keeps the ring inside the canvas.
	k := clamp(relTextScale(), 1, 2)
	cr := clamp(min(w, h)*0.15, 34*k, 62*k)
	n := len(c.kids)

	rMax := clamp((min(w, h)/2-margin-cr-8)/2, dirNodeMinR, dirNodeMaxR*k)
	rMin := min(dirNodeMinR*k, rMax)
	r := rMax
	pts := make([]fyne.Position, n)
	place := func(r float32) {
		rx := max(w/2-r-margin, cr+r+8)
		ry := max(h/2-r-margin, cr+r+8)
		for i := range pts {
			a := -math.Pi/2 + 2*math.Pi*float64(i)/float64(n)
			pts[i] = fyne.NewPos(cx+rx*float32(math.Cos(a)), cy+ry*float32(math.Sin(a)))
		}
	}
	for range 3 { // a few passes: shrinking nodes widens the ellipse
		place(r)
		if n < 2 {
			break
		}
		d := float32(math.MaxFloat32)
		for i := range pts {
			j := (i + 1) % n
			dx, dy := pts[i].X-pts[j].X, pts[i].Y-pts[j].Y
			d = min(d, sqrt(dx*dx+dy*dy))
		}
		r = clamp(d/2-6, rMin, rMax)
	}
	place(r)

	c.centre.place(cx, cy, cr)
	for i, k := range c.kids {
		p := pts[i]
		k.place(p.X, p.Y, r)
		dx, dy := p.X-cx, p.Y-cy
		d := sqrt(dx*dx + dy*dy)
		l := c.lines[i]
		if d <= cr+r {
			l.Hide()
			continue
		}
		l.Show()
		ux, uy := dx/d, dy/d
		l.Position1 = fyne.NewPos(cx+ux*cr, cy+uy*cr)
		l.Position2 = fyne.NewPos(p.X-ux*r, p.Y-uy*r)
		l.Refresh()
	}
	if c.parent != nil {
		pr := dirParentR * k
		px, py := pr+margin, pr+margin
		c.parent.place(px, py, pr)
		dx, dy := cx-px, cy-py
		d := sqrt(dx*dx + dy*dy)
		if d > cr+pr {
			ux, uy := dx/d, dy/d
			c.parent.line.Position1 = fyne.NewPos(px+ux*pr, py+uy*pr)
			c.parent.line.Position2 = fyne.NewPos(cx-ux*cr, cy-uy*cr)
			c.parent.line.Show()
		} else {
			c.parent.line.Hide()
		}
		c.parent.line.Refresh()
	}
}

func (c *dirCanvas) CreateRenderer() fyne.WidgetRenderer { return &dirCanvasRenderer{c: c} }

type dirCanvasRenderer struct{ c *dirCanvas }

func (r *dirCanvasRenderer) Layout(size fyne.Size) {
	r.c.size = size
	r.c.layout()
}
func (r *dirCanvasRenderer) MinSize() fyne.Size           { return fyne.NewSize(200, 200) }
func (r *dirCanvasRenderer) Refresh()                     { r.c.layout() }
func (r *dirCanvasRenderer) Objects() []fyne.CanvasObject { return r.c.objs }
func (r *dirCanvasRenderer) Destroy()                     {}

func (c *dirCanvas) focus() {
	if c.g.win != nil {
		c.g.win.Canvas().Focus(c)
	}
}

// Tapping the background takes keyboard focus.
func (c *dirCanvas) Tapped(*fyne.PointEvent) { c.focus() }

// Scrolling flips pages when there are more folders than fit.
func (c *dirCanvas) Scrolled(ev *fyne.ScrollEvent) {
	if time.Since(c.lastWheel) < 250*time.Millisecond {
		return
	}
	switch {
	case ev.Scrolled.DY < 0:
		c.lastWheel = time.Now()
		c.g.turnPage(1)
	case ev.Scrolled.DY > 0:
		c.lastWheel = time.Now()
		c.g.turnPage(-1)
	}
}

func (c *dirCanvas) FocusGained()   { c.focused = true; c.layout() }
func (c *dirCanvas) FocusLost()     { c.focused = false; c.layout() }
func (c *dirCanvas) TypedRune(rune) {}

func (c *dirCanvas) TypedKey(k *fyne.KeyEvent) {
	switch k.Name {
	case fyne.KeyReturn, fyne.KeyEnter:
		c.g.submit()
	case fyne.KeyBackspace, fyne.KeyUp:
		c.g.Up()
	case fyne.KeyRight, fyne.KeyPageDown:
		c.g.turnPage(1)
	case fyne.KeyLeft, fyne.KeyPageUp:
		c.g.turnPage(-1)
	}
}

// ------------------------------------------------------------- the nodes

type dirNode struct {
	widget.BaseWidget
	c    *dirCanvas
	kind dirNodeKind
	path string
	name string
	note string // fixed second line (centre node), else the name may wrap
	col  color.NRGBA

	circle *canvas.Circle
	title  *canvas.Text
	sub    *canvas.Text
	line   *canvas.Line // parent node only
	objs   []fyne.CanvasObject
}

func newDirNode(c *dirCanvas, kind dirNodeKind, path, name, sub string, col color.NRGBA, link bool) *dirNode {
	n := &dirNode{c: c, kind: kind, path: path, name: name, note: sub, col: col}
	fill := withAlpha(col, 0x55)
	if kind == dirNodeCentre {
		fill = withAlpha(col, 0xa0)
	}
	n.circle = canvas.NewCircle(fill)
	n.circle.StrokeColor = col
	n.circle.StrokeWidth = 3
	fg := theme.Color(theme.ColorNameForeground)
	n.title = canvas.NewText(name, fg)
	n.title.TextStyle = fyne.TextStyle{Bold: kind != dirNodeParent, Italic: link}
	n.title.Alignment = fyne.TextAlignCenter
	n.sub = canvas.NewText(sub, fg)
	n.sub.Alignment = fyne.TextAlignCenter
	n.objs = []fyne.CanvasObject{n.circle, n.title, n.sub}
	n.ExtendBaseWidget(n)
	return n
}

// place centres the node on (x, y) with radius r and fits the label inside.
func (n *dirNode) place(x, y, r float32) {
	n.Resize(fyne.NewSize(2*r, 2*r))
	n.Move(fyne.NewPos(x-r, y-r))

	n.circle.Resize(fyne.NewSize(2*r, 2*r))
	n.circle.Move(fyne.Position{})

	size := theme.TextSize()
	if n.kind == dirNodeCentre {
		size *= 1.2
	}
	if r < 34*clamp(relTextScale(), 1, 2) {
		size = theme.CaptionTextSize()
	}
	width := 2 * r * 0.86
	n.title.TextSize = size
	n.sub.TextStyle = n.title.TextStyle
	n.sub.TextSize = size
	switch {
	case n.note != "":
		n.title.Text = fitText(n.name, width, size, n.title.TextStyle)
		n.sub.Text = n.note
		n.sub.TextStyle = fyne.TextStyle{}
		n.sub.TextSize = theme.CaptionTextSize()
		n.sub.Show()
	case fyne.MeasureText(n.name, size, n.title.TextStyle).Width > width && n.kind == dirNodeChild:
		// Too long for one line: wrap onto a second so names sharing a
		// prefix stay distinguishable.
		first, rest := splitToFit(n.name, width, size, n.title.TextStyle)
		n.title.Text = first
		n.sub.Text = fitTail(rest, width, size, n.title.TextStyle)
		n.sub.Show()
	default:
		n.title.Text = fitText(n.name, width, size, n.title.TextStyle)
		n.sub.Hide()
	}
	ts := fyne.MeasureText(n.title.Text, size, n.title.TextStyle)

	if n.sub.Visible() {
		ss := fyne.MeasureText(n.sub.Text, n.sub.TextSize, n.sub.TextStyle)
		top := r - (ts.Height+ss.Height)/2
		n.title.Move(fyne.NewPos(0, top))
		n.title.Resize(fyne.NewSize(2*r, ts.Height))
		n.sub.Move(fyne.NewPos(0, top+ts.Height))
		n.sub.Resize(fyne.NewSize(2*r, ss.Height))
	} else {
		n.title.Move(fyne.NewPos(0, r-ts.Height/2))
		n.title.Resize(fyne.NewSize(2*r, ts.Height))
	}
	n.circle.Refresh()
	n.title.Refresh()
	n.sub.Refresh()
}

// fitText shortens s with an ellipsis until it fits in width.
func fitText(s string, width, size float32, style fyne.TextStyle) string {
	if fyne.MeasureText(s, size, style).Width <= width {
		return s
	}
	r := []rune(s)
	lo, hi := 0, len(r) // binary search the longest prefix that fits
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if fyne.MeasureText(string(r[:mid])+"…", size, style).Width <= width {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(r[:lo]) + "…"
}

// fitTail keeps the end of s, which usually tells similar names apart,
// replacing the start with an ellipsis until it fits in width.
func fitTail(s string, width, size float32, style fyne.TextStyle) string {
	if fyne.MeasureText(s, size, style).Width <= width {
		return s
	}
	r := []rune(s)
	lo, hi := 0, len(r) // longest suffix that fits
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if fyne.MeasureText("…"+string(r[len(r)-mid:]), size, style).Width <= width {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return "…" + string(r[len(r)-lo:])
}

// splitToFit breaks s into the longest first line that fits in width,
// preferring to break after a separator such as '-', '_', '.' or ' '.
func splitToFit(s string, width, size float32, style fyne.TextStyle) (string, string) {
	r := []rune(s)
	lo, hi := 1, len(r)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if fyne.MeasureText(string(r[:mid]), size, style).Width <= width {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	cut := lo
	for i := lo; i > lo/2; i-- {
		if strings.ContainsRune("-_. ", r[i-1]) {
			cut = i
			break
		}
	}
	return string(r[:cut]), string(r[cut:])
}

func (n *dirNode) CreateRenderer() fyne.WidgetRenderer {
	return &dirNodeRenderer{n: n}
}

type dirNodeRenderer struct{ n *dirNode }

func (r *dirNodeRenderer) Layout(fyne.Size)             {}
func (r *dirNodeRenderer) MinSize() fyne.Size           { return fyne.NewSize(1, 1) }
func (r *dirNodeRenderer) Refresh()                     { canvas.Refresh(r.n.circle) }
func (r *dirNodeRenderer) Objects() []fyne.CanvasObject { return r.n.objs }
func (r *dirNodeRenderer) Destroy()                     {}

func (n *dirNode) Tapped(*fyne.PointEvent) {
	g := n.c.g
	n.c.focus()
	switch n.kind {
	case dirNodeChild:
		g.Navigate(n.path)
	case dirNodeCentre, dirNodeParent:
		g.Up()
	}
}

func (n *dirNode) MouseIn(*desktop.MouseEvent) {
	n.circle.StrokeWidth = 6
	n.circle.Refresh()
	var hint string
	switch n.kind {
	case dirNodeChild:
		hint = "Open " + tildePath(n.path)
	case dirNodeCentre:
		if p := filepath.Dir(n.path); p != n.path {
			hint = tildePath(n.path) + "  ·  click to go up to " + tildePath(p)
		} else {
			hint = tildePath(n.path)
		}
	case dirNodeParent:
		hint = "Up to " + tildePath(n.path)
	}
	n.c.g.setStatus(hint)
}

func (n *dirNode) MouseMoved(*desktop.MouseEvent) {}

func (n *dirNode) MouseOut() {
	n.circle.StrokeWidth = 3
	n.circle.Refresh()
	n.c.g.setStatus("")
}

func (n *dirNode) Cursor() desktop.Cursor { return desktop.PointerCursor }

func toNRGBA(c color.Color) color.NRGBA {
	return color.NRGBAModel.Convert(c).(color.NRGBA)
}

// ------------------------------------------- new component tabbed chooser

const (
	chooserTabPref = "newComponentTab"
	chooserFuzzy   = "fuzzy"
	chooserGraph   = "graph"
)

// componentChooser puts the fuzzy path picker and the folder graph in tabs
// along the bottom. It validates as whichever tab is showing, and remembers
// the last tab used as the default for next time.
type componentChooser struct {
	widget.BaseWidget

	OnSubmit func(path string)

	app    fyne.App
	win    fyne.Window
	picker *PathPicker
	graph  *DirGraph
	tabs   *container.AppTabs

	onValid func(error)
}

var _ fyne.Validatable = (*componentChooser)(nil)

func newComponentChooser(a fyne.App, win fyne.Window) *componentChooser {
	c := &componentChooser{app: a, win: win}
	c.ExtendBaseWidget(c)

	c.picker = NewPathPicker(win, "")
	c.graph = NewDirGraph(win, "")
	submit := func(p string) {
		if c.OnSubmit != nil {
			c.OnSubmit(p)
		}
	}
	c.picker.OnSubmit = submit
	c.graph.OnSubmit = submit
	c.picker.SetOnValidationChanged(func(error) {
		if !c.graphActive() {
			c.revalidate()
		}
	})
	c.graph.OnChanged = func(string) {
		if c.graphActive() {
			c.revalidate()
		}
	}

	c.tabs = container.NewAppTabs(
		// The fuzzy finder gets extra-large text, like the other dialog inputs.
		container.NewTabItemWithIcon("Fuzzy find", theme.SearchIcon(), container.NewThemeOverride(c.picker, largeTextTheme(a))),
		container.NewTabItemWithIcon("Folder graph", theme.FolderIcon(), c.graph),
	)
	c.tabs.SetTabLocation(container.TabLocationBottom)
	if a.Preferences().StringWithFallback(chooserTabPref, chooserFuzzy) == chooserGraph {
		c.tabs.SelectIndex(1)
	}
	c.tabs.OnSelected = func(*container.TabItem) {
		v := chooserFuzzy
		if c.graphActive() {
			v = chooserGraph
		}
		c.app.Preferences().SetString(chooserTabPref, v)
		c.revalidate()
		c.Focus()
	}
	return c
}

func (c *componentChooser) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(c.tabs)
}

func (c *componentChooser) graphActive() bool { return c.tabs != nil && c.tabs.SelectedIndex() == 1 }

// Focus gives keyboard focus to the active tab.
func (c *componentChooser) Focus() {
	if c.graphActive() {
		c.win.Canvas().Focus(c.graph.Focusable())
	} else {
		c.win.Canvas().Focus(c.picker.Entry())
	}
}

// Path is the folder chosen in the active tab.
func (c *componentChooser) Path() string {
	if c.graphActive() {
		return c.graph.Path()
	}
	return c.picker.Path()
}

func (c *componentChooser) Validate() error {
	if c.graphActive() {
		return c.graph.Validate()
	}
	return c.picker.Validate()
}

func (c *componentChooser) SetOnValidationChanged(f func(error)) { c.onValid = f }

func (c *componentChooser) revalidate() {
	if c.onValid != nil {
		c.onValid(c.Validate())
	}
}

// Close releases the picker's index subscription.
func (c *componentChooser) Close() { c.picker.Close() }
