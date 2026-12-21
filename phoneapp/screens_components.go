package main

import (
	"context"
	"fmt"
	"image/color"
	"reflect"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

// noProjectName titles the trailing group of components with no (known)
// project.
const noProjectName = "No project"

// compRow is one row of the Components list: a project header or a component.
type compRow struct {
	Header bool
	Title  string              // header: the project name
	Colour string              // project colour, "" when none
	Comp   remoteapi.Component // component rows
}

// filterComponents keeps the components whose name, path or project name
// contains query (plain, case-insensitive). An empty query keeps all.
func filterComponents(comps []remoteapi.Component, projects []remoteapi.Project, query string) []remoteapi.Component {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return comps
	}
	names := map[string]string{}
	for _, p := range projects {
		names[p.ID] = p.Name
	}
	var out []remoteapi.Component
	for _, c := range comps {
		if strings.Contains(strings.ToLower(c.Name), q) ||
			strings.Contains(strings.ToLower(c.Path), q) ||
			strings.Contains(strings.ToLower(names[c.ProjectID]), q) {
			out = append(out, c)
		}
	}
	return out
}

// buildRows groups comps by project in projects order, with unknown or
// missing projects in a trailing "No project" group. Empty groups are left out.
func buildRows(comps []remoteapi.Component, projects []remoteapi.Project) []compRow {
	known := map[string]bool{}
	for _, p := range projects {
		known[p.ID] = true
	}
	var rows []compRow
	for _, p := range projects {
		var group []compRow
		for _, c := range comps {
			if c.ProjectID == p.ID {
				group = append(group, compRow{Comp: c, Colour: p.Colour})
			}
		}
		if len(group) > 0 {
			rows = append(rows, compRow{Header: true, Title: p.Name, Colour: p.Colour})
			rows = append(rows, group...)
		}
	}
	var rest []compRow
	for _, c := range comps {
		if c.ProjectID == "" || !known[c.ProjectID] {
			rest = append(rest, compRow{Comp: c})
		}
	}
	if len(rest) > 0 {
		rows = append(rows, compRow{Header: true, Title: noProjectName})
		rows = append(rows, rest...)
	}
	return rows
}

var neutralColour = color.NRGBA{R: 0x88, G: 0x88, B: 0x88, A: 0xff}

// parseColour reads "#rrggbb" or "#rgb" (the # is optional), falling back to
// a neutral grey.
func parseColour(s string) color.Color {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return neutralColour
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return neutralColour
	}
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}

// statusDot is the colour of the busiest-task dot, ok false for no dot.
func statusDot(worst string) (color.Color, bool) {
	switch worst {
	case remoteapi.StatusActive:
		return color.NRGBA{R: 0x2e, G: 0xb8, B: 0x4d, A: 0xff}, true
	case remoteapi.StatusAttention:
		return color.NRGBA{R: 0xf5, G: 0x92, B: 0x1b, A: 0xff}, true
	case remoteapi.StatusIdle:
		return color.NRGBA{R: 0x2f, G: 0x7d, B: 0xe1, A: 0xff}, true
	case remoteapi.StatusRunning:
		return color.NRGBA{R: 0x80, G: 0x80, B: 0x80, A: 0xff}, true
	}
	return nil, false
}

// compTap is a row that can be tapped.
type compTap struct {
	widget.BaseWidget
	content fyne.CanvasObject
	onTap   func()
}

func newCompTap(content fyne.CanvasObject, onTap func()) *compTap {
	r := &compTap{content: content, onTap: onTap}
	r.ExtendBaseWidget(r)
	return r
}

func (r *compTap) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(r.content)
}

func (r *compTap) Tapped(*fyne.PointEvent) {
	if r.onTap != nil {
		r.onTap()
	}
}

// newCompRow builds the visual row for a component.
func newCompRow(row compRow, onTap func()) *compTap {
	strip := canvas.NewRectangle(parseColour(row.Colour))
	strip.SetMinSize(fyne.NewSize(5, 0))
	name := widget.NewLabel(row.Comp.Name)
	name.TextStyle = fyne.TextStyle{Bold: true}
	name.Truncation = fyne.TextTruncateEllipsis
	path := widget.NewLabel(row.Comp.Path)
	path.Truncation = fyne.TextTruncateEllipsis
	path.SizeName = theme.SizeNameCaptionText
	right := []fyne.CanvasObject{}
	if c, ok := statusDot(row.Comp.Worst); ok {
		dot := canvas.NewCircle(c)
		right = append(right, container.NewCenter(container.NewGridWrap(fyne.NewSize(12, 12), dot)))
	}
	right = append(right, widget.NewLabel(fmt.Sprintf("%d open", row.Comp.Open)))
	body := container.NewBorder(nil, nil, nil, container.NewHBox(right...),
		container.NewVBox(name, path))
	return newCompTap(container.NewBorder(nil, nil, strip, nil, body), onTap)
}

func newHeaderRow(row compRow) fyne.CanvasObject {
	l := widget.NewLabel(row.Title)
	l.TextStyle = fyne.TextStyle{Bold: true}
	strip := canvas.NewRectangle(parseColour(row.Colour))
	strip.SetMinSize(fyne.NewSize(5, 0))
	return container.NewBorder(nil, widget.NewSeparator(), strip, nil, l)
}

// lastComps is the Components view most recently shown, for tests.
var lastComps *compsView

// compsView is the Components screen's state.
type compsView struct {
	u      *App
	board  remoteapi.Board
	loaded bool
	query  string
	list   *fyne.Container // the rows, rebuilt when the board or query changes
	empty  *widget.Label
}

// rebuild redraws the rows from the current board and query.
func (v *compsView) rebuild() {
	comps := filterComponents(v.board.Components, v.board.Projects, v.query)
	rows := buildRows(comps, v.board.Projects)
	objs := make([]fyne.CanvasObject, 0, len(rows))
	for _, r := range rows {
		if r.Header {
			objs = append(objs, newHeaderRow(r))
			continue
		}
		c := r.Comp
		objs = append(objs, newCompRow(r, func() { v.u.showTasks(c) }))
	}
	v.list.Objects = objs
	v.list.Refresh()
	v.empty.SetText(map[bool]string{true: "No components match.", false: "No components."}[v.query != ""])
	v.empty.Hidden = len(rows) > 0 || !v.loaded
	v.empty.Refresh()
}

// showComponents shows the Components page as the root.
func (u *App) showComponents() {
	bar := u.newPollBar()
	v := &compsView{u: u, list: container.NewVBox(), empty: widget.NewLabel("")}
	v.empty.Hide()
	lastComps = v

	search := widget.NewEntry()
	search.SetPlaceHolder("Search components")
	search.OnChanged = func(s string) { v.query = s; v.rebuild() }

	tools := container.NewGridWithColumns(2,
		widget.NewButtonWithIcon("Status", theme.InfoIcon(), u.showBoardStatus),
		widget.NewButtonWithIcon("Settings", theme.SettingsIcon(), u.showBoardSettings),
	)
	top := container.NewVBox(tools, search, bar)
	body := container.NewBorder(top, nil, nil, nil,
		container.NewVScroll(container.NewVBox(v.list, v.empty)))

	refresh := func() {
		call(u, func(ctx context.Context) (remoteapi.Board, error) {
			return u.api.Board(ctx)
		}, func(b remoteapi.Board, err error) {
			u.pollResult(err)
			if err != nil || (v.loaded && reflect.DeepEqual(b, v.board)) {
				return
			}
			v.board, v.loaded = b, true
			v.rebuild()
		})
	}
	u.setRootPage(ScreenComponents, "Components", body, &page{Refresh: refresh})
	refresh()
}

// terminalLine is one line of the Status listing.
func terminalLine(t remoteapi.Terminal) string {
	name := t.ComponentName
	if name == "" {
		name = t.ComponentID
	}
	state := t.State
	if state == "" {
		state = remoteapi.StatusRunning
	}
	return fmt.Sprintf("%s: %s (%s)", name, t.Session, state)
}

// showBoardStatus lists the board's running terminals in a dialog.
func (u *App) showBoardStatus() {
	call(u, func(ctx context.Context) ([]remoteapi.Terminal, error) {
		return u.api.Status(ctx)
	}, func(ts []remoteapi.Terminal, err error) {
		if err != nil {
			dialog.ShowError(err, u.win)
			return
		}
		var obj fyne.CanvasObject
		if len(ts) == 0 {
			obj = widget.NewLabel("No agents are running.")
		} else {
			lines := make([]fyne.CanvasObject, len(ts))
			for i, t := range ts {
				l := widget.NewLabel(terminalLine(t))
				l.Wrapping = fyne.TextWrapWord
				lines[i] = l
			}
			obj = container.NewVScroll(container.NewVBox(lines...))
		}
		d := dialog.NewCustom("Status", "Close", obj, u.win)
		d.Resize(fyne.NewSize(300, 300))
		d.Show()
	})
}

// showBoardSettings offers to forget the pairing.
func (u *App) showBoardSettings() {
	forget := widget.NewButton("Forget this board / Pair again", func() {
		u.forgetCreds()
		u.api = nil
		u.showConnect("")
	})
	u.push("Settings", container.NewVBox(forget, layout.NewSpacer()), &page{})
}
