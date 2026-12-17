package main

import (
	"errors"
	"image/color"
	"strings"
)

// agentTaskPicker (Shift+A in a component's actions) fuzzy-selects one of
// the component's agent tasks (kept by the context drawer) and starts the
// configured agent on it: Enter runs Settings.AgentCmd in the component's
// folder with the task's text as its last argument, in a new tab of the
// component's terminal page (a tmux session of its own), or in an OS
// terminal if the settings say so. Open tasks come first; done ones are
// listed after them, ticked, so they can be run again.
func (u *ui) agentTaskPicker(c *Component) {
	tasks := agentTasks(u.board.ContextFor("c:" + c.ID))
	items := make([]switcherItem, len(tasks))
	for i, t := range tasks {
		line := oneLine(t.Text)
		label := line
		if t.Done {
			label = "✓ " + line
		}
		items[i] = switcherItem{label: label, match: line, color: color.Transparent}
	}
	where := "a new terminal tab"
	if u.board.Settings.AgentInOSTerminal {
		where = "an OS terminal"
	}
	u.showSwitcher(switcher{
		title:       "Start agent – " + componentTitle(c),
		placeholder: "type to filter agent tasks…",
		empty:       "No agent tasks for this component yet. Add some in the context drawer (A). Esc to close.",
		hint:        "↑/↓ to select · Enter to start " + agentName(u.board) + " in " + where + " · Esc to close",
		items:       items,
		choose: func(i int) {
			if u.componentByID(c.ID) != c {
				return // removed meanwhile
			}
			u.startAgent(c, tasks[i].Text)
		},
	})
}

// agentTasks lists ctx's agent tasks with text, open ones first, each group
// in the drawer's order.
func agentTasks(ctx *Context) []*ContextItem {
	if ctx == nil {
		return nil
	}
	return openFirst(ctx.AgentTasks)
}

// openFirst lists items with text, open ones first, each group in the
// drawer's order.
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
	return append(open, done...)
}

// startAgent runs the configured agent on task in c's folder. The task's
// text goes to the agent as a single argument (see Board.AgentArgv), never
// through a shell string of our making: the embedded tab quotes every word
// for tmux (shellJoin), and the OS terminal command gets them as "$@".
func (u *ui) startAgent(c *Component, task string) {
	u.startAgentTitled(c, agentName(u.board), task)
}

// startAgentTitled is startAgent with title for the terminal tab.
func (u *ui) startAgentTitled(c *Component, title, task string) {
	argv := u.board.AgentArgv(task)
	if argv == nil {
		showErr(errors.New("the agent task is empty"), u.win)
		return
	}
	if u.board.Settings.AgentInOSTerminal {
		runCommandArgs(u.board.AgentTerminalCmd(), c.Path, argv,
			[]string{"AGENT_TASK=" + strings.TrimSpace(task)}, u.commandErr)
		return
	}
	u.OpenTerminalTab(c, title, argv...)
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
