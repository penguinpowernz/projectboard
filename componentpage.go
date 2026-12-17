package main

import (
	"fmt"
	"os"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/fyne-io/terminal"
)

// The component terminal page takes over the whole window with an embedded
// terminal running tmux in the component's folder. It is opened with t on a
// component's actions (graph bar, actions modal or component page). Each component's terminal keeps running while you are
// back on the board, so returning to it picks up where you left off; when
// tmux exits (the session ends or is detached) the terminal is dropped and
// the board (or the component page it was opened from) shown.
type componentPage struct {
	pane   *fyne.Container
	title  *widget.Label
	path   *PathLabel
	body   *fyne.Container // holds the shown component's terminal
	compID string          // component shown, "" when the page is hidden
	back   string          // component whose info page to go back to, "" for the board

	terms map[string]*terminal.Terminal // running terminals by component ID
}

func (u *ui) buildComponentPage() *componentPage {
	cp := &componentPage{terms: map[string]*terminal.Terminal{}}
	back := newIconButton("Board", theme.NavigateBackIcon(), u.hideComponentPage)
	back.Importance = widget.LowImportance
	cp.title = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	cp.title.Truncation = fyne.TextTruncateEllipsis
	cp.path = NewPathLabel("")
	head := container.NewBorder(nil, nil, back, nil, container.NewGridWithColumns(2, cp.title, cp.path))
	cp.body = container.NewStack()
	cp.pane = container.NewBorder(head, nil, nil, nil, cp.body)
	cp.pane.Hide()
	return cp
}

// showComponentPage shows c's terminal full-window, starting tmux for it
// if it isn't already running.
func (u *ui) showComponentPage(c *Component) {
	cp := u.cpage
	t := cp.terms[c.ID]
	if t == nil {
		t = u.startTmux(c)
		cp.terms[c.ID] = t
	}
	cp.back = ""
	if u.info.visible() {
		cp.back = u.info.compID
		u.info.leave()
	}
	cp.compID = c.ID
	cp.title.SetText(c.Name)
	cp.path.SetPath(tildePath(c.Path))
	cp.body.Objects = []fyne.CanvasObject{t}
	cp.body.Refresh()
	u.root.Hide()
	cp.pane.Show()
	u.win.Canvas().Focus(t)
}

// hideComponentPage goes back to the board, or to the component page it
// was opened from, leaving the terminal running.
func (u *ui) hideComponentPage() {
	cp := u.cpage
	back := cp.back
	cp.compID, cp.back = "", ""
	cp.body.Objects = nil
	cp.body.Refresh()
	cp.pane.Hide()
	u.win.Canvas().Unfocus()
	if back != "" {
		for _, c := range u.board.Components {
			if c.ID == back {
				u.showInfoPage(c)
				return
			}
		}
	}
	u.root.Show()
}

// startTmux makes a terminal that attaches to (or creates) the component's
// tmux session in its folder. The terminal has to be on the canvas before
// the pty opens, which the caller does straight away; the terminal waits for
// its first layout before starting tmux.
//
// The session lives in the tmux server, not in the board, so closing the
// board or detaching (prefix d) leaves it running and the next open picks up
// where it left off, until the machine reboots.
func (u *ui) startTmux(c *Component) *terminal.Terminal {
	t := terminal.New()
	dir := ""
	if st, err := os.Stat(c.Path); err == nil && st.IsDir() {
		dir = c.Path
		t.SetStartDir(dir)
	}
	id := c.ID
	session := tmuxSession(c)
	args := []string{"new-session", "-A", "-s", session}
	if dir != "" {
		// -c only applies when the session is created. The path is its
		// own argv entry (no shell), taken as -c's value whatever it holds.
		args = append(args, "-c", dir)
	}
	go func() {
		err := t.RunLocalCommand("tmux", args...)
		fyne.Do(func() {
			cp := u.cpage
			if cp.terms[id] == t {
				delete(cp.terms, id)
			}
			if cp.compID == id {
				u.hideComponentPage()
			}
			if err != nil {
				showErr(fmt.Errorf("starting tmux: %w", err), u.win)
			}
		})
	}()
	return t
}

// tmuxSession names a component's tmux session after its unique,
// never-changing ID, so renaming or moving the component still reattaches
// the same session. Component IDs are hex, but anything other than
// [A-Za-z0-9_-] is dropped anyway, since tmux treats "." and ":" in a
// session name as target separators.
func tmuxSession(c *Component) string {
	var b strings.Builder
	for _, r := range c.ID {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		b.WriteString("component")
	}
	return "pb-" + b.String()
}

// doubleTapCard wraps a card so double-clicking it (anywhere but on its
// buttons) runs onDouble.
type doubleTapCard struct {
	widget.BaseWidget
	content  fyne.CanvasObject
	onDouble func()
	onPress  func() // optional: a single click, run on release (contextdrawer.go)
}

func newDoubleTapCard(content fyne.CanvasObject, onDouble func()) *doubleTapCard {
	d := &doubleTapCard{content: content, onDouble: onDouble}
	d.ExtendBaseWidget(d)
	return d
}

func (d *doubleTapCard) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(d.content)
}

func (d *doubleTapCard) DoubleTapped(*fyne.PointEvent) { d.onDouble() }
