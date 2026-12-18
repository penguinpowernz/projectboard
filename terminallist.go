package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
)

// The running-terminals list (Ctrl+T, or Ctrl+Shift+L inside a terminal)
// is a fuzzy modal of every component terminal running in tmux, open in a
// tab or not, showing what each runs and where. Enter goes to the
// terminal; x (Ctrl+X) kills it and whatever runs in it; b (Ctrl+B) starts
// a new terminal in the same folder. The plain keys act only while the
// filter is empty, since typing filters.
//
// Ctrl+T is left alone while a terminal has focus: the terminal sends every
// Ctrl+letter to the program in it as well as running any shortcut, so the
// shell would get ^T (transpose) too. Ctrl+Shift+L is used there instead.
// On a component's page Ctrl+T keeps unlocking its actions (task 42).

// terminalListShortcut opens the list from inside a terminal.
var terminalListShortcut = &desktop.CustomShortcut{KeyName: fyne.KeyL,
	Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift}

// shellNames are programs that count as an idle prompt rather than as
// something running.
var shellNames = map[string]bool{
	"sh": true, "bash": true, "zsh": true, "fish": true, "dash": true, "ksh": true,
	"mksh": true, "tcsh": true, "csh": true, "nu": true, "elvish": true, "xonsh": true,
	"ash": true, "yash": true, "oksh": true, "pwsh": true,
}

// isShellCommand reports whether a pane's current command is just a shell
// (so the terminal is idle). Login shells show as "-bash".
func isShellCommand(cmd string) bool {
	cmd = filepath.Base(strings.TrimPrefix(strings.TrimSpace(cmd), "-"))
	if cmd == "" || cmd == "." {
		return true
	}
	if shellNames[cmd] {
		return true
	}
	if sh := os.Getenv("SHELL"); sh != "" && cmd == filepath.Base(sh) {
		return true
	}
	return false
}

// terminalItem describes a running terminal as a switcher row.
func terminalItem(r runningTerminal, projectPath string) switcherItem {
	name := r.Comp.Name
	if strings.TrimSpace(name) == "" {
		name = tildePath(r.Comp.Path)
	}
	status := "idle"
	col := theme.Color(theme.ColorNameDisabled)
	if !isShellCommand(r.Command) {
		status = "running " + r.Command
		col = theme.Color(theme.ColorNameSuccess)
	} else if r.Command != "" {
		status = "idle (" + r.Command + ")"
	}
	if txt, c := agentStateLabel(r.State); txt != "" && !isShellCommand(r.Command) {
		status, col = txt+" ("+r.Command+")", c
	}
	where := tildePath(r.PWD)
	if where == "" {
		where = "?"
	}
	label := fmt.Sprintf("%s #%d  ·  %s  ·  %s", name, r.N, status, where)
	if r.Tab == nil {
		label += "  ·  not open"
	}
	match := name + " " + r.Command + " " + where
	if projectPath != "" {
		match += " " + projectPath
	}
	return switcherItem{label: label, match: match, color: col}
}

// terminalList (Ctrl+T) shows the running-terminals modal.
func (u *ui) terminalList() {
	if modals.top() != nil {
		return
	}
	var terms []runningTerminal
	load := func() []switcherItem {
		terms = u.RunningTerminals()
		items := make([]switcherItem, len(terms))
		for i, r := range terms {
			path := ""
			if p := u.board.Project(r.Comp.ProjectID); p != nil {
				path = strings.Join(u.board.ProjectPath(p), " ")
			}
			items[i] = terminalItem(r, path)
		}
		return items
	}
	items := load()

	// Start on the terminal being shown, if any.
	start := 0
	if set := u.cpage.sets[u.cpage.compID]; set != nil {
		if t := set.selected(); t != nil {
			for i, r := range terms {
				if r.Session == t.Session {
					start = i
				}
			}
		}
	}

	at := func(i int) (runningTerminal, bool) {
		if i < 0 || i >= len(terms) {
			return runningTerminal{}, false
		}
		return terms[i], true
	}
	u.showSwitcher(switcher{
		title:       "Running terminals",
		placeholder: "type to filter terminals…",
		empty:       "No terminals running. Open one with t on a component's actions.",
		hint:        "↑/↓ select · Enter go to it · x kill · b new terminal in its folder (Ctrl+X/Ctrl+B while filtering) · Esc close",
		items:       items,
		start:       start,
		reload:      load,
		choose: func(i int) {
			if r, ok := at(i); ok {
				u.goToTerminal(r.Comp.ID, r.Session)
			}
		},
		keys: []switcherKey{
			{r: 'x', name: fyne.KeyX, fn: func(i int) {
				if r, ok := at(i); ok {
					u.killTerminal(r.Session)
				}
			}},
			{r: 'b', name: fyne.KeyB, close: true, fn: func(i int) {
				if r, ok := at(i); ok {
					if c := u.componentByID(r.Comp.ID); c != nil {
						u.openTerminalTabIn(c, r.PWD, "")
					}
				}
			}},
		},
	})
}

// goToTerminal shows the terminal page of the component with the given ID
// on the tab of the given tmux session, attaching the session as a tab if
// it isn't open in one.
func (u *ui) goToTerminal(compID, session string) {
	c := u.componentByID(compID)
	if c == nil {
		return
	}
	n, ok := parseTabSession(c.ID, session)
	if !ok {
		return
	}
	set := u.termSet(c) // a new set attaches every running session
	var t *termTab
	for _, o := range set.list {
		if o.Session == session {
			t = o
		}
	}
	if t == nil {
		spec := tabSpec{}
		for _, p := range tmuxPanes() {
			if p.Session == session {
				spec.title, spec.task = p.Title, p.Task
			}
		}
		t = u.addTerminalTab(c, set, n, spec)
	}
	set.tabs.Select(t.item)
	u.showTermSet(c, set)
}

// killTerminal ends a tmux session and everything running in it, closing
// its tab if one is open.
func (u *ui) killTerminal(session string) {
	for _, t := range u.TerminalTabs() {
		if t.Session == session {
			u.closeTerminalTab(t)
			return
		}
	}
	if err := tmuxKill(session); err != nil {
		fyne.LogError("killing tmux session "+session, err)
	}
	u.unlinkTaskTerm(session)
}
