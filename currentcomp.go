package main

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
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

// currentComponent is the last component selected, or nil if there is none
// (or it has since been removed).
func (u *ui) currentComponent() *Component {
	if u.curComp == "" {
		return nil
	}
	return u.componentByID(u.curComp)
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
// project's name in big letters (its own name if it has no project), with
// its path beneath.
func (u *ui) currentComponentHeader(c *Component) fyne.CanvasObject {
	name := c.Name
	if p := u.board.Project(c.ProjectID); p != nil && strings.TrimSpace(p.Name) != "" {
		name = p.Name
	}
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
	var show func(actions []keyAction, sub bool)
	show = func(actions []keyAction, sub bool) {
		armed, inSub = nil, sub
		var bar fyne.CanvasObject
		bar, keys = keyBar(actions, func() { d.Hide() },
			func(s []keyAction) { show(s, true) }, &armed, u.win.Canvas().Unfocus)
		body.Objects = []fyne.CanvasObject{bar}
		body.Refresh()
		if d != nil && d.shown {
			u.win.Canvas().Unfocus() // keys must reach the modal's handlers
		}
	}
	show(u.componentKeyActions(c), false)

	hint := widget.NewLabel("Press a button's letter to use it · Esc to close")
	hint.Importance = widget.LowImportance
	d = newGlassModal(u.win, container.NewVBox(u.currentComponentHeader(c), body, hint))
	ctxKey := "c:" + c.ID
	modals.showWithKeys(d, func(r rune) bool {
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

// glassPane is the glass modal's full-window overlay: transparent, with the
// content centred; tapping it (off the content) calls tapped.
type glassPane struct {
	widget.BaseWidget
	content *tapSink
	tapped  func()
}

func (p *glassPane) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewCenter(p.content))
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
