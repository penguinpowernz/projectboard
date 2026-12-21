package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"

	"fyne.io/fyne/v2"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

// Starting the agent from the phone (PHONEAPP.md 2.7 and 2.8). A remote
// start never opens an embedded terminal or moves the desktop window: it
// always runs the agent in a detached tmux session, even when
// Settings.AgentInOSTerminal is set, which the component's terminal page
// picks up as a tab.

// errNoTasks is the answer to a start that names no tasks.
var errNoTasks = errors.New("task_ids required")

// errEmptyTask is the answer to a start whose tasks have no text.
var errEmptyTask = errors.New("the agent task is empty")

// errBadChoice is the answer to a start whose model or effort isn't one the
// board offers for the agent.
var errBadChoice = errors.New("unknown model or effort")

// startMu serializes remote starts, so two at once can't pick the same tmux
// session number.
var startMu sync.Mutex

// choiceOffered reports whether ch is allowed by cfg: a list that is empty
// accepts anything, as the agent has no flags for it.
func choiceOffered(cfg AgentModelConfig, ch AgentChoice) bool {
	ok := func(v string, has func(string) bool, n int) bool { return v == "" || n == 0 || has(v) }
	return ok(ch.Model, func(v string) bool {
		for _, m := range cfg.Models {
			if m.ID == v {
				return true
			}
		}
		return false
	}, len(cfg.Models)) && ok(ch.Effort, func(v string) bool {
		for _, e := range cfg.Efforts {
			if choiceValue(e) == v {
				return true
			}
		}
		return false
	}, len(cfg.Efforts))
}

// runTmux runs tmux with args and waits. Tests swap it for a recorder.
var runTmux = func(args ...string) error { return exec.Command("tmux", args...).Run() }

// listTmuxSessions lists the running tmux sessions. Tests swap it.
var listTmuxSessions = tmuxSessions

// tasksByID finds the tasks with the IDs ids among tasks, in the order of
// ids; ok is false if one is missing.
func tasksByID(tasks []*ContextItem, ids []string) (found []*ContextItem, ok bool) {
	for _, id := range ids {
		var it *ContextItem
		for _, t := range tasks {
			if t.ID == id {
				it = t
				break
			}
		}
		if it == nil {
			return nil, false
		}
		found = append(found, it)
	}
	return found, true
}

// itemTexts is the text of each of tasks.
func itemTexts(tasks []*ContextItem) []string {
	texts := make([]string, len(tasks))
	for i, t := range tasks {
		texts[i] = t.Text
	}
	return texts
}

// Options implements remoteBoard: the defaults of the desktop's start
// dialog for the tasks.
func (r uiRemoteBoard) Options(compID string, taskIDs []string) (o remoteapi.Options, err error) {
	fyne.DoAndWait(func() {
		u := r.u
		all, ok := u.agentTasks(compID)
		if !ok {
			err = errNoComponent
			return
		}
		tasks, ok := tasksByID(all, taskIDs)
		if !ok {
			err = errNoTask
			return
		}
		s := u.board.Settings
		provider := u.board.agentProviderKey()
		cfg := u.board.AgentModelConfig(provider)
		o = remoteapi.Options{
			Agent:        agentName(u.board),
			TaskText:     remoteapi.TasksText(itemTexts(tasks)),
			ExtraContext: s.ExtraContext,
			Subagents:    s.AgentSubagents,
			Review:       s.AgentReview,
			Commit:       s.AgentCommit,
			Efforts:      cfg.Efforts,
		}
		for _, m := range cfg.Models {
			o.Models = append(o.Models, remoteapi.Model{Label: m.Label, ID: m.ID})
		}
		ch := u.board.lastAgentChoice()
		if len(tasks) > 0 && tasks[0].Agent != nil {
			ch = *tasks[0].Agent
		}
		o.Choice = remoteapi.Choice{Model: ch.Model, Effort: ch.Effort}
	})
	return o, err
}

// Start implements remoteBoard: it starts the agent on the tasks in a
// detached tmux session. Several tasks share one prompt (TasksText) and the
// session is tied to all of them.
func (r uiRemoteBoard) Start(compID string, req remoteapi.StartRequest) (res remoteapi.StartResult, err error) {
	if len(req.TaskIDs) == 0 {
		return res, errNoTasks
	}
	var (
		c      *Component
		prompt string
	)
	fyne.DoAndWait(func() {
		u := r.u
		all, ok := u.agentTasks(compID)
		if !ok {
			err = errNoComponent
			return
		}
		tasks, ok := tasksByID(all, req.TaskIDs)
		if !ok {
			err = errNoTask
			return
		}
		task := remoteapi.TasksText(itemTexts(tasks))
		if task == "" {
			err = errEmptyTask
			return
		}
		ch := AgentChoice{Model: req.Model, Effort: req.Effort}.normalized()
		if !choiceOffered(u.board.AgentModelConfig(u.board.agentProviderKey()), ch) {
			err = errBadChoice
			return
		}
		c = u.componentByID(compID)
		prompt = remoteapi.Prompt(task, req.Extras)
		res.Prompt = u.board.Settings.WithExtraContext(prompt)
	})
	if err != nil {
		return remoteapi.StartResult{}, err
	}
	ch := AgentChoice{Model: req.Model, Effort: req.Effort}.normalized()
	startMu.Lock()
	defer startMu.Unlock()
	res.Session, err = r.u.startAgentDetached(c, "", prompt, joinTasks(req.TaskIDs...), ch, req.Extras)
	if err != nil {
		return remoteapi.StartResult{}, err
	}
	return res, nil
}

// startAgentDetached runs the agent on prompt in c's folder in a new
// detached tmux session, and returns the session's name. title labels the
// terminal tab (the agent's name if ""); taskID is the ID of the task the
// session is tied to, or the IDs of several joined by commas (joinTasks).
// o are the extras the prompt was built with, remembered as the last
// choices as the start dialog does, and ch the model and effort, kept on
// the tasks. It must not be called on the UI thread.
//
// The window stays where it is, whatever Settings.AgentInOSTerminal says:
// an OS terminal on an unattended desktop can't be tracked or reached
// later.
func (u *ui) startAgentDetached(c *Component, title, prompt, taskID string, ch AgentChoice, o remoteapi.Extras) (session string, err error) {
	var argv []string
	var tasks []*ContextItem
	var dir string
	var env []string
	fyne.DoAndWait(func() {
		if c == nil || u.componentByID(c.ID) != c {
			err = errNoComponent
			return
		}
		all, _ := u.agentTasks(c.ID)
		var ok bool
		if tasks, ok = tasksByID(all, splitTasks(taskID)); !ok {
			err = errNoTask
			return
		}
		s := &u.board.Settings
		changed := false
		if s.AgentSubagents != o.Subagents || s.AgentReview != o.Review || s.AgentCommit != o.Commit {
			s.AgentSubagents, s.AgentReview, s.AgentCommit = o.Subagents, o.Review, o.Commit
			changed = true
		}
		provider := u.board.agentProviderKey()
		if cfg := u.board.AgentModelConfig(provider); (len(cfg.Models) > 0 || len(cfg.Efforts) > 0) && s.AgentLast[provider] != ch {
			if s.AgentLast == nil {
				s.AgentLast = map[string]AgentChoice{}
			}
			s.AgentLast[provider] = ch
			changed = true
		}
		if changed {
			u.save()
		}
		u.keepAgentChoice(ch, tasks...)
		if title == "" {
			title = agentName(u.board)
		}
		if argv = u.board.AgentArgvWith(s.WithExtraContext(prompt), ch); argv == nil {
			err = errEmptyTask
			return
		}
		if st, e := os.Stat(c.Path); e == nil && st.IsDir() {
			dir = c.Path
		}
		env = c.EnvPairs()
		var open []int
		if set := u.cpage.sets[c.ID]; set != nil {
			for _, t := range set.list {
				open = append(open, t.N)
			}
		}
		session = tabSession(c.ID, nextTabNumber(c.ID, open, listTmuxSessions()))
	})
	if err != nil {
		return "", err
	}

	// One tmux command sequence: the session, then its tags. Every value is
	// its own argument, and the agent's words are quoted for the shell tmux
	// runs them with, so the prompt stays one word.
	args := []string{"new-session", "-d", "-s", session}
	if dir != "" {
		args = append(args, "-c", dir)
	}
	args = append(args, tmuxEnvArgs(env)...)
	args = append(args, "--", shellJoin(argv))
	args = append(args, tmuxTagArgs(session, title, taskID)...)
	if err := runTmux(args...); err != nil {
		return "", errors.New("starting tmux: " + err.Error())
	}

	fyne.Do(func() {
		for _, t := range tasks {
			u.linkTaskTerm(t.ID, c.ID, session)
		}
		// If the component's terminal page is built, show the session as a
		// tab (it attaches to the session just made). The window is left
		// alone.
		if set := u.cpage.sets[c.ID]; set != nil && u.componentByID(c.ID) == c {
			if n, ok := parseTabSession(c.ID, session); ok {
				t := u.addTerminalTab(c, set, n, tabSpec{title: title})
				t.Task = taskID
			}
		}
		if u.toast != nil {
			u.toast.show("Phone started " + agentName(u.board) + " on " + componentTitle(c))
		}
	})
	return session, nil
}

// remoteTaskIDs splits the tasks query parameter of the options call.
func remoteTaskIDs(q string) []string {
	var ids []string
	for _, id := range strings.Split(q, ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}
