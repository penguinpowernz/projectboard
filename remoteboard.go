package main

import (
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
}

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
