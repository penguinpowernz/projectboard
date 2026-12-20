package main

import (
	"errors"
	"fmt"
	"image/color"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// clockIcon marks an agent task waiting to be run (Material's "schedule").
var clockIcon = fyne.NewStaticResource("clock.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#000000" d="M11.99 2C6.47 2 2 6.48 2 12s4.47 10 9.99 10C17.52 22 22 17.52 22 12S17.52 2 11.99 2zM12 20c-4.42 0-8-3.58-8-8s3.58-8 8-8 8 3.58 8 8-3.58 8-8 8zm.5-13H11v6l5.25 3.15.75-1.23-4.5-2.67z"/></svg>`))

// agentTaskPicker (a in a component's actions) fuzzy-selects one of
// the component's agent tasks (kept by the context drawer) and starts the
// configured agent on it: Enter runs Settings.AgentCmd in the component's
// folder with the task's text as its last argument, in a new tab of the
// component's terminal page (a tmux session of its own), or in an OS
// terminal if the settings say so. Open tasks come first; done ones are
// listed after them, dimmed, so they can be run again. Each row starts
// with an icon: a green terminal while the task runs in an embedded
// terminal (a click on it goes there), else a tick when done or a clock
// while it waits.
//
// Typing always filters: Enter on a task's row activates a bar of action
// buttons (switcher.buttons), whose letters then work as hotkeys, and
// Enter again sends the task to the agent; Escape puts the buttons away so
// typing can go on. So Enter Enter starts the agent on the selected task.
//
// The tasks can be managed from here too: typing text no task has and
// Enter adds it (and selects it, the picker staying open), and with the
// buttons active e edits the selected task, d deletes it after asking
// "Really?" in place, x kills every terminal the task runs in (after
// "Really?" too), and Space ticks it done (or open again). Ctrl+E, Ctrl+D
// and Ctrl+X do the same while typing.
//
// m (Ctrl+M while typing) marks the selected task, shown in blue, or
// unmarks it; with tasks marked, Enter starts the agent on all of them at
// once (see startAgentOnTasks) rather than on the selected one. With none
// marked, Enter on a task already running in one of the component's
// terminals goes to that terminal instead of starting the agent again.
func (u *ui) agentTaskPicker(c *Component) { u.agentTaskPickerAt(c, "") }

// agentTaskPickerAt is agentTaskPicker with the task whose ID is current
// (if any, e.g. the shown terminal tab's task) moved to the top and
// highlighted in blue.
func (u *ui) agentTaskPickerAt(c *Component, current string) {
	key := "c:" + c.ID
	sec := ctxSectionByKey('a')
	var tasks []*ContextItem
	marked := map[string]bool{} // marked tasks, by ID
	load := func() []switcherItem {
		tasks = currentFirst(agentTasks(u.board.ContextFor(key)), current)
		items := u.agentTaskItems(c, tasks)
		if len(tasks) > 0 && current != "" && tasks[0].ID == current {
			items[0].current = true
		}
		for i, t := range tasks {
			items[i].marked = marked[t.ID]
		}
		return items
	}
	// task gives the i'th task if it and c are still there.
	task := func(i int) *ContextItem {
		if u.componentByID(c.ID) != c || i < 0 || i >= len(tasks) ||
			!ctxHasItem(u.board.ContextFor(key), sec, tasks[i]) {
			return nil
		}
		return tasks[i]
	}
	where := "a new terminal tab"
	if u.board.Settings.AgentInOSTerminal {
		where = "an OS terminal"
	}
	var refresh func()
	refresh = u.showSwitcher(switcher{
		title:           "Start agent – " + componentTitle(c),
		placeholder:     "type to filter agent tasks, or a new one…",
		empty:           "No agent tasks for this component yet. Type one and Enter to add it · Esc to close",
		hint:            "↑/↓ select · Enter for the task's actions, Enter again to start " + agentName(u.board) + " in " + where + " (on the marked tasks, if any), or go to a running task's terminal · Ctrl+M mark · Ctrl+L link to the shown terminal · Ctrl+E edit · Ctrl+D delete · Ctrl+X kill terminals · Esc close",
		items:           load(),
		reload:          load,
		createWhat:      "agent task",
		createKeepsOpen: true,
		createOnlyOver:  35, // longer text is a new task, not a search
		buttons:         true,
		halfWidth:       true,
		chooseLabel:     "Send to " + capitalize(agentName(u.board)),
		chooseIcon:      theme.MailSendIcon(),
		create: func(text string) {
			if u.componentByID(c.ID) != c {
				return
			}
			items := sec.items(u.board.EnsureContext(key))
			*items = append(*items, &ContextItem{ID: newID(), Text: text})
			u.itemsChanged()
		},
		choose: func(i int) {
			var picked []*ContextItem
			for j, t := range tasks {
				if marked[t.ID] && task(j) != nil {
					picked = append(picked, t)
				}
			}
			if len(picked) > 0 {
				u.startAgentOnTasks(c, picked)
			} else if it := task(i); it != nil {
				if l, running := u.taskTerms[it.ID]; running && l.compID == c.ID {
					u.goToTaskTerminal(it.ID)
				} else {
					u.startAgent(c, it)
				}
			}
		},
		keys: []switcherKey{
			{r: 'm', name: fyne.KeyM, label: "Mark", icon: theme.CheckButtonCheckedIcon(), fn: func(i int) {
				if it := task(i); it != nil {
					if marked[it.ID] {
						delete(marked, it.ID)
					} else {
						marked[it.ID] = true
					}
				}
			}},
			{r: 'e', name: fyne.KeyE, label: "Edit", icon: theme.DocumentCreateIcon(), dialog: true, fn: func(i int) {
				if it := task(i); it != nil {
					u.editCtxItem(key, sec, it, func() {
						u.itemsChanged()
						refresh()
					})
				}
			}},
			{r: 'd', name: fyne.KeyD, label: "Delete", icon: theme.DeleteIcon(), confirm: "delete", fn: func(i int) {
				if it := task(i); it != nil {
					u.removeCtxItem(key, sec, it, u.itemsChanged)
				}
			}},
			{r: 'l', name: fyne.KeyL, label: "Link to shown terminal", icon: theme.ComputerIcon(), fn: func(i int) {
				if it := task(i); it != nil {
					u.tieTaskToShownTab(c, it)
				}
			}},
			{r: 'x', name: fyne.KeyX, label: "Kill terminals", icon: theme.CancelIcon(), confirm: "kill its terminals", fn: func(i int) {
				if it := task(i); it != nil {
					if u.killTaskTerminals(it.ID) == 0 {
						u.toast.show("That task has no terminal running")
					}
				}
			}},
			{r: ' ', label: "Done", icon: theme.ConfirmIcon(), fn: func(i int) {
				if it := task(i); it != nil {
					it.setDone(!it.Done)
					u.itemsChanged()
				}
			}},
		},
	})
}

// agentTaskItems are the agent task picker's rows for c's tasks, each
// with an icon: a green terminal (a button going to it) while the task
// runs in one of c's terminal tabs, else a tick if it is done, or a clock
// while it waits. Done tasks are dimmed. The selected row shows the
// task's whole text, wrapped.
func (u *ui) agentTaskItems(c *Component, tasks []*ContextItem) []switcherItem {
	items := make([]switcherItem, len(tasks))
	for i, t := range tasks {
		line := oneLine(t.Text)
		it := switcherItem{label: line, match: line, color: color.Transparent, dim: t.Done, full: strings.TrimSpace(t.Text)}
		switch l, running := u.taskTerms[t.ID]; {
		case running && l.compID == c.ID:
			id := t.ID
			it.icon = theme.NewSuccessThemedResource(theme.ComputerIcon())
			it.iconTap = func() { u.goToTaskTerminal(id) }
		case t.Done:
			it.icon = theme.NewSuccessThemedResource(theme.ConfirmIcon())
		default:
			it.icon = theme.NewThemedResource(clockIcon)
		}
		items[i] = it
	}
	return items
}

// ctxSectionByKey is the context section with hotkey r (see ctxSections).
func ctxSectionByKey(r rune) *ctxSection {
	for _, s := range ctxSections() {
		if s.key == r {
			return s
		}
	}
	return nil
}

// agentTasks lists ctx's agent tasks with text, open ones first in the
// drawer's order, then the done ones, most recently closed first.
func agentTasks(ctx *Context) []*ContextItem {
	if ctx == nil {
		return nil
	}
	return openFirst(ctx.AgentTasks)
}

// currentFirst moves the item whose ID is id (if any) to the front of
// items, keeping the others' order.
func currentFirst(items []*ContextItem, id string) []*ContextItem {
	for i, t := range items {
		if id != "" && t.ID == id {
			out := append([]*ContextItem{t}, items[:i]...)
			return append(out, items[i+1:]...)
		}
	}
	return items
}

// openFirst lists items with text, open ones first in the drawer's order,
// then the done ones, most recently closed first.
func openFirst(items []*ContextItem) []*ContextItem {
	var open, done []*ContextItem
	for _, t := range items {
		switch {
		case t == nil || strings.TrimSpace(t.Text) == "":
		case t.Done:
			done = append(done, t)
		default:
			open = append(open, t)
		}
	}
	sortDone(done)
	return append(open, done...)
}

// doneLast returns a copy of items with the open ones first in their order,
// then the done ones, most recently closed first. Unlike openFirst it keeps
// items with no text.
func doneLast(items []*ContextItem) []*ContextItem {
	var open, done []*ContextItem
	for _, t := range items {
		if t.Done {
			done = append(done, t)
		} else {
			open = append(open, t)
		}
	}
	sortDone(done)
	return append(open, done...)
}

// sortDone orders done items most recently closed first; those with no
// closing time keep their order after the rest.
func sortDone(done []*ContextItem) {
	sort.SliceStable(done, func(i, j int) bool { return done[i].ClosedAt > done[j].ClosedAt })
}

// startAgent runs the configured agent on the agent task it in c's folder.
// The task's text goes to the agent as a single argument (see
// Board.AgentArgv), never through a shell string of our making: the
// embedded tab quotes every word for tmux (shellJoin), and the OS terminal
// command gets them as "$@". An embedded tab is linked to the task
// (taskterm.go), so each can be reached from the other.
//
// It asks first which extra instructions to add to the task (see
// agentOptions): a review for bugs and security issues, and a commit, and
// which model and effort to run it with, kept on the task for next time.
func (u *ui) startAgent(c *Component, it *ContextItem) {
	u.agentOptions(c, it.Text, it.Agent, func(prompt string, ch AgentChoice) {
		if u.componentByID(c.ID) != c {
			return
		}
		u.keepAgentChoice(ch, it)
		u.startAgentTitled(c, agentName(u.board), prompt, it.ID, ch)
	})
}

// keepAgentChoice notes ch on each of tasks, as the model and effort they
// were last started with, and saves the board if that changed anything.
func (u *ui) keepAgentChoice(ch AgentChoice, tasks ...*ContextItem) {
	changed := false
	for _, t := range tasks {
		if t.Agent == nil || *t.Agent != ch {
			c := ch
			t.Agent = &c
			changed = true
		}
	}
	if changed {
		u.save()
	}
}

// startAgentOnTasks runs the configured agent on several of c's agent
// tasks at once: one prompt lists them all (agentTasksText), with the
// extra instructions agentOptions asks for. The terminal tab is linked to
// the first of them.
func (u *ui) startAgentOnTasks(c *Component, tasks []*ContextItem) {
	if len(tasks) == 1 {
		u.startAgent(c, tasks[0])
		return
	}
	texts := make([]string, len(tasks))
	for i, t := range tasks {
		texts[i] = t.Text
	}
	u.agentOptions(c, agentTasksText(texts), tasks[0].Agent, func(prompt string, ch AgentChoice) {
		if u.componentByID(c.ID) != c {
			return
		}
		u.keepAgentChoice(ch, tasks...)
		u.startAgentTitled(c, agentName(u.board), prompt, tasks[0].ID, ch)
	})
}

// agentTasksText is one prompt asking for all of tasks to be done, each
// numbered; a single task is its own text.
func agentTasksText(tasks []string) string {
	var parts []string
	for _, t := range tasks {
		if t = strings.TrimSpace(t); t != "" {
			parts = append(parts, t)
		}
	}
	if len(parts) == 1 {
		return parts[0]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Do each of the following %d tasks.", len(parts))
	for i, t := range parts {
		fmt.Fprintf(&b, "\n\nTask %d:\n%s", i+1, t)
	}
	return b.String()
}

// startAgentTitled runs the agent on task (the prompt) in c's folder,
// with title for the terminal tab, which is linked to the context item
// with ID taskID (if not ""), and with the model and effort ch.
func (u *ui) startAgentTitled(c *Component, title, task, taskID string, ch AgentChoice) {
	task = u.board.Settings.WithExtraContext(task)
	argv := u.board.AgentArgvWith(task, ch)
	if argv == nil {
		showErr(errors.New("the agent task is empty"), u.win)
		return
	}
	u.launchAgent(c, task, func() {
		if u.board.Settings.AgentInOSTerminal {
			runCommandArgs(u.board.AgentTerminalCmd(), c.Path, argv,
				append(c.EnvPairs(), "AGENT_TASK="+strings.TrimSpace(task)), u.commandErr)
			return
		}
		u.openTab(c, tabSpec{title: title, argv: argv, task: taskID})
	}, nil)
}

// agentName is the agent's program name for labels, e.g. "claude".
func agentName(b *Board) string {
	if f := strings.Fields(b.Settings.AgentCmd); len(f) > 0 {
		name := f[0]
		if i := strings.LastIndexByte(name, '/'); i >= 0 && i < len(name)-1 {
			name = name[i+1:]
		}
		return name
	}
	return defaultAgentCmd
}

// oneLine collapses text's whitespace, newlines included, to single spaces.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// capitalize upper-cases s's first letter, e.g. "claude" -> "Claude".
func capitalize(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}
