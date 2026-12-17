package main

import (
	"image/color"
	"sort"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// fuzzyFilter returns the indexes of the texts that fuzzy-match query, best
// first. Space-separated terms must all match; an empty query keeps the
// original order. Matching is case-insensitive unless the query has capitals.
func fuzzyFilter(texts []string, query string) []int {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		out := make([]int, len(texts))
		for i := range texts {
			out[i] = i
		}
		return out
	}
	caseSensitive := strings.ToLower(query) != query
	type scored struct {
		i     int
		score int
	}
	var res []scored
	for i, text := range texts {
		total, ok := 0, true
		for _, t := range terms {
			s, m := fuzzyScore(t, text, caseSensitive)
			if !m {
				ok = false
				break
			}
			total += s
		}
		if ok {
			res = append(res, scored{i, total})
		}
	}
	sort.SliceStable(res, func(i, j int) bool { return res[i].score > res[j].score })
	out := make([]int, len(res))
	for i, r := range res {
		out[i] = r.i
	}
	return out
}

// filterProjects returns the projects whose names fuzzy-match query, best
// first (see fuzzyFilter).
func filterProjects(projects []*Project, query string) []*Project {
	names := make([]string, len(projects))
	for i, p := range projects {
		names[i] = p.Name
	}
	idx := fuzzyFilter(names, query)
	out := make([]*Project, len(idx))
	for i, j := range idx {
		out[i] = projects[j]
	}
	return out
}

// switcherItem is one row of a fuzzy switcher.
type switcherItem struct {
	label string      // what the row shows
	match string      // what the filter matches against
	color color.Color // swatch beside the label
}

// switcher describes a fuzzy-select modal.
type switcher struct {
	title       string
	placeholder string
	empty       string // hint when there are no items at all
	hint        string // keyboard hint otherwise
	items       []switcherItem
	choose      func(i int) // called with an index into items, after the modal closes
	onTab       func()      // optional; Tab closes the modal and calls it
	start       int         // row selected at first (with an empty filter)
	closed      func()      // optional; runs however the modal closes, before choose

	// create, if set, adds a last row offering to create an item named
	// after the filter text, whenever that text isn't already exactly (case
	// aside) an item's match text. Choosing the row closes the modal and
	// calls create with the trimmed text. createWhat names the kind of item
	// for the row and hint, e.g. "project".
	create     func(name string)
	createWhat string

	// keys are extra actions on the selected item, e.g. x to kill a
	// terminal. reload, if set, gives the items afresh after an action
	// that keeps the modal open.
	keys   []switcherKey
	reload func() []switcherItem
}

// switcherKey is an action on a switcher's selected item. Typing filters,
// so the plain key only acts while the filter is empty; Ctrl with the key
// acts always.
type switcherKey struct {
	r     rune         // plain key, while the filter is empty
	name  fyne.KeyName // with Ctrl (Cmd on macOS)
	close bool         // close the modal before fn; otherwise reload after it
	fn    func(i int)  // i indexes the items
}

// showSwitcher opens a modal list with a fuzzy filter. Typing filters,
// Up/Down move the selection, Enter chooses the selected item, Tab (if the
// switcher has an onTab) runs onTab, the switcher's keys act on the
// selected item and Escape closes it.
func (u *ui) showSwitcher(s switcher) {
	texts := make([]string, len(s.items))
	for i, it := range s.items {
		texts[i] = it.match
	}
	var (
		d       dialog.Dialog
		matches = fuzzyFilter(texts, "")
		sel     = -1
		newName string // non-empty: the last row offers to create this
	)
	rows := func() int {
		if newName != "" {
			return len(matches) + 1
		}
		return len(matches)
	}

	list := widget.NewList(
		func() int { return rows() },
		func() fyne.CanvasObject {
			sw := canvas.NewRectangle(color.Transparent)
			sw.CornerRadius = 4
			sw.SetMinSize(fyne.NewSize(14, 14))
			lbl := widget.NewLabel("")
			lbl.Truncation = fyne.TextTruncateEllipsis
			return container.NewBorder(nil, nil, container.NewCenter(sw), nil, lbl)
		},
		func(id widget.ListItemID, o fyne.CanvasObject) {
			if id < 0 || id >= rows() {
				return
			}
			var it switcherItem
			if id < len(matches) {
				it = s.items[matches[id]]
			} else {
				it = switcherItem{label: "＋ Create " + s.createWhat + " “" + newName + "”", color: color.Transparent}
			}
			row := o.(*fyne.Container)
			row.Objects[0].(*widget.Label).SetText(it.label)
			sw := row.Objects[1].(*fyne.Container).Objects[0].(*canvas.Rectangle)
			sw.FillColor = it.color
			sw.Refresh()
		},
	)

	entry := &switcherEntry{}
	entry.ExtendBaseWidget(entry)
	entry.SetPlaceHolder(s.placeholder)

	choose := func() {
		if sel >= len(matches) && sel < rows() {
			name := newName
			d.Hide()
			s.create(name)
			return
		}
		if sel < 0 || sel >= len(matches) {
			return
		}
		i := matches[sel]
		d.Hide()
		s.choose(i)
	}
	selectRow := func(i int) {
		if rows() == 0 {
			sel = -1
			list.UnselectAll()
			return
		}
		sel = max(0, min(rows()-1, i))
		list.Select(sel)
		list.ScrollTo(sel)
	}
	list.OnSelected = func(id widget.ListItemID) {
		sel = id
		u.win.Canvas().Focus(entry)
	}
	hint := widget.NewLabel(s.hint)
	hint.Importance = widget.LowImportance
	if len(s.items) == 0 {
		hint.SetText(s.empty)
	}

	entry.OnChanged = func(q string) {
		matches = fuzzyFilter(texts, q)
		newName = ""
		if name := strings.TrimSpace(q); s.create != nil && name != "" {
			newName = name
			for _, t := range texts {
				if strings.EqualFold(strings.TrimSpace(t), name) {
					newName = "" // already exists
					break
				}
			}
		}
		switch {
		case newName != "" && len(matches) == 0:
			hint.SetText("No " + s.createWhat + " called “" + newName + "” · Enter to create it · Esc to close")
		case newName != "":
			hint.SetText(s.hint + " · last row creates “" + newName + "”")
		case len(s.items) == 0:
			hint.SetText(s.empty)
		default:
			hint.SetText(s.hint)
		}
		list.UnselectAll()
		list.Refresh()
		list.ScrollToTop()
		selectRow(0)
	}
	entry.onMove = func(delta int) { selectRow(sel + delta) }
	act := func(k switcherKey) {
		if sel < 0 || sel >= len(matches) {
			return
		}
		i := matches[sel]
		if k.close {
			d.Hide()
			k.fn(i)
			return
		}
		k.fn(i)
		u.win.Canvas().Focus(entry) // fn may have moved focus (e.g. to a terminal)
		if s.reload == nil {
			return
		}
		s.items = s.reload()
		texts = make([]string, len(s.items))
		for j, it := range s.items {
			texts[j] = it.match
		}
		keep := sel
		entry.OnChanged(entry.Text) // re-filters and selects the first row
		selectRow(keep)
	}
	entry.onRune = func(r rune) bool {
		if entry.Text != "" {
			return false
		}
		for _, k := range s.keys {
			if k.r != 0 && k.r == r {
				act(k)
				return true
			}
		}
		return false
	}
	entry.onShortcut = func(name fyne.KeyName) bool {
		for _, k := range s.keys {
			if k.name != "" && k.name == name {
				act(k)
				return true
			}
		}
		return false
	}
	entry.onEnter = choose
	entry.onEscape = func() { d.Hide() }
	if s.onTab != nil {
		entry.onTab = func() {
			d.Hide()
			s.onTab()
		}
	}

	sizer := canvas.NewRectangle(nil)
	sizer.SetMinSize(fyne.NewSize(480, 320))
	content := container.NewBorder(newLargeField(u.app, entry), hint, nil, nil,
		container.NewStack(sizer, list))

	d = newCustomDialog(s.title, "Cancel", content, u.win)
	if s.closed != nil {
		d.SetOnClosed(s.closed)
	}
	modals.show(d)
	selectRow(s.start)
	u.win.Canvas().Focus(entry)
}

// projectSwitcher (Ctrl+K) fuzzy-selects a project: Enter opens the
// selected project's page, Tab goes to the projects page instead. Typing a
// name no project has offers to create it (the last row; the only row, and
// so Enter's choice, when nothing matches).
func (u *ui) projectSwitcher() {
	projects := append([]*Project(nil), u.board.Projects...)
	items := make([]switcherItem, len(projects))
	for i, p := range projects {
		items[i] = switcherItem{
			// Sub-projects show their parents, e.g. "Work › Website".
			label: strings.Join(u.board.ProjectPath(p), " › "),
			match: p.Name,
			color: parseHex(p.Color),
		}
	}
	u.showSwitcher(switcher{
		title:       "Switch project",
		placeholder: "type to filter projects…",
		empty:       "No projects yet. Type a name and Enter to create one, or Tab for the projects page.",
		hint:        "↑/↓ to select · Enter to open · Tab for all projects · Esc to close",
		items:       items,
		createWhat:  "project",
		create:      u.createProjectNamed,
		choose: func(i int) {
			if p := projects[i]; u.board.Project(p.ID) != nil { // not deleted meanwhile
				u.showProjectPage(p) // project page (projectspage.go)
			}
		},
		onTab: func() { u.setView(viewProjects) },
	})
}

// createProjectNamed makes a new top-level project called name, with the
// next palette colour, and opens its page; on the graph view it shows its
// new node instead (revealNewProject).
func (u *ui) createProjectNamed(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	p := &Project{
		ID:    newID(),
		Name:  name,
		Color: palette[len(u.board.Projects)%len(palette)],
	}
	u.board.Projects = append(u.board.Projects, p)
	u.save()
	u.refresh()
	if !u.revealNewProject(p) {
		u.showProjectPage(p)
	}
}

// revealNewProject, on the graph view, selects and centres a just-created
// project's node, widening the sidebar filter to all projects if the
// current one hides it. It reports false, doing nothing, on other views.
func (u *ui) revealNewProject(p *Project) bool {
	if u.view != viewGraph {
		return false
	}
	id := "p:" + p.ID
	if !u.graph.FocusNode(id) {
		u.showAllProjects()
		u.refreshGrid()
		u.graph.FocusNode(id)
	}
	return true
}

// componentSwitcher (Ctrl+P) fuzzy-selects a component and opens its
// actions modal (componentactions.go), or, on the graph view, selects its
// node and centres the graph on it. Rows show the component's project,
// and the filter matches the project path too, so "web api" can find the
// "api" component of the "Website" project.
func (u *ui) componentSwitcher() {
	comps := append([]*Component(nil), u.board.Components...)
	items := make([]switcherItem, len(comps))
	for i, c := range comps {
		name := c.Name
		if strings.TrimSpace(name) == "" {
			name = tildePath(c.Path)
		}
		it := switcherItem{label: name, match: name, color: color.Transparent}
		if p := u.board.Project(c.ProjectID); p != nil {
			path := strings.Join(u.board.ProjectPath(p), " › ")
			it.label = name + "  —  " + path
			it.match = name + " " + path
			it.color = parseHex(p.Color)
		}
		items[i] = it
	}
	title, hint := "Open component", "↑/↓ to select · Enter for actions · Esc to close"
	if u.view == viewGraph {
		title, hint = "Find component", "↑/↓ to select · Enter to show it in the graph · Esc to close"
	}
	u.showSwitcher(switcher{
		title:       title,
		placeholder: "type to filter components…",
		empty:       "No components yet.",
		hint:        hint,
		items:       items,
		choose: func(i int) {
			c := comps[i]
			for _, cur := range u.board.Components {
				if cur == c { // not deleted meanwhile
					if u.info.visible() {
						u.showInfoPage(c) // on a component page: go to c's
					} else if u.view == viewGraph {
						u.showInGraph(c)
					} else {
						u.componentActions(c)
					}
					return
				}
			}
		},
	})
}

// showInGraph selects c's node on the graph view and centres it. If the
// sidebar filter hides c, the filter switches to c's project (or to
// Unassigned) first so its node is drawn.
func (u *ui) showInGraph(c *Component) {
	id := "c:" + c.ID
	if u.graph.FocusNode(id) {
		return
	}
	if u.board.Project(c.ProjectID) != nil {
		u.filter = c.ProjectID
		u.selectProject(c.ProjectID)
	} else {
		u.filter = filterUnassigned
		u.sidebar.Select(1)
	}
	u.refreshGrid()
	u.graph.FocusNode(id)
}

// viewSwitcher (Ctrl+Shift+P) fuzzy-selects one of the app's views and
// switches to it. Settings is a dialog rather than a view, so choosing it
// opens the settings dialog.
func (u *ui) viewSwitcher() {
	views := []struct {
		name string
		open func()
	}{
		{"Projects", func() { u.setView(viewProjects) }},
		{"Cards", func() { u.setView(viewCards) }},
		{"Graph", func() { u.setView(viewGraph) }},
		{"Folders", func() { u.setView(viewFolders) }},
		{"Tasks", func() { u.setView(viewTasks) }},
		{"Agent tasks", func() { u.setView(viewAgentTasks) }},
		{"Research tasks", func() { u.setView(viewResearch) }},
		{"Reminders", func() { u.setView(viewReminders) }},
		{"Terminals", func() { u.setView(viewTerminals) }},
		{"Settings", u.settingsDialog},
	}
	items := make([]switcherItem, len(views))
	for i, v := range views {
		items[i] = switcherItem{label: v.name, match: v.name, color: color.Transparent}
	}
	u.showSwitcher(switcher{
		title:       "Go to view",
		placeholder: "type to filter views…",
		hint:        "↑/↓ to select · Enter to open · Esc to close",
		items:       items,
		choose:      func(i int) { views[i].open() },
	})
}

// switcherEntry forwards navigation keys to a switcher.
type switcherEntry struct {
	widget.Entry
	onMove   func(delta int)
	onEnter  func()
	onEscape func()
	onTab    func() // nil leaves Tab to move focus as usual

	onRune     func(r rune) bool         // optional; true if it used r
	onShortcut func(k fyne.KeyName) bool // optional; Ctrl+k, true if used
}

func (e *switcherEntry) TypedRune(r rune) {
	if e.onRune != nil && e.onRune(r) {
		return
	}
	e.Entry.TypedRune(r)
}

// TypedShortcut offers Ctrl+<key> to onShortcut first. Ctrl+X arrives as
// the cut shortcut, so it is offered as X.
func (e *switcherEntry) TypedShortcut(s fyne.Shortcut) {
	if e.onShortcut != nil {
		var name fyne.KeyName
		switch sh := s.(type) {
		case *fyne.ShortcutCut:
			if !sh.Secondary {
				name = fyne.KeyX
			}
		case *desktop.CustomShortcut:
			if sh.Modifier == fyne.KeyModifierShortcutDefault {
				name = sh.KeyName
			}
		}
		if name != "" && e.onShortcut(name) {
			return
		}
	}
	e.Entry.TypedShortcut(s)
}

// AcceptsTab makes Tab reach TypedKey rather than moving focus, when the
// switcher has a use for it.
func (e *switcherEntry) AcceptsTab() bool { return e.onTab != nil }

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
	case fyne.KeyTab:
		if e.onTab != nil {
			e.onTab()
			return
		}
		e.Entry.TypedKey(k)
	default:
		e.Entry.TypedKey(k)
	}
}
