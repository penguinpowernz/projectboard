package main

import (
	"fmt"
	"image/color"
	"math"
	"sort"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// Every terminal a component has running in tmux (open in a tab of its
// terminal page or not) shows on the graph as a small dot (coloured by
// what runs in it, see termColor) beside the component's node, linked to it
// by a short line, pulsing while something runs so a busy component stands
// out (an idle shell's dot stays steady). Clicking a dot says which agent task (or
// research task) the terminal is working on; double-clicking it goes to
// the terminal.
//
// While the graph is shown it asks tmux for the running terminals every
// graphTermsRefresh, off the UI thread, and redraws the dots only when
// they changed.

// graphTermsRefresh is how often the graph lists tmux's terminals.
const graphTermsRefresh = 2 * time.Second

const (
	termRadius = 5  // a terminal dot's radius, world units
	termGap    = 12 // between the component's circle and its dots
	termStep   = 0.6
	termPulse  = 900 * time.Millisecond // one way: dim to bright
)

// The terminal dots' colours: green while a program runs, white when the
// terminal is idle (at a shell), and, for a terminal whose agent reported
// a state through a Claude Code hook (see hook.go), yellow while it works,
// blue when it is done and dark purple when it needs attention.
var (
	termGreen  = color.NRGBA{0x39, 0xff, 0x14, 0xff}
	termWhite  = color.NRGBA{0xff, 0xff, 0xff, 0xff}
	termYellow = color.NRGBA{0xff, 0xd6, 0x0a, 0xff}
	termBlue   = color.NRGBA{0x2e, 0x9b, 0xff, 0xff}
	termPurple = color.NRGBA{0x8a, 0x2b, 0xd2, 0xff}
)

// termColor is the colour of a terminal's dot. A reported agent state only
// counts while a program (not just a shell) runs in the terminal, as in the
// terminals list: the state outlives the agent.
func termColor(t graphTerm) color.NRGBA {
	if isShellCommand(t.command) {
		return termWhite
	}
	switch t.state {
	case stateActive:
		return termYellow
	case stateDone:
		return termBlue
	case stateAttention:
		return termPurple
	}
	return termGreen
}

// termIdle reports whether the terminal sits at a shell, where its dot
// stays steady instead of pulsing.
func termIdle(t graphTerm) bool { return isShellCommand(t.command) }

// graphTerm is a component terminal running in tmux.
type graphTerm struct {
	compID  string
	session string
	n       int    // tab number
	task    string // ID of the task it was started for, "" if none
	command string // what runs in it now
	title   string // the tab title it was started with, "" if none
	state   string // what the agent in it last reported by hook, "" if nothing
}

// graphTermsFrom groups the component terminals among panes by component
// ID, each component's in tab order. An open tab's task counts when tmux
// didn't say one (it may have been started after panes were listed).
func graphTermsFrom(panes []tmuxPane, comps []*Component, tabs []*termTab) map[string][]graphTerm {
	tabTask := map[string]string{}
	for _, t := range tabs {
		if t.Task != "" {
			tabTask[t.Session] = t.Task
		}
	}
	out := map[string][]graphTerm{}
	for _, p := range panes {
		for _, c := range comps {
			n, ok := parseTabSession(c.ID, p.Session)
			if !ok {
				continue
			}
			task := p.Task
			if task == "" {
				task = tabTask[p.Session]
			}
			out[c.ID] = append(out[c.ID], graphTerm{compID: c.ID, session: p.Session, n: n,
				task: task, command: p.Command, title: p.Title, state: p.State})
			break
		}
	}
	for _, ts := range out {
		sort.Slice(ts, func(i, j int) bool { return ts[i].n < ts[j].n })
	}
	return out
}

func sameGraphTerms(a, b map[string][]graphTerm) bool {
	if len(a) != len(b) {
		return false
	}
	for k, as := range a {
		bs, ok := b[k]
		if !ok || len(as) != len(bs) {
			return false
		}
		for i := range as {
			if as[i] != bs[i] {
				return false
			}
		}
	}
	return true
}

// termNode is a terminal's dot on the graph.
type termNode struct {
	t      graphTerm
	parent *gnode
	w      *termNodeWidget
	glow   *canvas.Circle // pulsing ring around the dot
	line   *canvas.Line   // to the component's node
	label  *canvas.Text   // the terminal's title, shown while hovered

	cx, cy, sr float32 // screen centre and radius, for the pulse
}

// termTitle is the name a terminal's dot shows on hover.
func termTitle(t graphTerm) string {
	if t.title != "" {
		return t.title
	}
	return fmt.Sprintf("Terminal #%d", t.n)
}

// termOffset is where (world units, from its component's centre) the i'th
// terminal dot of a component of radius r goes: on an arc round its upper
// right, clockwise, clear of the label below.
func termOffset(r float32, i int) (float32, float32) {
	a := -math.Pi/2 + 0.6 + float64(i)*termStep
	d := float64(r + termGap + termRadius)
	return float32(math.Cos(a) * d), float32(math.Sin(a) * d)
}

// pollTerms lists tmux's terminals off the UI thread and shows them, if
// the graph is still running by then; one asking at a time. The panes also
// refresh which tasks run in which terminal.
func (g *GraphView) pollTerms() {
	if g.termsBusy || g.u == nil {
		return
	}
	g.termsBusy = true
	stop := g.stop
	go func() {
		panes := tmuxPanes()
		fyne.Do(func() {
			g.termsBusy = false
			if stop == nil || g.stop != stop {
				return // stopped (or restarted) meanwhile
			}
			g.u.setTaskTerms(panes)
			g.setTerms(graphTermsFrom(panes, g.u.board.Components, g.u.TerminalTabs()))
		})
	}()
}

// setTerms shows terms as the components' terminal dots, if they changed.
func (g *GraphView) setTerms(terms map[string][]graphTerm) {
	if sameGraphTerms(terms, g.terms) {
		return
	}
	g.terms = terms
	g.rebuildTerms()
	g.rebuildObjs()
	g.layoutObjects()
	g.Refresh()
}

// rebuildTerms makes the dots for the shown component nodes' terminals,
// starting the pulse if there are any and the graph is running, stopping
// it if there are none.
func (g *GraphView) rebuildTerms() {
	g.termNodes = g.termNodes[:0]
	for _, n := range g.nodes {
		if n.comp == nil {
			continue
		}
		for _, t := range g.terms[n.comp.ID] {
			tn := &termNode{t: t, parent: n}
			col := termColor(t)
			c := canvas.NewCircle(col)
			c.StrokeColor = col
			c.StrokeWidth = 1.5
			tn.w = newTermNodeWidget(g, tn, c)
			tn.glow = canvas.NewCircle(color.Transparent)
			tn.glow.StrokeWidth = 2
			tn.line = canvas.NewLine(withAlpha(col, 0xa0))
			tn.line.StrokeWidth = 1.5
			tn.label = canvas.NewText(termTitle(t), col)
			tn.label.TextSize = 12
			tn.label.TextStyle.Bold = true
			tn.label.Hide()
			g.termNodes = append(g.termNodes, tn)
		}
	}
	g.updateTermPulse()
}

// updateTermPulse runs the pulse while there are dots and the graph is
// running, and stops it otherwise.
func (g *GraphView) updateTermPulse() {
	want := len(g.termNodes) > 0 && g.stop != nil
	switch {
	case want && g.termAnim == nil:
		a := fyne.NewAnimation(termPulse, g.pulseTerms)
		a.RepeatCount = fyne.AnimationRepeatForever
		a.AutoReverse = true
		a.Curve = fyne.AnimationEaseInOut
		g.termAnim = a
		a.Start()
	case !want && g.termAnim != nil:
		g.termAnim.Stop()
		g.termAnim = nil
	}
}

// pulseTerms is the pulse's frame f (0 dim .. 1 bright): the dots' fill
// brightens and a ring swells out round each.
func (g *GraphView) pulseTerms(f float32) {
	for _, tn := range g.termNodes {
		c := tn.w.circle
		col := termColor(tn.t)
		if termIdle(tn.t) { // nothing running: steady, no ring
			c.FillColor = col
			c.Refresh()
			tn.glow.StrokeColor = color.Transparent
			tn.glow.Refresh()
			continue
		}
		c.FillColor = withAlpha(col, uint8(0x50+f*(0xff-0x50)))
		c.Refresh()
		r := tn.sr * (1.3 + 0.9*f)
		tn.glow.StrokeColor = withAlpha(col, uint8((1-f)*0xb0))
		tn.glow.Resize(fyne.NewSize(2*r, 2*r))
		tn.glow.Move(fyne.NewPos(tn.cx-r, tn.cy-r))
		tn.glow.Refresh()
	}
}

// termObjs are the dots' objects in draw order: lines and rings first, so
// the dots are on top of them.
func (g *GraphView) termObjs() (under, over []fyne.CanvasObject) {
	for _, tn := range g.termNodes {
		under = append(under, tn.line, tn.glow)
		over = append(over, tn.w)
	}
	for _, tn := range g.termNodes {
		over = append(over, tn.label) // above every dot
	}
	return under, over
}

// layoutTerms places each dot beside its component's node.
func (g *GraphView) layoutTerms() {
	counts := map[*gnode]int{}
	for _, tn := range g.termNodes {
		p := tn.parent
		i := counts[p]
		counts[p] = i + 1
		dx, dy := termOffset(p.r, i)
		c := g.toScreen(p.x+dx, p.y+dy)
		r := max(termRadius*g.scale, 3)
		tn.cx, tn.cy, tn.sr = c.X, c.Y, r
		tn.w.Resize(fyne.NewSize(2*r, 2*r))
		tn.w.Move(fyne.NewPos(c.X-r, c.Y-r))
		tn.w.Refresh()

		d := sqrt(dx*dx + dy*dy)
		ux, uy := dx/d, dy/d
		tn.line.Position1 = g.toScreen(p.x+ux*p.r, p.y+uy*p.r)
		tn.line.Position2 = g.toScreen(p.x+dx-ux*termRadius, p.y+dy-uy*termRadius)
		tn.line.Refresh()
		ls := tn.label.MinSize()
		tn.label.Resize(ls)
		tn.label.Move(fyne.NewPos(c.X+r+4, c.Y-ls.Height/2))
		if g.termAnim == nil { // no pulse to place the ring
			tn.glow.Hide()
		} else {
			tn.glow.Show()
		}
	}
}

// termTaskText says what the terminal is working on.
func (g *GraphView) termTaskText(t graphTerm) string {
	it, kind := g.u.findTask(t.compID, t.task)
	if it == nil {
		return fmt.Sprintf("Terminal #%d: no agent task", t.n)
	}
	return fmt.Sprintf("Terminal #%d · %s: %s", t.n, kind, clip(oneLine(it.Text), 200))
}

// goToTerm shows the terminal, unless it has ended meanwhile (going to it
// would start a new shell).
func (g *GraphView) goToTerm(t graphTerm) {
	if !tmuxHasSession(t.session) {
		g.u.unlinkTaskTerm(t.session)
		g.u.toast.show("That terminal has ended")
		g.pollTerms()
		return
	}
	g.u.goToTerminal(t.compID, t.session)
}

// termNodeWidget is a terminal's dot: click for its task, double-click to
// go to it.
type termNodeWidget struct {
	widget.BaseWidget
	g      *GraphView
	tn     *termNode
	circle *canvas.Circle
}

func newTermNodeWidget(g *GraphView, tn *termNode, c *canvas.Circle) *termNodeWidget {
	w := &termNodeWidget{g: g, tn: tn, circle: c}
	w.ExtendBaseWidget(w)
	return w
}

func (w *termNodeWidget) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(w.circle)
}

// Tapped says what the terminal is working on. Being DoubleTappable, it
// comes after the double-tap delay, and not for a double-click.
func (w *termNodeWidget) Tapped(*fyne.PointEvent) {
	w.g.u.toast.show(w.g.termTaskText(w.tn.t))
	w.g.TakeKeyboard()
}

func (w *termNodeWidget) DoubleTapped(*fyne.PointEvent) {
	w.g.Deselect()
	w.g.goToTerm(w.tn.t)
}

func (w *termNodeWidget) MouseIn(*desktop.MouseEvent) {
	w.circle.StrokeWidth = 3
	w.circle.Refresh()
	w.tn.label.Show()
	if w.g.OnHover == nil {
		return
	}
	t := w.tn.t
	status := "idle"
	if !isShellCommand(t.command) {
		status = "running " + t.command
		if l, _ := agentStateLabel(t.state); l != "" {
			status = l + " (" + t.command + ")"
		}
	}
	w.g.OnHover(fmt.Sprintf("Terminal #%d of %s  —  %s  ·  click: its task · double-click: go to it",
		t.n, w.tn.parent.comp.Name, status))
}

func (w *termNodeWidget) MouseMoved(ev *desktop.MouseEvent) { w.g.moveRightDrag(ev) }

func (w *termNodeWidget) MouseOut() {
	w.circle.StrokeWidth = 1.5
	w.circle.Refresh()
	w.tn.label.Hide()
	if w.g.OnHover != nil {
		w.g.OnHover("")
	}
}

func (w *termNodeWidget) Cursor() desktop.Cursor { return desktop.PointerCursor }
