package main

import (
	"image/color"
	"sort"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// filterProjects returns the projects whose names fuzzy-match query, best
// first. Space-separated terms must all match; an empty query keeps the
// board's order. Matching is case-insensitive unless the query has capitals.
func filterProjects(projects []*Project, query string) []*Project {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return append([]*Project(nil), projects...)
	}
	caseSensitive := strings.ToLower(query) != query
	type scored struct {
		p     *Project
		score int
	}
	var res []scored
	for _, p := range projects {
		total, ok := 0, true
		for _, t := range terms {
			s, m := fuzzyScore(t, p.Name, caseSensitive)
			if !m {
				ok = false
				break
			}
			total += s
		}
		if ok {
			res = append(res, scored{p, total})
		}
	}
	sort.SliceStable(res, func(i, j int) bool { return res[i].score > res[j].score })
	out := make([]*Project, len(res))
	for i, r := range res {
		out[i] = r.p
	}
	return out
}

// projectSwitcher (Ctrl+K) is a modal list of projects with a fuzzy filter.
// Typing filters, Up/Down move the selection, Enter opens the selected
// project's page and Escape closes it.
func (u *ui) projectSwitcher() {
	var (
		d       dialog.Dialog
		matches = filterProjects(u.board.Projects, "")
		sel     = -1
	)

	list := widget.NewList(
		func() int { return len(matches) },
		func() fyne.CanvasObject {
			sw := canvas.NewRectangle(color.Transparent)
			sw.CornerRadius = 4
			sw.SetMinSize(fyne.NewSize(14, 14))
			lbl := widget.NewLabel("")
			lbl.Truncation = fyne.TextTruncateEllipsis
			return container.NewBorder(nil, nil, container.NewCenter(sw), nil, lbl)
		},
		func(id widget.ListItemID, o fyne.CanvasObject) {
			if id < 0 || id >= len(matches) {
				return
			}
			p := matches[id]
			row := o.(*fyne.Container)
			// Sub-projects show their parents, e.g. "Work › Website".
			row.Objects[0].(*widget.Label).SetText(strings.Join(u.board.ProjectPath(p), " › "))
			sw := row.Objects[1].(*fyne.Container).Objects[0].(*canvas.Rectangle)
			sw.FillColor = parseHex(p.Color)
			sw.Refresh()
		},
	)

	entry := &switcherEntry{}
	entry.ExtendBaseWidget(entry)
	entry.SetPlaceHolder("type to filter projects…")

	choose := func() {
		if sel < 0 || sel >= len(matches) {
			return
		}
		p := matches[sel]
		d.Hide()
		if u.board.Project(p.ID) != nil { // not deleted meanwhile
			u.showProjectPage(p) // project page (projectspage.go)
		}
	}
	selectRow := func(i int) {
		if len(matches) == 0 {
			sel = -1
			list.UnselectAll()
			return
		}
		sel = max(0, min(len(matches)-1, i))
		list.Select(sel)
		list.ScrollTo(sel)
	}
	list.OnSelected = func(id widget.ListItemID) {
		sel = id
		u.win.Canvas().Focus(entry)
	}
	entry.OnChanged = func(q string) {
		matches = filterProjects(u.board.Projects, q)
		list.UnselectAll()
		list.Refresh()
		list.ScrollToTop()
		selectRow(0)
	}
	entry.onMove = func(delta int) { selectRow(sel + delta) }
	entry.onEnter = choose
	entry.onEscape = func() { d.Hide() }

	hint := widget.NewLabel("")
	hint.Importance = widget.LowImportance
	if len(u.board.Projects) == 0 {
		hint.SetText("No projects yet.")
	} else {
		hint.SetText("↑/↓ to select · Enter to open · Esc to close")
	}

	sizer := canvas.NewRectangle(nil)
	sizer.SetMinSize(fyne.NewSize(480, 320))
	content := container.NewBorder(newLargeField(u.app, entry), hint, nil, nil,
		container.NewStack(sizer, list))

	d = dialog.NewCustom("Switch project", "Cancel", content, u.win)
	d.Show()
	selectRow(0)
	u.win.Canvas().Focus(entry)
}

// switcherEntry forwards navigation keys to the project switcher.
type switcherEntry struct {
	widget.Entry
	onMove   func(delta int)
	onEnter  func()
	onEscape func()
}

func (e *switcherEntry) TypedKey(k *fyne.KeyEvent) {
	switch k.Name {
	case fyne.KeyDown:
		e.onMove(1)
	case fyne.KeyUp:
		e.onMove(-1)
	case fyne.KeyPageDown:
		e.onMove(8)
	case fyne.KeyPageUp:
		e.onMove(-8)
	case fyne.KeyReturn, fyne.KeyEnter:
		e.onEnter()
	case fyne.KeyEscape:
		e.onEscape()
	default:
		e.Entry.TypedKey(k)
	}
}
