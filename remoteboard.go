package main

import (
	"errors"
	"strings"

	"fyne.io/fyne/v2"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

// remoteBoard is all the remote API's handlers know of the board. The board
// is only touched on the Fyne UI thread, so the ui implementation does every
// call inside fyne.DoAndWait and hands back copies; handlers never hold a
// pointer into the board. Tests give the handlers an in-memory fake instead,
// so they need no Fyne app.
//
// tmux is not part of it: handlers call tmuxPanes themselves, off the UI
// thread, and combine the answer with a snapshot.
type remoteBoard interface {
	// Snapshot copies the projects, components and agent tasks as they are
	// now.
	Snapshot() remoteSnapshot
	// AddTask appends an agent task to the component and returns it.
	AddTask(compID, text string) (remoteapi.Task, error)
	// EditTask changes a task's text and/or ticks it done or open.
	EditTask(compID, taskID string, text *string, done *bool) (remoteapi.Task, error)
	// DeleteTask removes a task; its terminals are left running.
	DeleteTask(compID, taskID string) error
	// Options gives the start dialog's defaults for the tasks (none for a
	// general one).
	Options(compID string, taskIDs []string) (remoteapi.Options, error)
	// Start runs the agent on the tasks in a detached tmux session.
	Start(compID string, req remoteapi.StartRequest) (remoteapi.StartResult, error)
}

// Errors the write calls answer with; the handlers map them to statuses.
var (
	errNoComponent = errors.New("no such component")
	errNoTask      = errors.New("no such task")
	errBlankText   = errors.New("text required")
	errDuplicate   = errors.New("a task with that text already exists")
)

// remoteSnapshot is the board at one moment, in remoteapi types.
type remoteSnapshot struct {
	// Projects are in the board's order.
	Projects []remoteapi.Project
	// Components are in the board's order. Open is filled in; Running and
	// Worst need tmux, so the handler sets them.
	Components []remoteapi.Component
	// Tasks are each component's agent tasks (by component ID) in openFirst
	// order. Status is empty: it is worked out from tmux, off the UI thread.
	Tasks map[string][]remoteapi.Task
	// Tabs are the terminal tabs open on the board, for taskTermsFrom.
	Tabs []remoteTab
}

// remoteTab is a copy of the parts of a termTab that task status needs.
type remoteTab struct {
	CompID  string
	Session string
	Task    string
}

// Component finds a component in the snapshot by ID.
func (s remoteSnapshot) Component(id string) (remoteapi.Component, bool) {
	for _, c := range s.Components {
		if c.ID == id {
			return c, true
		}
	}
	return remoteapi.Component{}, false
}

// termTabs is the snapshot's tabs as termTabs, which is what taskTermsFrom
// takes.
func (s remoteSnapshot) termTabs() []*termTab {
	tabs := make([]*termTab, len(s.Tabs))
	for i, t := range s.Tabs {
		tabs[i] = &termTab{CompID: t.CompID, Session: t.Session, Task: t.Task}
	}
	return tabs
}

// componentsForTerms is the snapshot's components as Components, which is
// what taskTermsFrom takes (it only looks at the ID).
func (s remoteSnapshot) componentsForTerms() []*Component {
	comps := make([]*Component, len(s.Components))
	for i, c := range s.Components {
		comps[i] = &Component{ID: c.ID, Name: c.Name}
	}
	return comps
}

// uiRemoteBoard is the ui's remoteBoard.
type uiRemoteBoard struct{ u *ui }

// remoteBoard is the ui as the handlers' view of the board.
func (u *ui) remoteBoard() remoteBoard { return uiRemoteBoard{u} }

// Snapshot implements remoteBoard. fyne.DoAndWait runs f on the UI thread
// and returns once it has.
func (r uiRemoteBoard) Snapshot() remoteSnapshot {
	var s remoteSnapshot
	fyne.DoAndWait(func() { s = r.u.remoteSnapshot() })
	return s
}

// remoteSnapshot copies the board. It must run on the UI thread.
func (u *ui) remoteSnapshot() remoteSnapshot {
	b := u.board
	s := remoteSnapshot{
		Projects:   make([]remoteapi.Project, 0, len(b.Projects)),
		Components: make([]remoteapi.Component, 0, len(b.Components)),
		Tasks:      make(map[string][]remoteapi.Task, len(b.Components)),
	}
	for _, p := range b.Projects {
		s.Projects = append(s.Projects, remoteapi.Project{ID: p.ID, Name: p.Name, Colour: p.Color, Parent: p.ParentID})
	}
	for _, c := range b.Components {
		tasks := []remoteapi.Task{}
		open := 0
		if ctx := b.ContextFor("c:" + c.ID); ctx != nil {
			for _, t := range openFirst(ctx.AgentTasks) {
				tasks = append(tasks, remoteapi.Task{ID: t.ID, Text: t.Text, Done: t.Done, ClosedAt: t.ClosedAt})
				if !t.Done {
					open++
				}
			}
		}
		s.Tasks[c.ID] = tasks
		s.Components = append(s.Components, remoteapi.Component{
			ID: c.ID, Name: c.Name, Path: tildePath(c.Path), ProjectID: c.ProjectID, Open: open,
		})
	}
	if u.cpage != nil {
		for _, t := range u.TerminalTabs() {
			s.Tabs = append(s.Tabs, remoteTab{CompID: t.CompID, Session: t.Session, Task: t.Task})
		}
	}
	return s
}

// agentTasks finds the component's agent tasks, nil and false when the
// component is not on the board. Must run on the UI thread.
func (u *ui) agentTasks(compID string) ([]*ContextItem, bool) {
	if u.componentByID(compID) == nil {
		return nil, false
	}
	if ctx := u.board.ContextFor("c:" + compID); ctx != nil {
		return ctx.AgentTasks, true
	}
	return nil, true
}

// taskTextTaken reports whether a task other than skipID has text.
func taskTextTaken(tasks []*ContextItem, text, skipID string) bool {
	for _, t := range tasks {
		if t.ID != skipID && strings.TrimSpace(t.Text) == text {
			return true
		}
	}
	return false
}

func remoteTaskOf(t *ContextItem) remoteapi.Task {
	return remoteapi.Task{ID: t.ID, Text: t.Text, Done: t.Done, ClosedAt: t.ClosedAt}
}

// AddTask implements remoteBoard. The whole check and change run on the UI
// thread, like contextDrawer.addItem.
func (r uiRemoteBoard) AddTask(compID, text string) (t remoteapi.Task, err error) {
	fyne.DoAndWait(func() {
		u := r.u
		tasks, ok := u.agentTasks(compID)
		text = strings.TrimSpace(text)
		switch {
		case !ok:
			err = errNoComponent
			return
		case text == "":
			err = errBlankText
			return
		case taskTextTaken(tasks, text, ""):
			err = errDuplicate
			return
		}
		it := &ContextItem{ID: newID(), Text: text}
		ctx := u.board.EnsureContext("c:" + compID)
		ctx.AgentTasks = append(ctx.AgentTasks, it)
		t = remoteTaskOf(it)
		u.itemsChanged()
		if u.toast != nil {
			u.toast.show("Task added from phone")
		}
	})
	return t, err
}

// EditTask implements remoteBoard.
func (r uiRemoteBoard) EditTask(compID, taskID string, text *string, done *bool) (t remoteapi.Task, err error) {
	fyne.DoAndWait(func() {
		u := r.u
		tasks, ok := u.agentTasks(compID)
		if !ok {
			err = errNoComponent
			return
		}
		var it *ContextItem
		for _, x := range tasks {
			if x.ID == taskID {
				it = x
			}
		}
		if it == nil {
			err = errNoTask
			return
		}
		newText := ""
		if text != nil {
			newText = strings.TrimSpace(*text)
			if newText == "" {
				err = errBlankText
				return
			}
			if taskTextTaken(tasks, newText, taskID) {
				err = errDuplicate
				return
			}
		}
		if text != nil {
			it.Text = newText
		}
		if done != nil {
			it.setDone(*done)
		}
		t = remoteTaskOf(it)
		if text != nil || done != nil {
			u.itemsChanged()
		}
	})
	return t, err
}

// DeleteTask implements remoteBoard.
func (r uiRemoteBoard) DeleteTask(compID, taskID string) (err error) {
	fyne.DoAndWait(func() {
		u := r.u
		tasks, ok := u.agentTasks(compID)
		if !ok {
			err = errNoComponent
			return
		}
		for i, x := range tasks {
			if x.ID == taskID {
				ctx := u.board.ContextFor("c:" + compID)
				ctx.AgentTasks = append(tasks[:i:i], tasks[i+1:]...)
				u.itemsChanged()
				if u.toast != nil {
					u.toast.show("Task deleted from phone")
				}
				return
			}
		}
		err = errNoTask
	})
	return err
}
