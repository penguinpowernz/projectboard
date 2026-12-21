package main

import (
	"image/color"
	"strings"

	"fyne.io/fyne/v2/theme"
)

// notesActions is the Notes sub-menu for c (keyAction.sub): n adds a note
// and l lists them.
func (u *ui) notesActions(c *Component) []keyAction {
	return []keyAction{
		{key: 'n', label: "New note…", short: "New", icon: theme.ContentAddIcon(), run: func() { u.newNote(c) }},
		{key: 'l', label: "List notes", short: "List", icon: theme.ListIcon(), run: func() { u.showNotesList(c) }},
	}
}

// newNote puts the cursor in the notes add box for c (as the w hotkey does).
// Whatever showed the action menu has been closed by now.
func (u *ui) newNote(c *Component) {
	if u.componentByID(c.ID) != c {
		return
	}
	u.ctxHotkey("c:"+c.ID, 'w')
}

// notesItems are c's notes as switcher rows, newest first, each led by its
// "dd/mm" date when it has one. The match text also has the full date; the
// full text (shown for the selected row) is the whole note.
func notesItems(items []*ContextItem) []switcherItem {
	var out []switcherItem
	for _, n := range notesNewestFirst(items) {
		if strings.TrimSpace(n.Text) == "" {
			continue
		}
		line := oneLine(n.Text)
		label, full := line, strings.TrimSpace(n.Text)
		if d := noteDate(n); d != "" {
			label = d + "  " + line
			full = noteFullDate(n) + "\n" + full
		}
		out = append(out, switcherItem{
			label: label,
			match: strings.TrimSpace(noteFullDate(n) + " " + label),
			color: color.Transparent,
			full:  full,
		})
	}
	return out
}

// showNotesList lists c's notes, newest first, in a filterable modal.
// Enter copies the selected note's text to the clipboard.
func (u *ui) showNotesList(c *Component) {
	u.setCurrentComp(c.ID)
	var texts []string
	for _, n := range notesNewestFirst(u.board.ContextFor("c:" + c.ID).notesOrNil()) {
		if strings.TrimSpace(n.Text) != "" {
			texts = append(texts, strings.TrimSpace(n.Text))
		}
	}
	u.showSwitcher(switcher{
		title:       "Notes – " + componentTitle(c),
		placeholder: "type to filter notes…",
		empty:       "No notes for this component yet · Esc to close",
		hint:        "↑/↓ select · Enter copies the note · Esc close",
		items:       notesItems(u.board.ContextFor("c:" + c.ID).notesOrNil()),
		halfWidth:   true,
		choose: func(i int) {
			if i >= 0 && i < len(texts) {
				u.app.Clipboard().SetContent(texts[i])
			}
		},
	})
}

// notesOrNil is the context's notes, safe on nil.
func (c *Context) notesOrNil() []*ContextItem {
	if c == nil {
		return nil
	}
	return c.Notes
}
