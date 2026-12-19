package main

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// An agent or research task started in an embedded terminal is linked to
// that terminal, so each leads to the other: the task's row (in
// the context drawer, on the component page and on the item pages) gets a
// terminal button while the terminal runs, and the terminal page's header
// shows the shown tab's task, a click on which opens the component's page
// with the task on it.
//
// The link is kept in the tmux session itself, as its @pb_task option
// (tmuxTagArgs), so it survives the board restarting and goes when the
// session ends. The board keeps what tmux last said in u.taskTerms,
// refreshed off the UI thread when a page that shows tasks is opened, by
// the terminals page's polling and when a tab ends, and checked again
// before going to a terminal.

// taskTerm is the terminal a task runs in.
type taskTerm struct {
	compID  string
	session string
}

// A terminal can be tied to several tasks. Wherever a task is kept as a
// string (a pane's or tab's Task, the @pb_task option) it is the task IDs
// joined by commas, so a single ID, as saved before terminals could have
// several, reads as a list of one.

// splitTasks lists the task IDs in a comma separated string, without blanks
// or repeats.
func splitTasks(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range strings.Split(s, ",") {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// joinTasks is the string form of a list of task IDs.
func joinTasks(ids ...string) string {
	return strings.Join(splitTasks(strings.Join(ids, ",")), ",")
}

// hasTask reports whether id is among the tasks in s.
func hasTask(s, id string) bool {
	for _, t := range splitTasks(s) {
		if t == id {
			return true
		}
	}
	return false
}

// addTask is s with task id added to it.
func addTask(s, id string) string { return joinTasks(s, id) }

// taskTermsFrom works out from panes which terminal each task runs in.
// A task run more than once goes to its most recently active terminal.
// Tabs open on the terminal page count whatever tmux said, as one may
// have been started after panes were listed.
func taskTermsFrom(panes []tmuxPane, comps []*Component, tabs []*termTab) map[string]taskTerm {
	links := map[string]taskTerm{}
	active := map[string]int64{}
	for _, p := range panes {
		for _, id := range splitTasks(p.Task) {
			if a, seen := active[id]; seen && a >= p.Activity {
				continue
			}
			for _, c := range comps {
				if _, ok := parseTabSession(c.ID, p.Session); ok {
					links[id] = taskTerm{compID: c.ID, session: p.Session}
					active[id] = p.Activity
					break
				}
			}
		}
	}
	for _, t := range tabs {
		for _, id := range splitTasks(t.Task) {
			if _, ok := links[id]; !ok {
				links[id] = taskTerm{compID: t.CompID, session: t.Session}
			}
		}
	}
	return links
}

// setTaskTerms takes the links from panes, redrawing what shows them if
// they changed.
func (u *ui) setTaskTerms(panes []tmuxPane) {
	if u.info != nil {
		u.info.setTermPanes(panes) // the component page's terminals card
	}
	links := taskTermsFrom(panes, u.board.Components, u.TerminalTabs())
	if sameTaskTerms(links, u.taskTerms) {
		return
	}
	u.taskTerms = links
	u.taskTermsChanged()
}

func sameTaskTerms(a, b map[string]taskTerm) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// taskTermsInline makes refreshTaskTerms ask tmux on the calling goroutine.
// The tests set it: Fyne's test driver runs fyne.Do on the calling
// goroutine, so a background refresh would redraw the UI of a finished
// test while the next one is drawing, racing on Fyne's global theme stack.
var taskTermsInline bool

// refreshTaskTerms asks tmux for the links off the UI thread; one asking
// at a time.
func (u *ui) refreshTaskTerms() {
	if taskTermsInline {
		u.setTaskTerms(tmuxPanes())
		return
	}
	if u.taskTermsBusy {
		return
	}
	u.taskTermsBusy = true
	go func() {
		panes := tmuxPanes()
		fyne.Do(func() {
			u.taskTermsBusy = false
			u.setTaskTerms(panes)
		})
	}()
}

// linkTaskTerm links task to a session just started for it.
func (u *ui) linkTaskTerm(task, compID, session string) {
	if u.taskTerms == nil {
		u.taskTerms = map[string]taskTerm{}
	}
	l := taskTerm{compID: compID, session: session}
	if u.taskTerms[task] == l {
		return
	}
	u.taskTerms[task] = l
	u.taskTermsChanged()
}

// unlinkTaskTerm drops the links to a session that has ended.
func (u *ui) unlinkTaskTerm(session string) {
	changed := false
	for k, l := range u.taskTerms {
		if l.session == session {
			delete(u.taskTerms, k)
			changed = true
		}
	}
	if changed {
		u.taskTermsChanged()
	}
}

// taskTermsChanged redraws what shows task links.
func (u *ui) taskTermsChanged() {
	u.refreshItemsPage()
	if u.ctx != nil {
		u.ctx.refresh()
	}
	if u.info != nil {
		u.info.refresh()
	}
}

// taskTermButton goes to the terminal the item (in the context under key)
// runs in; nil if it runs in none.
func (u *ui) taskTermButton(key string, it *ContextItem) *kbButton {
	l, ok := u.taskTerms[it.ID]
	if !ok || key != "c:"+l.compID {
		return nil
	}
	id := it.ID
	// Green, so a running task stands out in the list.
	b := newIconButton("", theme.NewSuccessThemedResource(theme.ComputerIcon()), func() { u.goToTaskTerminal(id) })
	b.Importance = widget.LowImportance
	return b
}

// goToTaskTerminal shows the terminal the task with the given ID runs in,
// unless it has ended meanwhile (going to it would start a new shell).
func (u *ui) goToTaskTerminal(id string) {
	l, ok := u.taskTerms[id]
	if !ok {
		return
	}
	if !tmuxHasSession(l.session) {
		u.unlinkTaskTerm(l.session)
		u.toast.show("That task's terminal has ended")
		return
	}
	u.goToTerminal(l.compID, l.session)
}

// findTask (id may list several tasks, as a terminal's does) finds the agent or research task with the given ID in the
// context of the component with ID compID, and says which kind it is.
func (u *ui) findTask(compID, id string) (it *ContextItem, kind string) {
	ctx := u.board.ContextFor("c:" + compID)
	if ctx == nil || id == "" {
		return nil, ""
	}
	for _, want := range splitTasks(id) { // a terminal's first task still there
		for _, s := range []struct {
			kind  string
			items []*ContextItem
		}{{"Agent task", ctx.AgentTasks}, {"Research", ctx.Research}} {
			for _, o := range s.items {
				if o != nil && o.ID == want {
					return o, s.kind
				}
			}
		}
	}
	return nil, ""
}

// shownTab is the tab shown on the terminal page, nil if none.
func (u *ui) shownTab() *termTab {
	if set := u.cpage.sets[u.cpage.compID]; set != nil {
		return set.selected()
	}
	return nil
}

// updateTabTaskButton shows the shown tab's task in the terminal page's
// header, or hides the button if it has none (or it was removed).
func (u *ui) updateTabTaskButton() {
	b := u.cpage.task
	if t := u.shownTab(); t != nil {
		if it, kind := u.findTask(t.CompID, t.Task); it != nil {
			text := kind + ": " + clip(oneLine(it.Text), 48)
			if n := len(splitTasks(t.Task)); n > 1 {
				text += fmt.Sprintf(" (+%d more)", n-1)
			}
			b.SetText(text)
			b.Show()
			return
		}
	}
	b.Hide()
}

// goToShownTabTask shows the shown tab's task: an agent task in the agent
// task picker, at the top and highlighted; a research task on its
// component's page, where it is listed.
func (u *ui) goToShownTabTask() {
	t := u.shownTab()
	if t == nil {
		return
	}
	c := u.componentByID(t.CompID)
	it, kind := u.findTask(t.CompID, t.Task)
	if c == nil || it == nil {
		u.updateTabTaskButton()
		return
	}
	if kind == "Agent task" {
		u.agentTaskPickerAt(c, it.ID)
		return
	}
	u.showInfoPage(c)
}

// clip shortens s to at most n runes, ending it with "…" if cut.
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// taskRowButtons are an item row's buttons: the task's terminal (if it
// runs in one), then edit and remove.
func (u *ui) taskRowButtons(key string, it *ContextItem, edit, del fyne.CanvasObject) fyne.CanvasObject {
	if b := u.taskTermButton(key, it); b != nil {
		return container.NewHBox(b, edit, del)
	}
	return container.NewHBox(edit, del)
}

// killTaskTerminals ends every terminal the task with the given ID runs
// in: open tabs are closed (killing their tmux sessions), and sessions
// tagged with the task that have no tab are killed too. It says how many
// it ended.
func (u *ui) killTaskTerminals(id string) int {
	if id == "" {
		return 0
	}
	sessions := map[string]bool{}
	for _, p := range tmuxPanes() {
		if hasTask(p.Task, id) {
			sessions[p.Session] = true
		}
	}
	if l, ok := u.taskTerms[id]; ok && tmuxHasSession(l.session) {
		sessions[l.session] = true
	}
	n := 0
	for _, t := range u.TerminalTabs() {
		if hasTask(t.Task, id) || sessions[t.Session] {
			delete(sessions, t.Session)
			u.closeTerminalTab(t)
			u.unlinkTaskTerm(t.Session)
			n++
		}
	}
	for s := range sessions {
		if err := tmuxKill(s); err != nil {
			fyne.LogError("killing tmux session "+s, err)
			continue
		}
		u.unlinkTaskTerm(s)
		n++
	}
	return n
}

// tieTaskToTerminal ties one more task to the terminal in session, which
// keeps the tasks it already has.
func (u *ui) tieTaskToTerminal(compID, session, task string) {
	if task == "" {
		return
	}
	tasks := task
	for _, p := range tmuxPanes() {
		if p.Session == session {
			tasks = addTask(p.Task, task)
		}
	}
	for _, t := range u.TerminalTabs() {
		if t.Session == session {
			tasks = addTask(t.Task, tasks)
			t.Task = tasks
		}
	}
	if err := tmuxSetTask(session, tasks); err != nil {
		fyne.LogError("tagging tmux session "+session, err)
	}
	u.linkTaskTerm(task, compID, session)
	u.updateTabTaskButton()
}

// tieTaskToShownTab ties the task to the terminal tab shown on c's terminal
// page, if one is, else says so.
func (u *ui) tieTaskToShownTab(c *Component, it *ContextItem) {
	t := u.shownTab()
	if t == nil || t.CompID != c.ID {
		u.toast.show("No terminal tab is shown for this component")
		return
	}
	u.tieTaskToTerminal(c.ID, t.Session, it.ID)
	u.toast.show("Task tied to terminal " + t.Session)
}
