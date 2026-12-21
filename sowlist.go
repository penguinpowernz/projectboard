package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The statements of work menu: s on a component's actions opens a sub-menu
// with Create (n), List (l), Import from file (o), Import (i), AI prompt (p) and the sowRecent most recently used statements
// of work, named on their buttons and picked with 1, 2 and 3.

// sowRecent is how many statements of work the sub-menu offers by number.
const sowRecent = 3

// sowButtonName is a statement of work's name as it fits on a button.
func sowButtonName(s *SoW) string { return shorten(s.Name, 40) }

// sowActions is the statements of work sub-menu for c (keyAction.sub). It
// is made when the component's actions are, so the recent ones are those
// then; openSoW copes with one that has gone since.
func (u *ui) sowActions(c *Component) []keyAction {
	acts := []keyAction{
		{key: 'n', label: "Create statement of work…", short: "Create", icon: theme.ContentAddIcon(), run: func() { u.sowCreateDialog(c) }},
		{key: 'l', label: "List statements of work", short: "List", icon: theme.ListIcon(), run: func() { u.showSoWList(c) }},
		{key: 'o', label: "Import from file…", short: "Import file", icon: theme.FolderOpenIcon(), run: func() { u.sowImportFile(c) }},
		{key: 'i', label: "Import…", short: "Import", icon: theme.ContentPasteIcon(), run: func() { u.sowImportDialog(c) }},
		{key: 'p', label: "AI prompt example…", short: "AI prompt", icon: theme.HelpIcon(), run: func() { u.sowPromptDialog() }},
	}
	for i, s := range u.board.ContextFor("c:" + c.ID).RecentSoWs(sowRecent) {
		id, name := s.ID, sowButtonName(s)
		acts = append(acts, keyAction{
			key: rune('1' + i), label: name, short: name, icon: theme.ContentPasteIcon(),
			run: func() { u.openSoW(c, id) },
		})
	}
	return acts
}

// importSoW makes a new statement of work called name in c from JSON and
// opens it. A problem with the JSON or the name is the error.
func (u *ui) importSoW(c *Component, name string, data []byte) (*sowView, error) {
	in, err := parseSoW(data)
	if err != nil {
		return nil, err
	}
	if u.componentByID(c.ID) == nil {
		return nil, errors.New("the component has gone")
	}
	ctx := u.board.EnsureContext("c:" + c.ID)
	s, err := ctx.AddSoW(name)
	if err != nil {
		u.board.PruneContexts()
		return nil, err
	}
	s.Description, s.Phases = in.Description, in.Phases
	u.save()
	return u.showSoWPage(c, s.ID), nil
}

// sowImportFile asks for a JSON file, starting in c's folder, and imports
// it as a new statement of work named after the file.
func (u *ui) sowImportFile(c *Component) *dialog.FileDialog {
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil {
			showErr(err, u.win)
			return
		}
		if r == nil {
			return
		}
		defer r.Close()
		data, err := io.ReadAll(io.LimitReader(r, sowMaxJSONBytes+1))
		if err == nil {
			name := strings.TrimSuffix(r.URI().Name(), filepath.Ext(r.URI().Name()))
			_, err = u.importSoW(c, firstNonBlank(name, "Imported"), data)
		}
		if err != nil {
			showErr(err, u.win)
		}
	}, u.win)
	d.SetFilter(storage.NewExtensionFileFilter([]string{".json"}))
	if c.Path != "" {
		if l, err := storage.ListerForURI(storage.NewFileURI(c.Path)); err == nil {
			d.SetLocation(l)
		}
	}
	d.Resize(u.bigDialogSize(fyne.NewSize(800, 560)))
	d.Show()
	return d
}

// sowImportDialog asks for a name and pasted JSON, and imports them as a
// new statement of work for c. A problem is shown in the dialog so that
// what was pasted isn't lost.
func (u *ui) sowImportDialog(c *Component) *sowImport {
	name := newEscEntry()
	name.SetPlaceHolder("Name, e.g. Initial release")
	e := newSowEntry(true)
	e.Wrapping = fyne.TextWrapOff
	e.SetPlaceHolder("Paste the statement of work JSON here")
	e.SetMinRowsVisible(14)
	problem := widget.NewLabel("")
	problem.Importance = widget.DangerImportance
	problem.Wrapping = fyne.TextWrapWord
	e.OnChanged = func(string) { problem.SetText("") }

	var d *dialog.CustomDialog
	do := func() {
		if clipName(name.Text) == "" {
			problem.SetText("name required")
			return
		}
		if _, err := u.importSoW(c, name.Text, []byte(e.Text)); err != nil {
			problem.SetText(err.Error())
			return
		}
		d.Hide()
	}
	paste := newIconButton("Paste clipboard", theme.ContentPasteIcon(), func() {
		clip := u.app.Clipboard().Content()
		if len(clip) > sowMaxJSONBytes {
			problem.SetText(fmt.Sprintf("The clipboard is too big (over %d KiB)", sowMaxJSONBytes>>10))
			return
		}
		e.SetText(clip)
	})
	imp := newIconButton("Import", theme.ConfirmIcon(), do)
	imp.Importance = widget.HighImportance
	content := container.NewBorder(name, container.NewVBox(problem, container.NewHBox(paste, imp)), nil, nil, e)
	d = newCustomDialog("Import statement of work (JSON)", "Cancel", content, u.win)
	d.Resize(u.bigDialogSize(fyne.NewSize(700, 560)))
	modals.show(d)
	u.win.Canvas().Focus(name)
	return &sowImport{text: e, problem: problem, do: do}
}

// openSoW opens c's statement of work with that id, or lists them if it
// has gone.
func (u *ui) openSoW(c *Component, id string) {
	if u.showSoWPage(c, id) == nil {
		u.showSoWList(c)
	}
}

// sowCreateDialog asks for the name of a new statement of work for c, and
// opens it once made. It returns the name box and the dialog.
func (u *ui) sowCreateDialog(c *Component) (*escEntry, *formDialog) {
	name := newEscEntry()
	name.SetPlaceHolder("Name, e.g. Initial release")
	name.Validator = func(s string) error {
		if clipName(s) == "" {
			return errors.New("name required")
		}
		return nil
	}
	var dlg *formDialog
	dlg = newFormDialog("New statement of work", "Create", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Name", newLargeField(u.app, name)),
	}, func(ok bool) {
		if ok {
			u.createSoW(c, name.Text)
		}
	}, u.win)
	name.OnSubmitted = func(string) { dlg.Submit() }
	dlg.Resize(u.bigDialogSize(fyne.NewSize(520, 0)))
	modals.show(dlg)
	u.win.Canvas().Focus(name)
	return name, dlg
}

// createSoW adds an empty statement of work called name to c and opens it.
// It gives nil, after showing why, if it can't.
func (u *ui) createSoW(c *Component, name string) *sowView {
	if u.componentByID(c.ID) == nil {
		return nil
	}
	ctx := u.board.EnsureContext("c:" + c.ID)
	s, err := ctx.AddSoW(name)
	if err != nil {
		u.board.PruneContexts() // in case the context was just made
		showErr(err, u.win)
		return nil
	}
	u.save()
	return u.showSoWPage(c, s.ID)
}

// sowList is an open list of a component's statements of work.
type sowList struct {
	u    *ui
	c    *Component
	dlg  *dialog.CustomDialog
	body *fyne.Container
	ids  []string // the statements of work shown, in order
}

// showSoWList lists all of c's statements of work, the most recently used
// first. Pressing one (or its number, for the first nine) opens it; the
// bin button deletes it once confirmed; n creates one.
func (u *ui) showSoWList(c *Component) *sowList {
	u.setCurrentComp(c.ID)
	l := &sowList{u: u, c: c, body: container.NewVBox()}

	create := newIconButton("Create…", theme.ContentAddIcon(), l.create)
	hint := widget.NewLabel("Press a number to open it · n to create · Esc to close")
	hint.Importance = widget.LowImportance
	content := container.NewBorder(NewPathLabel(tildePath(c.Path)), container.NewVBox(hint, container.NewHBox(create)),
		nil, nil, container.NewVScroll(l.body))

	title := "Statements of work"
	if n := strings.TrimSpace(c.Name); n != "" {
		title += " · " + n
	}
	l.dlg = newCustomDialog(title, "Close", content, u.win)
	l.dlg.Resize(u.bigDialogSize(fyne.NewSize(600, 520)))
	l.rebuild()
	modals.showWithRunes(l.dlg, func(r rune) bool {
		switch {
		case r >= '1' && r <= '9':
			l.openAt(int(r - '1'))
		case r == 'n' || r == 'N':
			l.create()
		}
		return true // letters aren't the board's now
	})
	return l
}

// rebuild shows the statements of work as they are now.
func (l *sowList) rebuild() {
	var all []*SoW
	if ctx := l.u.board.ContextFor("c:" + l.c.ID); ctx != nil {
		all = ctx.RecentSoWs(len(ctx.SoWs))
	}
	l.ids = l.ids[:0]
	var rows []fyne.CanvasObject
	hidden := 0
	for i, s := range all {
		if i >= sowMaxPerComp { // a hand-edited board with more: don't stall drawing them
			hidden = len(all) - i
			break
		}
		l.ids = append(l.ids, s.ID)
		label := shorten(s.Name, 60)
		if i < 9 {
			label = fmt.Sprintf("%d   %s", i+1, label)
		}
		open := newButton(label, func() { l.openAt(i) })
		open.Alignment = widget.ButtonAlignLeading
		sum := widget.NewLabel(s.summary())
		sum.Importance = widget.LowImportance
		del := newIconButton("", theme.DeleteIcon(), func() { l.deleteAt(i) })
		del.Importance = widget.LowImportance
		rows = append(rows, container.NewBorder(nil, nil, nil, container.NewHBox(sum, del), open))
	}
	if hidden > 0 {
		more := widget.NewLabel(fmt.Sprintf("…and %d more, the least recently used. Delete some to see them.", hidden))
		more.Importance = widget.LowImportance
		rows = append(rows, more)
	}
	if len(rows) == 0 {
		none := widget.NewLabel("No statements of work yet: create one.")
		none.Importance = widget.LowImportance
		rows = append(rows, none)
	}
	l.body.Objects = rows
	l.body.Refresh()
}

// openAt closes the list and opens the i'th statement of work in it.
func (l *sowList) openAt(i int) {
	if i < 0 || i >= len(l.ids) {
		return
	}
	id := l.ids[i]
	l.dlg.Hide()
	l.u.openSoW(l.c, id)
}

// create closes the list and asks for the name of a new statement of work.
func (l *sowList) create() {
	l.dlg.Hide()
	l.u.sowCreateDialog(l.c)
}

// deleteAt deletes the i'th statement of work in the list, once confirmed.
func (l *sowList) deleteAt(i int) {
	if i < 0 || i >= len(l.ids) {
		return
	}
	id := l.ids[i]
	s := l.u.board.ContextFor("c:" + l.c.ID).FindSoW(id)
	if s == nil {
		l.rebuild()
		return
	}
	showConfirm("Delete statement of work",
		fmt.Sprintf("Delete %q with its description, phases and tasks?", s.Name),
		func(ok bool) {
			if !ok {
				return
			}
			l.u.board.ContextFor("c:" + l.c.ID).RemoveSoW(id)
			l.u.board.PruneContexts()
			l.u.save()
			l.rebuild()
		}, l.u.win)
}
