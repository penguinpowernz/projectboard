package main

import (
	"fmt"
	"image/color"
	"log"
	"strings"
	"time"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The context drawer is a pane on the right of the window (Ctrl+/ shows and
// hides it) holding notes, tasks, agent tasks, research tasks, reminders and
// a freeform markdown wiki page for one project or component, and for a
// component the component modules (git and moduleFactories'). Each part is
// a collapsible section (sections.go) that can be moved while closed.
//
// What it shows follows what was last picked: the project on the project
// page (or picked in the sidebar), a card once one is clicked, or a node on
// the graph once it is selected.
//
// Whether it is open is the user's choice alone (Ctrl+/ or its close
// button), kept across restarts: picking things, changing pages and opening
// dialogs never open or close it. The one exception is a context hotkey
// typed on an action grid while it is closed: it peeks out for the add and
// closes again after (see ctxHotkey), without changing the saved choice.
//
// Everything is kept in the board file (Board.Contexts), keyed like the
// graph's node ids: "p:<project id>" or "c:<component id>".

const contextDrawerPref = "contextDrawer" // drawer shown, kept across restarts

// wikiSaveDelay is how long typing in the wiki must pause before it is
// saved; it is also saved when the wiki loses focus and on quit.
const wikiSaveDelay = 800 * time.Millisecond

// ctxSection is one list section of the drawer.
type ctxSection struct {
	id        string // stable, for the saved section order (sections.go)
	title     string
	noun      string // for "Add <noun>…"
	key       rune   // hotkey that starts adding one (see ctxSections)
	checkable bool   // items can be ticked off
	items     func(c *Context) *[]*ContextItem

	list *fyne.Container // the item rows
	add  *drawerEntry    // new item box
}

type contextDrawer struct {
	u   *ui
	key string // whose context is shown, "" for none

	pane   fyne.CanvasObject // the whole drawer, hidden while closed
	focus  *drawerFocus      // takes the keyboard for the add hotkeys
	keys   *fyne.Container   // hotkey hint, shown while focused
	scroll *container.Scroll
	swatch *canvas.Rectangle
	title  *widget.Label
	empty  *fyne.Container // shown when there is nothing to show
	body   fyne.CanvasObject

	list     *sectionList // all the sections, in the user's order
	sections []*ctxSection
	modules  []componentModule // shown while a component is

	wiki        *wikiEntry
	wikiPreview *widget.RichText
	wikiPrevBtn *kbButton
	wikiStack   *fyne.Container
	loading     bool // setting the wiki text, not the user typing
	dirty       bool // wiki edited since last save
	saveTimer   *time.Timer
	peek        bool // shown just for a context hotkey's add; not the user's choice
}

// ctxSections makes a fresh set of the context's list sections, in the
// drawer's order. The drawer and the component page (componentinfo.go)
// each have their own set, as each section holds its widgets.
//
// The sections' hotkeys (w note, k task, a agent task, x research,
// m reminder) are letters no action grid or graph action bar uses
// (componentKeyActions, projectKeyActions, folderActions), so those can
// pass them on to the drawer while they have the keyboard: see ctxHotkey.
func ctxSections() []*ctxSection {
	return []*ctxSection{
		{id: "notes", title: "Notes", noun: "note", key: 'w', items: func(c *Context) *[]*ContextItem { return &c.Notes }},
		{id: "tasks", title: "Tasks", noun: "task", key: 'k', checkable: true, items: func(c *Context) *[]*ContextItem { return &c.Tasks }},
		{id: "agent-tasks", title: "Agent tasks", noun: "agent task", key: 'a', checkable: true, items: func(c *Context) *[]*ContextItem { return &c.AgentTasks }},
		{id: "research", title: "Research", noun: "research task", key: 'x', checkable: true, items: func(c *Context) *[]*ContextItem { return &c.Research }},
		{id: "reminders", title: "Reminders", noun: "reminder", key: 'm', checkable: true, items: func(c *Context) *[]*ContextItem { return &c.Reminders }},
	}
}

// ctxKeys is the section hotkeys, lowercase, in the drawer's order.
var ctxKeys = func() []rune {
	var keys []rune
	for _, s := range ctxSections() {
		keys = append(keys, s.key)
	}
	return keys
}()

// isCtxHotkey reports whether r (in either case) adds to a context section.
func isCtxHotkey(r rune) bool {
	r = unicode.ToLower(r)
	for _, k := range ctxKeys {
		if k == r {
			return true
		}
	}
	return false
}

// ctxHotkeyHint lists the section hotkeys, e.g. "W note · K task · …",
// labelled like the action buttons' keys.
func ctxHotkeyHint() string {
	var parts []string
	for _, s := range ctxSections() {
		parts = append(parts, keyLabel(s.key)+" "+s.noun)
	}
	return strings.Join(parts, " · ")
}

// ctxHotkey is a context hotkey r typed while an action grid or the
// graph's action bar has the keyboard; key is whose actions those are
// ("" for none, e.g. a folder). It reports whether r was one.
//
// The caller closes its dialog first. With the component page shown (the
// drawer is hidden behind it) the page's own add box gets the cursor, if
// it shows key; otherwise the drawer switches to key's context (keeping
// what it shows when key is ""), and its add box for r's section gets the
// cursor. A closed drawer peeks out for this, closing again once the item
// is added or Escape leaves the box, and the user's open/closed choice is
// left as it was.
func (u *ui) ctxHotkey(key string, r rune) bool {
	if !isCtxHotkey(r) {
		return false
	}
	if u.info.visible() {
		if key == "" || key == u.info.key() {
			u.info.hotkey(r)
		}
		return true
	}
	if key != "" && u.board.hasContextOwner(key) {
		u.ctx.show(key)
	}
	if !u.ctx.valid() {
		return true // nothing to add to
	}
	if !u.ctx.pane.Visible() {
		u.showContextPane(true)
		u.ctx.peek = true
	}
	u.ctx.hotkey(r)
	return true
}

func (u *ui) buildContextDrawer() *contextDrawer {
	d := &contextDrawer{u: u}
	d.sections = ctxSections()
	d.list = newSectionList(u.app.Preferences(), "drawer", nil)

	// The component modules come first (git, then moduleFactories'), shown
	// only while a component is (refresh).
	d.modules = newComponentModules(u)
	for _, m := range d.modules {
		m := m
		d.list.add(m.ID(), m.Title(), m.Object(), nil)
		m.SetOnChanged(func() {
			d.list.setTitle(m.ID(), m.Title())
		})
	}

	for _, s := range d.sections {
		s := s
		s.list = container.NewVBox()
		s.add = newDrawerEntry(d)
		s.add.SetPlaceHolder(fmt.Sprintf("Add %s…  (%s)", s.noun, keyLabel(s.key)))
		s.add.OnSubmitted = func(text string) {
			if d.addItem(s, text) {
				s.add.SetText("")
				d.endPeek()
			}
		}
		d.list.add(s.id, s.title, container.NewVBox(s.list, s.add), nil)
	}

	d.wiki = newWikiEntry(d)
	d.wiki.SetPlaceHolder("Freeform notes, in markdown…")
	d.wiki.OnChanged = func(string) { d.wikiChanged() }
	d.wikiPreview = widget.NewRichText()
	d.wikiPreview.Wrapping = fyne.TextWrapWord
	d.wikiPreview.Hide()
	d.wikiPrevBtn = newIconButton("Preview", theme.VisibilityIcon(), d.toggleWikiPreview)
	d.wikiPrevBtn.Importance = widget.LowImportance
	d.wikiStack = container.NewStack(d.wiki, proseView(u.app, d.wikiPreview))
	wikiBox := container.NewBorder(container.NewHBox(d.wikiPrevBtn), nil, nil, nil, d.wikiStack)
	d.list.add("wiki", "Wiki page", wikiBox, nil)
	d.list.load()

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
	d.scroll = container.NewVScroll(d.list)
	d.body = d.scroll

	keyHint := widget.NewLabel(ctxHotkeyHint() + " · Esc to leave")
	keyHint.Wrapping = fyne.TextWrapWord
	keyHint.Importance = widget.LowImportance
	d.keys = container.NewVBox(keyHint)
	d.keys.Hide()

	// The focus widget sits behind everything: clicking any empty part of
	// the drawer gives it the keyboard, for the add hotkeys.
	d.focus = newDrawerFocus(d)
	d.pane = container.NewStack(d.focus, container.NewBorder(container.NewPadded(container.NewVBox(header, d.keys)), nil, nil, nil,
		container.NewStack(d.body, d.empty)))
	return d
}

// hasFocus reports whether something in the drawer has the keyboard.
func (d *contextDrawer) hasFocus() bool {
	f := d.u.win.Canvas().Focused()
	if f == nil {
		return false
	}
	if f == fyne.Focusable(d.wiki) || f == fyne.Focusable(d.focus) {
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
	if strings.HasPrefix(key, "c:") {
		d.u.setCurrentComp(key[2:])
	}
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
		d.showModules()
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
		d.list.setTitle(s.id, sectionTitle(s, items))
		s.list.Objects = s.list.Objects[:0]
		if s.key == 'a' {
			items = doneLast(items)
		}
		if s.id == "notes" {
			items = notesNewestFirst(items)
		}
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
		setSafeMarkdown(d.wikiPreview, wiki)
	}
	d.showModules()
}

// showModules shows the component modules' sections while a component is
// shown, loading it into them if the drawer is out, and hides them
// otherwise (a project has no folder).
func (d *contextDrawer) showModules() {
	var comp *Component
	if d.key != "" && d.key[0] == 'c' {
		comp = d.u.componentByID(d.key[2:])
	}
	for _, m := range d.modules {
		d.list.setShown(m.ID(), comp != nil)
		if comp == nil {
			continue
		}
		if d.pane.Visible() {
			m.Load(comp, false)
		}
		d.list.setTitle(m.ID(), m.Title())
	}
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

// itemRow is one item of the drawer's context. A component's agent tasks
// end with a blue play button that starts the agent on the task, asking
// first for the extra instructions (agentOptions), as Enter does in the
// agent task picker. Done tasks get no play button.
func (d *contextDrawer) itemRow(s *ctxSection, it *ContextItem) fyne.CanvasObject {
	row := d.u.ctxItemRow(d.key, s, it, d.changed)
	if s.key != 'a' || !strings.HasPrefix(d.key, "c:") || it.Done {
		return row
	}
	c := d.u.componentByID(strings.TrimPrefix(d.key, "c:"))
	if c == nil {
		return row
	}
	play := d.u.agentPlayButton(c, s, it)
	play.SetIcon(theme.NewPrimaryThemedResource(theme.MediaPlayIcon()))
	return container.NewBorder(nil, nil, nil, play, row)
}

// ctxItemRow is one item of key's context: a tick box for checkable
// sections, its text, and edit and delete buttons. changed runs after the
// item is edited, ticked or removed.
func (u *ui) ctxItemRow(key string, s *ctxSection, it *ContextItem, changed func()) fyne.CanvasObject {
	text := it.Text
	if sum := reminderSummary(it); sum != "" && s.id == "reminders" {
		text += "  (" + sum + ")"
	}
	lbl := widget.NewLabel(text)
	lbl.Wrapping = fyne.TextWrapWord
	if it.Done {
		lbl.Importance = widget.LowImportance
	}
	edit := newIconButton("", theme.DocumentCreateIcon(), func() { u.editCtxItem(key, s, it, changed) })
	edit.Importance = widget.LowImportance
	del := newIconButton("", theme.DeleteIcon(), func() { u.removeCtxItem(key, s, it, changed) })
	del.Importance = widget.LowImportance
	var left fyne.CanvasObject
	if d := noteDate(it); d != "" && s.id == "notes" {
		dl := widget.NewLabel(d)
		dl.Importance = widget.LowImportance
		left = newTooltip(dl, noteFullDate(it))
	}
	if s.checkable {
		chk := widget.NewCheck("", nil)
		chk.SetChecked(it.Done)
		chk.OnChanged = func(on bool) {
			if !u.board.hasContextOwner(key) {
				return
			}
			it.setDone(on)
			changed()
		}
		left = chk
	}
	return container.NewBorder(nil, nil, left, u.taskRowButtons(key, it, edit, del), lbl)
}

// addItem adds text to section s of the shown context, reporting whether
// it did.
func (d *contextDrawer) addItem(s *ctxSection, text string) bool {
	text = strings.TrimSpace(text)
	if text == "" || !d.valid() {
		return false
	}
	items := s.items(d.u.board.EnsureContext(d.key))
	*items = append(*items, newContextItem(text))
	d.changed()
	return true
}

// editCtxItem changes an item's text in a dialog.
func (u *ui) editCtxItem(key string, s *ctxSection, it *ContextItem, changed func()) {
	validate := func(t string) error {
		if strings.TrimSpace(t) == "" {
			return fmt.Errorf("text required")
		}
		return nil
	}
	// Agent tasks are often long prompts: they get a multi-line text area
	// (Ctrl+Enter saves).
	var field fyne.CanvasObject
	var focus fyne.Focusable
	var text func() string
	var onSubmit func(func())
	if s.id == "agent-tasks" {
		e := newEscTextArea(5)
		e.SetText(it.Text)
		e.Validator = validate
		field, focus, text = e, e, func() string { return e.Text }
		onSubmit = func(f func()) { e.onSubmit = f }
	} else {
		e := newEscEntry()
		e.SetText(it.Text)
		e.Validator = validate
		field, focus, text = e, e, func() string { return e.Text }
		onSubmit = func(f func()) { e.OnSubmitted = func(string) { f() } }
	}
	var dlg *formDialog
	fields := []*widget.FormItem{widget.NewFormItem("Text", newLargeField(u.app, field))}
	applyExtra := func() bool { return true }
	if s.id == "reminders" {
		var extra []*widget.FormItem
		extra, applyExtra = reminderFields(it, u.win)
		fields = append(fields, extra...)
	}
	dlg = newFormDialog("Edit "+s.noun, "Save", "Cancel", fields, func(ok bool) {
		if !ok || !u.board.hasContextOwner(key) || !ctxHasItem(u.board.ContextFor(key), s, it) {
			return
		}
		if !applyExtra() {
			return
		}
		it.Text = strings.TrimSpace(text())
		changed()
	}, u.win)
	onSubmit(dlg.Submit)
	dlg.Resize(u.bigDialogSize(fyne.NewSize(560, 0)))
	modals.show(dlg)
	u.win.Canvas().Focus(focus)
}

// ctxHasItem reports whether it is still in section s of c (it may have
// been removed elsewhere while its edit dialog was open).
func ctxHasItem(c *Context, s *ctxSection, it *ContextItem) bool {
	if c == nil {
		return false
	}
	for _, o := range *s.items(c) {
		if o == it {
			return true
		}
	}
	return false
}

// removeCtxItem deletes an item from key's context.
func (u *ui) removeCtxItem(key string, s *ctxSection, it *ContextItem, changed func()) {
	c := u.board.ContextFor(key)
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
	changed()
}

// changed saves the board and redraws the drawer after a list edit, and
// the component page too, which may show the same context.
func (d *contextDrawer) changed() {
	d.flush()
	d.save()
	d.refresh()
	d.u.info.refresh()
	d.u.refreshItemsPage()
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
// The component page's pending wiki edits are saved here too.
func (d *contextDrawer) saveOnExit() {
	if d.saveTimer != nil {
		d.saveTimer.Stop()
		d.saveTimer = nil
	}
	pageDirty := d.u.info != nil && d.u.info.stopTimer()
	if !d.dirty && !pageDirty {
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
	setSafeMarkdown(d.wikiPreview, d.wiki.Text)
	d.wiki.Hide()
	d.wikiPreview.Show()
	d.wikiPrevBtn.SetText("Edit")
}

// --------------------------------------------------------------- ui glue

// toggleContextDrawer (Ctrl+/) shows or hides the context drawer. Shown
// this way it takes the keyboard, so its add hotkeys work straight away.
func (u *ui) toggleContextDrawer() {
	if u.info.visible() {
		return // the drawer is behind the component page, which shows the same
	}
	show := !u.ctx.pane.Visible()
	u.setContextDrawer(show)
	if show {
		u.ctx.takeKeyboard()
	}
}

// setContextDrawer shows or hides the drawer, remembering the choice
// across restarts. It is only for the user's own toggle.
func (u *ui) setContextDrawer(show bool) {
	u.ctx.peek = false
	u.app.Preferences().SetBool(contextDrawerPref, show)
	u.showContextPane(show)
}

// showContextPane shows or hides the drawer without remembering it.
func (u *ui) showContextPane(show bool) {
	if show == u.ctx.pane.Visible() {
		return
	}
	if show {
		u.ctx.pane.Show()
		u.ctx.refresh()
	} else {
		u.ctx.flush()
		if u.ctx.hasFocus() {
			u.win.Canvas().Unfocus()
		}
		u.ctx.pane.Hide()
	}
	u.ctxSplit.Refresh()
}

// endPeek closes the drawer again if it only peeked out for a context
// hotkey (ctxHotkey), reporting whether it did.
func (d *contextDrawer) endPeek() bool {
	if !d.peek {
		return false
	}
	d.peek = false
	d.u.showContextPane(false)
	return true
}

// showContext points the drawer at key ("p:<id>" or "c:<id>"); popOut
// also opens the drawer if it is closed.
func (u *ui) showContext(key string, popOut bool) {
	u.ctx.show(key)
	if popOut {
		u.setContextDrawer(true)
	}
}

// graphSelected shows the context of a node just selected on the graph,
// leaving the drawer open or closed as the user left it.
func (u *ui) graphSelected(n *gnode) {
	u.ctx.show(n.id)
}

// takeKeyboard focuses the drawer itself (not one of its text boxes), so
// typing a hotkey adds an item. Not while a dialog is open.
func (d *contextDrawer) takeKeyboard() {
	if d.pane.Visible() && modals.top() == nil {
		d.u.win.Canvas().Focus(d.focus)
	}
}

// hotkey starts adding an item to the section whose key is r, reporting
// whether there is one: it opens the section and puts the cursor in its
// add box. Typing in a text box never gets here, as the box has the
// keyboard rather than the drawer.
func (d *contextDrawer) hotkey(r rune) bool {
	r = unicode.ToLower(r)
	for _, s := range d.sections {
		if s.key != r {
			continue
		}
		if !d.valid() {
			return true // nothing to add to; the hint says what to do
		}
		d.list.setOpen(s.id, true)
		d.u.win.Canvas().Focus(s.add)
		d.scrollTo(s.add)
		return true
	}
	return false
}

// scrollTo scrolls the drawer so o, inside the sections, is in view.
func (d *contextDrawer) scrollTo(o fyne.CanvasObject) {
	drv := fyne.CurrentApp().Driver()
	top := drv.AbsolutePositionForObject(o).Y - drv.AbsolutePositionForObject(d.list).Y
	bottom := top + o.Size().Height
	view := d.scroll.Size().Height
	off := d.scroll.Offset.Y
	switch {
	case top < off:
		off = top
	case bottom > off+view:
		off = bottom - view
	default:
		return
	}
	d.scroll.ScrollToOffset(fyne.NewPos(0, max(0, off)))
}

// ------------------------------------------------------------- widgets

// drawerFocus fills the drawer behind its contents. Clicking an empty part
// of the drawer focuses it; while focused it outlines the drawer and the
// add hotkeys (ctxSections) work. Escape gives the keyboard back.
type drawerFocus struct {
	widget.BaseWidget
	d       *contextDrawer
	focused bool
}

var (
	_ fyne.Focusable = (*drawerFocus)(nil)
	_ fyne.Tappable  = (*drawerFocus)(nil)
)

func newDrawerFocus(d *contextDrawer) *drawerFocus {
	f := &drawerFocus{d: d}
	f.ExtendBaseWidget(f)
	return f
}

func (f *drawerFocus) CreateRenderer() fyne.WidgetRenderer {
	r := &drawerFocusRenderer{f: f, outline: canvas.NewRectangle(color.Transparent)}
	r.outline.CornerRadius = 6
	r.outline.StrokeWidth = 2
	r.Refresh()
	return r
}

func (f *drawerFocus) Tapped(*fyne.PointEvent) { f.d.takeKeyboard() }

func (f *drawerFocus) FocusGained() {
	f.focused = true
	f.d.keys.Show()
	f.Refresh()
}

func (f *drawerFocus) FocusLost() {
	f.focused = false
	f.d.keys.Hide()
	f.Refresh()
}

func (f *drawerFocus) TypedRune(r rune) {
	if modals.top() != nil {
		return
	}
	f.d.hotkey(r)
}

func (f *drawerFocus) TypedKey(k *fyne.KeyEvent) {
	if k.Name == fyne.KeyEscape && !modals.closeTop() {
		f.d.u.win.Canvas().Unfocus()
	}
}

type drawerFocusRenderer struct {
	f       *drawerFocus
	outline *canvas.Rectangle
}

func (r *drawerFocusRenderer) Layout(size fyne.Size) { r.outline.Resize(size) }
func (r *drawerFocusRenderer) MinSize() fyne.Size    { return fyne.NewSize(0, 0) }
func (r *drawerFocusRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.outline}
}
func (r *drawerFocusRenderer) Destroy() {}
func (r *drawerFocusRenderer) Refresh() {
	r.outline.StrokeColor = color.Transparent
	if r.f.focused {
		r.outline.StrokeColor = theme.Color(theme.ColorNameFocus)
	}
	r.outline.Refresh()
}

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

// TypedKey: Escape closes a dialog if one is open, else closes a drawer
// that only peeked out for a context hotkey, else gives the keyboard back
// to the drawer so another hotkey can be typed.
func (e *drawerEntry) TypedKey(k *fyne.KeyEvent) {
	if k.Name == fyne.KeyEscape {
		if !modals.closeTop() && !e.d.endPeek() {
			e.d.takeKeyboard()
		}
		return
	}
	e.Entry.TypedKey(k)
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

func (e *wikiEntry) TypedKey(k *fyne.KeyEvent) {
	if k.Name == fyne.KeyEscape {
		if !modals.closeTop() {
			e.d.takeKeyboard()
		}
		return
	}
	e.Entry.TypedKey(k)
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
