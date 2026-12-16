package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/fyne-io/terminal"
)

// The component page takes over the whole window with an embedded terminal
// running zellij in the component's folder. It is opened by double-clicking
// a component card. Each component's terminal keeps running while you are
// back on the board, so returning to it picks up where you left off; when
// zellij exits (quit or detach) the terminal is dropped and the board shown.
type componentPage struct {
	pane   *fyne.Container
	title  *widget.Label
	path   *PathLabel
	body   *fyne.Container // holds the shown component's terminal
	compID string          // component shown, "" when the page is hidden

	terms map[string]*terminal.Terminal // running terminals by component ID
}

func (u *ui) buildComponentPage() *componentPage {
	cp := &componentPage{terms: map[string]*terminal.Terminal{}}
	back := widget.NewButtonWithIcon("Board", theme.NavigateBackIcon(), u.hideComponentPage)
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

// showComponentPage shows c's terminal full-window, starting zellij for it
// if it isn't already running.
func (u *ui) showComponentPage(c *Component) {
	cp := u.cpage
	t := cp.terms[c.ID]
	if t == nil {
		t = u.startZellij(c)
		cp.terms[c.ID] = t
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

// hideComponentPage goes back to the board, leaving the terminal running.
func (u *ui) hideComponentPage() {
	cp := u.cpage
	cp.compID = ""
	cp.body.Objects = nil
	cp.body.Refresh()
	cp.pane.Hide()
	u.root.Show()
	u.win.Canvas().Unfocus()
}

// startZellij makes a terminal that attaches to (or creates) the
// component's zellij session in its folder. The terminal has to be on the
// canvas before the pty opens, which the caller does straight away; the
// terminal waits for its first layout before starting zellij.
func (u *ui) startZellij(c *Component) *terminal.Terminal {
	t := terminal.New()
	if st, err := os.Stat(c.Path); err == nil && st.IsDir() {
		t.SetStartDir(c.Path)
	}
	id := c.ID
	session := zellijSession(c)
	go func() {
		err := t.RunLocalCommand("zellij", "attach", "--create", session)
		fyne.Do(func() {
			cp := u.cpage
			if cp.terms[id] == t {
				delete(cp.terms, id)
			}
			if cp.compID == id {
				u.hideComponentPage()
			}
			if err != nil {
				showErr(fmt.Errorf("starting zellij: %w", err), u.win)
			}
		})
	}()
	return t
}

// zellijSession names a component's zellij session after the component
// (or its folder), so an existing session of that name is reattached,
// keeping to characters that are safe in a session name
// and short enough for zellij's socket path.
func zellijSession(c *Component) string {
	name := c.Name
	if strings.TrimSpace(name) == "" {
		name = filepath.Base(c.Path)
	}
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteRune('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 32 {
		s = strings.TrimRight(s[:32], "-")
	}
	if s == "" {
		s = "component"
	}
	return s
}

// doubleTapCard wraps a card so double-clicking it (anywhere but on its
// buttons) runs onDouble.
type doubleTapCard struct {
	widget.BaseWidget
	content  fyne.CanvasObject
	onDouble func()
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
