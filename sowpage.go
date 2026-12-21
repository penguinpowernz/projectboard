package main

import (
	"errors"
	"fmt"
	"log"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// s on a component's actions opens a sub-menu for its statements of work
// (sow.go), of which it can have several, each with a name: n creates one
// (asking its name), l lists them all, and 1, 2 and 3 open the three most
// recently used.
//
// The statement of work page takes over the window (like the documents
// page) and shows one: its name, description and a card
// for each phase with the phase's description and tasks. A task can be ticked off as ignored
// (the eye button: it stays, dimmed, as not part of the work), edited or
// deleted, and dragged by its row to another phase or another place in its
// phase; a line shows where it will land. The window scrolls while a task
// is dragged near its top or bottom edge.
//
// The SoW can be pasted in as JSON (Paste JSON…, which replaces the
// current content once confirmed), copied out as JSON, or made by hand: add
// phases, then type tasks into a phase's box and press Enter. Everything is
// saved as it is changed; text typed into a box is saved when the box
// loses focus or the page is left. Esc or the Back button goes back to
// where the page was opened from.
//
// Below the description are: a collapsed "End-of-phase task" box whose text
// is sent to the agent at the end of each phase; the "Pause between phases"
// tick (on by default); and the model and effort the agent is started with
// (as in the agent start dialog, if the agent offers any), with a "Reset
// phases" button that gives every phase the SoW's choice. Each phase card
// ticks "Send phase as one prompt (uses subagents)" and can choose its own
// model and effort. In the Edit task dialog Ctrl+N saves the task and
// closes it.

// sowEdge is how close to the top or bottom of the list, in text-scaled
// pixels, a dragged task has to be for the list to scroll, and sowScroll
// how far it scrolls on each drag event.
const (
	sowEdge   = 36
	sowScroll = 24
)

const sowJSONExample = `{
  "description": "What the work is",
  "phases": [
    {
      "name": "Phase 1",
      "description": "Groundwork",
      "tasks": [
        "Set up the repository",
        {"text": "Write the parser", "description": "Lenient about shape"}
      ]
    }
  ]
}`

// sowEntry is an entry on which Escape closes the topmost dialog, or with
// none open calls onEsc (leaving the page), and that tells onBlur when it
// loses focus.
type sowEntry struct {
	escEntry
	onBlur func()
	onEsc  func()
	onSave func() // called on Ctrl+N, if set
}

func (e *sowEntry) TypedShortcut(s fyne.Shortcut) {
	if e.onSave != nil && isSaveShortcut(s) {
		e.onSave()
		return
	}
	e.escEntry.TypedShortcut(s)
}

// isSaveShortcut reports whether s is Ctrl+N.
func isSaveShortcut(s fyne.Shortcut) bool {
	cs, ok := s.(*desktop.CustomShortcut)
	return ok && cs.KeyName == fyne.KeyN && cs.Modifier == fyne.KeyModifierShortcutDefault
}

func (e *sowEntry) TypedKey(k *fyne.KeyEvent) {
	if k.Name == fyne.KeyEscape && e.onEsc != nil && modals.top() == nil {
		e.onEsc()
		return
	}
	e.escEntry.TypedKey(k)
}

func newSowEntry(multiLine bool) *sowEntry {
	e := &sowEntry{}
	if multiLine {
		e.MultiLine = true
		e.Wrapping = fyne.TextWrapWord
		e.SetMinRowsVisible(2)
	} else {
		e.Wrapping = fyne.TextWrap(fyne.TextTruncateClip)
	}
	e.ExtendBaseWidget(e)
	return e
}

func (e *sowEntry) FocusLost() {
	e.escEntry.FocusLost()
	if e.onBlur != nil {
		e.onBlur()
	}
}

// sowView is the open SoW page.
type sowView struct {
	u      *ui
	compID string
	key    string // the component's context: "c:<id>"
	id     string // the statement of work shown
	back   string // component whose info page to go back to, "" for the board
	pane   *fyne.Container

	name    *sowEntry
	desc    *sowEntry
	endAcc  *widget.Accordion // the end-of-phase task, collapsed
	endText *sowEntry
	pause   *widget.Check
	picker  *agentModelPicker // the SoW's model and effort, nil if none offered
	summary *widget.Label
	copyBtn *kbButton
	playBtn *kbButton // plays the statement of work, or pauses it (sowrun.go)
	delBtn  *kbButton
	body    *fyne.Container // a card for each phase
	scroll  *container.Scroll
	overlay *fyne.Container
	source  *canvas.Rectangle // dims the task being dragged
	marker  *canvas.Rectangle // shows where it will land

	cards    []*sowCard
	loading  bool   // setting the name or description, not the user typing
	dirty    bool   // text edited since last save
	focusAdd string // phase whose add box gets the keyboard after the next rebuild
	focusNew string // phase whose name box does

	expanded map[string]bool // phase id -> the user opened (true) or closed (false) a done phase; absent: done phases are collapsed

	drag sowDrag
}

// sowCard is one phase's card.
type sowCard struct {
	phase     *SoWPhase
	obj       fyne.CanvasObject
	list      *fyne.Container // the task rows
	fold      *kbButton       // expands or collapses a done phase
	collapsed bool            // only the header and "Phase done" show
	rows      []*sowRow
	name      *sowEntry
	add       *sowEntry
	play      *kbButton
	done      *widget.Check
}

// sowDrag is the task being dragged and where it would land.
type sowDrag struct {
	taskID string
	phase  string // phase it would land in, "" if none yet
	index  int    // place among that phase's other tasks
}

// showSoWPage shows c's statement of work with that id, which becomes its
// most recently used. It gives nil if c has no such one.
func (u *ui) showSoWPage(c *Component, id string) *sowView {
	cur := u.board.ContextFor("c:" + c.ID).FindSoW(id)
	if cur == nil {
		return nil
	}
	u.setCurrentComp(c.ID)
	back := ""
	if u.sow != nil {
		back = u.sow.back // switching statements of work keeps the way back
		u.leaveSoWPage()
	}
	u.docs.leave()
	if u.info.visible() {
		back = u.info.compID
		u.info.leave()
	}
	if u.cpage.compID != "" {
		u.leaveComponentPage()
	}
	v := &sowView{back: back, u: u, compID: c.ID, key: "c:" + c.ID, id: id}
	cur.touch()
	u.save()

	v.name = newSowEntry(false)
	v.name.onEsc = v.exit
	v.name.TextStyle = fyne.TextStyle{Bold: true}
	v.name.SetPlaceHolder("Name")
	v.name.OnChanged = func(t string) {
		if v.loading {
			return
		}
		// A blank name isn't taken: the old one stays until the box is left.
		if s, n := v.sow(), clipName(t); s != nil && n != "" && n != s.Name {
			s.Name = n
			v.dirty = true
		}
	}
	v.name.onBlur = func() {
		if s := v.sow(); s != nil && v.name.Text != s.Name { // blank, or tidied up
			v.loading = true
			v.name.SetText(s.Name)
			v.loading = false
		}
		v.flush()
	}

	v.desc = newSowEntry(true)
	v.desc.onEsc = v.exit
	v.desc.SetMinRowsVisible(3)
	v.desc.SetPlaceHolder("What the work is…")
	v.desc.OnChanged = func(t string) {
		if s := v.sow(); s != nil && !v.loading {
			s.Description = clipText(t)
			v.dirty = true
		}
	}
	v.desc.onBlur = v.flush

	v.summary = widget.NewLabel("")
	v.summary.Importance = widget.LowImportance
	v.copyBtn = newIconButton("Copy JSON", theme.ContentCopyIcon(), v.copyJSON)
	v.delBtn = newIconButton("Delete…", theme.DeleteIcon(), v.deleteSoW)
	v.playBtn = newIconButton("Play", theme.MediaPlayIcon(), v.togglePlay)
	v.endText = newSowEntry(true)
	v.endText.onEsc = v.exit
	v.endText.SetPlaceHolder("e.g. Review the code for bugs and security issues")
	v.endText.OnChanged = func(t string) {
		if s := v.sow(); s != nil && !v.loading {
			s.EndPrompt = clipText(t)
			v.dirty = true
		}
	}
	v.endText.onBlur = v.flush
	v.endAcc = widget.NewAccordion(widget.NewAccordionItem("End-of-phase task (sent after each phase)", v.endText))

	v.pause = widget.NewCheck("Pause between phases", func(on bool) {
		if s := v.sow(); s != nil && !v.loading {
			s.NoPhasePause = !on
			v.dirty = true
			v.flush()
		}
	})
	v.pause.Checked = true
	modelRow := v.sowModelRow()

	toolbar := container.NewHBox(
		v.playBtn,
		newIconButton("Paste JSON…", theme.ContentPasteIcon(), func() { v.importDialog() }),
		newIconButton("Add phase", theme.ContentAddIcon(), v.addPhase),
		newIconButton("Phases: one prompt (subagents)", theme.ListIcon(), func() {
			if sw := v.sow(); sw != nil {
				sw.setAllBatch(true)
				v.changed()
			}
		}),
		v.copyBtn, v.delBtn, v.summary)

	v.body = container.NewVBox()
	v.source = canvas.NewRectangle(withAlpha(toNRGBA(theme.Color(theme.ColorNameBackground)), 0xaa))
	v.source.CornerRadius = 6
	v.marker = canvas.NewRectangle(theme.Color(theme.ColorNamePrimary))
	v.source.Hide()
	v.marker.Hide()
	v.overlay = container.NewWithoutLayout(v.source, v.marker)
	v.scroll = container.NewVScroll(container.NewStack(v.body, v.overlay))

	hint := widget.NewLabel("Drag a task by its row to move it · eye: ignore or include it · Ctrl+N saves an edited task · Esc to go back")
	hint.Importance = widget.LowImportance
	left := container.NewVBox(
		NewPathLabel(tildePath(c.Path)),
		widget.NewLabelWithStyle("Name", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		v.name,
		widget.NewLabelWithStyle("Description", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		v.desc)
	right := container.NewVBox(v.endAcc, v.pause, modelRow)
	top := container.NewVBox(container.New(twoThirdsLayout{}, left, right), toolbar, widget.NewSeparator())
	content := container.NewBorder(top, hint, nil, nil, v.scroll)

	title := "Statement of work"
	if n := strings.TrimSpace(c.Name); n != "" {
		title += " · " + n
	}
	backBtn := newIconButton("Back", theme.NavigateBackIcon(), v.exit)
	backBtn.Importance = widget.LowImportance
	heading := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	heading.Truncation = fyne.TextTruncateEllipsis
	content = container.NewBorder(container.NewVBox(container.NewBorder(nil, nil, backBtn, nil, heading), widget.NewSeparator()),
		nil, nil, nil, content)
	v.pane = u.sowPane
	v.pane.Objects = []fyne.CanvasObject{container.NewPadded(content)}
	u.sow = v

	v.load()
	u.root.Hide()
	v.pane.Show()
	v.pane.Refresh()
	u.win.Canvas().Unfocus()
	return v
}

// exit goes back to where the page was opened from.
func (v *sowView) exit() { v.u.hideSoWPage() }

// hideSoWPage goes back to the component's info page the SoW page was
// opened from, or the board.
func (u *ui) hideSoWPage() {
	v := u.sow
	if v == nil {
		return
	}
	back := v.back
	u.leaveSoWPage()
	if back != "" {
		if c := u.componentByID(back); c != nil {
			u.showInfoPage(c)
			return
		}
	}
	u.root.Show()
	u.win.Canvas().Unfocus()
}

// leaveSoWPage takes the page off the window without showing anything in
// its place, saving what was typed.
func (u *ui) leaveSoWPage() {
	v := u.sow
	if v == nil {
		return
	}
	v.flush()
	u.sow = nil
	u.sowPane.Objects = nil
	u.sowPane.Hide()
	u.win.Canvas().Unfocus()
}

// sowSaveOnExit saves text typed into an open statement of work page
// that hasn't been saved yet, once the app has stopped, when error dialogs
// can no longer be shown.
func (u *ui) sowSaveOnExit() {
	v := u.sow
	if v == nil || !v.dirty {
		return
	}
	v.dirty = false
	if !v.live() {
		return
	}
	if err := u.board.Save(); err != nil {
		log.Printf("saving board: %v", err)
	}
}

// sow is the statement of work shown, nil if it has been deleted.
func (v *sowView) sow() *SoW {
	return v.u.board.ContextFor(v.key).FindSoW(v.id)
}

// live reports whether the component is still on the board.
func (v *sowView) live() bool { return v.u.componentByID(v.compID) != nil }

// load shows the name, the description and the phases.
func (v *sowView) load() {
	v.loading = true
	name, text, end, pause := "", "", "", true
	if s := v.sow(); s != nil {
		name, text, end, pause = s.Name, s.Description, s.EndPrompt, s.pausesBetween()
	}
	v.endText.SetText(end)
	v.pause.SetChecked(pause)
	if v.name.Text != name {
		v.name.SetText(name)
	}
	if v.desc.Text != text {
		v.desc.SetText(text)
	}
	v.loading = false
	v.rebuild()
}

// choiceRow makes the model and effort picker for a SoW or phase whose
// choice is *model and *effort ("" for the agent's last choice), saving
// changes. It gives nil, nil if the agent offers nothing to choose.
func (v *sowView) choiceRow(model, effort *string) (*agentModelPicker, fyne.CanvasObject) {
	u := v.u
	cfg := u.board.AgentModelConfig(agentName(u.board))
	var preset *AgentChoice
	if *model != "" || *effort != "" {
		preset = &AgentChoice{Model: *model, Effort: *effort}
	}
	p := newAgentModelPicker(cfg, preset, u.board.lastAgentChoice(), func() { u.win.Canvas().Unfocus() })
	if !p.offered() || len(p.rows()) == 0 {
		return nil, nil
	}
	store := func() {
		ch := p.choice()
		*model, *effort = ch.Model, ch.Effort
		v.dirty = true
	}
	// Chosen with the mouse or keys; no rebuild, so the slider isn't lost
	// while it moves, and the save waits for it to be let go.
	if p.model != nil {
		old := p.model.OnChanged
		p.model.OnChanged = func(t string) {
			old(t)
			store()
			v.flush()
		}
	}
	if p.effort != nil {
		old, ended := p.effort.OnChanged, p.effort.OnChangeEnded
		p.effort.OnChanged = func(f float64) { old(f); store() }
		p.effort.OnChangeEnded = func(f float64) { ended(f); v.flush() }
	}
	return p, container.NewVBox(p.rows()...)
}

// sowModelRow is the SoW's model and effort with the Reset phases button,
// or an empty box if the agent offers no choice.
func (v *sowView) sowModelRow() fyne.CanvasObject {
	s := v.sow()
	if s == nil {
		return container.NewVBox()
	}
	p, row := v.choiceRow(&s.Model, &s.Effort)
	v.picker = p
	if p == nil {
		return container.NewVBox()
	}
	reset := newIconButton("Reset phases", theme.ViewRefreshIcon(), func() {
		if s := v.sow(); s != nil {
			s.resetPhaseChoices()
			v.changed()
		}
	})
	return container.NewBorder(nil, nil, nil, reset, row)
}

// flush saves text typed since the last save.
func (v *sowView) flush() {
	if !v.dirty {
		return
	}
	v.dirty = false
	if s := v.sow(); s != nil && v.live() {
		s.touch()
		v.u.save()
	}
}

// changed saves a change to the structure and shows it.
func (v *sowView) changed() {
	if !v.live() {
		v.u.leaveSoWPage()
		v.u.root.Show()
		return
	}
	v.dirty = false
	if s := v.sow(); s != nil {
		s.touch()
	}
	v.u.save()
	v.rebuild()
}

// rebuild shows the phases from the SoW as it is now, keeping the scroll
// place.
func (v *sowView) rebuild() {
	off := v.scroll.Offset
	s := v.sow()
	v.cards = nil
	var objs []fyne.CanvasObject
	if s != nil {
		for i, p := range s.Phases {
			c := v.buildCard(i, len(s.Phases), p)
			v.cards = append(v.cards, c)
			objs = append(objs, c.obj)
		}
	}
	if len(objs) == 0 {
		none := widget.NewLabel("No phases yet: paste a statement of work as JSON, or add a phase.")
		none.Importance = widget.LowImportance
		none.Wrapping = fyne.TextWrapWord
		objs = append(objs, none)
	}
	v.body.Objects = objs
	v.body.Refresh()
	v.scroll.Offset = off
	v.scroll.Refresh()

	v.summary.SetText(s.summary() + v.runNote())
	v.updatePlay()
	v.copyBtn.SetText("Copy JSON")
	setEnabled(v.copyBtn, !s.empty())

	for _, c := range v.cards {
		switch c.phase.ID {
		case v.focusNew:
			v.u.win.Canvas().Focus(c.name)
		case v.focusAdd:
			v.u.win.Canvas().Focus(c.add)
		}
	}
	v.focusNew, v.focusAdd = "", ""
}

// buildCard makes phase p's card; it is the idx'th of n.
func (v *sowView) buildCard(idx, n int, p *SoWPhase) *sowCard {
	c := &sowCard{phase: p}

	c.name = newSowEntry(false)
	c.name.onEsc = v.exit
	c.name.TextStyle = fyne.TextStyle{Bold: true}
	c.name.SetPlaceHolder("Phase name")
	c.name.SetText(p.Name)
	c.name.OnChanged = func(t string) { p.Name, v.dirty = clipText(t), true }
	c.name.onBlur = v.flush

	up := newIconButton("", theme.MoveUpIcon(), func() {
		if s := v.sow(); s != nil && s.MovePhase(p.ID, -1) {
			v.changed()
		}
	})
	up.Importance = widget.LowImportance
	setEnabled(up, idx > 0)
	down := newIconButton("", theme.MoveDownIcon(), func() {
		if s := v.sow(); s != nil && s.MovePhase(p.ID, 1) {
			v.changed()
		}
	})
	down.Importance = widget.LowImportance
	setEnabled(down, idx < n-1)
	del := newIconButton("", theme.DeleteIcon(), func() { v.deletePhase(p) })
	del.Importance = widget.LowImportance
	play := newIconButton("", theme.MediaPlayIcon(), func() {
		v.flush()
		if comp := v.u.componentByID(v.compID); comp != nil {
			v.u.sowPlayPhase(comp, v.id, p.ID)
		}
	})
	play.Importance = widget.LowImportance
	setEnabled(play, v.sow() != nil && v.sow().phasePlayable(p))
	c.play = play
	collapsed := p.Done && !v.expanded[p.ID]
	chev := theme.MenuDropDownIcon()
	if collapsed {
		chev = theme.MenuExpandIcon()
	}
	fold := newIconButton("", chev, func() {
		if v.expanded == nil {
			v.expanded = map[string]bool{}
		}
		v.expanded[p.ID] = collapsed
		v.rebuild()
	})
	fold.Importance = widget.LowImportance
	c.fold = fold
	btns := container.NewHBox(play, up, down, del)
	if p.Done {
		btns = container.NewHBox(fold, play, up, down, del)
	}
	head := container.NewBorder(nil, nil, nil, btns, c.name)

	desc := newSowEntry(true)
	desc.SetPlaceHolder("What this phase is for…")
	desc.SetText(p.Description)
	desc.OnChanged = func(t string) { p.Description, v.dirty = clipText(t), true }
	desc.onBlur = v.flush

	batch := widget.NewCheck("Send phase as one prompt (uses subagents)", func(on bool) {
		p.Batch = on
		v.dirty = true
		v.flush()
	})
	batch.Checked = p.Batch
	done := widget.NewCheck("Phase done", func(on bool) {
		if v.loading {
			return
		}
		p.Done = on
		delete(v.expanded, p.ID) // back to the default: done collapsed
		v.dirty = true
		v.flush()
		v.updatePlay()
		setEnabled(c.play, v.sow() != nil && v.sow().phasePlayable(p))
		v.rebuild()
	})
	done.Checked = p.Done
	c.done = done
	var pickRow fyne.CanvasObject = container.NewVBox()
	if _, row := v.choiceRow(&p.Model, &p.Effort); row != nil {
		pickRow = row
	}

	c.list = container.NewVBox()
	for _, t := range p.Tasks {
		r := newSowRow(v, p, t)
		c.rows = append(c.rows, r)
		c.list.Add(r)
	}
	if len(p.Tasks) == 0 {
		none := widget.NewLabel("No tasks: add one below, or drag one here.")
		none.Importance = widget.LowImportance
		c.list.Add(none)
	}

	c.add = newSowEntry(false)
	c.add.onEsc = v.exit
	c.add.SetPlaceHolder("Add task…  (Enter)")
	c.add.OnSubmitted = func(text string) {
		if p.AddTask(text) == nil {
			return
		}
		v.focusAdd = p.ID
		v.changed()
	}

	hide := container.NewVBox(desc, batch)
	rest := container.NewVBox(pickRow, c.list, c.add)
	if collapsed {
		hide.Hide()
		rest.Hide()
	}
	c.collapsed = collapsed
	c.obj = infoCard(container.NewVBox(head, hide, done, rest))
	return c
}

// addPhase adds an empty phase and puts the cursor in its name.
func (v *sowView) addPhase() {
	s := v.sow()
	if s == nil {
		return
	}
	p := s.AddPhase("")
	v.focusNew = p.ID
	v.changed()
	v.scroll.ScrollToBottom()
}

// deletePhase deletes p, once confirmed if it has tasks.
func (v *sowView) deletePhase(p *SoWPhase) {
	del := func() {
		if s := v.sow(); s != nil {
			s.RemovePhase(p.ID)
			v.changed()
		}
	}
	if len(p.Tasks) == 0 {
		del()
		return
	}
	showConfirm("Delete phase",
		fmt.Sprintf("Delete %q and its %d tasks?", p.Name, len(p.Tasks)),
		func(ok bool) {
			if ok {
				del()
			}
		}, v.u.win)
}

// deleteSoW deletes the statement of work, once confirmed, and leaves the
// page.
func (v *sowView) deleteSoW() {
	s := v.sow()
	if s == nil {
		return
	}
	showConfirm("Delete statement of work",
		fmt.Sprintf("Delete %q with its description, phases and tasks?", s.Name),
		func(ok bool) {
			if !ok {
				return
			}
			v.u.board.ContextFor(v.key).RemoveSoW(v.id)
			v.u.board.PruneContexts()
			v.dirty = false // nothing left to save but the deletion
			if v.live() {
				v.u.save()
			}
			v.exit()
		}, v.u.win)
}

// copyJSON puts the statement of work on the clipboard as JSON.
func (v *sowView) copyJSON() {
	if s := v.sow(); !s.empty() {
		v.u.app.Clipboard().SetContent(s.JSON())
		v.copyBtn.SetText("Copied")
	}
}

// replace gives the statement of work shown the description and phases of
// s, keeping its name.
func (v *sowView) replace(s *SoW) {
	cur := v.sow()
	if cur == nil {
		return
	}
	cur.Description, cur.Phases = s.Description, s.Phases
	v.load()
	v.changed()
}

// sowImport is the import dialog's parts.
type sowImport struct {
	text    *sowEntry
	problem *widget.Label
	do      func() // what the Import button does
}

// importDialog asks for JSON to read the statement of work from. A problem
// with it is shown in the dialog, so that what was pasted isn't lost.
func (v *sowView) importDialog() *sowImport {
	u := v.u
	e := newSowEntry(true)
	e.Wrapping = fyne.TextWrapOff
	e.TextStyle = fyne.TextStyle{Monospace: true}
	e.SetMinRowsVisible(16)
	e.SetPlaceHolder(sowJSONExample)
	problem := widget.NewLabel("")
	problem.Importance = widget.DangerImportance
	problem.Wrapping = fyne.TextWrapWord
	e.OnChanged = func(string) { problem.SetText("") }

	var d *dialog.CustomDialog
	do := func() {
		s, err := parseSoW([]byte(e.Text))
		if err != nil {
			problem.SetText(err.Error())
			return
		}
		apply := func() {
			d.Hide()
			v.replace(s)
		}
		if !v.sow().empty() {
			showConfirm("Replace statement of work", "This replaces the current statement of work, its phases and tasks.",
				func(ok bool) {
					if ok {
						apply()
					}
				}, u.win)
			return
		}
		apply()
	}
	paste := newIconButton("Paste clipboard", theme.ContentPasteIcon(), func() {
		clip := u.app.Clipboard().Content()
		if len(clip) > sowMaxJSONBytes { // don't load a huge clipboard into the box
			problem.SetText(fmt.Sprintf("The clipboard is too big (over %d KiB)", sowMaxJSONBytes>>10))
			return
		}
		e.SetText(clip)
	})
	imp := newIconButton("Import", theme.ConfirmIcon(), do)
	imp.Importance = widget.HighImportance
	content := container.NewBorder(nil, container.NewVBox(problem, container.NewHBox(paste, imp)), nil, nil, e)
	d = newCustomDialog("Paste statement of work (JSON)", "Cancel", content, u.win)
	d.Resize(u.bigDialogSize(fyne.NewSize(700, 560)))
	modals.show(d)
	u.win.Canvas().Focus(e)
	return &sowImport{text: e, problem: problem, do: do}
}

// promptDialog shows the prompt that has an AI model write the JSON for the
// import from a markdown document (sowAIPrompt), to read or copy into an
// agent chat. The text can be edited before it is copied. It returns the
// box with the text and the Copy button.
func (v *sowView) promptDialog() (*sowEntry, *kbButton) { return v.u.sowPromptDialog() }

// sowPromptDialog is the AI prompt dialog, also offered by the statements
// of work sub-menu.
func (u *ui) sowPromptDialog() (*sowEntry, *kbButton) {
	e := newSowEntry(true)
	e.Wrapping = fyne.TextWrapWord
	e.SetMinRowsVisible(16)
	e.SetText(sowAIPrompt())
	note := widget.NewLabel("Give this to an AI model with your markdown document after it, then paste its JSON reply into the import box.")
	note.Importance = widget.LowImportance
	note.Wrapping = fyne.TextWrapWord

	cp := newIconButton("Copy prompt", theme.ContentCopyIcon(), nil)
	cp.OnTapped = func() {
		u.app.Clipboard().SetContent(e.Text)
		cp.SetText("Copied")
	}
	e.OnChanged = func(string) { cp.SetText("Copy prompt") }
	content := container.NewBorder(note, container.NewHBox(cp), nil, nil, e)
	d := newCustomDialog("AI prompt: markdown to statement of work", "Close", content, u.win)
	d.Resize(u.bigDialogSize(fyne.NewSize(700, 560)))
	modals.show(d)
	u.win.Canvas().Focus(e)
	return e, cp
}

// sowEdit is the Edit task dialog and its boxes.
type sowEdit struct {
	dlg  *formDialog
	text *sowEntry
	desc *sowEntry
}

// editTask changes a task's text and description in a dialog; Ctrl+N in
// either box saves it.
func (v *sowView) editTask(t *SoWTask) *sowEdit {
	u := v.u
	text := newSowEntry(false)
	text.SetText(t.Text)
	text.Validator = func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New("text required")
		}
		return nil
	}
	desc := newSowEntry(true)
	desc.SetText(t.Description)
	taskField := newLargeField(u.app, text)
	taskField.Validator = text.Validator // shows the hint, as for an escEntry
	var dlg *formDialog
	dlg = newFormDialog("Edit task", "Save", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Task", taskField),
		widget.NewFormItem("Details", newLargeField(u.app, desc)),
	}, func(ok bool) {
		if !ok {
			return
		}
		if _, _, cur := v.sow().FindTask(t.ID); cur == nil { // deleted meanwhile
			return
		}
		t.Text = clipText(strings.TrimSpace(text.Text))
		t.Description = clipText(strings.TrimSpace(desc.Text))
		v.changed()
	}, u.win)
	text.OnSubmitted = func(string) { dlg.Submit() }
	text.onSave, desc.onSave = dlg.Submit, dlg.Submit
	dlg.Resize(u.bigDialogSize(fyne.NewSize(560, 0)))
	modals.show(dlg)
	u.win.Canvas().Focus(text)
	return &sowEdit{dlg: dlg, text: text, desc: desc}
}

// ---------------------------------------------------------- task rows

// sowRow is a task's row. A drag starting anywhere on it, except on its
// buttons, moves the task.
type sowRow struct {
	widget.BaseWidget
	v       *sowView
	phaseID string
	task    *SoWTask
	content fyne.CanvasObject
	play    *kbButton // sends just this task to the agent
}

var _ fyne.Draggable = (*sowRow)(nil)

func newSowRow(v *sowView, p *SoWPhase, t *SoWTask) *sowRow {
	r := &sowRow{v: v, phaseID: p.ID, task: t}

	text := widget.NewLabel(t.Text)
	text.Wrapping = fyne.TextWrapWord
	body := fyne.CanvasObject(text)
	if t.Description != "" {
		d := widget.NewLabel(t.Description)
		d.Wrapping = fyne.TextWrapWord
		d.Importance = widget.LowImportance
		body = container.NewVBox(text, d)
	}
	eye := theme.VisibilityIcon()
	if t.Ignored {
		eye = theme.VisibilityOffIcon()
		text.Importance = widget.LowImportance
		text.TextStyle = fyne.TextStyle{Italic: true}
		text.SetText(t.Text + "  (ignored)")
	}
	if t.Done && !t.Ignored {
		text.Importance = widget.LowImportance
		text.SetText(t.Text + "  (done)")
	}
	if run := v.u.sowRunOf(v.id); t.inProgress() || (run != nil && run.taskID == t.ID) {
		text.SetText(t.Text + "  (in progress)")
	}
	toggle := newIconButton("", eye, func() {
		t.Ignored = !t.Ignored
		v.changed()
	})
	toggle.Importance = widget.LowImportance
	var tick fyne.Resource = theme.NewDisabledResource(theme.ConfirmIcon())
	if t.Done {
		tick = theme.NewSuccessThemedResource(theme.ConfirmIcon())
	}
	doneBtn := newIconButton("", tick, func() {
		t.Done = !t.Done
		if !t.Done {
			p.EndSent = false // the phase's end prompt is due again
		}
		v.changed()
	})
	doneBtn.Importance = widget.LowImportance
	edit := newIconButton("", theme.DocumentCreateIcon(), func() { v.editTask(t) })
	edit.Importance = widget.LowImportance
	del := newIconButton("", theme.DeleteIcon(), func() {
		if s := v.sow(); s != nil {
			s.RemoveTask(t.ID)
			v.changed()
		}
	})
	del.Importance = widget.LowImportance

	play := newIconButton("", theme.MediaPlayIcon(), func() {
		v.flush()
		if comp := v.u.componentByID(v.compID); comp != nil {
			v.u.sowPlayTask(comp, v.id, p.ID, t.ID)
		}
	})
	play.Importance = widget.LowImportance
	setEnabled(play, !t.Done && !t.Ignored)
	r.play = play

	grip := widget.NewIcon(theme.MenuIcon())
	r.content = container.NewBorder(nil, nil, container.NewHBox(grip, toggle, doneBtn), container.NewHBox(play, edit, del), body)
	r.ExtendBaseWidget(r)
	return r
}

func (r *sowRow) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(r.content) }

func (r *sowRow) Dragged(ev *fyne.DragEvent) { r.v.dragged(r, ev) }
func (r *sowRow) DragEnd()                   { r.v.dragEnd(r) }

// ------------------------------------------------------------- dragging

// dragged follows a task's row being dragged: dims the row, scrolls the
// list if the pointer is by its edge, and shows where the task would land.
func (v *sowView) dragged(r *sowRow, ev *fyne.DragEvent) {
	drv := fyne.CurrentApp().Driver()
	origin := drv.AbsolutePositionForObject(v.body)
	if v.drag.taskID != r.task.ID {
		v.drag = sowDrag{taskID: r.task.ID}
		pos := drv.AbsolutePositionForObject(r).Subtract(origin)
		v.source.Move(pos)
		v.source.Resize(r.Size())
		v.source.Show()
	}
	v.autoScroll(ev.AbsolutePosition.Y)
	origin = drv.AbsolutePositionForObject(v.body) // it moved if the list did
	y := ev.AbsolutePosition.Y

	v.drag.phase = ""
	v.marker.Hide()
	if len(v.cards) > 0 {
		spans := make([][2]float32, len(v.cards))
		for i, c := range v.cards {
			top := drv.AbsolutePositionForObject(c.obj).Y
			spans[i] = [2]float32{top, top + c.obj.Size().Height}
		}
		c := v.cards[spanAt(spans, y)]
		var centers []float32
		var rows []*sowRow // the card's rows but the dragged one
		for _, row := range c.rows {
			if row.task.ID != r.task.ID {
				rows = append(rows, row)
				centers = append(centers, drv.AbsolutePositionForObject(row).Y+row.Size().Height/2)
			}
		}
		i := sowDropSlot(centers, y)
		v.drag.phase, v.drag.index = c.phase.ID, i

		listPos := drv.AbsolutePositionForObject(c.list)
		at := listPos.Y
		switch {
		case i < len(rows):
			at = drv.AbsolutePositionForObject(rows[i]).Y
		case len(rows) > 0:
			last := rows[len(rows)-1]
			at = drv.AbsolutePositionForObject(last).Y + last.Size().Height
		}
		const thick = 3
		v.marker.Move(fyne.NewPos(listPos.X-origin.X, at-origin.Y-thick/2))
		v.marker.Resize(fyne.NewSize(c.list.Size().Width, thick))
		v.marker.Show()
	}
	v.overlay.Refresh()
}

// dragEnd drops the dragged task where the line was.
func (v *sowView) dragEnd(r *sowRow) {
	d := v.drag
	v.drag = sowDrag{}
	v.source.Hide()
	v.marker.Hide()
	v.overlay.Refresh()
	if d.taskID != r.task.ID || d.phase == "" {
		return
	}
	if s := v.sow(); s != nil && s.MoveTask(d.taskID, d.phase, d.index) {
		v.changed()
	}
}

// autoScroll scrolls the list while the pointer (at y, on the screen) is
// by its top or bottom edge.
func (v *sowView) autoScroll(y float32) {
	k := relTextScale() / textZoomDefault
	top := fyne.CurrentApp().Driver().AbsolutePositionForObject(v.scroll).Y
	bottom := top + v.scroll.Size().Height
	off := v.scroll.Offset.Y
	switch {
	case y < top+sowEdge*k:
		off -= sowScroll * k
	case y > bottom-sowEdge*k:
		off += sowScroll * k
	default:
		return
	}
	most := max(0, v.scroll.Content.MinSize().Height-v.scroll.Size().Height)
	off = max(0, min(off, most))
	if off != v.scroll.Offset.Y {
		v.scroll.ScrollToOffset(fyne.NewPos(0, off))
	}
}

// sowDropSlot is the place a dragged task takes among the other tasks of
// a phase whose rows are centred at centers (top to bottom) when dropped at
// y: after each row whose centre is above y.
func sowDropSlot(centers []float32, y float32) int {
	n := 0
	for _, c := range centers {
		if y > c {
			n++
		}
	}
	return n
}
