package main

import (
	"errors"
	"fmt"
	"image/color"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const (
	filterAll        = ""
	filterUnassigned = "-"
)

// cardBaseSize is a card's size at stock text size; cards grow with the zoom.
var cardBaseSize = fyne.NewSize(360, 132)

// cardSize is the grid cell for a card at the current text zoom. It grows at
// half the rate of the text so more cards still fit; refreshGrid makes sure
// it is never smaller than a card's minimum size.
func cardSize() fyne.Size {
	f := (1 + clamp(relTextScale(), 1, 2)) / 2
	return fyne.NewSize(cardBaseSize.Width*f, cardBaseSize.Height*f)
}

type ui struct {
	app   fyne.App
	win   fyne.Window
	board *Board

	filter string // filterAll, filterUnassigned or a project ID

	grid     *ReorderGrid // component cards; drag to reorder
	empty    *fyne.Container
	sidebar  *widget.List
	sideRows []sideRow         // what the sidebar shows, row by row
	side     fyne.CanvasObject // sidebar pane; Ctrl+\ hides/shows it
	split    *container.Split

	ctx      *contextDrawer   // right-hand context drawer; Ctrl+/ (contextdrawer.go)
	ctxSplit *container.Split // main area | context drawer

	view      string // viewCards or viewGraph
	cardsPane fyne.CanvasObject
	graphPane fyne.CanvasObject
	graph     *GraphView
	cardsBtn  *kbButton
	graphBtn  *kbButton

	foldersPane *FolderGraph
	foldersBtn  *kbButton
	projectsBtn *kbButton // lit on the projects page and project pages

	pages *projectPages // projects page and project page (projectspage.go)

	itemPages map[string]*itemsPage // tasks, agent tasks, research, reminders (listpages.go)
	itemBtns  map[string]*kbButton
	terms     *terminalsPage // running terminals page (listpages.go)
	termsBtn  *kbButton
	debPkgs   *debPkgsPage // Debian packages page (debpkgs.go)
	debBtn    *kbButton

	compactLabels map[*kbButton]string // icon-only view buttons' labels, shown while lit
	viewBar       *container.Scroll    // the view buttons

	root    fyne.CanvasObject // the board: toolbar, sidebar and views
	cpage   *componentPage    // full-window component terminal (componentpage.go)
	info    *infoPage         // full-window component page (componentinfo.go)
	docs    *docsPage         // full-window documents page (docs.go)
	toast   *toaster          // short self-dismissing messages (toast.go)
	sow     *sowView          // the open statement of work page, if any (sowpage.go)
	sowPane *fyne.Container   // holds its content, hidden when it isn't open
	// statements of work being played (or paused), by SoW ID (sowrun.go)
	sowRuns map[string]*sowRun

	taskTerms     map[string]taskTerm // terminal each agent/research task runs in, by task ID (taskterm.go)
	taskTermsBusy bool                // tmux is being asked for them

	curComp string // ID of the last component selected anywhere: Ctrl+G shows its actions (currentcomp.go)

	shown   bool // window is on screen rather than hidden in the tray (tray.go)
	focused bool // app has keyboard focus
}

const (
	viewCards   = "cards"
	viewGraph   = "graph"
	viewFolders = "folders"

	foldersDirPref = "foldersDir" // last folder shown on the folders page
)

func newUI(a fyne.App, b *Board) *ui {
	u := &ui{app: a, board: b}
	applyTheme(a, textZoom(a), themeName(a))
	homeIndex.Refresh() // warm the path picker's folder index
	u.win = a.NewWindow("Project Board")
	u.win.Resize(fyne.NewSize(1200, 760))
	u.win.SetContent(u.build())
	// With nothing focused, keys typed on the graph view still go to the
	// graph (Space for key hints). Installed before modals so an open
	// dialog gets them first.
	u.win.Canvas().SetOnTypedRune(func(r rune) {
		if u.sow != nil {
			return // letters aren't the board's while the statement of work shows
		}
		if u.docs.visible() {
			u.docs.typedRune(r) // documents page, nothing focused
			return
		}
		if u.cpage.compID != "" {
			u.cpage.typedRune(u, r) // terminal page, no terminal focused
			return
		}
		if u.info.visible() {
			u.info.typedRune(r)
			return
		}
		if u.view == viewGraph {
			u.graph.TypedRune(r)
		}
	})
	u.win.Canvas().SetOnTypedKey(func(k *fyne.KeyEvent) {
		if u.sow != nil {
			if k.Name == fyne.KeyEscape && !modals.closeTop() {
				u.hideSoWPage() // statement of work page, nothing focused
			}
			return
		}
		if u.docs.visible() {
			u.docs.typedKey(k)
			return
		}
		if u.cpage.compID != "" {
			u.cpage.typedKey(u, k)
			return
		}
		if u.info.visible() {
			u.info.typedKey(k)
			return
		}
		if u.view == viewGraph {
			u.graph.TypedKey(k)
		}
	})
	modals.install(u.win) // Escape closes the topmost dialog
	u.win.SetOnDropped(u.dropped)
	u.win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyN, Modifier: fyne.KeyModifierShortcutDefault},
		func(fyne.Shortcut) {
			if u.view == viewProjects {
				u.projectDialog(nil) // Ctrl+N on the projects page makes a project
				return
			}
			u.newComponentDialog()
		})
	u.win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyP, Modifier: fyne.KeyModifierShortcutDefault},
		func(fyne.Shortcut) { u.componentSwitcher() })
	u.win.Canvas().AddShortcut(viewSwitcherShortcut, func(fyne.Shortcut) { u.viewSwitcher() })
	u.win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyK, Modifier: fyne.KeyModifierShortcutDefault},
		func(fyne.Shortcut) { u.projectSwitcher() })
	u.win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyBackslash, Modifier: fyne.KeyModifierShortcutDefault},
		func(fyne.Shortcut) { u.toggleSidebar() })
	u.win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeySlash, Modifier: fyne.KeyModifierShortcutDefault},
		func(fyne.Shortcut) { u.toggleContextDrawer() })
	u.win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeySpace, Modifier: fyne.KeyModifierShortcutDefault},
		func(fyne.Shortcut) { u.graphNodeSwitcher() }) // graphfind.go
	u.win.Canvas().AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyT, Modifier: fyne.KeyModifierShortcutDefault},
		func(fyne.Shortcut) {
			if u.info.visible() {
				u.info.toggleLock() // component page's action lock (task 42)
				return
			}
			u.terminalList() // running terminals (terminallist.go)
		})
	u.win.Canvas().AddShortcut(terminalListShortcut, func(fyne.Shortcut) { u.terminalList() })
	// Ctrl+R: research tasks (research.go). Not added to terminals, which
	// keep Ctrl+R for the shell's history search.
	u.win.Canvas().AddShortcut(researchShortcut, func(fyne.Shortcut) { u.researchKey() })
	u.win.Canvas().AddShortcut(currentComponentShortcut, func(fyne.Shortcut) { u.currentComponentActions() })
	u.installTerminalShortcuts() // terminal page tabs (componentpage.go)
	u.setView(a.Preferences().StringWithFallback("view", viewCards))
	u.refresh()
	return u
}

func (u *ui) save() {
	if err := u.board.Save(); err != nil {
		showErr(fmt.Errorf("saving board: %w", err), u.win)
	}
}

// ---------------------------------------------------------------- layout

func (u *ui) build() fyne.CanvasObject {
	addComp := newIconButton("New component", theme.ContentAddIcon(), func() { u.newComponentDialog() })
	addComp.Importance = widget.HighImportance
	addProj := newIconButton("New project", theme.FolderNewIcon(), func() { u.projectDialog(nil) })
	settings := newIconButton("", theme.SettingsIcon(), u.settingsDialog)
	u.projectsBtn = newIconButton("Projects", theme.FolderNewIcon(), func() { u.setView(viewProjects) })
	u.cardsBtn = newIconButton("Cards", theme.GridIcon(), func() { u.setView(viewCards) })
	u.graphBtn = newIconButton("Graph", theme.ListIcon(), func() { u.setView(viewGraph) })
	u.foldersBtn = newIconButton("Folders", theme.FolderIcon(), func() { u.setView(viewFolders) })
	viewBtns := []fyne.CanvasObject{layout.NewSpacer(), u.projectsBtn, u.cardsBtn, u.graphBtn, u.foldersBtn, widget.NewSeparator()}
	u.itemBtns = map[string]*kbButton{}
	u.compactLabels = map[*kbButton]string{}
	itemIcons := map[string]fyne.Resource{viewTasks: theme.ConfirmIcon(), viewAgentTasks: theme.MediaPlayIcon(),
		viewResearch: theme.SearchIcon(), viewReminders: theme.HistoryIcon()}
	for _, iv := range itemViews {
		v := iv.view
		label := iv.title
		if v == viewResearch {
			label = "Research"
		}
		u.itemBtns[v] = newIconButton("", itemIcons[v], func() { u.setView(v) })
		u.compactLabels[u.itemBtns[v]] = label
		viewBtns = append(viewBtns, u.itemBtns[v])
	}
	u.termsBtn = newIconButton("", theme.ComputerIcon(), func() { u.setView(viewTerminals) })
	u.compactLabels[u.termsBtn] = "Terminals"
	viewBtns = append(viewBtns, u.termsBtn)
	u.debBtn = newIconButton("", theme.DownloadIcon(), func() { u.setView(viewDebPkgs) })
	u.compactLabels[u.debBtn] = "Debian packages"
	viewBtns = append(viewBtns, u.debBtn)
	// The view buttons scroll sideways rather than widening the window
	// when they don't all fit; while they fit the spacer keeps them right.
	u.viewBar = container.NewHScroll(container.NewHBox(viewBtns...))
	views := u.viewBar
	top := container.NewBorder(nil, nil, container.NewHBox(addComp, addProj), container.NewHBox(widget.NewSeparator(), settings), views)

	u.grid = NewReorderGrid(cardSize())
	u.grid.OnReorder = u.reorderVisible
	hint := widget.NewLabel("No components here yet.\nClick “New component” or drop a folder onto the window.")
	hint.Alignment = fyne.TextAlignCenter
	u.empty = container.NewCenter(hint)
	u.cardsPane = container.NewVScroll(container.NewPadded(u.grid))

	u.graph = NewGraphView(u)
	status := widget.NewLabel("")
	status.Truncation = fyne.TextTruncateEllipsis
	status.Importance = widget.LowImportance
	u.graph.OnHover = status.SetText
	fit := newIconButton("Fit", theme.ZoomFitIcon(), u.graph.FitView)
	fit.Importance = widget.LowImportance
	shake := newIconButton("Re-layout", theme.ViewRefreshIcon(), u.graph.Relayout)
	shake.Importance = widget.LowImportance
	boxBtn := newIconButton("Box", theme.ContentAddIcon(), func() {
		u.graph.SetBoxMode(true)
		u.graph.TakeKeyboard() // so Escape can cancel it
	})
	boxBtn.Importance = widget.LowImportance
	help := widget.NewLabel("space for key hints · b or shift-drag draws a box · drag nodes · right-drag a project to move its group · drag background to pan · scroll to zoom · double-click for actions · right-click for menu")
	help.Importance = widget.LowImportance
	help.Truncation = fyne.TextTruncateEllipsis
	graphBar := container.NewBorder(nil, nil, nil, container.NewHBox(boxBtn, fit, shake), container.NewGridWithColumns(2, status, help))
	u.graphPane = container.NewBorder(nil, graphBar, nil, nil, u.graph)

	startDir := u.app.Preferences().String(foldersDirPref)
	if st, err := os.Stat(startDir); err != nil || !st.IsDir() {
		startDir = "" // gone since last time: start at home
	}
	u.foldersPane = NewFolderGraph(u.win, startDir)
	u.foldersPane.OnChanged = func(p string) { u.app.Preferences().SetString(foldersDirPref, p) }
	u.foldersPane.OnAction = u.folderActions

	u.pages = u.buildProjectPages()
	u.itemPages = u.buildItemPages()
	u.terms = u.buildTerminalsPage()
	u.debPkgs = u.buildDebPkgsPage()
	main := container.NewStack(u.cardsPane, u.graphPane, u.foldersPane, u.empty, u.pages.listPane, u.pages.pagePane, u.terms.pane, u.debPkgs.pane)
	for _, iv := range itemViews {
		main.Add(u.itemPages[iv.view].pane)
	}

	u.sidebar = u.buildSidebar()
	sideHeader := widget.NewLabelWithStyle("Projects", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	u.side = container.NewBorder(sideHeader, nil, nil, nil, u.sidebar)

	u.ctx = u.buildContextDrawer()
	u.ctxSplit = container.NewHSplit(main, u.ctx.pane)
	u.ctxSplit.Offset = 0.72
	if !u.app.Preferences().Bool(contextDrawerPref) {
		u.ctx.pane.Hide()
	}

	u.split = container.NewHSplit(u.side, u.ctxSplit)
	u.split.Offset = 0.2
	u.root = container.NewBorder(container.NewPadded(top), nil, nil, nil, u.split)
	u.cpage = u.buildComponentPage()
	u.info = u.buildInfoPage()
	u.docs = u.buildDocsPage()
	u.sowPane = container.NewStack()
	u.sowPane.Hide()
	u.toast = newToaster()
	return container.NewStack(u.root, u.cpage.pane, u.info.pane, u.docs.pane, u.sowPane, u.toast.layer)
}

// toggleSidebar (Ctrl+\) hides or shows the projects sidebar. The split
// gives the main area the full width while the sidebar is hidden and keeps
// its offset, so the sidebar comes back at the same size.
func (u *ui) toggleSidebar() {
	if u.side.Visible() {
		u.side.Hide()
	} else {
		u.side.Show()
	}
	u.split.Refresh()
}

// sidebarIndent is how far each level of the sidebar tree is indented.
const sidebarIndent = 16

// sideRow is one row of the sidebar.
type sideRow struct {
	kind  int        // sideAll, sideUnassigned, sideProject or sideComponent
	proj  *Project   // sideProject
	comp  *Component // sideComponent
	depth int
}

const (
	sideAll = iota
	sideUnassigned
	sideProject
	sideComponent
)

// buildSideRows lays the sidebar out as a tree: "All components", then
// "Unassigned" with the unassigned components under it, then the projects
// in tree order (board.ProjectTree), each followed by its sub-projects and
// then its own components. Components are sorted alphabetically within
// their project.
func (u *ui) buildSideRows() {
	rows := []sideRow{{kind: sideAll}, {kind: sideUnassigned}}
	comps := func(projectID string, depth int) {
		for _, c := range u.sortedComponents(projectID) {
			rows = append(rows, sideRow{kind: sideComponent, comp: c, depth: depth})
		}
	}
	comps("", 1)
	// ProjectTree is depth-first, so a project's subtree ends at the next
	// project no deeper than it: emit its components there.
	var open []TreeProject
	closeTo := func(depth int) {
		for len(open) > 0 && open[len(open)-1].Depth >= depth {
			t := open[len(open)-1]
			open = open[:len(open)-1]
			comps(t.ID, t.Depth+1)
		}
	}
	for _, t := range u.board.ProjectTree() {
		closeTo(t.Depth)
		rows = append(rows, sideRow{kind: sideProject, proj: t.Project, depth: t.Depth})
		open = append(open, t)
	}
	closeTo(0)
	u.sideRows = rows
}

// sortedComponents returns the components directly in projectID ("" for
// unassigned) sorted by name, case-insensitively, then by path.
func (u *ui) sortedComponents(projectID string) []*Component {
	var out []*Component
	for _, c := range u.board.Components {
		if c.ProjectID == projectID {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := strings.ToLower(componentTitle(out[i])), strings.ToLower(componentTitle(out[j]))
		if a != b {
			return a < b
		}
		return out[i].Path < out[j].Path
	})
	return out
}

// componentTitle is a component's name, or its path if it has none.
func componentTitle(c *Component) string {
	if strings.TrimSpace(c.Name) != "" {
		return c.Name
	}
	return tildePath(c.Path)
}

func (u *ui) buildSidebar() *widget.List {
	u.buildSideRows()
	l := widget.NewList(
		func() int { return len(u.sideRows) },
		func() fyne.CanvasObject {
			indent := canvas.NewRectangle(color.Transparent)
			sw := canvas.NewRectangle(color.Transparent)
			sw.CornerRadius = 4
			sw.SetMinSize(fyne.NewSize(14, 14))
			icon := widget.NewIcon(theme.FolderIcon())
			lbl := widget.NewLabel("")
			lbl.Truncation = fyne.TextTruncateEllipsis
			edit := newIconButton("", theme.DocumentCreateIcon(), nil)
			edit.Importance = widget.LowImportance
			del := newIconButton("", theme.DeleteIcon(), nil)
			del.Importance = widget.LowImportance
			left := container.NewHBox(indent, container.NewCenter(sw), icon)
			return container.NewBorder(nil, nil, left, container.NewHBox(edit, del), lbl)
		},
		func(id widget.ListItemID, o fyne.CanvasObject) {
			row := o.(*fyne.Container)
			lbl := row.Objects[0].(*widget.Label)
			left := row.Objects[1].(*fyne.Container)
			indent := left.Objects[0].(*canvas.Rectangle)
			swBox := left.Objects[1].(*fyne.Container)
			sw := swBox.Objects[0].(*canvas.Rectangle)
			icon := left.Objects[2].(*widget.Icon)
			btns := row.Objects[2].(*fyne.Container)
			edit, del := btns.Objects[0].(*kbButton), btns.Objects[1].(*kbButton)
			if id < 0 || id >= len(u.sideRows) {
				return
			}
			r := u.sideRows[id]

			swBox.Show()
			icon.Hide()
			lbl.TextStyle = fyne.TextStyle{}
			switch r.kind {
			case sideAll:
				lbl.SetText(fmt.Sprintf("All components (%d)", len(u.board.Components)))
				sw.FillColor = color.Transparent
				btns.Hide()
			case sideUnassigned:
				lbl.SetText(fmt.Sprintf("Unassigned (%d)", u.countIn("")))
				sw.FillColor = color.Transparent
				btns.Hide()
			case sideProject:
				p := r.proj
				lbl.TextStyle = fyne.TextStyle{Bold: true}
				lbl.SetText(fmt.Sprintf("%s (%d)", p.Name, u.countIn(p.ID)))
				sw.FillColor = parseHex(p.Color)
				btns.Show()
				edit.OnTapped = func() { u.projectDialog(p) }
				del.OnTapped = func() { u.deleteProject(p) }
			case sideComponent:
				c := r.comp
				lbl.SetText(componentTitle(c))
				swBox.Hide()
				icon.Show()
				btns.Show()
				edit.OnTapped = func() { u.componentDialog(c) }
				del.OnTapped = func() { u.deleteComponent(c) }
			}
			indent.SetMinSize(fyne.NewSize(float32(r.depth*sidebarIndent), 0))
			if r.depth == 0 {
				indent.Hide() // no HBox padding for top-level rows
			} else {
				indent.Show()
			}
			lbl.Refresh()
			left.Refresh()
			sw.Refresh()
		},
	)
	l.OnSelected = func(id widget.ListItemID) {
		if id < 0 || id >= len(u.sideRows) {
			return
		}
		r := u.sideRows[id]
		prevFilter := u.filter
		switch r.kind {
		case sideAll:
			u.filter = filterAll
		case sideUnassigned:
			u.filter = filterUnassigned
		case sideProject:
			u.filter = r.proj.ID
		case sideComponent:
			// A component row acts like a button: show it in the graph, or
			// open its actions, and keep the filter's row selected.
			c := r.comp
			u.selectFilterRow()
			u.showContext("c:"+c.ID, false)
			if u.view == viewGraph {
				u.showInGraph(c)
			} else {
				u.componentActions(c)
			}
			return
		}
		// Picking a project shows its context; re-selecting the same row
		// (e.g. on refresh) leaves a picked card's context alone.
		if r.kind == sideProject && u.filter != prevFilter {
			u.showContext("p:"+r.proj.ID, false)
		}
		u.refreshGrid()
	}
	l.Select(0)
	return l
}

// selectFilterRow selects the sidebar row of the current filter.
func (u *ui) selectFilterRow() {
	switch u.filter {
	case filterAll:
		u.sidebar.Select(0)
	case filterUnassigned:
		u.sidebar.Select(1)
	default:
		u.selectProject(u.filter)
	}
}

func (u *ui) countIn(projectID string) int {
	n := 0
	for _, c := range u.board.Components {
		if c.ProjectID == projectID {
			n++
		}
	}
	return n
}

func (u *ui) refresh() {
	// If the filtered project vanished, fall back to "All".
	if u.filter != filterAll && u.filter != filterUnassigned && u.board.Project(u.filter) == nil {
		u.filter = filterAll
		u.sidebar.Select(0)
	}
	u.buildSideRows()
	u.sidebar.Refresh()
	// Rows follow the project tree, so adding, deleting or re-parenting a
	// project can move the selected project to another row.
	if u.board.Project(u.filter) != nil {
		u.selectProject(u.filter)
	}
	u.refreshGrid()
	u.ctx.refresh() // names may have changed, or the shown item gone
	u.info.refresh()
}

// visible returns the projects and components the current filter shows.
func (u *ui) visible() (projs []*Project, comps []*Component) {
	for _, c := range u.board.Components {
		switch {
		case u.filter == filterAll:
		case u.filter == filterUnassigned && c.ProjectID == "":
		case u.filter == c.ProjectID:
		default:
			continue
		}
		comps = append(comps, c)
	}
	for _, p := range u.board.Projects {
		if u.filter == filterAll || u.filter == p.ID {
			projs = append(projs, p)
		}
	}
	return projs, comps
}

// graphVisible widens a project filter for the graph view to the whole
// project subtree, so a project shows with its sub-projects (linked to it)
// and their components. Other filters are returned unchanged.
func (u *ui) graphVisible(projs []*Project, comps []*Component) ([]*Project, []*Component) {
	if u.board.Project(u.filter) == nil {
		return projs, comps
	}
	in := func(id string) bool { return id != "" && u.board.IsAncestor(u.filter, id) }
	projs, comps = nil, nil
	for _, p := range u.board.Projects {
		if in(p.ID) {
			projs = append(projs, p)
		}
	}
	for _, c := range u.board.Components {
		if in(c.ProjectID) {
			comps = append(comps, c)
		}
	}
	return projs, comps
}

func (u *ui) setView(v string) {
	if v == viewProject && u.board.Project(u.pages.projectID) == nil {
		v = viewProjects // no project chosen (e.g. at startup)
	}
	if v != viewGraph && v != viewFolders && v != viewProjects && v != viewProject &&
		v != viewTerminals && v != viewDebPkgs && !isItemView(v) {
		v = viewCards
	}
	if u.sow != nil {
		u.leaveSoWPage() // switching view goes back to the board
		u.root.Show()
	}
	if u.docs != nil && u.docs.visible() {
		u.docs.leave() // switching view goes back to the board
		u.root.Show()
	}
	if u.info != nil && u.info.visible() {
		u.hideInfoPage() // switching view goes back to the board
	}
	if u.cpage != nil && u.cpage.compID != "" {
		u.leaveComponentPage() // so does leaving the terminal page (task 54)
		u.root.Show()
	}
	u.view = v
	u.app.Preferences().SetString("view", v)
	u.refreshTaskTerms() // item pages show which tasks run in a terminal
	panes := []struct {
		view string
		pane fyne.CanvasObject
		btn  *kbButton
	}{
		{viewCards, u.cardsPane, u.cardsBtn},
		{viewGraph, u.graphPane, u.graphBtn},
		{viewFolders, u.foldersPane, u.foldersBtn},
		{viewProjects, u.pages.listPane, u.projectsBtn},
		{viewProject, u.pages.pagePane, nil},
		{viewTerminals, u.terms.pane, u.termsBtn},
		{viewDebPkgs, u.debPkgs.pane, u.debBtn},
	}
	for _, iv := range itemViews {
		panes = append(panes, struct {
			view string
			pane fyne.CanvasObject
			btn  *kbButton
		}{iv.view, u.itemPages[iv.view].pane, u.itemBtns[iv.view]})
	}
	for _, p := range panes {
		if p.view == v {
			p.pane.Show()
		} else {
			p.pane.Hide()
		}
		if p.btn != nil {
			lit := p.view == v || (p.btn == u.projectsBtn && v == viewProject)
			p.btn.Importance = widget.MediumImportance
			if lit {
				p.btn.Importance = widget.HighImportance
			}
			// The item and terminal pages' buttons show just their icon
			// unless their page is shown, so the bar fits.
			if label, ok := u.compactLabels[p.btn]; ok {
				p.btn.Text = ""
				if lit {
					p.btn.Text = label
				}
			}
			p.btn.Refresh()
		}
	}
	// A button's label came or went: lay the bar out again.
	u.viewBar.Content.Refresh()
	u.viewBar.Refresh()
	if v == viewGraph {
		u.graph.Start()
	} else {
		u.graph.Stop()
		// Drop the graph's selection and the keyboard with it, so its
		// action keys can't fire while another view is showing.
		u.graph.Deselect()
		u.graph.SetHints(false)
		u.graph.SetBoxMode(false)
		if u.win.Canvas().Focused() == fyne.Focusable(u.graph) {
			u.win.Canvas().Unfocus()
		}
	}
	if v == viewFolders {
		u.foldersPane.Start()
	} else {
		u.foldersPane.Stop()
	}
	if v == viewTerminals {
		u.startTerminalsPage()
	} else {
		u.stopTerminalsPage()
	}
	u.refreshGrid()
	if v == viewDebPkgs {
		u.loadDebPkgs()
	}
	if v == viewFolders {
		u.win.Canvas().Focus(u.foldersPane.Focusable())
	}
	if v == viewGraph {
		u.graph.TakeKeyboard() // Space for key hints
	}
}

func (u *ui) selectProject(id string) {
	for i, r := range u.sideRows {
		if r.kind == sideProject && r.proj.ID == id {
			u.sidebar.Select(i)
			return
		}
	}
}

// showAllProjects clears the sidebar filter back to "All".
func (u *ui) showAllProjects() {
	if u.filter != filterAll {
		u.sidebar.Select(0)
	}
}

func (u *ui) refreshGrid() {
	if u.view == viewFolders {
		u.empty.Hide()
		return
	}
	if u.view == viewProjects || u.view == viewProject {
		u.empty.Hide()
		u.refreshProjectPages()
		return
	}
	if isItemView(u.view) {
		u.empty.Hide()
		u.refreshItemsPage()
		return
	}
	if u.view == viewDebPkgs {
		u.empty.Hide()
		return
	}
	if u.view == viewTerminals {
		u.empty.Hide()
		u.terms.sig = "" // names or colours may have changed
		u.pollTerminals()
		return
	}
	projs, comps := u.visible()
	if u.view == viewGraph {
		projs, comps = u.graphVisible(projs, comps)
		u.graph.Rebuild(projs, comps)
	} else {
		objs := make([]fyne.CanvasObject, 0, len(comps))
		for _, c := range comps {
			objs = append(objs, u.card(c))
		}
		// Size the cells for the current zoom, and never smaller than a card
		// needs, so nothing clips at the largest text size.
		cell := cardSize()
		if len(objs) > 0 {
			cell = cell.Max(objs[0].MinSize())
		}
		u.grid.SetCellSize(cell)
		u.grid.SetItems(objs)
	}
	if len(comps) == 0 && (u.view != viewGraph || len(projs) == 0) {
		u.empty.Show()
	} else {
		u.empty.Hide()
	}
}

// reorderVisible moves the from'th shown card to the to'th shown card's place.
// Visible cards keep board order, so moving within the full list is enough
// even when a project filter hides some components.
func (u *ui) reorderVisible(from, to int) {
	_, comps := u.visible()
	if from < 0 || to < 0 || from >= len(comps) || to >= len(comps) {
		return
	}
	u.board.MoveComponent(comps[from].ID, comps[to].ID)
	u.save()
	u.refreshGrid()
}

// ------------------------------------------------------------------ card

func (u *ui) card(c *Component) fyne.CanvasObject {
	bg := canvas.NewRectangle(theme.Color(theme.ColorNameInputBackground))
	bg.CornerRadius = 10
	bg.StrokeWidth = 1
	bg.StrokeColor = theme.Color(theme.ColorNameSeparator)

	projName := ""
	if p := u.board.Project(c.ProjectID); p != nil {
		col := parseHex(p.Color)
		bg.FillColor = withAlpha(col, 0x55)
		bg.StrokeColor = col
		bg.StrokeWidth = 2
		projName = p.Name
	}

	name := widget.NewLabelWithStyle(c.Name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	name.Truncation = fyne.TextTruncateEllipsis

	var menuBtn *kbButton
	menuBtn = newIconButton("", theme.MoreVerticalIcon(), func() {
		menu := fyne.NewMenu("",
			fyne.NewMenuItem("Edit…", func() { u.componentDialog(c) }),
			fyne.NewMenuItem("Copy path", func() { u.app.Clipboard().SetContent(c.Path) }),
			fyne.NewMenuItemSeparator(),
			fyne.NewMenuItem("Remove", func() { u.deleteComponent(c) }),
		)
		pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(menuBtn)
		pos = pos.Add(fyne.NewPos(0, menuBtn.Size().Height))
		widget.ShowPopUpMenuAtPosition(menu, u.win.Canvas(), pos)
	})
	menuBtn.Importance = widget.LowImportance

	right := []fyne.CanvasObject{}
	if projName != "" {
		pl := canvas.NewText(projName, theme.Color(theme.ColorNameForeground))
		pl.TextSize = theme.CaptionTextSize()
		pl.TextStyle = fyne.TextStyle{Italic: true}
		right = append(right, container.NewCenter(pl))
	}
	right = append(right, menuBtn)
	top := container.NewBorder(nil, nil, nil, container.NewHBox(right...), name)

	path := NewPathLabel(c.Path)

	files := newIconButton("Files", theme.FolderOpenIcon(), func() { u.run(u.board.FilesCmd(c), c) })
	term := newIconButton("Terminal", theme.ComputerIcon(), func() { u.run(u.board.TerminalCmd(c), c) })
	custom := newIconButton(shorten(u.board.CustomLabel(c), 12), theme.MediaPlayIcon(), func() { u.run(u.board.CustomCmd(c), c) })
	if strings.TrimSpace(u.board.CustomCmd(c)) == "" {
		custom.Disable()
	}
	buttons := container.NewGridWithColumns(3, files, term, custom)

	content := container.NewBorder(top, buttons, nil, nil, path)
	card := newDoubleTapCard(container.NewStack(bg, container.NewPadded(content)), func() { u.showInfoPage(c) })
	card.onPress = func() { u.showContext("c:"+c.ID, false) } // context drawer follows the clicked card
	return card
}

func (u *ui) run(cmdline string, c *Component) { u.runIn(cmdline, c.Path) }

// runIn runs cmdline in the given folder, showing any failure.
func (u *ui) runIn(cmdline, path string) {
	runCommand(cmdline, path, u.commandErr)
}

// commandErr shows why a command run by runCommand failed, unless it was
// killed by a signal.
func (u *ui) commandErr(err error) {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return // killed by a signal (e.g. window closed) – not interesting
		}
	}
	fyne.Do(func() { showErr(err, u.win) })
}

// --------------------------------------------------------------- dialogs

func (u *ui) projectNames() []string {
	names := []string{"(none)"}
	for _, p := range u.board.Projects {
		names = append(names, p.Name)
	}
	return names
}

// newComponentDialog (Ctrl+N) asks for a path and, optionally, a project;
// everything else can be edited afterwards. The project starts as the one
// being viewed (sidebar pick or project page); Tab in the path box, or the
// project button, opens a fuzzy project picker to change it.
func (u *ui) newComponentDialog() {
	projID := u.currentProjectID()

	swatch := canvas.NewRectangle(color.Transparent)
	swatch.CornerRadius = 4
	swatch.SetMinSize(fyne.NewSize(14, 14))
	projBtn := newButton("", nil)
	projBtn.Alignment = widget.ButtonAlignLeading
	projBtn.Importance = widget.LowImportance
	showProj := func() {
		if p := u.board.Project(projID); p != nil {
			projBtn.SetText(strings.Join(u.board.ProjectPath(p), " › ") + "   (Tab to change)")
			swatch.FillColor = parseHex(p.Color)
		} else {
			projID = ""
			projBtn.SetText("(none)   (Tab to choose)")
			swatch.FillColor = color.Transparent
		}
		swatch.Refresh()
	}
	showProj()
	projRow := container.NewBorder(nil, nil, container.NewCenter(swatch), nil, projBtn)

	picker := NewPathPicker(u.win)
	pickProject := func() {
		u.projectPicker(projID, func(id string) {
			projID = id
			showProj()
		}, func() { u.win.Canvas().Focus(picker.Entry()) })
	}
	projBtn.OnTapped = pickProject
	picker.OnTab = pickProject

	var d *formDialog
	d = newFormDialog("New component", "Add", "Cancel", []*widget.FormItem{
		// The fuzzy finder gets extra-large text, like the other dialog inputs.
		widget.NewFormItem("Folder", newLargeField(u.app, picker)),
		widget.NewFormItem("Project", projRow),
	}, func(confirm bool) {
		if confirm {
			if p := picker.Path(); p != "" {
				if u.board.Project(projID) == nil {
					projID = "" // deleted while the dialog was open
				}
				u.addComponentsTo(projID, p)
			}
		}
	}, u.win)
	picker.OnSubmit = func(string) { d.Submit() }
	d.SetOnClosed(picker.Close)
	d.Resize(u.bigDialogSize(fyne.NewSize(860, 660)))
	modals.show(d)
	u.win.Canvas().Focus(picker.Entry())
}

// currentProjectID is the project being viewed: the project page's, or the
// one picked in the sidebar; "" if none.
func (u *ui) currentProjectID() string {
	if u.view == viewProject && u.board.Project(u.pages.projectID) != nil {
		return u.pages.projectID
	}
	if u.board.Project(u.filter) != nil {
		return u.filter
	}
	return ""
}

// projectPicker fuzzy-selects a project, or "(none)", and passes its ID to
// choose. The current project starts selected. closed runs however the
// picker closes, e.g. to give focus back.
func (u *ui) projectPicker(currentID string, choose func(id string), closed func()) {
	ids := []string{""}
	items := []switcherItem{{label: "(none)", match: "none", color: color.Transparent}}
	start := 0
	for _, t := range u.board.ProjectTree() {
		if t.ID == currentID {
			start = len(ids)
		}
		ids = append(ids, t.ID)
		items = append(items, switcherItem{
			label: strings.Join(u.board.ProjectPath(t.Project), " › "),
			match: t.Name,
			color: parseHex(t.Color),
		})
	}
	u.showSwitcher(switcher{
		title:       "Choose project",
		placeholder: "type to filter projects…",
		hint:        "↑/↓ to select · Enter to choose · Esc to cancel",
		items:       items,
		start:       start,
		choose:      func(i int) { choose(ids[i]) },
		closed:      closed,
	})
}

// folderActions offers what can be done with a folder from the folders page.
func (u *ui) folderActions(path string) {
	u.showActionGrid(filepath.Base(path), "", NewPathLabel(tildePath(path)), u.folderKeyActions(path),
		func() { u.win.Canvas().Focus(u.foldersPane.Focusable()) })
}

// folderKeyActions lists what can be done with the folder at path, each
// with its key.
func (u *ui) folderKeyActions(path string) []keyAction {
	settings := u.board.Settings
	cmd := func(key rune, label string, icon fyne.Resource, cmdline string) keyAction {
		return keyAction{
			key: key, label: label, icon: icon,
			run:      func() { u.runIn(cmdline, path) },
			disabled: strings.TrimSpace(cmdline) == "",
		}
	}
	actions := []keyAction{
		{key: 'n', label: "Create component here", icon: theme.ContentAddIcon(), important: true,
			disabled: u.hasComponentAt(path), text: "Already on the board",
			run: func() {
				// Stay on the folders page; just say it was created.
				u.addComponents(path)
				u.toast.show("Created component " + filepath.Base(path))
			}},
		cmd('t', "Open terminal", theme.ComputerIcon(), settings.TerminalCmd),
		cmd('f', "Open folder", theme.FolderOpenIcon(), settings.FilesCmd),
		cmd('o', openInLabel(settings.CustomLabel), theme.DocumentCreateIcon(), settings.CustomCmd),
		{key: 'c', label: "Copy path", icon: theme.ContentCopyIcon(), run: func() { u.app.Clipboard().SetContent(path) }},
	}
	return actions
}

// hasComponentAt reports whether a component already points at path.
func (u *ui) hasComponentAt(path string) bool {
	for _, c := range u.board.Components {
		if filepath.Clean(c.Path) == filepath.Clean(path) {
			return true
		}
	}
	return false
}

// addComponents puts the given paths on the board with default settings,
// in the currently selected project.
func (u *ui) addComponents(paths ...string) {
	u.addComponentsTo(u.currentProjectID(), paths...)
}

// addComponentsTo puts the given paths on the board with default settings,
// in project proj ("" for none).
func (u *ui) addComponentsTo(proj string, paths ...string) {
	for _, p := range paths {
		u.board.Components = append(u.board.Components, &Component{
			ID: newID(), Name: filepath.Base(p), Path: p, ProjectID: proj,
		})
	}
	u.save()
	u.refresh()
}

// componentDialog edits an existing component.
func (u *ui) componentDialog(c *Component) {
	// A plain path box (no fuzzy-find list): the path is usually already
	// right, so just let it be edited or re-picked with the folder browser.
	pathE := newEscEntry()
	pathE.SetText(tildePath(c.Path))
	pathE.SetPlaceHolder("~/src/…")
	pathE.Validator = func(s string) error {
		p := expandPath(s)
		if p == "" {
			return errors.New("choose a folder")
		}
		fi, err := os.Stat(p)
		if err != nil {
			return errors.New("path does not exist")
		}
		if !fi.IsDir() {
			return errors.New("not a folder")
		}
		return nil
	}
	browse := newIconButton("", theme.FolderOpenIcon(), func() {
		fd := dialog.NewFolderOpen(func(lu fyne.ListableURI, err error) {
			if err != nil || lu == nil {
				return
			}
			pathE.SetText(tildePath(lu.Path()))
			u.win.Canvas().Focus(pathE)
		}, u.win)
		fd.Resize(fyne.NewSize(800, 560))
		modals.show(fd)
	})
	browse.Importance = widget.LowImportance
	pathE.ActionItem = browse // not wrapped, so the form still sees the validator

	nameE := newEscEntry()
	nameE.SetText(c.Name)
	nameE.SetPlaceHolder(filepath.Base(c.Path))
	pathE.OnChanged = func(s string) {
		if p := expandPath(s); p != "" {
			nameE.SetPlaceHolder(filepath.Base(p))
		}
	}

	projSel := newEscSelect(u.projectNames())
	projSel.SetSelected("(none)")
	if p := u.board.Project(c.ProjectID); p != nil {
		projSel.SetSelected(p.Name)
	}

	customLabelE := newEscEntry()
	customLabelE.SetText(c.CustomLabel)
	customLabelE.SetPlaceHolder(u.board.Settings.CustomLabel)
	customCmdE := newEscEntry()
	customCmdE.SetText(c.CustomCmd)
	customCmdE.SetPlaceHolder("default: " + u.board.Settings.CustomCmd)
	filesE := newEscEntry()
	filesE.SetText(c.FilesCmd)
	filesE.SetPlaceHolder("default: " + u.board.Settings.FilesCmd)
	termE := newEscEntry()
	termE.SetText(c.TerminalCmd)
	termE.SetPlaceHolder("default: " + u.board.Settings.TerminalCmd)

	help := widget.NewLabel("Commands run with sh -c; $COMP_PATH and $PWD are set to the path.\nLeave blank to use the defaults from Settings.")
	help.Importance = widget.LowImportance
	help.Wrapping = fyne.TextWrapWord

	items := []*widget.FormItem{
		widget.NewFormItem("Path", pathE),
		widget.NewFormItem("Name", nameE),
		widget.NewFormItem("Project", projSel),
		widget.NewFormItem("Custom label", customLabelE),
		widget.NewFormItem("Custom command", customCmdE),
		widget.NewFormItem("Files command", filesE),
		widget.NewFormItem("Terminal command", termE),
		widget.NewFormItem("", help),
	}

	var d *formDialog
	d = newFormDialog("Edit component", "Save", "Cancel", items, func(confirm bool) {
		if !confirm {
			return
		}
		c.Path = expandPath(pathE.Text)
		c.Name = strings.TrimSpace(nameE.Text)
		if c.Name == "" {
			c.Name = filepath.Base(c.Path)
		}
		c.ProjectID = ""
		if i := projSel.SelectedIndex(); i > 0 {
			c.ProjectID = u.board.Projects[i-1].ID
		}
		c.CustomLabel = strings.TrimSpace(customLabelE.Text)
		c.CustomCmd = strings.TrimSpace(customCmdE.Text)
		c.FilesCmd = strings.TrimSpace(filesE.Text)
		c.TerminalCmd = strings.TrimSpace(termE.Text)
		u.save()
		u.refresh()
	}, u.win)
	pathE.OnSubmitted = func(string) { d.Submit() }
	d.Resize(fyne.NewSize(760, 0))
	modals.show(d)
}

var palette = []string{"#e57373", "#64b5f6", "#81c784", "#ffb74d", "#ba68c8", "#4db6ac", "#f06292", "#a1887f", "#90a4ae", "#dce775"}

// parentChoices lists the projects that p may be put under (none of p's own
// sub-tree, so it can't become its own ancestor), labelled by their full
// path. The first choice is always "(none)" with an empty ID.
func (u *ui) parentChoices(p *Project) (labels, ids []string) {
	labels, ids = []string{"(none)"}, []string{""}
	used := map[string]bool{"(none)": true}
	for _, t := range u.board.ProjectTree() {
		if p.ID != "" && u.board.IsAncestor(p.ID, t.ID) {
			continue // p itself or one of its sub-projects
		}
		base := strings.Join(u.board.ProjectPath(t.Project), " › ")
		// Select matches options by text, so keep labels unique.
		label := base
		for n := 2; used[label]; n++ {
			label = fmt.Sprintf("%s (%d)", base, n)
		}
		used[label] = true
		labels = append(labels, label)
		ids = append(ids, t.ID)
	}
	return labels, ids
}

func (u *ui) projectDialog(p *Project) { u.projectDialogIn(p, "") }

// projectDialogIn edits p, or creates a new project under parentID when p
// is nil.
func (u *ui) projectDialogIn(p *Project, parentID string) {
	isNew := p == nil
	if isNew {
		p = &Project{Color: palette[len(u.board.Projects)%len(palette)], ParentID: parentID}
	}
	nameE := newEscEntry()
	nameE.SetText(p.Name)
	nameE.Validator = func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New("name required")
		}
		return nil
	}

	chosen := p.Color
	swatch := canvas.NewRectangle(parseHex(chosen))
	swatch.CornerRadius = 6
	swatch.SetMinSize(fyne.NewSize(36, 28))

	quick := container.NewHBox()
	for _, hex := range palette {
		hex := hex
		r := canvas.NewRectangle(parseHex(hex))
		r.CornerRadius = 4
		r.SetMinSize(fyne.NewSize(22, 22))
		b := newButton("", func() {
			chosen = hex
			swatch.FillColor = parseHex(hex)
			swatch.Refresh()
		})
		b.Importance = widget.LowImportance
		quick.Add(container.NewStack(b, container.NewPadded(r)))
	}
	more := newButton("More…", func() {
		cp := dialog.NewColorPicker("Project colour", "", func(col color.Color) {
			chosen = toHex(col)
			swatch.FillColor = parseHex(chosen)
			swatch.Refresh()
		}, u.win)
		cp.Advanced = true
		cp.SetColor(parseHex(chosen))
		modals.show(cp)
	})
	colorRow := container.NewVBox(container.NewHBox(swatch, more), quick)

	parentLabels, parentIDs := u.parentChoices(p)
	parentSel := newEscSelect(parentLabels)
	parentSel.SetSelectedIndex(0)
	for i, id := range parentIDs {
		if id != "" && id == p.ParentID {
			parentSel.SetSelectedIndex(i)
		}
	}

	title, ok := "Edit project", "Save"
	if isNew {
		title, ok = "New project", "Create"
	}
	d := newFormDialog(title, ok, "Cancel", []*widget.FormItem{
		widget.NewFormItem("Name", newLargeField(u.app, nameE)),
		widget.NewFormItem("Colour", colorRow),
		widget.NewFormItem("Parent project", parentSel),
	}, func(confirm bool) {
		if !confirm {
			return
		}
		newParent := ""
		if i := parentSel.SelectedIndex(); i > 0 && i < len(parentIDs) {
			newParent = parentIDs[i]
		}
		// The board may have changed while the dialog was open.
		if !u.board.CanSetParent(p.ID, newParent) {
			showErr(errors.New("that parent project is gone or would make a project its own sub-project"), u.win)
			return
		}
		p.Name = strings.TrimSpace(nameE.Text)
		p.Color = chosen
		p.ParentID = newParent
		if isNew {
			p.ID = newID()
			u.board.Projects = append(u.board.Projects, p)
		}
		u.save()
		u.refresh()
		if isNew {
			u.revealNewProject(p) // on the graph: show its new node
		}
	}, u.win)
	d.Resize(fyne.NewSize(520, 0))
	modals.show(d)
	u.win.Canvas().Focus(nameE)
}

// agentWhereOptions are the choices for Settings.AgentInOSTerminal.
var agentWhereOptions = []string{
	"A new tab of the component's terminal page",
	"An OS terminal (agent terminal command)",
}

// graphLayoutOptions are the choices for Settings.GraphAbsolute.
var graphLayoutOptions = []string{
	"Automatic: nodes arrange themselves",
	"Absolute: nodes stay where you put them",
}

func (u *ui) settingsDialog() {
	s := &u.board.Settings
	filesE := newEscEntry()
	filesE.SetText(s.FilesCmd)
	termE := newEscEntry()
	termE.SetText(s.TerminalCmd)
	labelE := newEscEntry()
	labelE.SetText(s.CustomLabel)
	customE := newEscEntry()
	customE.SetText(s.CustomCmd)
	agentE := newEscEntry()
	agentE.SetText(s.AgentCmd)
	agentE.SetPlaceHolder(defaultAgentCmd)
	extraE := widget.NewMultiLineEntry()
	extraE.SetText(s.ExtraContext)
	extraE.SetPlaceHolder("e.g. never install an npm package")
	extraE.SetMinRowsVisible(4)
	extraE.Wrapping = fyne.TextWrapWord
	agentTermE := newEscEntry()
	agentTermE.SetText(s.AgentTerminalCmd)
	agentTermE.SetPlaceHolder(defaultAgentTerminalCmd)
	agentWhere := newEscSelect(agentWhereOptions)
	agentWhere.SetSelectedIndex(0)
	if s.AgentInOSTerminal {
		agentWhere.SetSelectedIndex(1)
	}
	agentModels := u.agentModelSettings()
	// Text size and colour theme: applied live while changing, saved on
	// Save, undone on Cancel.
	origZoom := textZoom(u.app)
	zoom := origZoom
	origTheme := themeName(u.app)
	themeSel := newEscSelect(themeLabels)
	themeSel.SetSelectedIndex(themeIndex(origTheme))
	chosenTheme := func() string { return themeNames[max(0, themeSel.SelectedIndex())] }
	zoomLbl := widget.NewLabel(zoomText(zoom))
	var d *formDialog
	setZoom := func(z float64) {
		z = clampZoom(z)
		if math.Abs(z-zoom) < 1e-9 {
			return
		}
		zoom = z
		zoomLbl.SetText(zoomText(z))
		applyTheme(u.app, z, chosenTheme())
		u.refreshGrid()
		if d != nil {
			d.Resize(fyne.NewSize(640, 0)) // grow to fit the new text size
		}
	}
	slider := newEscSlider(textZoomMin, textZoomMax)
	slider.Step = textZoomStep
	slider.SetValue(zoom)
	slider.OnChanged = setZoom
	reset := newButton("Reset", func() { slider.SetValue(textZoomDefault) })
	reset.Importance = widget.LowImportance
	zoomRow := container.NewBorder(nil, nil, nil, container.NewHBox(zoomLbl, reset), slider)
	themeSel.OnChanged = func(string) {
		applyTheme(u.app, zoom, chosenTheme())
		u.refresh()
	}

	graphSel := newEscSelect(graphLayoutOptions)
	graphSel.SetSelectedIndex(0)
	if s.GraphAbsolute {
		graphSel.SetSelectedIndex(1)
	}

	colourSel := newEscSelect(projectColourOptions)
	colourSel.SetSelectedIndex(0)
	if projectColourMode(u.app) == projectColourPage {
		colourSel.SetSelectedIndex(1)
	}

	help := widget.NewLabel("Defaults used by every component that doesn't override them.\nRun with sh -c in the component directory; $COMP_PATH and $PWD are set to its path.\nAgents (A in a component's actions) run the agent command with the agent task's text as its last argument; the agent terminal command gets that command line as \"$@\" (and the text as $AGENT_TASK).\nAgent models are offered when an agent starts, one per line as \"Label = id\"; efforts are lowest first, comma separated; \"default\" passes no flag, and blank means the built-in lists.\nFile: " + u.board.path)
	help.Importance = widget.LowImportance
	help.Wrapping = fyne.TextWrapWord

	d = newFormDialog("Settings", "Save", "Cancel", append(append([]*widget.FormItem{
		widget.NewFormItem("Theme", themeSel),
		widget.NewFormItem("Text size", zoomRow),
		widget.NewFormItem("Project colour on", colourSel),
		widget.NewFormItem("Graph layout", graphSel),
		widget.NewFormItem("Files command", filesE),
		widget.NewFormItem("Terminal command", termE),
		widget.NewFormItem("Custom label", labelE),
		widget.NewFormItem("Custom command", customE),
		widget.NewFormItem("Agent command", agentE),
		widget.NewFormItem("Start agents in", agentWhere),
		widget.NewFormItem("Agent terminal command", agentTermE),
		widget.NewFormItem("Extra context", extraE),
	}, agentModels.items...), widget.NewFormItem("", help)), func(confirm bool) {
		if !confirm {
			if zoom != origZoom || chosenTheme() != origTheme {
				applyTheme(u.app, origZoom, origTheme)
				u.refresh()
			}
			return
		}
		u.app.Preferences().SetFloat(textZoomPref, zoom)
		u.app.Preferences().SetString(themePref, chosenTheme())
		mode := projectColourHeader
		if colourSel.SelectedIndex() == 1 {
			mode = projectColourPage
		}
		u.app.Preferences().SetString(projectColourPref, mode)
		s.FilesCmd = strings.TrimSpace(filesE.Text)
		s.TerminalCmd = strings.TrimSpace(termE.Text)
		s.CustomLabel = strings.TrimSpace(labelE.Text)
		s.CustomCmd = strings.TrimSpace(customE.Text)
		s.AgentCmd = strings.TrimSpace(agentE.Text)
		s.AgentTerminalCmd = strings.TrimSpace(agentTermE.Text)
		s.ExtraContext = strings.TrimSpace(extraE.Text)
		s.AgentInOSTerminal = agentWhere.SelectedIndex() == 1
		agentModels.save()
		if abs := graphSel.SelectedIndex() == 1; abs != s.GraphAbsolute {
			s.GraphAbsolute = abs
			u.graph.SetAbsolute(abs)
		}
		u.save()
		u.refresh()
	}, u.win)
	d.Resize(fyne.NewSize(640, 0))
	modals.show(d)
}

// zoomText shows a zoom as a percentage of Fyne's stock text size.
func zoomText(z float64) string { return fmt.Sprintf("%3.0f%%", z*100) }

// bigDialogSize scales a dialog size designed for the default zoom to the
// current one, without outgrowing the window.
func (u *ui) bigDialogSize(want fyne.Size) fyne.Size {
	k := relTextScale() / textZoomDefault
	want = fyne.NewSize(want.Width*k, want.Height*k)
	if win := u.win.Canvas().Size(); win.Width > 0 && win.Height > 0 {
		want = want.Min(fyne.NewSize(win.Width*0.95, win.Height*0.95))
	}
	return want
}

func (u *ui) deleteProject(p *Project) {
	showConfirm("Delete project",
		fmt.Sprintf("Delete project %q?\nIts components stay on the board, unassigned.", p.Name),
		func(ok bool) {
			if !ok {
				return
			}
			u.board.RemoveProject(p.ID)
			u.save()
			u.refresh()
		}, u.win)
}

func (u *ui) deleteComponent(c *Component) {
	showConfirm("Remove component",
		fmt.Sprintf("Remove %q from the board?\n(Nothing on disk is touched.)", c.Name),
		func(ok bool) {
			if ok {
				u.removeComponent(c)
			}
		}, u.win)
}

// removeComponent takes c off the board without asking (the graph's action
// bar and the actions grid ask in place first). Nothing on disk is touched.
func (u *ui) removeComponent(c *Component) {
	daemons.stopComponent(c.ID) // its daemon specs go with its context
	u.board.RemoveComponent(c.ID)
	u.save()
	u.refresh()
}

// --------------------------------------------------------------- helpers

func expandPath(s string) string {
	s = strings.TrimSpace(s)
	if s == "~" || strings.HasPrefix(s, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			s = filepath.Join(home, s[1:])
		}
	}
	if s == "" {
		return ""
	}
	if abs, err := filepath.Abs(s); err == nil {
		s = abs
	}
	return s
}

func shorten(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func parseHex(s string) color.NRGBA {
	var r, g, b uint8
	if _, err := fmt.Sscanf(strings.TrimPrefix(s, "#"), "%02x%02x%02x", &r, &g, &b); err != nil {
		return color.NRGBA{0x90, 0xa4, 0xae, 0xff}
	}
	return color.NRGBA{r, g, b, 0xff}
}

func toHex(c color.Color) string {
	n := color.NRGBAModel.Convert(c).(color.NRGBA)
	return fmt.Sprintf("#%02x%02x%02x", n.R, n.G, n.B)
}

func withAlpha(c color.NRGBA, a uint8) color.NRGBA {
	c.A = a
	return c
}
