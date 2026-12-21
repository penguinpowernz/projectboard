package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

// remoteStatusRank orders task statuses by how much they need looking at, for
// a component's Worst: attention first, then active, running, idle, waiting.
var remoteStatusRank = map[string]int{
	remoteapi.StatusAttention: 5,
	remoteapi.StatusActive:    4,
	remoteapi.StatusRunning:   3,
	remoteapi.StatusIdle:      2,
	remoteapi.StatusWaiting:   1,
}

// remoteTaskStatus is a task's status from whether it is ticked, whether it
// is in a terminal and that terminal's hook state (a tmuxPane.State).
func remoteTaskStatus(done, inTerm bool, hook string) string {
	switch {
	case !inTerm && done:
		return remoteapi.StatusDone
	case !inTerm:
		return remoteapi.StatusWaiting
	case hook == "active":
		return remoteapi.StatusActive
	case hook == "done":
		return remoteapi.StatusIdle
	case hook == "attention":
		return remoteapi.StatusAttention
	}
	return remoteapi.StatusRunning
}

// remoteBoardFrom builds the GET /api/v1/board answer from a snapshot and the
// tmux panes. Running counts the open tasks that are in a terminal; Worst is
// the highest ranked status among them and the component's waiting tasks, ""
// when it has no open tasks.
func remoteBoardFrom(s remoteSnapshot, panes []tmuxPane) remoteapi.Board {
	terms := taskTermsFrom(panes, s.componentsForTerms(), s.termTabs())
	state := map[string]string{} // session -> hook state
	for _, p := range panes {
		state[p.Session] = p.State
	}
	b := remoteapi.Board{
		Projects:   append([]remoteapi.Project{}, s.Projects...),
		Components: make([]remoteapi.Component, 0, len(s.Components)),
	}
	for _, c := range s.Components {
		c.Running, c.Worst = 0, ""
		for _, t := range s.Tasks[c.ID] {
			if t.Done {
				continue
			}
			term, in := terms[t.ID]
			if in && term.compID != c.ID {
				in = false
			}
			st := remoteTaskStatus(false, in, state[term.session])
			if in {
				c.Running++
			}
			if remoteStatusRank[st] > remoteStatusRank[c.Worst] {
				c.Worst = st
			}
		}
		b.Components = append(b.Components, c)
	}
	return b
}

// board is the remoteBoard the handlers read.
func (r *remoteServer) board() remoteBoard {
	if r.rboard != nil {
		return r.rboard
	}
	return r.u.remoteBoard()
}

// tmuxList lists the tmux panes, off the UI thread.
func (r *remoteServer) tmuxList() []tmuxPane {
	if r.panes != nil {
		return r.panes()
	}
	return tmuxPanes()
}

// handleBoard answers GET /api/v1/board: the projects and the components
// with their open and running task counts and worst state.
func (r *remoteServer) handleBoard(w http.ResponseWriter, req *http.Request) {
	snap := r.board().Snapshot()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(remoteBoardFrom(snap, r.tmuxList()))
}

// remoteTasksFrom builds the GET /api/v1/components/{id}/tasks answer: the
// component's agent tasks in the snapshot's (openFirst) order, each with its
// status and, when it is in one of the component's terminals, that
// terminal's session and last activity. ok is false for an unknown component.
func remoteTasksFrom(s remoteSnapshot, compID string, panes []tmuxPane) (tasks []remoteapi.Task, ok bool) {
	if _, ok := s.Component(compID); !ok {
		return nil, false
	}
	terms := taskTermsFrom(panes, s.componentsForTerms(), s.termTabs())
	state := map[string]string{}   // session -> hook state
	activity := map[string]int64{} // session -> last activity
	for _, p := range panes {
		state[p.Session] = p.State
		activity[p.Session] = p.Activity
	}
	tasks = []remoteapi.Task{}
	for _, t := range s.Tasks[compID] {
		term, in := terms[t.ID]
		if in && term.compID != compID {
			in = false
		}
		t.Status = remoteTaskStatus(t.Done, in, state[term.session])
		t.Session, t.Activity = "", 0
		if in {
			t.Session, t.Activity = term.session, activity[term.session]
		}
		tasks = append(tasks, t)
	}
	return tasks, true
}

// handleTasks answers GET /api/v1/components/{id}/tasks.
func (r *remoteServer) handleTasks(w http.ResponseWriter, req *http.Request) {
	snap := r.board().Snapshot()
	tasks, ok := remoteTasksFrom(snap, req.PathValue("id"), r.tmuxList())
	if !ok {
		http.Error(w, "no such component", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(tasks)
}

// remoteStatusFrom builds the GET /api/v1/status answer: every tmux pane that
// is one of a board component's terminals, in the board's component order and
// then tab order. State is the terminal's hook state as a status (running
// when no hook has reported). Panes that belong to no component are not board
// terminals and are left out.
func remoteStatusFrom(s remoteSnapshot, panes []tmuxPane) []remoteapi.Terminal {
	type found struct {
		term remoteapi.Terminal
		comp int
		tab  int
	}
	var fs []found
	for _, p := range panes {
		for i, c := range s.Components {
			n, ok := parseTabSession(c.ID, p.Session)
			if !ok {
				continue
			}
			fs = append(fs, found{remoteapi.Terminal{
				ComponentID:   c.ID,
				ComponentName: c.Name,
				Session:       p.Session,
				Title:         p.Title,
				TaskIDs:       splitTasks(p.Task),
				State:         remoteTaskStatus(false, true, p.State),
				Activity:      p.Activity,
			}, i, n})
			break
		}
	}
	sort.SliceStable(fs, func(a, b int) bool {
		if fs[a].comp != fs[b].comp {
			return fs[a].comp < fs[b].comp
		}
		return fs[a].tab < fs[b].tab
	})
	out := make([]remoteapi.Terminal, len(fs))
	for i, f := range fs {
		out[i] = f.term
	}
	return out
}

// handleStatus answers GET /api/v1/status.
func (r *remoteServer) handleStatus(w http.ResponseWriter, req *http.Request) {
	snap := r.board().Snapshot()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(remoteStatusFrom(snap, r.tmuxList()))
}

// remoteWriteErr answers a failed write with the status its error means.
func remoteWriteErr(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, errNoComponent), errors.Is(err, errNoTask):
		code = http.StatusNotFound
	case errors.Is(err, errBlankText), errors.Is(err, errNoTasks), errors.Is(err, errEmptyTask), errors.Is(err, errBadChoice):
		code = http.StatusBadRequest
	case errors.Is(err, errDuplicate):
		code = http.StatusConflict
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(remoteapi.Error{Error: err.Error()})
}

// remoteDecode reads a JSON body into v, answering 413 for one over the cap
// and 400 for bad JSON. It reports whether the handler may go on.
func remoteDecode(w http.ResponseWriter, req *http.Request, v any) bool {
	err := json.NewDecoder(req.Body).Decode(v)
	if err == nil {
		return true
	}
	var tooBig *http.MaxBytesError
	code := http.StatusBadRequest
	if errors.As(err, &tooBig) {
		code = http.StatusRequestEntityTooLarge
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(remoteapi.Error{Error: "bad request body"})
	return false
}

func remoteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// handleAddTask answers POST /api/v1/components/{id}/tasks with 201 and the
// new task.
func (r *remoteServer) handleAddTask(w http.ResponseWriter, req *http.Request) {
	var body remoteapi.AddTaskRequest
	if !remoteDecode(w, req, &body) {
		return
	}
	t, err := r.board().AddTask(req.PathValue("id"), body.Text)
	if err != nil {
		remoteWriteErr(w, err)
		return
	}
	t.Status = remoteapi.StatusWaiting
	remoteJSON(w, http.StatusCreated, t)
}

// handlePatchTask answers PATCH /api/v1/components/{id}/tasks/{tid}.
func (r *remoteServer) handlePatchTask(w http.ResponseWriter, req *http.Request) {
	var body remoteapi.PatchTaskRequest
	if !remoteDecode(w, req, &body) {
		return
	}
	t, err := r.board().EditTask(req.PathValue("id"), req.PathValue("tid"), body.Text, body.Done)
	if err != nil {
		remoteWriteErr(w, err)
		return
	}
	t.Status = remoteapi.StatusWaiting
	if t.Done {
		t.Status = remoteapi.StatusDone
	}
	remoteJSON(w, http.StatusOK, t)
}

// handleDeleteTask answers DELETE /api/v1/components/{id}/tasks/{tid} with
// 204.
func (r *remoteServer) handleDeleteTask(w http.ResponseWriter, req *http.Request) {
	if err := r.board().DeleteTask(req.PathValue("id"), req.PathValue("tid")); err != nil {
		remoteWriteErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleOptions answers GET /api/v1/agent/options?component={id}&tasks={tid,…}.
func (r *remoteServer) handleOptions(w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query()
	o, err := r.board().Options(q.Get("component"), remoteTaskIDs(q.Get("tasks")))
	if err != nil {
		remoteWriteErr(w, err)
		return
	}
	remoteJSON(w, http.StatusOK, o)
}

// handleStart answers POST /api/v1/components/{id}/start.
func (r *remoteServer) handleStart(w http.ResponseWriter, req *http.Request) {
	var body remoteapi.StartRequest
	if !remoteDecode(w, req, &body) {
		return
	}
	res, err := r.board().Start(req.PathValue("id"), body)
	if err != nil {
		remoteWriteErr(w, err)
		return
	}
	remoteJSON(w, http.StatusOK, res)
}
