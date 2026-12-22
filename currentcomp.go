package main

import (
	"fmt"
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The current component is the last one selected anywhere: on the graph,
// as a card, in the sidebar or a list (the context drawer follows it), or
// by opening its page, terminals, documents or actions (u.curComp). Ctrl+G
// shows its actions from anywhere, even inside a terminal, as the graph's
// floating action bar would (componentKeyActions, keyBar), so e.g.
// Ctrl+G t t goes to its embedded terminals.

// currentComponentShortcut (Ctrl+G) shows the current component's actions.
var currentComponentShortcut = &desktop.CustomShortcut{KeyName: fyne.KeyG, Modifier: fyne.KeyModifierShortcutDefault}

// graphShortcut (Ctrl+Shift+G) goes to the graph page, from anywhere, even
// inside a terminal.
var graphShortcut = &desktop.CustomShortcut{KeyName: fyne.KeyG,
	Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift}

// currentComponent is the last component selected, or nil if there is none
// (or it has since been removed).
func (u *ui) currentComponent() *Component {
	if u.curComp == "" {
		return nil
	}
	return u.componentByID(u.curComp)
}

// setCurrentComp makes the component id current and moves it to the front
// of the most-recently-used list (u.compMRU).
func (u *ui) setCurrentComp(id string) {
	u.curComp = id
	u.compMRU = touchMRU(u.compMRU, id)
}

// touchMRU returns mru with id moved (or added) to the front.
func touchMRU(mru []string, id string) []string {
	if id == "" {
		return mru
	}
	out := make([]string, 0, len(mru)+1)
	out = append(out, id)
	for _, m := range mru {
		if m != id && len(out) < maxMRU {
			out = append(out, m)
		}
	}
	return out
}

// maxMRU bounds the most-recently-used list, so IDs of deleted components
// can't pile up.
const maxMRU = 200

// orderByMRU returns the indexes of ids ordered by mru (most recent first),
// ids not in mru after those in their original order, and skipping the one
// equal to skip.
func orderByMRU(ids []string, mru []string, skip string) []int {
	pos := make(map[string]int, len(ids))
	for i, id := range ids {
		if _, ok := pos[id]; !ok {
			pos[id] = i
		}
	}
	used := make(map[int]bool)
	var out []int
	for _, m := range mru {
		if i, ok := pos[m]; ok && m != skip && !used[i] {
			used[i] = true
			out = append(out, i)
		}
	}
	for i, id := range ids {
		if id != skip && !used[i] {
			out = append(out, i)
		}
	}
	return out
}

// currentComponentActions (Ctrl+G) shows the current component's actions
// in a glass modal, or closes it if it is already on top. It does nothing
// while there is no current component.
func (u *ui) currentComponentActions() {
	if top := modals.top(); top != nil {
		if _, ok := top.d.(*glassModal); ok {
			modals.closeTop()
			return
		}
	}
	c := u.currentComponent()
	if c == nil {
		return
	}
	u.showGlassActions(c)
}

// currentComponentHeader is the glass modal's header: the component's
// name in big letters, with its path beneath.
func (u *ui) currentComponentHeader(c *Component) fyne.CanvasObject {
	name := c.Name
	if strings.TrimSpace(name) == "" {
		name = "Component"
	}
	title := canvas.NewText(name, theme.Color(theme.ColorNameForeground))
	title.TextStyle = fyne.TextStyle{Bold: true}
	title.TextSize = theme.TextHeadingSize() * 2.4
	return container.NewVBox(title, NewPathLabel(tildePath(c.Path)))
}

// showGlassActions shows c's actions over whatever is on screen, with
// neither a dialog background nor a dimmed backdrop: just the header and
// the graph bar's floating buttons. Their keys work as on the graph bar,
// t opening the Terminal sub-menu; Escape goes back from a sub-menu, or
// closes. The context drawer's add hotkeys add to c's context. A click
// off the buttons closes it.
func (u *ui) showGlassActions(c *Component) {
	var d *glassModal
	var armed *armButton
	var keys map[rune]func()
	inSub := false
	body := container.NewStack()
	var termList fyne.CanvasObject // the terminals, if any
	var hint *widget.Label         // the line below them
	hintText := "Press a button's letter to use it · Esc to close"
	var show func(actions []keyAction, sub bool)
	show = func(actions []keyAction, sub bool) {
		armed, inSub = nil, sub
		// Digits belong to a sub-menu's own keys (e.g. 1-3 for the SoWs).
		if termList != nil {
			if sub {
				termList.Hide()
			} else {
				termList.Show()
			}
		}
		if hint != nil {
			if sub {
				hint.SetText("Press a button's key to use it · Esc to go back")
			} else {
				hint.SetText(hintText)
			}
		}
		var bar fyne.CanvasObject
		bar, keys = keyBar(actions, func() { d.Hide() },
			func(s []keyAction) { show(s, true) }, &armed, u.win.Canvas().Unfocus)
		body.Objects = []fyne.CanvasObject{bar}
		body.Refresh()
		if d != nil && d.shown {
			d.Refresh()              // the content's size changed
			u.win.Canvas().Unfocus() // keys must reach the modal's handlers
		}
	}
	show(u.componentKeyActions(c), false)

	terms := u.RunningTerminals()
	if len(terms) > maxGlassTerminals {
		terms = terms[:maxGlassTerminals]
	}
	if len(terms) > 0 {
		hintText = "Press a button's letter to use it · 1-" + string(rune('0'+len(terms))) + " for a terminal · Esc to close"
	}
	hint = widget.NewLabel(hintText)
	hint.Importance = widget.LowImportance
	items := []fyne.CanvasObject{u.currentComponentHeader(c), body}
	if len(terms) > 0 {
		termList = glassTerminalList(terms)
		items = append(items, termList)
	}
	items = append(items, hint)
	pad := theme.Padding() * 5
	bg := canvas.NewRectangle(glassBackground)
	bg.CornerRadius = theme.InputRadiusSize()
	d = newGlassModal(u.win, container.NewStack(bg, container.New(layout.NewCustomPaddedLayout(pad, pad, pad*1.5, pad*1.5), container.NewVBox(items...))))
	ctxKey := "c:" + c.ID
	modals.showWithKeys(d, func(r rune) bool {
		// Digits pick a terminal, ahead of the buttons' keys (but not a
		// sub-menu's: they are its own).
		if i := int(r - '1'); !inSub && r >= '1' && r <= '9' && i < len(terms) {
			d.Hide()
			u.goToTerminal(terms[i].Comp.ID, terms[i].Session)
			return true
		}
		if armed != nil && !armed.isKey(keys, r) {
			armed.disarm() // another key: not confirmed
			armed = nil
		}
		if f := lookupKey(keys, r); f != nil {
			f()
			return true
		}
		if isCtxHotkey(r) {
			d.Hide()
			return u.ctxHotkey(ctxKey, r)
		}
		return false
	}, func(k *fyne.KeyEvent) bool {
		if armed != nil {
			switch confirm, cancel := armKey(k.Name); {
			case confirm:
				armed.press()
				return true
			case cancel: // Escape only disarms
				armed.disarm()
				armed = nil
				return true
			}
		}
		if k.Name == fyne.KeyEscape && inSub {
			show(u.componentKeyActions(c), false)
			return true
		}
		return false
	})
	if top := modals.top(); top != nil {
		top.ctxKey = ctxKey // for Ctrl+R (research.go)
	}
}

// maxGlassTerminals is how many terminals the glass modal lists (keys 1-9).
const maxGlassTerminals = 9

// glassBackground is the translucent black behind the glass modal's content.
var glassBackground = color.NRGBA{A: 190}

// glassTerminalList lists terminals as "1  name - status", one per row.
func glassTerminalList(terms []runningTerminal) fyne.CanvasObject {
	rows := []fyne.CanvasObject{}
	for i, r := range terms {
		rows = append(rows, glassTerminalRow(i+1, r))
	}
	return container.NewVBox(rows...)
}

func glassTerminalRow(n int, r runningTerminal) fyne.CanvasObject {
	it := terminalItem(r, "")
	name := r.Comp.Name
	if strings.TrimSpace(name) == "" {
		name = tildePath(r.Comp.Path)
	}
	status := strings.Split(it.label, "  ·  ")
	st := "idle"
	if len(status) > 1 {
		st = status[1]
	}
	t := canvas.NewText(fmt.Sprintf("%d  %s — %s", n, name, st), it.color)
	t.TextSize = theme.TextSize()
	return t
}

// glassModal is a dialog.Dialog with no background and no backdrop: its
// content floats, centred, over the window, which shows through around it.
// It covers the whole window so clicks don't reach what is behind; a click
// off the content closes it.
type glassModal struct {
	win      fyne.Window
	pane     *glassPane
	onClosed []func()
	shown    bool
}

func newGlassModal(win fyne.Window, content fyne.CanvasObject) *glassModal {
	d := &glassModal{win: win}
	d.pane = &glassPane{content: &tapSink{content: content}, tapped: d.Hide}
	d.pane.ExtendBaseWidget(d.pane)
	d.pane.content.ExtendBaseWidget(d.pane.content)
	return d
}

func (d *glassModal) Show() {
	if d.shown {
		return
	}
	d.shown = true
	cv := d.win.Canvas()
	d.pane.Move(fyne.NewPos(0, 0))
	d.pane.Resize(cv.Size())
	cv.Overlays().Add(d.pane)
}

// Hide removes the modal and runs its closed callbacks, once per Show.
func (d *glassModal) Hide() {
	if !d.shown {
		return
	}
	d.shown = false
	d.win.Canvas().Overlays().Remove(d.pane)
	for _, f := range d.onClosed {
		f()
	}
}

func (d *glassModal) Dismiss()                  { d.Hide() }
func (d *glassModal) SetDismissText(string)     {}
func (d *glassModal) SetOnClosed(closed func()) { d.onClosed = append(d.onClosed, closed) }
func (d *glassModal) Refresh()                  { d.pane.Refresh() }
func (d *glassModal) Resize(size fyne.Size)     { d.pane.Resize(size) }
func (d *glassModal) MinSize() fyne.Size        { return d.pane.MinSize() }

// topAnchorLayout centres its single child horizontally and places it
// about 12% down the window, clamped so it stays fully on screen.
type topAnchorLayout struct{}

func (topAnchorLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		ms := o.MinSize()
		w := fyne.Min(ms.Width, size.Width)
		h := fyne.Min(ms.Height, size.Height)
		o.Resize(fyne.NewSize(w, h))
		o.Move(fyne.NewPos((size.Width-w)/2, topAnchorY(size.Height, h)))
	}
}

func topAnchorY(winH, h float32) float32 {
	y := winH * 0.12
	if y+h > winH {
		y = winH - h
	}
	if y < 0 {
		y = 0
	}
	return y
}

func (topAnchorLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	for _, o := range objs {
		s = s.Max(o.MinSize())
	}
	return s
}

// glassPane is the glass modal's full-window overlay: a translucent scrim
// over the whole app, with the content centred; tapping it (off the content) calls tapped.
type glassPane struct {
	widget.BaseWidget
	content *tapSink
	tapped  func()
}

func (p *glassPane) CreateRenderer() fyne.WidgetRenderer {
	scrim := canvas.NewRectangle(color.NRGBA{A: 140})
	return widget.NewSimpleRenderer(container.NewStack(scrim, container.New(&topAnchorLayout{}, p.content)))
}

func (p *glassPane) Tapped(*fyne.PointEvent) { p.tapped() }

// tapSink holds the glass modal's content, taking the taps that miss its
// buttons so they don't close the modal.
type tapSink struct {
	widget.BaseWidget
	content fyne.CanvasObject
}

func (s *tapSink) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(s.content)
}

func (s *tapSink) Tapped(*fyne.PointEvent) {}
