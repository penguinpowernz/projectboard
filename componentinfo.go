package main

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The component info page takes over the whole window for one component:
// its name in large letters with its full path and a copy button right
// after it, the graph's action buttons (less Copy path, which the button
// by the path does), the README.md from the component's folder rendered
// across two columns with its context's lists (reminders, notes, tasks,
// agent tasks, research) stacked as cards in the third under the component
// modules' cards (git, gitmodule.go, and moduleFactories'), and its wiki
// page rendered as markdown below. While the component has terminals
// running in tmux a card listing them heads the third column; clicking one
// goes to that terminal. The third column's cards collapse when their
// header is clicked, and can be moved while collapsed (sections.go). It is
// opened by
// double-clicking a component card, or with p on a component's actions;
// Esc or the Board button goes back.
//
// The action buttons start locked (dim, and their keys do nothing) so that
// typing on the page can't run something by accident; Ctrl+T unlocks them,
// and locks them again. Running an action (by its key or a click) locks
// them again too, as does Esc while they are unlocked.
//
// The lists and wiki are the same Context the context drawer shows
// (Board.Contexts["c:<id>"]); the drawer is hidden while the page is shown,
// and each refreshes the other after a change.

// infoSectionOrder is the default order of the context's sections in the
// third column, as indexes into ctxSections().
var infoSectionOrder = []int{4, 0, 1, 2, 3} // reminders, notes, tasks, agent tasks, research

type infoPage struct {
	u      *ui
	compID string // component shown, "" when the page is hidden

	pane  fyne.CanvasObject
	focus *pageFocus // takes the keyboard for the action keys

	title   *canvas.Text
	path    *widget.Label
	copyBtn *kbButton

	readme     *widget.RichText
	readmePath string // folder the README was read from, "" to reread

	lockIcon *widget.Icon
	lockNote *widget.Label
	bar      *fyne.Container // holds the action grid
	keys     map[rune]func()
	unlocked bool
	sub      []keyAction // sub-menu shown in the bar (keyAction.sub), nil for the component's actions

	list     *sectionList // the third column's cards, in the user's order
	sections []*ctxSection
	adds     []*pageEntry

	listEmpty map[string]bool
	middles   []*fyne.Container // each section's list area, collapsing when empty
	termCard  fyne.CanvasObject // the running terminals card, hidden when there are none
	termList  *fyne.Container
	termPanes []tmuxPane // what tmux last said (setTaskTerms), for the terminals card

	modules      []componentModule // cards under the terminals card
	forceModules bool              // the next refresh reloads the modules

	wikiView  *widget.RichText
	wikiTap   *doubleTapCard
	wikiEdit  *pageWikiEntry
	loading   bool // setting the wiki text, not the user typing
	dirty     bool // wiki edited since last save
	saveTimer *time.Timer
}

func (u *ui) buildInfoPage() *infoPage {
	p := &infoPage{u: u, keys: map[rune]func(){}}
	k := relTextScale() / textZoomDefault

	back := newIconButton("Board", theme.NavigateBackIcon(), u.hideInfoPage)
	back.Importance = widget.LowImportance

	p.title = canvas.NewText("", theme.Color(theme.ColorNameForeground))
	p.title.TextStyle = fyne.TextStyle{Bold: true}
	p.title.TextSize = theme.TextHeadingSize() * 1.6
	p.path = widget.NewLabel("")
	p.path.TextStyle = fyne.TextStyle{Monospace: true}
	p.path.Wrapping = fyne.TextWrapBreak
	p.copyBtn = newIconButton("Copy", theme.ContentCopyIcon(), p.copyPath)
	p.copyBtn.Importance = widget.LowImportance
	// The copy button sits right after the path (task 63); a path too long
	// for the row wraps, with the button at its end.
	pathRow := container.New(&trailingLayout{}, p.path, container.NewCenter(p.copyBtn))
	head := container.NewVBox(container.NewHBox(back), p.title, pathRow)

	p.lockIcon = widget.NewIcon(theme.WarningIcon())
	p.lockNote = widget.NewLabel("")
	p.lockNote.Importance = widget.LowImportance
	// The keys the overview card used to list (task 64), wrapping so a
	// narrow window doesn't widen the page.
	keyHint := widget.NewLabel("Ctrl+T unlocks the actions for one use · Ctrl+R research tasks · Esc goes back · " + ctxHotkeyHint())
	keyHint.Importance = widget.LowImportance
	keyHint.Wrapping = fyne.TextWrapWord
	lockRow := container.NewVBox(container.NewHBox(p.lockIcon, p.lockNote), keyHint)
	p.bar = container.NewStack()

	// The third column's cards, by default: the component's running
	// terminals, the modules (git first), then the context's lists.
	p.list = newSectionList(u.app.Preferences(), "page", func(s *section) fyne.CanvasObject {
		return infoCard(container.NewBorder(s.head, nil, nil, nil, s.body))
	})
	p.termList = container.NewVBox()
	p.termCard = p.list.add("terminals", "Terminals", p.termList, nil).obj
	p.list.get("terminals").shown = false
	p.modules = newComponentModules(u)
	for _, m := range p.modules {
		m := m
		p.list.add(m.ID(), m.Title(), m.Object(), nil)
		m.SetOnChanged(func() {
			p.list.setTitle(m.ID(), m.Title())
		})
	}
	all := ctxSections()
	listEmpty := map[string]bool{} // by section id, kept by load
	p.listEmpty = listEmpty
	tall := func(s *section) fyne.CanvasObject {
		return infoCardTall(container.NewBorder(s.head, nil, nil, nil, s.body), infoCardHeight, func() bool { return s.open && !listEmpty[s.id] })
	}
	for _, i := range infoSectionOrder {
		s := all[i]
		s.list = container.NewVBox()
		add := newPageEntry(p)
		add.SetPlaceHolder(fmt.Sprintf("Add %s…  (%s)", s.noun, keyLabel(s.key)))
		add.OnSubmitted = func(text string) {
			if p.addItem(s, text) {
				add.SetText("")
			}
		}
		scroll := container.NewVScroll(s.list)
		scroll.SetMinSize(fyne.NewSize(0, 120*k))
		// The middle collapses to nothing while the section has no items.
		middle := container.New(&collapseLayout{empty: func() bool { return len(s.list.Objects) == 0 }}, scroll)
		p.middles = append(p.middles, middle)
		listEmpty[s.id] = true
		p.sections = append(p.sections, s)
		p.adds = append(p.adds, add)
		p.list.add(s.id, s.title, container.NewBorder(nil, add, nil, nil, middle), tall)
	}
	p.list.load()
	// The README from the component's folder, across the first two columns.
	p.readme = widget.NewRichText()
	p.readme.Wrapping = fyne.TextWrapWord
	readmeHead := widget.NewLabelWithStyle("README.md", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	readme := infoCard(container.NewBorder(readmeHead, nil, nil, nil, proseView(p.u.app, p.readme)))
	grid := container.New(&twoThirdsLayout{}, readme, p.list)

	// The wiki: rendered markdown, double-click to edit.
	p.wikiView = widget.NewRichText()
	p.wikiView.Wrapping = fyne.TextWrapWord
	p.wikiTap = newDoubleTapCard(container.NewPadded(proseView(p.u.app, p.wikiView)), p.editWiki)
	p.wikiTap.onPress = p.takeKeyboard
	p.wikiEdit = newPageWikiEntry(p)
	p.wikiEdit.SetPlaceHolder("Freeform notes, in markdown…")
	p.wikiEdit.OnChanged = func(string) { p.wikiChanged() }
	p.wikiEdit.Hide()
	wikiHead := widget.NewLabelWithStyle("Wiki page", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	wikiHint := widget.NewLabel("double-click to edit · Esc to finish")
	wikiHint.Importance = widget.LowImportance
	wiki := infoCard(container.NewBorder(container.NewHBox(wikiHead, wikiHint), nil, nil, nil,
		container.NewStack(p.wikiTap, p.wikiEdit)))

	body := container.NewVBox(head, widget.NewSeparator(), lockRow, p.bar, widget.NewSeparator(), grid, wiki)
	// The focus widget sits behind everything: clicking an empty part of
	// the page gives it the keyboard, for the action keys.
	p.focus = newPageFocus(p)
	pane := container.NewStack(p.focus, container.NewVScroll(container.NewPadded(body)))
	pane.Hide()
	p.pane = pane
	return p
}

// infoCard puts content on a rounded card background.
func infoCard(content fyne.CanvasObject) fyne.CanvasObject {
	bg := newThemeRect(theme.ColorNameInputBackground, theme.ColorNameSeparator, 10, 1)
	return container.NewPadded(container.NewStack(bg, container.NewPadded(content)))
}

// infoCardHeight is how much taller than their content the context cards
// in the third column are.
const infoCardHeight = 1.5

// infoCardTall is infoCard made scale times as tall as it needs to be, the
// extra going to the content, while open reports true.
func infoCardTall(content fyne.CanvasObject, scale float32, open func() bool) fyne.CanvasObject {
	bg := newThemeRect(theme.ColorNameInputBackground, theme.ColorNameSeparator, 10, 1)
	card := container.New(&tallLayout{scale: scale, open: open}, container.NewStack(bg, container.NewPadded(content)))
	return container.NewPadded(card)
}

// tallLayout stacks its objects at full size, asking for scale times
// their minimum height (unless open is set and reports false, e.g. for a
// collapsed card).
type tallLayout struct {
	scale float32
	open  func() bool
}

func (l *tallLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(size)
	}
}

func (l *tallLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var min fyne.Size
	for _, o := range objs {
		if o.Visible() {
			min = min.Max(o.MinSize())
		}
	}
	if l.open == nil || l.open() {
		min.Height *= l.scale
	}
	return min
}

// setTermPanes takes what tmux says is running and redraws the terminals
// card from it.
func (p *infoPage) setTermPanes(panes []tmuxPane) {
	p.termPanes = panes
	p.refreshTerminals()
}

// infoTerminals is the shown component's running terminals, by tab number.
func (p *infoPage) infoTerminals() []runningTerminal {
	var out []runningTerminal
	for _, r := range p.u.runningTerminalsFrom(p.termPanes) {
		if r.Comp.ID == p.compID {
			out = append(out, r)
		}
	}
	return out
}

// refreshTerminals redraws the terminals card, hiding it when the
// component has none running.
func (p *infoPage) refreshTerminals() {
	if !p.visible() {
		return
	}
	titles := map[string]string{}
	for _, pn := range p.termPanes {
		titles[pn.Session] = pn.Title
	}
	terms := p.infoTerminals()
	p.termList.Objects = p.termList.Objects[:0]
	for _, r := range terms {
		compID, session := r.Comp.ID, r.Session
		b := newIconButton(infoTermLabel(r, titles[session]), theme.ComputerIcon(), func() {
			p.goToTerminal(compID, session)
		})
		b.Importance = widget.LowImportance
		b.Alignment = widget.ButtonAlignLeading
		if !isShellCommand(r.Command) {
			b.Icon = theme.NewSuccessThemedResource(theme.ComputerIcon())
		}
		p.termList.Add(b)
	}
	p.termList.Refresh()
	p.list.setTitle("terminals", fmt.Sprintf("Terminals (%d)", len(terms)))
	p.list.setShown("terminals", len(terms) > 0)
}

// infoTermLabel describes a running terminal on the terminals card: its
// tab number, its title if it was given one, and what runs in it.
func infoTermLabel(r runningTerminal, title string) string {
	parts := []string{fmt.Sprintf("#%d", r.N)}
	if t := strings.TrimSpace(title); t != "" {
		parts = append(parts, t)
	}
	switch {
	case !isShellCommand(r.Command):
		parts = append(parts, "running "+r.Command)
	case r.Command != "":
		parts = append(parts, "idle ("+r.Command+")")
	default:
		parts = append(parts, "idle")
	}
	return strings.Join(parts, "  ·  ")
}

// goToTerminal goes to one of the component's terminals from the card,
// unless it has ended meanwhile (going to it would start a new shell).
func (p *infoPage) goToTerminal(compID, session string) {
	if !tmuxHasSession(session) {
		p.u.toast.show("That terminal has ended")
		p.u.refreshTaskTerms()
		return
	}
	p.u.goToTerminal(compID, session)
}

// visible reports whether the page is showing a component.
func (p *infoPage) visible() bool { return p != nil && p.compID != "" }

func (p *infoPage) key() string { return "c:" + p.compID }

// comp is the component shown, nil if none or it has been removed.
func (p *infoPage) comp() *Component {
	if p.compID == "" {
		return nil
	}
	for _, c := range p.u.board.Components {
		if c.ID == p.compID {
			return c
		}
	}
	return nil
}

// showInfoPage shows c's page full-window, its actions locked.
func (u *ui) showInfoPage(c *Component) {
	p := u.info
	u.setCurrentComp(c.ID)
	u.docs.leave()
	if u.sow != nil {
		u.leaveSoWPage()
	}
	u.ctx.flush() // the drawer's wiki edits, before the page reads the wiki
	if p.compID != c.ID {
		p.flush()
		p.stopEditingWiki()
	}
	p.compID = c.ID
	p.unlocked, p.sub = false, nil
	p.readmePath = ""     // read the README afresh each time the page opens
	p.forceModules = true // and the modules (the git state…)
	u.graph.Deselect()
	u.graph.SetHints(false)
	if cp := u.cpage; cp.pane.Visible() {
		cp.compID, cp.back = "", ""
		cp.body.Objects = nil
		cp.body.Refresh()
		cp.pane.Hide()
	}
	u.root.Hide()
	p.pane.Show()
	p.refresh()
	p.takeKeyboard()
	u.refreshTaskTerms() // its task rows show which run in a terminal
}

// hideInfoPage goes back to the board.
func (u *ui) hideInfoPage() {
	p := u.info
	if !p.visible() {
		return
	}
	p.leave()
	u.root.Show()
	u.win.Canvas().Unfocus()
	u.ctx.refresh()
	u.refreshItemsPage() // items may have changed on the page
}

// leave hides the page without showing anything in its place.
func (p *infoPage) leave() {
	p.flush()
	p.stopEditingWiki()
	p.compID = ""
	p.unlocked, p.sub = false, nil
	p.pane.Hide()
}

// refresh redraws the page from the board, e.g. after an edit, and goes
// back to the board if the component has gone.
func (p *infoPage) refresh() {
	if !p.visible() {
		return
	}
	c := p.comp()
	if c == nil {
		p.u.hideInfoPage()
		return
	}
	// canvas.Text doesn't truncate and its width would widen the window,
	// so a very long name is cut short.
	title := []rune(componentTitle(c))
	if len(title) > 48 {
		title = append(title[:47], '…')
	}
	p.title.Text = string(title)
	p.title.Color = theme.Color(theme.ColorNameForeground)
	p.title.Refresh()
	p.path.SetText(c.Path)
	p.buildBar(c)
	if p.readmePath != c.Path {
		p.loadReadme(c.Path)
	}
	force := p.forceModules
	p.forceModules = false
	for _, m := range p.modules {
		m.Load(c, force)
		p.list.setTitle(m.ID(), m.Title())
	}

	ctx := p.u.board.ContextFor(p.key())
	key := p.key()
	for _, s := range p.sections {
		var items []*ContextItem
		if ctx != nil {
			items = *s.items(ctx)
		}
		p.list.setTitle(s.id, sectionTitle(s, items))
		s.list.Objects = s.list.Objects[:0]
		shown := items
		if s.id == "notes" {
			shown = notesNewestFirst(items)
		}
		for _, it := range shown {
			s.list.Add(p.u.ctxItemRow(key, s, it, p.changed))
		}
		s.list.Refresh()
		p.listEmpty[s.id] = len(items) == 0
	}
	for _, m := range p.middles {
		m.Refresh()
	}
	p.list.Refresh()

	wiki := ""
	if ctx != nil {
		wiki = ctx.Wiki
	}
	if !p.wikiEdit.Visible() {
		p.renderWiki(wiki)
	}
	p.refreshTerminals()
}

// loadReadme reads the README in dir off the UI thread (the folder may be
// on a slow disk) and shows it, unless the page has moved on meanwhile.
func (p *infoPage) loadReadme(dir string) {
	p.readmePath = dir
	p.readme.ParseMarkdown("*Loading README…*")
	go func() {
		md, truncated, err := readReadme(dir)
		fyne.Do(func() {
			if p.readmePath != dir {
				return
			}
			p.readme.Segments = readmeSegments(md, truncated, err)
			p.readme.Refresh()
		})
	}()
}

// ------------------------------------------------------------- actions

// buildBar lays out the component's actions like the graph's action bar:
// dim and inert while locked, lit and pressable by their keys once
// unlocked. The page's own "open component page" action is left out, as
// is Copy path: the button next to the path copies it.
func (p *infoPage) buildBar(c *Component) {
	keys := map[rune]func(){}
	var cells []fyne.CanvasObject
	actions := p.sub
	if actions == nil {
		actions = p.u.componentKeyActions(c)
	}
	for _, a := range actions {
		if p.sub == nil && (a.key == 'p' || a.key == 'c') {
			continue // its README (this page's), and Copy path (the button by the path)
		}
		run := a.run
		press := func() {
			if p.unlocked {
				// Lock first: the action may open a dialog, go to another
				// view or remove the component.
				p.lock()
				run()
			}
		}
		if a.sub != nil {
			sub := a.sub
			press = func() {
				if p.unlocked { // stays unlocked for the sub-menu's action
					p.sub = sub
					p.buildBar(c)
				}
			}
		}
		if !p.unlocked {
			a.disabled = true
		}
		setKey(keys, a, press)
		cells = append(cells, container.NewPadded(keyButton(a, press)))
	}
	p.keys = keys
	cols := max(1, min(4, len(cells)))
	p.bar.Objects = []fyne.CanvasObject{container.NewGridWithColumns(cols, cells...)}
	p.bar.Refresh()

	if p.unlocked {
		p.lockIcon.SetResource(theme.ConfirmIcon())
		p.lockNote.SetText("Unlocked for one action · press a button's letter to use it · Ctrl+T or Esc to lock")
	} else {
		p.lockIcon.SetResource(theme.WarningIcon())
		p.lockNote.SetText("Locked · press Ctrl+T to unlock the actions")
	}
}

// toggleLock (Ctrl+T) unlocks or locks the action buttons.
func (p *infoPage) toggleLock() {
	if !p.visible() || modals.top() != nil {
		return
	}
	c := p.comp()
	if c == nil {
		return
	}
	p.unlocked, p.sub = !p.unlocked, nil
	p.buildBar(c)
}

// lock locks the action buttons if they are unlocked.
func (p *infoPage) lock() {
	if !p.unlocked {
		return
	}
	p.unlocked, p.sub = false, nil
	if c := p.comp(); c != nil {
		p.buildBar(c)
	}
}

// typedRune presses the action whose key is r, if the actions are
// unlocked and no dialog is open. The context hotkeys (ctxSections) put
// the cursor in a section's add box, locked or not: they only move focus.
// Once unlocked, an action wins over the context hotkey for the same
// letter (a starts the agent rather than adding an agent task).
func (p *infoPage) typedRune(r rune) {
	if !p.visible() || modals.top() != nil {
		return
	}
	if p.unlocked {
		if f := lookupKey(p.keys, r); f != nil {
			f()
			return
		}
	}
	p.hotkey(r)
}

// hotkey puts the cursor in the add box of the section whose key is r
// (either case), opening the section if it is collapsed, reporting whether
// there is one.
func (p *infoPage) hotkey(r rune) bool {
	r = unicode.ToLower(r)
	for i, s := range p.sections {
		if s.key == r {
			p.list.setOpen(s.id, true)
			p.u.win.Canvas().Focus(p.adds[i])
			return true
		}
	}
	return false
}

// typedKey: Escape closes a dialog if one is open, else locks the
// actions if they are unlocked, else goes back.
func (p *infoPage) typedKey(k *fyne.KeyEvent) {
	if k.Name != fyne.KeyEscape || modals.closeTop() {
		return
	}
	if p.unlocked {
		p.lock()
		return
	}
	p.u.hideInfoPage()
}

func (p *infoPage) copyPath() {
	c := p.comp()
	if c == nil {
		return
	}
	p.u.app.Clipboard().SetContent(c.Path)
	p.copyBtn.SetText("Copied")
	time.AfterFunc(1500*time.Millisecond, func() {
		fyne.Do(func() { p.copyBtn.SetText("Copy") })
	})
}

// takeKeyboard focuses the page itself (not a text box), so the action
// keys work. Not while a dialog is open.
func (p *infoPage) takeKeyboard() {
	if p.visible() && modals.top() == nil {
		p.u.win.Canvas().Focus(p.focus)
	}
}

// ------------------------------------------------------------- context

// addItem adds text to section s of the component's context, reporting
// whether it did.
func (p *infoPage) addItem(s *ctxSection, text string) bool {
	text = strings.TrimSpace(text)
	if text == "" || p.comp() == nil {
		return false
	}
	items := s.items(p.u.board.EnsureContext(p.key()))
	*items = append(*items, newContextItem(text))
	p.changed()
	return true
}

// changed saves the board and redraws the page, and the drawer, which
// may show the same context.
func (p *infoPage) changed() {
	p.flush()
	p.u.board.PruneContexts()
	p.u.save()
	p.refresh()
	p.u.ctx.refresh()
}

func (p *infoPage) renderWiki(md string) {
	if strings.TrimSpace(md) == "" {
		md = "*No wiki page yet. Double-click here to write one.*"
	}
	setSafeMarkdown(p.wikiView, md)
}

// editWiki swaps the rendered wiki for a text box holding its markdown.
func (p *infoPage) editWiki() {
	if p.comp() == nil || modals.top() != nil {
		return
	}
	wiki := ""
	if ctx := p.u.board.ContextFor(p.key()); ctx != nil {
		wiki = ctx.Wiki
	}
	p.loading = true
	p.wikiEdit.SetText(wiki)
	p.loading = false
	p.wikiTap.Hide()
	p.wikiEdit.Show()
	p.u.win.Canvas().Focus(p.wikiEdit)
}

// stopEditingWiki saves the wiki and shows it rendered again.
func (p *infoPage) stopEditingWiki() {
	p.flush()
	if !p.wikiEdit.Visible() {
		return
	}
	p.wikiEdit.Hide()
	p.wikiTap.Show()
	wiki := ""
	if ctx := p.u.board.ContextFor(p.key()); ctx != nil {
		wiki = ctx.Wiki
	}
	p.renderWiki(wiki)
	p.u.ctx.refresh()
}

// wikiChanged keeps the typed wiki text and saves it once typing pauses.
func (p *infoPage) wikiChanged() {
	if p.loading || p.comp() == nil {
		return
	}
	p.u.board.EnsureContext(p.key()).Wiki = p.wikiEdit.Text
	p.dirty = true
	if p.saveTimer != nil {
		p.saveTimer.Stop()
	}
	p.saveTimer = time.AfterFunc(wikiSaveDelay, func() { fyne.Do(p.flush) })
}

// flush saves wiki edits not yet saved.
func (p *infoPage) flush() {
	if p.saveTimer != nil {
		p.saveTimer.Stop()
		p.saveTimer = nil
	}
	if !p.dirty {
		return
	}
	p.dirty = false
	p.u.board.PruneContexts()
	p.u.save()
}

// stopTimer drops a pending wiki save, reporting whether there were
// unsaved edits (main.go saves them itself on exit).
func (p *infoPage) stopTimer() bool {
	if p.saveTimer != nil {
		p.saveTimer.Stop()
		p.saveTimer = nil
	}
	d := p.dirty
	p.dirty = false
	return d
}

// ------------------------------------------------------------- widgets

// pageFocus fills the page behind its contents. Clicking an empty part of
// the page focuses it; while focused, typed keys go to the page's actions.
type pageFocus struct {
	widget.BaseWidget
	p *infoPage
}

var (
	_ fyne.Focusable = (*pageFocus)(nil)
	_ fyne.Tappable  = (*pageFocus)(nil)
)

func newPageFocus(p *infoPage) *pageFocus {
	f := &pageFocus{p: p}
	f.ExtendBaseWidget(f)
	return f
}

func (f *pageFocus) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(layout.NewSpacer())
}

func (f *pageFocus) MinSize() fyne.Size      { return fyne.NewSize(0, 0) }
func (f *pageFocus) Tapped(*fyne.PointEvent) { f.p.takeKeyboard() }
func (f *pageFocus) FocusGained()            {}
func (f *pageFocus) FocusLost()              {}

// TypedRune: with a dialog open (e.g. Ctrl+P's actions grid) the page
// keeps the keyboard, so the dialog's own keys are passed on to it.
func (f *pageFocus) TypedRune(r rune) {
	if top := modals.top(); top != nil {
		if top.onRune != nil {
			top.onRune(r)
		}
		return
	}
	f.p.typedRune(r)
}
func (f *pageFocus) TypedKey(k *fyne.KeyEvent) { f.p.typedKey(k) }

// pageEntry is a one-line "add item" box on the page. Escape gives the
// keyboard back to the page; Ctrl+T still toggles the lock.
type pageEntry struct {
	widget.Entry
	p *infoPage
}

func newPageEntry(p *infoPage) *pageEntry {
	e := &pageEntry{p: p}
	e.Wrapping = fyne.TextWrap(fyne.TextTruncateClip) // as widget.NewEntry
	e.ExtendBaseWidget(e)
	return e
}

func (e *pageEntry) TypedKey(k *fyne.KeyEvent) {
	if k.Name == fyne.KeyEscape {
		if !modals.closeTop() {
			e.p.takeKeyboard()
		}
		return
	}
	e.Entry.TypedKey(k)
}

func (e *pageEntry) TypedShortcut(s fyne.Shortcut) {
	if isLockShortcut(s) {
		e.p.toggleLock()
		return
	}
	e.Entry.TypedShortcut(s)
}

// pageWikiEntry is the multi-line box the wiki is edited in. Losing focus
// or Escape saves it and shows it rendered again.
type pageWikiEntry struct {
	widget.Entry
	p *infoPage
}

func newPageWikiEntry(p *infoPage) *pageWikiEntry {
	e := &pageWikiEntry{p: p}
	e.MultiLine = true
	e.Wrapping = fyne.TextWrapWord
	e.SetMinRowsVisible(14)
	e.ExtendBaseWidget(e)
	return e
}

func (e *pageWikiEntry) FocusLost() {
	e.Entry.FocusLost()
	e.p.stopEditingWiki()
}

func (e *pageWikiEntry) TypedKey(k *fyne.KeyEvent) {
	if k.Name == fyne.KeyEscape {
		if !modals.closeTop() {
			e.p.takeKeyboard() // FocusLost stops the editing
		}
		return
	}
	e.Entry.TypedKey(k)
}

func (e *pageWikiEntry) TypedShortcut(s fyne.Shortcut) {
	if isLockShortcut(s) {
		e.p.toggleLock()
		return
	}
	e.Entry.TypedShortcut(s)
}

// isLockShortcut reports whether s is Ctrl+T.
func isLockShortcut(s fyne.Shortcut) bool {
	cs, ok := s.(*desktop.CustomShortcut)
	return ok && cs.KeyName == fyne.KeyT && cs.Modifier == fyne.KeyModifierShortcutDefault
}

// collapseLayout stacks its objects at full size, asking for no space at
// all while empty reports true.
type collapseLayout struct {
	empty func() bool
}

func (l *collapseLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(size)
	}
}

func (l *collapseLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var min fyne.Size
	if l.empty != nil && l.empty() {
		return min
	}
	for _, o := range objs {
		min = min.Max(o.MinSize())
	}
	return min
}
