package main

import (
	"image/color"
	"sort"
	"strings"
	"unicode/utf8"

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

	icon    fyne.Resource // optional icon before the label
	iconTap func()        // optional; makes the icon a button that closes the modal and calls it
	dim     bool          // shows the label dimmed, e.g. for a done task
	full    string        // optional; shown in place of label, untruncated and word-wrapped, while the row is selected
	current bool          // highlights the row in blue, e.g. the shown terminal's task
	marked  bool          // highlights the row in a stronger blue, e.g. a task marked to run with others
}

// currentRowColor is the background of a switcher row marked current.
var currentRowColor = color.NRGBA{R: 0x26, G: 0x8b, B: 0xd2, A: 0x50}

// markedRowColor is the background of a switcher row marked by the user.
var markedRowColor = color.NRGBA{R: 0x26, G: 0x8b, B: 0xd2, A: 0xc0}

// armedRowColor is the background of a switcher row asking "Really?" (an
// action with confirm set, e.g. delete, armed on it).
var armedRowColor = color.NRGBA{R: 0xdc, G: 0x32, B: 0x2f, A: 0xc0}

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
	// halfWidth sizes the modal to half the window's width (never under
	// 480) instead of to fit its hint, which the hint then truncates to.
	halfWidth bool

	// create, if set, adds a last row offering to create an item named
	// after the filter text, whenever that text isn't already exactly (case
	// aside) an item's match text. Choosing the row closes the modal and
	// calls create with the trimmed text. createWhat names the kind of item
	// for the row and hint, e.g. "project".
	create     func(name string)
	createWhat string
	// createKeepsOpen keeps the modal open after create, with the filter
	// cleared, the items reloaded and the new item (by its match text)
	// selected.
	createKeepsOpen bool
	// createOnlyOver, if positive, stops filtering once the trimmed filter
	// text is longer than this many characters: only the create row is
	// shown then (or an item whose match text is exactly that text).
	createOnlyOver int

	// keys are extra actions on the selected item, e.g. x to kill a
	// terminal. reload, if set, gives the items afresh after an action
	// that keeps the modal open.
	keys   []switcherKey
	reload func() []switcherItem

	// buttons puts the keys behind Enter, so typing never clashes with
	// them: every typed character filters, and Enter on an item's row
	// activates a bar of buttons (styled like the graph's action bar) for
	// the keys, with the Enter action (chooseLabel, chooseIcon) first.
	// While it is active the plain keys press the buttons, Enter chooses
	// (so Enter Enter chooses the selected item) and Escape puts it away
	// so typing can go on. Ctrl+key acts in both modes.
	buttons     bool
	chooseLabel string
	chooseIcon  fyne.Resource
}

// switcherKey is an action on a switcher's selected item. Typing filters,
// so the plain key only acts while the filter is empty (with
// switcher.buttons, only while the buttons are active); Ctrl with the key
// acts always.
type switcherKey struct {
	r     rune         // plain key, while the filter is empty
	name  fyne.KeyName // with Ctrl (Cmd on macOS)
	close bool         // close the modal before fn; otherwise reload after it
	fn    func(i int)  // i indexes the items
	// dialog: fn opens a dialog of its own, so the switcher neither takes
	// the focus back nor reloads after it; fn's dialog calls the refresh
	// func showSwitcher returns once it changes something.
	dialog bool
	// confirm, if set (a verb, e.g. "delete"), asks "Really?" in place
	// first: the selected row and the hint say so, and only the same key
	// again or Enter runs fn. Escape, Backspace, any other key or moving
	// the selection cancels.
	confirm string
	// relock: with buttons, lock them again (back to typing) after the key runs.
	relock bool
	// label and icon are the key's button, for a switcher with buttons.
	label string
	icon  fyne.Resource
}

// switcherWidth is the width a switcher's modal is given: wide enough for
// its hint, or with half set, half the window's width, but at least 480.
func switcherWidth(half bool, hintW, winW float32) float32 {
	if half {
		return max(480, winW/2)
	}
	return max(480, hintW)
}

// showSwitcher opens a modal list with a fuzzy filter. Typing filters,
// Up/Down move the selection, Enter chooses the selected item, Tab (if the
// switcher has an onTab) runs onTab, the switcher's keys act on the
// selected item and Escape closes it. The returned refresh reloads the
// items (s.reload) and takes the focus back, for a key's own dialog to call
// once it has changed something; it does nothing once the modal is closed.
func (u *ui) showSwitcher(s switcher) (refresh func()) {
	texts := make([]string, len(s.items))
	for i, it := range s.items {
		texts[i] = it.match
	}
	var (
		d         dialog.Dialog
		matches   = fuzzyFilter(texts, "")
		sel       = -1
		newName   string // non-empty: the last row offers to create this
		armed     = -1   // index into s.keys of the action waiting for "Really?"
		closed    bool
		selectRow func(i int)
		active    bool // s.buttons: the button bar has the keys (see switcher.buttons)
		lastQ     string
	)
	rows := func() int {
		if newName != "" {
			return len(matches) + 1
		}
		return len(matches)
	}

	var list *widget.List
	newRow := func() fyne.CanvasObject {
		sw := canvas.NewRectangle(color.Transparent)
		sw.CornerRadius = 4
		sw.SetMinSize(fyne.NewSize(14, 14))
		lbl := widget.NewLabel("")
		lbl.Truncation = fyne.TextTruncateEllipsis
		icon := widget.NewIcon(nil)
		icon.Hide()
		btn := widget.NewButtonWithIcon("", nil, nil)
		btn.Importance = widget.LowImportance
		btn.Hide()
		left := container.NewHBox(container.NewCenter(sw), icon, btn)
		bg := canvas.NewRectangle(color.Transparent)
		bg.CornerRadius = 4
		return container.NewStack(bg, container.NewBorder(nil, nil, left, nil, lbl))
	}
	list = widget.NewList(
		func() int { return rows() },
		newRow,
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
			wrap := id == sel && it.full != ""
			if wrap {
				it.label = it.full
			}
			if armed >= 0 && id == sel {
				it.label = armText + " " + s.keys[armed].confirm + " “" + it.label + "”"
			}
			stack := o.(*fyne.Container)
			bg := stack.Objects[0].(*canvas.Rectangle)
			bg.FillColor = color.Transparent
			if it.current {
				bg.FillColor = currentRowColor
			}
			if it.marked {
				bg.FillColor = markedRowColor
			}
			if armed >= 0 && id == sel {
				bg.FillColor = armedRowColor
			}
			bg.Refresh()
			row := stack.Objects[1].(*fyne.Container)
			lbl := row.Objects[0].(*widget.Label)
			lbl.Importance = widget.MediumImportance
			if it.dim {
				lbl.Importance = widget.LowImportance
			}
			lbl.Truncation, lbl.Wrapping = fyne.TextTruncateEllipsis, fyne.TextWrapOff
			if wrap {
				lbl.Truncation, lbl.Wrapping = fyne.TextTruncateOff, fyne.TextWrapWord
			}
			lbl.SetText(it.label)
			lbl.Refresh()
			left := row.Objects[1].(*fyne.Container)
			sw := left.Objects[0].(*fyne.Container).Objects[0].(*canvas.Rectangle)
			sw.FillColor = it.color
			sw.Refresh()
			icon, btn := left.Objects[1].(*widget.Icon), left.Objects[2].(*widget.Button)
			icon.Hide()
			btn.Hide()
			switch {
			case it.icon != nil && it.iconTap != nil:
				tap := it.iconTap
				btn.SetIcon(it.icon)
				btn.OnTapped = func() {
					d.Hide()
					tap()
				}
				btn.Show()
			case it.icon != nil:
				icon.SetResource(it.icon)
				icon.Show()
			}
		},
	)

	entry := &switcherEntry{}
	entry.ExtendBaseWidget(entry)
	entry.SetPlaceHolder(s.placeholder)

	// The hint grows with the filter text ("last row creates “…”"), so it
	// truncates; the modal is made wide enough for the plain hints, so it
	// keeps the width it opened with as the text is typed.
	hint := widget.NewLabel(s.empty)
	hintW := hint.MinSize().Width
	hint.SetText(s.hint)
	hintW = max(hintW, hint.MinSize().Width)
	hint.Truncation = fyne.TextTruncateEllipsis
	hint.Importance = widget.LowImportance
	if len(s.items) == 0 {
		hint.SetText(s.empty)
	}
	setHint := func() {
		hint.Importance = widget.LowImportance
		switch {
		case active:
			hint.SetText(switcherButtonsHint(s))
		case newName != "" && len(matches) == 0:
			hint.SetText("No " + s.createWhat + " called “" + newName + "” · Enter to create it · Esc to close")
		case newName != "":
			hint.SetText(s.hint + " · last row creates “" + newName + "”")
		case len(s.items) == 0:
			hint.SetText(s.empty)
		default:
			hint.SetText(s.hint)
		}
	}
	// The selected row, if its item has full text, is made tall enough
	// for that text wrapped; tall is the row given a height, reset to the
	// template's once another row is selected.
	baseH := newRow().MinSize().Height
	tall := -1
	fit := func() {
		if tall >= 0 && tall != sel {
			list.SetItemHeight(tall, baseH)
			tall = -1
		}
		if sel < 0 || sel >= len(matches) || s.items[matches[sel]].full == "" {
			return
		}
		w := list.Size().Width
		if w <= 0 { // not laid out yet: the modal's opening width
			w = max(480, hintW)
		}
		row := newRow()
		list.UpdateItem(sel, row)
		row.Resize(fyne.NewSize(w, baseH))
		list.SetItemHeight(sel, max(baseH, row.MinSize().Height))
		tall = sel
	}
	disarm := func() {
		if armed < 0 {
			return
		}
		armed = -1
		setHint()
		list.Refresh()
		fit()
	}
	// The button bar (s.buttons): always shown, so the modal keeps its
	// size, but disabled until Enter activates it. Its presses act as the
	// keys do; they are wired up below, once act and choose exist.
	var (
		bar       fyne.CanvasObject
		barEnable func(bool)
		barPress  = make([]func(), len(s.keys)+1) // [0] is Enter's
	)
	setActive := func(on bool) {
		if bar == nil || on == active {
			return
		}
		active = on
		disarm()
		barEnable(on)
		setHint()
	}
	if s.buttons {
		bar, barEnable = switcherButtonBar(s, func(j int) {
			if f := barPress[j]; f != nil {
				f()
			}
		})
		barEnable(false)
	}
	reloadItems := func() {
		if s.reload == nil {
			return
		}
		s.items = s.reload()
		texts = make([]string, len(s.items))
		for j, it := range s.items {
			texts[j] = it.match
		}
	}

	choose := func() {
		if sel >= len(matches) && sel < rows() {
			name := newName
			if !s.createKeepsOpen {
				d.Hide()
				s.create(name)
				return
			}
			s.create(name)
			reloadItems()
			entry.SetText("") // re-filters and selects the first row
			for row, i := range matches {
				if strings.EqualFold(oneLine(texts[i]), oneLine(name)) {
					selectRow(row)
					break
				}
			}
			u.win.Canvas().Focus(entry)
			return
		}
		if sel < 0 || sel >= len(matches) {
			return
		}
		i := matches[sel]
		d.Hide()
		s.choose(i)
	}
	selectRow = func(i int) {
		if rows() == 0 {
			sel = -1
			list.UnselectAll()
			return
		}
		if i = max(0, min(rows()-1, i)); i != sel {
			disarm()
		}
		sel = i
		if sel >= len(matches) {
			setActive(false) // the create row has no buttons
		}
		fit()
		list.Select(sel)
		list.ScrollTo(sel)
	}
	list.OnSelected = func(id widget.ListItemID) {
		if id != sel {
			disarm()
		}
		sel = id
		fit()
		list.RefreshItem(id)
		u.win.Canvas().Focus(entry)
	}
	entry.OnChanged = func(q string) {
		if q != lastQ {
			lastQ = q
			setActive(false) // editing the filter: back to typing
		}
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
		if name := strings.TrimSpace(q); s.createOnlyOver > 0 && utf8.RuneCountInString(name) > s.createOnlyOver {
			matches = nil // too long to be a search: just the create row
			for i, t := range texts {
				if strings.EqualFold(strings.TrimSpace(t), name) {
					matches = append(matches, i)
				}
			}
		}
		armed = -1
		setHint()
		list.UnselectAll()
		list.Refresh()
		list.ScrollToTop()
		selectRow(0)
	}
	entry.onMove = func(delta int) { selectRow(sel + delta) }
	refresh = func() {
		if closed {
			return
		}
		reloadItems()
		keep := sel
		entry.OnChanged(entry.Text) // re-filters and selects the first row
		selectRow(keep)
		u.win.Canvas().Focus(entry)
	}
	run := func(k switcherKey) {
		armed = -1
		if sel < 0 || sel >= len(matches) {
			setHint()
			return
		}
		i := matches[sel]
		switch {
		case k.close:
			d.Hide()
			k.fn(i)
		case k.dialog:
			setHint()
			list.Refresh()
			k.fn(i)
		default:
			k.fn(i)
			u.win.Canvas().Focus(entry) // fn may have moved focus (e.g. to a terminal)
			if s.reload != nil {
				refresh()
			} else {
				setHint()
				list.Refresh()
			}
		}
		if k.relock {
			setActive(false)
		}
	}
	act := func(j int) {
		k := s.keys[j]
		if k.confirm == "" || armed == j {
			run(k)
			return
		}
		if sel < 0 || sel >= len(matches) {
			return
		}
		armed = j
		again := "Ctrl+" + string(k.name)
		if (active || (entry.Text == "" && !s.buttons)) && k.r != 0 {
			again = switcherKeyLabel(k.r)
		}
		hint.Importance = widget.DangerImportance
		hint.SetText(armText + " " + again + " or Enter to " + k.confirm + " it · Esc to cancel")
		list.Refresh()
		fit()
	}
	if bar != nil {
		barPress[0] = func() {
			u.win.Canvas().Focus(entry)
			choose()
		}
		for j := range s.keys {
			barPress[j+1] = func() {
				u.win.Canvas().Focus(entry) // a clicked button took it
				if armed >= 0 && armed != j {
					disarm()
				}
				act(j)
			}
		}
	}
	entry.onRune = func(r rune) bool {
		if armed >= 0 && s.keys[armed].r == r {
			act(armed)
			return true
		}
		disarm() // another key: not confirmed
		if s.buttons && !active {
			return false // typing filters; the keys wait for Enter
		}
		if !active && entry.Text != "" {
			return false
		}
		for j, k := range s.keys {
			if k.r != 0 && k.r == r {
				act(j)
				return true
			}
		}
		return active // no typing while the buttons have the keys
	}
	entry.onShortcut = func(name fyne.KeyName) bool {
		if armed >= 0 && s.keys[armed].name == name {
			act(armed)
			return true
		}
		disarm()
		for j, k := range s.keys {
			if k.name != "" && k.name == name {
				act(j)
				return true
			}
		}
		return false
	}
	entry.onKey = func(k *fyne.KeyEvent) bool {
		if armed < 0 {
			if active && k.Name == fyne.KeyEscape {
				setActive(false) // back to typing; a second Escape closes
				return true
			}
			return false
		}
		confirm, cancel := armKey(k.Name)
		switch {
		case confirm:
			act(armed)
		case cancel: // Escape only disarms; it doesn't close the switcher
			disarm()
		default:
			return false // moving the selection disarms (selectRow)
		}
		return true
	}
	entry.onEnter = choose
	if s.buttons {
		entry.onEnter = func() {
			if active || sel < 0 || sel >= len(matches) {
				choose() // the create row creates at once
				return
			}
			setActive(true)
		}
	}
	entry.onEscape = func() { d.Hide() }
	if s.onTab != nil {
		entry.onTab = func() {
			d.Hide()
			s.onTab()
		}
	}

	sizer := canvas.NewRectangle(nil)
	sizer.SetMinSize(fyne.NewSize(switcherWidth(s.halfWidth, hintW, u.win.Canvas().Size().Width), 320))
	bottom := fyne.CanvasObject(hint)
	if bar != nil {
		bottom = container.NewVBox(bar, hint)
	}
	content := container.NewBorder(newLargeField(u.app, entry), bottom, nil, nil,
		container.NewStack(sizer, list))

	d = newCustomDialog(s.title, "Cancel", content, u.win)
	d.SetOnClosed(func() {
		closed = true
		if s.closed != nil {
			s.closed()
		}
	})
	modals.show(d)
	selectRow(s.start)
	u.win.Canvas().Focus(entry)
	return refresh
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
// glass actions modal (currentcomp.go, as Ctrl+G does), or, on the graph view, selects its
// node and centres the graph on it. Rows show the component's project,
// and the filter matches the project path too, so "web api" can find the
// "api" component of the "Website" project.
func (u *ui) componentSwitcher() {
	all := u.board.Components
	ids := make([]string, len(all))
	for i, c := range all {
		ids[i] = c.ID
	}
	var comps []*Component // most recently used first, without the current one
	for _, i := range orderByMRU(ids, u.compMRU, u.curComp) {
		comps = append(comps, all[i])
	}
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
					if u.docs.visible() {
						u.showDocsPage(c) // on a documents page: go to c's
					} else if u.info.visible() {
						u.showInfoPage(c) // on a component page: go to c's
					} else if u.view == viewGraph {
						u.showInGraph(c)
					} else {
						u.setCurrentComp(c.ID)
						u.showGlassActions(c)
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
// switches to it. Settings is a page like the others.
func (u *ui) viewSwitcher() {
	views := []struct {
		name string
		open func()
	}{
		{"View: Projects", func() { u.setView(viewProjects) }},
		{"View: Cards", func() { u.setView(viewCards) }},
		{"View: Graph", func() { u.setView(viewGraph) }},
		{"View: Service Coupling", func() { u.setView(viewCoupling) }},
		{"View: Folders", func() { u.setView(viewFolders) }},
		{"View: Tasks", func() { u.setView(viewTasks) }},
		{"View: Agent tasks", func() { u.setView(viewAgentTasks) }},
		{"View: Research tasks", func() { u.setView(viewResearch) }},
		{"View: Reminders", func() { u.setView(viewReminders) }},
		{"View: Statements of work", func() { u.setView(viewSoWs) }},
		{"View: Terminals", func() { u.setView(viewTerminals) }},
		{"View: Debian packages", func() { u.setView(viewDebPkgs) }},
		{"View: Prompts log", func() { u.setView(viewPrompts) }},
		{"View: Settings", func() { u.setView(viewSettings) }},
	}
	state := "off"
	if u.board.Settings.PromptGuard {
		state = "on"
	}
	views = append(views, struct {
		name string
		open func()
	}{"Toggle prompt guard (currently " + state + ")", func() {
		set := &u.board.Settings
		set.PromptGuard = !set.PromptGuard
		u.save()
		if set.PromptGuard {
			u.toast.show("Prompt guard on")
		} else {
			u.toast.show("Prompt guard off")
		}
	}})
	curTheme := themeName(u.app)
	for i, n := range themeNames {
		n := n
		label := "Theme: " + themeLabels[i]
		if n == curTheme {
			label += " (current)"
		}
		views = append(views, struct {
			name string
			open func()
		}{label, func() {
			applyTheme(u.app, textZoom(u.app), n)
			u.app.Preferences().SetString(themePref, n)
			u.refresh()
		}})
	}
	views = append(views, struct {
		name string
		open func()
	}{"Restart", func() { u.restart() }})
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
	onKey      func(*fyne.KeyEvent) bool // optional; first look at every key, true if used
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
	if e.onKey != nil && e.onKey(k) {
		return
	}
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

// switcherKeyLabel is how a switcher key is shown: as keyLabel, with
// Space spelled out.
func switcherKeyLabel(r rune) string {
	if r == ' ' {
		return "Space"
	}
	return keyLabel(r)
}

// switcherButtonsHint is the hint of a switcher with buttons while they
// are active: Enter's action, then the keys'.
func switcherButtonsHint(s switcher) string {
	parts := []string{"Enter " + strings.ToLower(s.chooseLabel)}
	for _, k := range s.keys {
		if k.r != 0 && k.label != "" {
			parts = append(parts, switcherKeyLabel(k.r)+" "+strings.ToLower(k.label))
		}
	}
	return strings.Join(parts, " · ") + " · ↑/↓ select · Esc back to typing"
}

// switcherButtonBar builds the button bar of a switcher with buttons
// (switcher.buttons): Enter's action, highlighted, then a button per key
// with a label, flowing at their natural size in a compact row (wrapping only when the
// width runs out), each styled like the graph's action
// bar (keyButtonParts) with its key in a cell on its left. Pressing button
// j calls press(j), 0 being Enter's and j+1 key j's. enable turns all the
// buttons on or off.
func switcherButtonBar(s switcher, press func(j int)) (bar fyne.CanvasObject, enable func(bool)) {
	var buttons []*kbButton
	var cells []fyne.CanvasObject
	add := func(a keyAction, j int, important bool) {
		cell, b, _ := keyButtonParts(a, func() { press(j) })
		if important {
			b.Importance = widget.HighImportance
		}
		buttons = append(buttons, b)
		cells = append(cells, container.NewPadded(cell))
	}
	add(keyAction{key: '⏎', label: s.chooseLabel, icon: s.chooseIcon}, 0, true)
	for j, k := range s.keys {
		if k.label == "" || k.r == 0 {
			continue
		}
		key := k.r
		if key == ' ' {
			key = '␣'
		}
		add(keyAction{key: key, label: k.label, icon: k.icon}, j+1, false)
	}
	enable = func(on bool) {
		for _, b := range buttons {
			if on {
				b.Enable()
			} else {
				b.Disable()
			}
		}
	}
	return container.New(&flowLayout{}, cells...), enable
}

// flowLayout lays objects out left to right at their minimum size,
// wrapping to a new row when the width runs out. Its minimum width is only
// the widest object, so it never forces its container wider.
type flowLayout struct {
	width float32 // width of the last Layout, used to size MinSize's rows
}

const flowDefaultWidth = 520

// rows reports the total height of the objects wrapped at width w and, when
// place is set, positions them.
func (l *flowLayout) rows(objs []fyne.CanvasObject, w float32, place bool) float32 {
	var x, y, rowH float32
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		ms := o.MinSize()
		if x > 0 && x+ms.Width > w {
			x, y, rowH = 0, y+rowH, 0
		}
		if place {
			o.Move(fyne.NewPos(x, y))
			o.Resize(ms)
		}
		x += ms.Width
		rowH = max(rowH, ms.Height)
	}
	return y + rowH
}

func (l *flowLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	l.width = size.Width
	l.rows(objs, size.Width, true)
}

func (l *flowLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var maxW float32
	for _, o := range objs {
		if o.Visible() {
			maxW = max(maxW, o.MinSize().Width)
		}
	}
	w := l.width
	if w <= 0 {
		w = flowDefaultWidth
	}
	return fyne.NewSize(maxW, l.rows(objs, max(w, maxW), false))
}
