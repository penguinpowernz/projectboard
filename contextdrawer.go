package main

import (
	"fmt"
	"image/color"
	"log"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The context drawer is a pane on the right of the window (Ctrl+/ shows and
// hides it) holding notes, tasks, agent tasks, research tasks, reminders and
// a freeform markdown wiki page for one project or component. Each part is
// a collapsible section.
//
// What it shows follows what was last picked: the project on the project
// page (or picked in the sidebar), a card once one is clicked, or a node on
// the graph once it is selected (which also pops the drawer out).
//
// Everything is kept in the board file (Board.Contexts), keyed like the
// graph's node ids: "p:<project id>" or "c:<component id>".

const contextDrawerPref = "contextDrawer" // drawer shown, kept across restarts

// wikiSaveDelay is how long typing in the wiki must pause before it is
// saved; it is also saved when the wiki loses focus and on quit.
const wikiSaveDelay = 800 * time.Millisecond

// ctxSection is one list section of the drawer.
type ctxSection struct {
	title     string
	noun      string // for "Add <noun>…"
	checkable bool   // items can be ticked off
	items     func(c *Context) *[]*ContextItem

	acc  *widget.AccordionItem
	list *fyne.Container // the item rows
	add  *drawerEntry    // new item box
}

type contextDrawer struct {
	u   *ui
	key string // whose context is shown, "" for none

	pane   fyne.CanvasObject // the whole drawer, hidden while closed
	swatch *canvas.Rectangle
	title  *widget.Label
	empty  *fyne.Container // shown when there is nothing to show
	body   fyne.CanvasObject

	acc      *widget.Accordion
	sections []*ctxSection

	wiki        *wikiEntry
	wikiPreview *widget.RichText
	wikiPrevBtn *kbButton
	wikiStack   *fyne.Container
	loading     bool // setting the wiki text, not the user typing
	dirty       bool // wiki edited since last save
	saveTimer   *time.Timer
}

func (u *ui) buildContextDrawer() *contextDrawer {
	d := &contextDrawer{u: u}
	d.sections = []*ctxSection{
		{title: "Notes", noun: "note", items: func(c *Context) *[]*ContextItem { return &c.Notes }},
		{title: "Tasks", noun: "task", checkable: true, items: func(c *Context) *[]*ContextItem { return &c.Tasks }},
		{title: "Agent tasks", noun: "agent task", checkable: true, items: func(c *Context) *[]*ContextItem { return &c.AgentTasks }},
		{title: "Research", noun: "research task", checkable: true, items: func(c *Context) *[]*ContextItem { return &c.Research }},
		{title: "Reminders", noun: "reminder", checkable: true, items: func(c *Context) *[]*ContextItem { return &c.Reminders }},
	}

	d.acc = widget.NewAccordion()
	d.acc.MultiOpen = true
	for _, s := range d.sections {
		s := s
		s.list = container.NewVBox()
		s.add = newDrawerEntry(d)
		s.add.SetPlaceHolder("Add " + s.noun + "…")
		s.add.OnSubmitted = func(text string) {
			if d.addItem(s, text) {
				s.add.SetText("")
			}
		}
		s.acc = widget.NewAccordionItem(s.title, container.NewVBox(s.list, s.add))
		d.acc.Append(s.acc)
	}

	d.wiki = newWikiEntry(d)
	d.wiki.SetPlaceHolder("Freeform notes, in markdown…")
	d.wiki.OnChanged = func(string) { d.wikiChanged() }
	d.wikiPreview = widget.NewRichText()
	d.wikiPreview.Wrapping = fyne.TextWrapWord
	d.wikiPreview.Hide()
	d.wikiPrevBtn = newIconButton("Preview", theme.VisibilityIcon(), d.toggleWikiPreview)
	d.wikiPrevBtn.Importance = widget.LowImportance
	d.wikiStack = container.NewStack(d.wiki, d.wikiPreview)
	wikiBox := container.NewBorder(container.NewHBox(d.wikiPrevBtn), nil, nil, nil, d.wikiStack)
	d.acc.Append(widget.NewAccordionItem("Wiki page", wikiBox))
	for i := range d.acc.Items {
		d.acc.Open(i)
	}

	d.swatch = canvas.NewRectangle(color.Transparent)
	d.swatch.CornerRadius = 4
	d.swatch.SetMinSize(fyne.NewSize(14, 14))
	d.title = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	d.title.Truncation = fyne.TextTruncateEllipsis
	closeBtn := newIconButton("", theme.CancelIcon(), u.toggleContextDrawer)
	closeBtn.Importance = widget.LowImportance
	header := container.NewBorder(nil, nil, container.NewCenter(d.swatch), closeBtn, d.title)

	hint := widget.NewLabel("Pick a project, click a card or select a graph node to see its context.")
	hint.Wrapping = fyne.TextWrapWord
	hint.Alignment = fyne.TextAlignCenter
	hint.Importance = widget.LowImportance
	d.empty = container.NewCenter(hint)
	d.body = container.NewVScroll(d.acc)

	d.pane = container.NewBorder(container.NewPadded(header), nil, nil, nil, container.NewStack(d.body, d.empty))
	return d
}

// hasFocus reports whether something in the drawer has the keyboard.
func (d *contextDrawer) hasFocus() bool {
	f := d.u.win.Canvas().Focused()
	if f == nil {
		return false
	}
	if f == fyne.Focusable(d.wiki) {
		return true
	}
	for _, s := range d.sections {
		if f == fyne.Focusable(s.add) {
			return true
		}
	}
	return false
}

// ctx returns the shown context, or nil if there is none yet.
func (d *contextDrawer) ctx() *Context { return d.u.board.ContextFor(d.key) }

// valid reports whether the drawer shows something that is on the board.
func (d *contextDrawer) valid() bool { return d.key != "" && d.u.board.hasContextOwner(d.key) }

// show switches the drawer to key's context.
func (d *contextDrawer) show(key string) {
	if key == d.key {
		d.refresh()
		return
	}
	d.flush() // the wiki edits belong to the old key
	d.key = key
	d.wikiPreview.Hide()
	d.wiki.Show()
	d.wikiPrevBtn.SetText("Preview")
	d.refresh()
}

// refresh redraws the drawer from the board, e.g. after a rename or delete.
func (d *contextDrawer) refresh() {
	if !d.valid() {
		d.key = ""
		d.title.SetText("No context")
		d.swatch.FillColor = color.Transparent
		d.swatch.Refresh()
		d.body.Hide()
		d.empty.Show()
		return
	}
	d.empty.Hide()
	d.body.Show()
	d.showTitle()
	c := d.ctx()
	for _, s := range d.sections {
		var items []*ContextItem
		if c != nil {
			items = *s.items(c)
		}
		s.acc.Title = sectionTitle(s, items)
		s.list.Objects = s.list.Objects[:0]
		for _, it := range items {
			s.list.Add(d.itemRow(s, it))
		}
		s.list.Refresh()
	}
	wiki := ""
	if c != nil {
		wiki = c.Wiki
	}
	if d.wiki.Text != wiki {
		d.loading = true
		d.wiki.SetText(wiki)
		d.loading = false
	}
	if d.wikiPreview.Visible() {
		d.wikiPreview.ParseMarkdown(wiki)
	}
	d.acc.Refresh()
}

// showTitle names the project or component shown.
func (d *contextDrawer) showTitle() {
	b := d.u.board
	id := d.key[2:]
	d.swatch.FillColor = color.Transparent
	switch d.key[0] {
	case 'p':
		if p := b.Project(id); p != nil {
			d.title.SetText(strings.Join(b.ProjectPath(p), " › "))
			d.swatch.FillColor = parseHex(p.Color)
		}
	case 'c':
		for _, c := range b.Components {
			if c.ID == id {
				d.title.SetText(componentTitle(c))
				if p := b.Project(c.ProjectID); p != nil {
					d.swatch.FillColor = parseHex(p.Color)
				}
			}
		}
	}
	d.swatch.Refresh()
}

// sectionTitle is a section's heading with how many items are in it (and,
// for checkable ones, how many are still open).
func sectionTitle(s *ctxSection, items []*ContextItem) string {
	if len(items) == 0 {
		return s.title
	}
	if !s.checkable {
		return fmt.Sprintf("%s (%d)", s.title, len(items))
	}
	open := 0
	for _, it := range items {
		if !it.Done {
			open++
		}
	}
	return fmt.Sprintf("%s (%d/%d)", s.title, open, len(items))
}

// itemRow is one item: a tick box for checkable sections, its text, and
// edit and delete buttons.
func (d *contextDrawer) itemRow(s *ctxSection, it *ContextItem) fyne.CanvasObject {
	key := d.key
	lbl := widget.NewLabel(it.Text)
	lbl.Wrapping = fyne.TextWrapWord
	if it.Done {
		lbl.Importance = widget.LowImportance
	}
	edit := newIconButton("", theme.DocumentCreateIcon(), func() { d.editItem(key, s, it) })
	edit.Importance = widget.LowImportance
	del := newIconButton("", theme.DeleteIcon(), func() { d.removeItem(key, s, it) })
	del.Importance = widget.LowImportance
	var left fyne.CanvasObject
	if s.checkable {
		chk := widget.NewCheck("", nil)
		chk.SetChecked(it.Done)
		chk.OnChanged = func(on bool) {
			if !d.u.board.hasContextOwner(key) {
				return
			}
			it.Done = on
			d.changed()
		}
		left = chk
	}
	return container.NewBorder(nil, nil, left, container.NewHBox(edit, del), lbl)
}

// addItem adds text to section s of the shown context, reporting whether
// it did.
func (d *contextDrawer) addItem(s *ctxSection, text string) bool {
	text = strings.TrimSpace(text)
	if text == "" || !d.valid() {
		return false
	}
	items := s.items(d.u.board.EnsureContext(d.key))
	*items = append(*items, &ContextItem{ID: newID(), Text: text})
	d.changed()
	return true
}

// editItem changes an item's text in a dialog.
func (d *contextDrawer) editItem(key string, s *ctxSection, it *ContextItem) {
	e := newEscEntry()
	e.SetText(it.Text)
	e.Validator = func(t string) error {
		if strings.TrimSpace(t) == "" {
			return fmt.Errorf("text required")
		}
		return nil
	}
	var dlg *formDialog
	dlg = newFormDialog("Edit "+s.noun, "Save", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Text", newLargeField(d.u.app, e)),
	}, func(ok bool) {
		if !ok || !d.u.board.hasContextOwner(key) {
			return
		}
		it.Text = strings.TrimSpace(e.Text)
		d.changed()
	}, d.u.win)
	e.OnSubmitted = func(string) { dlg.Submit() }
	dlg.Resize(d.u.bigDialogSize(fyne.NewSize(560, 0)))
	modals.show(dlg)
	d.u.win.Canvas().Focus(e)
}

// removeItem deletes an item from key's context.
func (d *contextDrawer) removeItem(key string, s *ctxSection, it *ContextItem) {
	c := d.u.board.ContextFor(key)
	if c == nil {
		return
	}
	items := s.items(c)
	out := (*items)[:0]
	for _, o := range *items {
		if o != it {
			out = append(out, o)
		}
	}
	// Clear the tail so the dropped item isn't kept alive by the array.
	for i := len(out); i < len(*items); i++ {
		(*items)[i] = nil
	}
	*items = out
	d.changed()
}

// changed saves the board and redraws the drawer after a list edit.
func (d *contextDrawer) changed() {
	d.flush()
	d.save()
	d.refresh()
}

func (d *contextDrawer) save() {
	d.u.board.PruneContexts()
	d.u.save()
}

// wikiChanged keeps the typed wiki text and saves it once typing pauses.
func (d *contextDrawer) wikiChanged() {
	if d.loading || !d.valid() {
		return
	}
	d.u.board.EnsureContext(d.key).Wiki = d.wiki.Text
	d.dirty = true
	if d.saveTimer != nil {
		d.saveTimer.Stop()
	}
	d.saveTimer = time.AfterFunc(wikiSaveDelay, func() { fyne.Do(d.flush) })
}

// flush saves wiki edits not yet saved.
func (d *contextDrawer) flush() {
	if d.saveTimer != nil {
		d.saveTimer.Stop()
		d.saveTimer = nil
	}
	if !d.dirty {
		return
	}
	d.dirty = false
	d.save()
}

// saveOnExit saves pending wiki edits once the app has stopped, when error
// dialogs can no longer be shown.
func (d *contextDrawer) saveOnExit() {
	if d.saveTimer != nil {
		d.saveTimer.Stop()
		d.saveTimer = nil
	}
	if !d.dirty {
		return
	}
	d.dirty = false
	d.u.board.PruneContexts()
	if err := d.u.board.Save(); err != nil {
		log.Printf("saving board: %v", err)
	}
}

// toggleWikiPreview switches the wiki between editing and rendered markdown.
func (d *contextDrawer) toggleWikiPreview() {
	if d.wikiPreview.Visible() {
		d.wikiPreview.Hide()
		d.wiki.Show()
		d.wikiPrevBtn.SetText("Preview")
		d.u.win.Canvas().Focus(d.wiki)
		return
	}
	d.flush()
	d.wikiPreview.ParseMarkdown(d.wiki.Text)
	d.wiki.Hide()
	d.wikiPreview.Show()
	d.wikiPrevBtn.SetText("Edit")
}

// --------------------------------------------------------------- ui glue

// toggleContextDrawer (Ctrl+/) shows or hides the context drawer.
func (u *ui) toggleContextDrawer() {
	u.setContextDrawer(!u.ctx.pane.Visible())
}

// setContextDrawer shows or hides the drawer, remembering the choice.
func (u *ui) setContextDrawer(show bool) {
	if show == u.ctx.pane.Visible() {
		return
	}
	if show {
		u.ctx.refresh()
		u.ctx.pane.Show()
	} else {
		u.ctx.flush()
		if u.ctx.hasFocus() {
			u.win.Canvas().Unfocus()
		}
		u.ctx.pane.Hide()
	}
	u.app.Preferences().SetBool(contextDrawerPref, show)
	u.ctxSplit.Refresh()
}

// showContext points the drawer at key ("p:<id>" or "c:<id>"); popOut
// also opens the drawer if it is closed.
func (u *ui) showContext(key string, popOut bool) {
	u.ctx.show(key)
	if popOut {
		u.setContextDrawer(true)
	}
}

// graphSelected shows the context of a node just selected on the graph.
// A closed drawer pops out only once the double-click delay has passed
// with the node still selected: opening it narrows the graph, which moves
// the nodes, so doing it at once would make a double-click miss.
func (u *ui) graphSelected(n *gnode) {
	u.ctx.show(n.id)
	if u.ctx.pane.Visible() {
		return
	}
	time.AfterFunc(doubleTapDelay()+50*time.Millisecond, func() {
		fyne.Do(func() {
			if u.view == viewGraph && u.graph.sel == n {
				u.setContextDrawer(true)
			}
		})
	})
}

// ------------------------------------------------------------- widgets

// drawerEntry is a one-line entry in the drawer. Ctrl+/ still toggles the
// drawer while it has focus.
type drawerEntry struct {
	widget.Entry
	d *contextDrawer
}

func newDrawerEntry(d *contextDrawer) *drawerEntry {
	e := &drawerEntry{d: d}
	e.Wrapping = fyne.TextWrap(fyne.TextTruncateClip) // as widget.NewEntry
	e.ExtendBaseWidget(e)
	return e
}

func (e *drawerEntry) TypedShortcut(s fyne.Shortcut) {
	if isDrawerShortcut(s) {
		e.d.u.toggleContextDrawer()
		return
	}
	e.Entry.TypedShortcut(s)
}

// wikiEntry is the multi-line wiki box. It saves when it loses focus.
type wikiEntry struct {
	widget.Entry
	d *contextDrawer
}

func newWikiEntry(d *contextDrawer) *wikiEntry {
	e := &wikiEntry{d: d}
	e.MultiLine = true
	e.Wrapping = fyne.TextWrapWord
	e.SetMinRowsVisible(12)
	e.ExtendBaseWidget(e)
	return e
}

func (e *wikiEntry) FocusLost() {
	e.Entry.FocusLost()
	e.d.flush()
}

func (e *wikiEntry) TypedShortcut(s fyne.Shortcut) {
	if isDrawerShortcut(s) {
		e.d.u.toggleContextDrawer()
		return
	}
	e.Entry.TypedShortcut(s)
}

// isDrawerShortcut reports whether s is Ctrl+/.
func isDrawerShortcut(s fyne.Shortcut) bool {
	cs, ok := s.(*desktop.CustomShortcut)
	return ok && cs.KeyName == fyne.KeySlash && cs.Modifier == fyne.KeyModifierShortcutDefault
}

// A single click on a card runs its onPress on mouse release, straight
// away: as the card is DoubleTappable, Fyne would hold a Tapped back for
// the double-click delay.
func (d *doubleTapCard) MouseDown(*desktop.MouseEvent) {}

func (d *doubleTapCard) MouseUp(ev *desktop.MouseEvent) {
	if ev.Button == desktop.MouseButtonPrimary && d.onPress != nil {
		d.onPress()
	}
}
