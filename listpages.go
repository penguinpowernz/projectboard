package main

import (
	"fmt"
	"image/color"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The item pages (task 65) each show one kind of context item (tasks,
// agent tasks, research tasks or reminders) from every component and
// project on the board in one table, with the project and component each
// is in, in the project's colour. Ticking, editing and removing an item
// work as in the context drawer; clicking a row shows its owner's context
// in the drawer and double-clicking opens the owner's page.
//
// The terminals page (task 66) lists every component terminal running in
// tmux with its component and project, what it is running and when it was
// last active, newest first. It is listed again every few seconds while
// shown.

const (
	viewTasks      = "tasks"
	viewAgentTasks = "agenttasks"
	viewResearch   = "research"
	viewReminders  = "reminders"
	viewTerminals  = "terminals"

	itemsHideDonePref = "itemsHideDone" // item pages hide ticked-off items
)

// itemViews are the item pages, with the ctxSections key of the section
// each shows.
var itemViews = []struct {
	view  string
	title string
	key   rune
}{
	{viewTasks, "Tasks", 'k'},
	{viewAgentTasks, "Agent tasks", 'a'},
	{viewResearch, "Research tasks", 'x'},
	{viewReminders, "Reminders", 'm'},
}

// isItemView reports whether v is one of the item pages.
func isItemView(v string) bool {
	for _, iv := range itemViews {
		if iv.view == v {
			return true
		}
	}
	return false
}

// itemsPage is one item page.
type itemsPage struct {
	view    string
	section *ctxSection
	pane    *fyne.Container
	title   *widget.Label
	filter  *widget.Entry
	hide    *widget.Check
	rows    *fyne.Container
	empty   *widget.Label
	cols    []float32 // column widths, see itemColumns
}

// itemRow is one item and whose it is, for an item page.
type itemRow struct {
	key  string // context key, "c:<id>" or "p:<id>"
	item *ContextItem
	proj *Project   // nil if none
	comp *Component // nil for a project's own item
}

// itemColumns are the item table's column widths, as fractions: the item
// (with its tick box and buttons), the project and the component.
var itemColumns = []float32{0.56, 0.22, 0.22}

// agentTaskColumns are the agent tasks page's column widths: the task's
// text gets more room there, as the project column holds only the direct
// parent project (task 71).
var agentTaskColumns = []float32{0.7, 0.15, 0.15}

// pageColumns are the column widths of item page view.
func pageColumns(view string) []float32 {
	if view == viewAgentTasks {
		return agentTaskColumns
	}
	return itemColumns
}

func (u *ui) buildItemPages() map[string]*itemsPage {
	pages := map[string]*itemsPage{}
	for _, iv := range itemViews {
		var sec *ctxSection
		for _, s := range ctxSections() {
			if s.key == iv.key {
				sec = s
			}
		}
		p := &itemsPage{view: iv.view, section: sec, cols: pageColumns(iv.view)}
		p.title = widget.NewLabelWithStyle(iv.title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		p.filter = widget.NewEntry()
		p.filter.SetPlaceHolder("filter by text, project or component…")
		p.filter.OnChanged = func(string) { u.refreshItemsPage() }
		p.hide = widget.NewCheck("Hide done", func(on bool) {
			u.app.Preferences().SetBool(itemsHideDonePref, on)
			u.refreshItemsPage()
		})
		p.hide.Checked = u.app.Preferences().Bool(itemsHideDonePref)
		p.title.SizeName = theme.SizeNameSubHeadingText
		head := container.NewVBox(p.title, container.NewBorder(nil, nil, nil, p.hide, p.filter))

		bold := func(s string) fyne.CanvasObject {
			return widget.NewLabelWithStyle(s, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		}
		cols := container.New(&columnsLayout{widths: p.cols}, bold(sec.title), bold("Project"), bold("Component"))
		p.rows = container.NewVBox()
		p.empty = widget.NewLabel("")
		p.empty.Alignment = fyne.TextAlignCenter
		p.empty.Importance = widget.LowImportance
		hint := widget.NewLabel("click a row to show its context · double-click to open its page")
		hint.Importance = widget.LowImportance
		p.pane = container.NewBorder(container.NewVBox(container.NewPadded(head), cols, widget.NewSeparator()),
			hint, nil, nil, container.NewVScroll(container.NewVBox(p.rows, p.empty)))
		p.pane.Hide()
		pages[iv.view] = p
	}
	return pages
}

// itemRows lists every item of section s on the board: by project (in
// project tree order, unassigned last), a project's own items before its
// components', components by name, items in their own order.
func (u *ui) itemRows(s *ctxSection) []itemRow {
	order := map[string]int{}
	for i, tp := range u.board.ProjectTree() {
		order[tp.Project.ID] = i
	}
	projRank := func(p *Project) int {
		if p == nil {
			return len(order)
		}
		return order[p.ID]
	}
	type owner struct {
		key  string
		proj *Project
		comp *Component
	}
	var owners []owner
	for _, p := range u.board.Projects {
		owners = append(owners, owner{key: "p:" + p.ID, proj: p})
	}
	for _, c := range u.board.Components {
		owners = append(owners, owner{key: "c:" + c.ID, proj: u.board.Project(c.ProjectID), comp: c})
	}
	sort.SliceStable(owners, func(i, j int) bool {
		a, b := owners[i], owners[j]
		if ra, rb := projRank(a.proj), projRank(b.proj); ra != rb {
			return ra < rb
		}
		if (a.comp == nil) != (b.comp == nil) {
			return a.comp == nil
		}
		if a.comp != nil {
			return strings.ToLower(componentTitle(a.comp)) < strings.ToLower(componentTitle(b.comp))
		}
		return false
	})
	var rows []itemRow
	for _, o := range owners {
		ctx := u.board.ContextFor(o.key)
		if ctx == nil {
			continue
		}
		for _, it := range *s.items(ctx) {
			rows = append(rows, itemRow{key: o.key, item: it, proj: o.proj, comp: o.comp})
		}
	}
	return rows
}

// matches reports whether the row's text, project or component holds
// every word of the filter, ignoring case.
func (u *ui) itemRowMatches(r itemRow, filter string) bool {
	hay := r.item.Text
	if r.proj != nil {
		hay += " " + strings.Join(u.board.ProjectPath(r.proj), " ")
	}
	if r.comp != nil {
		hay += " " + componentTitle(r.comp) + " " + r.comp.Path
	}
	hay = strings.ToLower(hay)
	for _, w := range strings.Fields(strings.ToLower(filter)) {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// refreshItemsPage redraws the item page being shown, if any.
func (u *ui) refreshItemsPage() {
	p := u.itemPages[u.view]
	if p == nil {
		return
	}
	all := u.itemRows(p.section)
	if p.view == viewAgentTasks {
		// done tasks at the bottom, most recently closed first
		sort.SliceStable(all, func(i, j int) bool {
			a, b := all[i].item, all[j].item
			if a.Done != b.Done {
				return !a.Done
			}
			return a.Done && a.ClosedAt > b.ClosedAt
		})
	}
	open := 0
	p.rows.Objects = p.rows.Objects[:0]
	for _, r := range all {
		if !r.item.Done {
			open++
		}
		if (p.hide.Checked && r.item.Done) || !u.itemRowMatches(r, p.filter.Text) {
			continue
		}
		p.rows.Add(u.itemRowView(p, r))
	}
	p.rows.Refresh()
	base := ""
	for _, iv := range itemViews {
		if iv.view == p.view {
			base = iv.title
		}
	}
	p.title.SetText(fmt.Sprintf("%s · %d open of %d", base, open, len(all)))
	switch {
	case len(all) == 0:
		p.empty.SetText(fmt.Sprintf("No %ss yet. Add them on a component's page or in the context drawer (Ctrl+/).", p.section.noun))
		p.empty.Show()
	case len(p.rows.Objects) == 0:
		p.empty.SetText("Nothing matches.")
		p.empty.Show()
	default:
		p.empty.Hide()
	}
}

// itemRowView is one row of an item page.
func (u *ui) itemRowView(p *itemsPage, r itemRow) fyne.CanvasObject {
	item := u.ctxItemRow(r.key, p.section, r.item, u.itemsChanged)
	var col color.Color
	projName := "—"
	if r.proj != nil {
		col = parseHex(r.proj.Color)
		if p.view == viewAgentTasks {
			projName = r.proj.Name // only the direct parent (task 71)
		} else {
			projName = strings.Join(u.board.ProjectPath(r.proj), " › ")
		}
	}
	compName := "(project)"
	if r.comp != nil {
		compName = componentTitle(r.comp)
	}
	if p.view == viewAgentTasks && r.comp != nil && !r.item.Done {
		item = container.NewBorder(nil, nil, u.agentPlayButton(r.comp, p.section, r.item), nil, item)
	}
	row := container.New(&columnsLayout{widths: p.cols}, item, colourChip(projName, col), colourChip(compName, col))
	key := r.key
	card := newDoubleTapCard(row, func() { u.openContextOwner(key) })
	card.onPress = func() { u.showContext(key, false) }
	return card
}

// agentPlayButton starts the configured agent on it in c's folder, as
// Enter does in the agent task picker (task 71). A project's own agent
// tasks have no folder to run in, so they get no button.
func (u *ui) agentPlayButton(c *Component, sec *ctxSection, it *ContextItem) *kbButton {
	compID := c.ID
	b := newIconButton("", theme.MediaPlayIcon(), func() {
		c := u.componentByID(compID)
		if c == nil || !ctxHasItem(u.board.ContextFor("c:"+compID), sec, it) || strings.TrimSpace(it.Text) == "" {
			return // removed meanwhile
		}
		u.startAgent(c, it)
	})
	b.Importance = widget.LowImportance
	return b
}

// itemsChanged saves the board after an item page changed an item and
// redraws everything that may show it.
func (u *ui) itemsChanged() {
	u.board.PruneContexts()
	u.save()
	u.refreshItemsPage()
	u.ctx.refresh()
	u.info.refresh()
}

// openContextOwner opens the page of the component or project whose
// context key is key.
func (u *ui) openContextOwner(key string) {
	if id, ok := strings.CutPrefix(key, "c:"); ok {
		if c := u.componentByID(id); c != nil {
			u.showInfoPage(c)
		}
		return
	}
	if id, ok := strings.CutPrefix(key, "p:"); ok {
		if p := u.board.Project(id); p != nil {
			u.showProjectPage(p)
		}
	}
}

// colourChip is a label on a rounded background in a project's colour (a
// plain background if col is nil, for no project).
func colourChip(text string, col color.Color) fyne.CanvasObject {
	lbl := widget.NewLabel(text)
	lbl.Truncation = fyne.TextTruncateEllipsis
	if col == nil {
		lbl.Importance = widget.LowImportance
		return lbl
	}
	c := color.NRGBAModel.Convert(col).(color.NRGBA)
	bg := canvas.NewRectangle(withAlpha(c, 0x55))
	bg.StrokeColor = c
	bg.StrokeWidth = 1.5
	bg.CornerRadius = 6
	return container.NewPadded(container.NewStack(bg, lbl))
}

// columnsLayout lays its objects out in a row, each given a fraction of
// the width (widths, in order); all are as tall as the tallest needs.
type columnsLayout struct{ widths []float32 }

func (l *columnsLayout) frac(i int) float32 {
	if i < len(l.widths) {
		return l.widths[i]
	}
	return 0
}

func (l *columnsLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	x := float32(0)
	for i, o := range objs {
		w := size.Width * l.frac(i)
		if i == len(objs)-1 {
			w = size.Width - x
		}
		o.Move(fyne.NewPos(x, 0))
		o.Resize(fyne.NewSize(w, size.Height))
		x += w
	}
}

func (l *columnsLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var w, h float32
	for _, o := range objs {
		m := o.MinSize()
		w += m.Width
		h = max(h, m.Height)
	}
	return fyne.NewSize(w, h)
}

// ------------------------------------------------------------ terminals

// terminalsRefresh is how often the terminals page lists tmux again.
const terminalsRefresh = 3 * time.Second

// terminalColumns: component, project, status, folder, last active, and
// the Open and Kill buttons.
var terminalColumns = []float32{0.2, 0.17, 0.17, 0.22, 0.1, 0.07, 0.07}

type terminalsPage struct {
	pane  *fyne.Container
	title *widget.Label
	rows  *fyne.Container
	empty *widget.Label
	stop  chan struct{} // closed to stop the polling, nil while stopped
	sig   string        // what the rows show, to redraw only on change

	// The rows' "last active" labels and times, updated in place
	// between redraws.
	agoLbls  []*widget.Label
	agoTimes []time.Time
}

func (u *ui) buildTerminalsPage() *terminalsPage {
	tp := &terminalsPage{}
	tp.title = widget.NewLabelWithStyle("Terminals", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	tp.title.SizeName = theme.SizeNameSubHeadingText
	refresh := newIconButton("Refresh", theme.ViewRefreshIcon(), func() { u.pollTerminals() })
	refresh.Importance = widget.LowImportance
	head := container.NewBorder(nil, nil, nil, refresh, tp.title)
	bold := func(s string) fyne.CanvasObject {
		return widget.NewLabelWithStyle(s, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	}
	cols := container.New(&columnsLayout{widths: terminalColumns}, bold("Component"), bold("Project"),
		bold("Status"), bold("Folder"), bold("Active"), layout.NewSpacer(), layout.NewSpacer())
	tp.rows = container.NewVBox()
	tp.empty = widget.NewLabel("No terminals running. Open one with t on a component's actions.")
	tp.empty.Alignment = fyne.TextAlignCenter
	tp.empty.Importance = widget.LowImportance
	hint := widget.NewLabel("newest activity first · double-click a row or Open to go to it · Ctrl+T for the searchable list")
	hint.Importance = widget.LowImportance
	tp.pane = container.NewBorder(container.NewVBox(container.NewPadded(head), cols, widget.NewSeparator()),
		hint, nil, nil, container.NewVScroll(container.NewVBox(tp.rows, tp.empty)))
	tp.pane.Hide()
	return tp
}

// startTerminalsPage lists the terminals now and every terminalsRefresh
// while the page is shown. tmux is run off the UI thread.
func (u *ui) startTerminalsPage() {
	tp := u.terms
	if tp.stop != nil {
		return
	}
	stop := make(chan struct{})
	tp.stop = stop
	tp.sig = ""
	u.pollTerminals()
	go func() {
		t := time.NewTicker(terminalsRefresh)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				u.pollTerminals()
			}
		}
	}()
}

// stopTerminalsPage stops the polling.
func (u *ui) stopTerminalsPage() {
	if tp := u.terms; tp != nil && tp.stop != nil {
		close(tp.stop)
		tp.stop = nil
	}
}

// pollTerminals lists tmux's panes in the background and shows them, if
// the page is still shown by then.
func (u *ui) pollTerminals() {
	go func() {
		panes := tmuxPanes()
		fyne.Do(func() {
			u.setTaskTerms(panes)
			if u.view == viewTerminals && u.terms.stop != nil {
				u.showTerminals(panes)
			}
		})
	}()
}

// sortTerminalsByActivity orders terminals most recently active first;
// ties (and unknown times) keep their order.
func sortTerminalsByActivity(terms []runningTerminal) {
	sort.SliceStable(terms, func(i, j int) bool { return terms[i].Active.After(terms[j].Active) })
}

// showTerminals redraws the page's rows from panes, if they changed.
func (u *ui) showTerminals(panes []tmuxPane) {
	tp := u.terms
	terms := u.runningTerminalsFrom(panes)
	sortTerminalsByActivity(terms)
	now := time.Now()
	var sig strings.Builder
	for _, r := range terms {
		fmt.Fprintf(&sig, "%s|%s|%s|%s|%v|%s\n", r.Session, componentTitle(r.Comp), r.Comp.ProjectID,
			r.Command, r.Tab != nil, r.PWD)
	}
	for _, p := range u.board.Projects { // names and colours
		fmt.Fprintf(&sig, "%s|%s|%s|%s\n", p.ID, p.Name, p.Color, p.ParentID)
	}
	if sig.String() == tp.sig {
		// Same rows in the same order: only the times move on.
		for i, r := range terms {
			if i < len(tp.agoLbls) {
				tp.agoTimes[i] = r.Active
				tp.agoLbls[i].SetText(agoText(now, r.Active))
			}
		}
		return
	}
	tp.sig = sig.String()
	running := 0
	tp.rows.Objects = tp.rows.Objects[:0]
	tp.agoLbls, tp.agoTimes = tp.agoLbls[:0], tp.agoTimes[:0]
	for _, r := range terms {
		if !isShellCommand(r.Command) {
			running++
		}
		row, ago := u.terminalRowView(r, now)
		tp.rows.Add(row)
		tp.agoLbls = append(tp.agoLbls, ago)
		tp.agoTimes = append(tp.agoTimes, r.Active)
	}
	tp.rows.Refresh()
	tp.title.SetText(fmt.Sprintf("Terminals · %d running something of %d", running, len(terms)))
	showIf(tp.empty, len(terms) == 0)
}

// terminalRowView is one row of the terminals page.
// It returns the row and its "last active" label.
func (u *ui) terminalRowView(r runningTerminal, now time.Time) (fyne.CanvasObject, *widget.Label) {
	var col color.Color
	projName := "—"
	if p := u.board.Project(r.Comp.ProjectID); p != nil {
		col = parseHex(p.Color)
		projName = strings.Join(u.board.ProjectPath(p), " › ")
	}
	status := widget.NewLabel("")
	status.Truncation = fyne.TextTruncateEllipsis
	if isShellCommand(r.Command) {
		status.SetText("idle")
		status.Importance = widget.LowImportance
	} else {
		status.SetText("running " + r.Command)
		status.Importance = widget.SuccessImportance
	}
	if r.Tab == nil {
		status.SetText(status.Text + " · not open")
	}
	where := NewPathLabel(tildePath(r.PWD))
	active := widget.NewLabel(agoText(now, r.Active))
	compID, session := r.Comp.ID, r.Session
	open := newIconButton("Open", theme.ComputerIcon(), func() { u.goToTerminal(compID, session) })
	open.Importance = widget.LowImportance
	var kill *kbButton
	kill = newIconButton("Kill", theme.DeleteIcon(), func() {
		// Asks in place, as Remove does on the graph (task 53).
		if kill.Text != armText {
			kill.Importance = widget.DangerImportance
			kill.SetText(armText)
			return
		}
		u.killTerminal(session)
		u.terms.sig = ""
		u.pollTerminals()
	})
	kill.Importance = widget.LowImportance
	name := fmt.Sprintf("%s #%d", componentTitle(r.Comp), r.N)
	row := container.New(&columnsLayout{widths: terminalColumns}, colourChip(name, col), colourChip(projName, col),
		status, where, active, open, kill)
	return newDoubleTapCard(row, func() { u.goToTerminal(compID, session) }), active
}

// agoText says how long before now t was, e.g. "now", "42s", "5m",
// "3h" or "2d"; "?" if t is unknown.
func agoText(now, t time.Time) string {
	if t.IsZero() {
		return "?"
	}
	d := now.Sub(t)
	switch {
	case d < 5*time.Second:
		return "now"
	case d < time.Minute:
		return fmt.Sprintf("%ds ago", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
}
