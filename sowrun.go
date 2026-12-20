package main

import (
	"fmt"
	"github.com/penguinpowernz/projectboard/remoteapi"
	"strings"

	"fyne.io/fyne/v2/theme"
)

// A statement of work can be played (the Play button on its page): its
// tasks are then given to the agent one at a time, in order, phase by
// phase, skipping those that are ignored or done. Each task starts the
// agent in a new terminal tab (as the agent task picker does, with the
// extra instructions and the model last chosen there); when the agent
// reports that it is done (the Stop hook, see hook.go) the task is ticked
// off as done and the next one is sent. Pause lets the task that is
// running carry on, but sends no more once it is finished, until Play is
// pressed again. The run also pauses by itself when the task that finished
// was the last one left in its phase, so each phase can be checked before
// the next is started.
//
// The task being worked on is marked in progress with the tmux session of
// its terminal (SoWTask.Session), which is kept with the board. After the
// board restarts, restoreSoWRuns ties each such task back to its session
// if that is still running, as a paused run, so the agent finishing it
// still ticks it off; if the session has gone the mark is cleared. A run
// is otherwise only kept in memory, so nothing is playing after a
// restart. Detaching from the terminal leaves the run as it is, as the
// session goes on; if the session itself ends before the agent said it
// was done, the run stops and the task is left not done.

// sowSessionAlive reports whether a tmux session is still running; a
// variable so tests can stand in for tmux.
var sowSessionAlive = tmuxHasSession

// sowRun is what playing one statement of work is doing.
type sowRun struct {
	compID, sowID string
	playing       bool   // the next task is sent when the current one finishes
	taskID        string // the task running, "" if none
	session       string // the terminal it runs in
}

// running reports whether a task of the run is running.
func (r *sowRun) running() bool { return r != nil && r.session != "" }

// nextTask is the first task that is neither ignored nor done, with its
// phase; nil if there is none.
func (s *SoW) nextTask() (*SoWPhase, *SoWTask) {
	if s != nil {
		for _, p := range s.Phases {
			for _, t := range p.Tasks {
				if !t.Ignored && !t.Done {
					return p, t
				}
			}
		}
	}
	return nil, nil
}

// sowTaskPrompt is what the agent is told for task t of phase p of s: the
// task and its details, with the statement of work and the phase for
// context. The agent's extra instructions are added after it.
func sowTaskPrompt(s *SoW, p *SoWPhase, t *SoWTask) string {
	var b strings.Builder
	b.WriteString("You are working through a statement of work, one task at a time.")
	if n := strings.TrimSpace(s.Name); n != "" {
		fmt.Fprintf(&b, "\n\nStatement of work: %s", n)
	}
	if d := strings.TrimSpace(s.Description); d != "" {
		fmt.Fprintf(&b, "\n%s", d)
	}
	if p != nil {
		fmt.Fprintf(&b, "\n\nPhase: %s", strings.TrimSpace(p.Name))
		if d := strings.TrimSpace(p.Description); d != "" {
			fmt.Fprintf(&b, "\n%s", d)
		}
	}
	fmt.Fprintf(&b, "\n\nYour task:\n%s", strings.TrimSpace(t.Text))
	if d := strings.TrimSpace(t.Description); d != "" {
		fmt.Fprintf(&b, "\n\nDetails:\n%s", d)
	}
	return b.String()
}

// sowRunOf is the run of the statement of work with that id, nil if it
// has never been played.
func (u *ui) sowRunOf(sowID string) *sowRun { return u.sowRuns[sowID] }

// sowPlaying reports whether the statement of work is being played.
func (u *ui) sowPlaying(sowID string) bool {
	r := u.sowRunOf(sowID)
	return r != nil && r.playing
}

// sowPlay starts sending the statement of work's tasks to the agent. If a
// task is still running (the run was paused meanwhile) it just carries on
// from it.
func (u *ui) sowPlay(c *Component, sowID string) {
	if u.componentByID(c.ID) != c || u.board.ContextFor("c:"+c.ID).FindSoW(sowID) == nil {
		return
	}
	if u.board.Settings.AgentInOSTerminal {
		u.toast.show("Playing a statement of work needs the agent in an embedded terminal")
		return
	}
	if u.sowRuns == nil {
		u.sowRuns = map[string]*sowRun{}
	}
	r := u.sowRuns[sowID]
	if r == nil {
		r = &sowRun{compID: c.ID, sowID: sowID}
		u.sowRuns[sowID] = r
	}
	if r.running() && !sowSessionAlive(r.session) {
		u.sowClearTask(r) // its terminal has gone
	}
	r.playing = true
	if !r.running() {
		u.sowSendNext(r)
	}
	u.sowRunChanged(sowID)
}

// sowPause stops the next task being sent once the running one finishes.
func (u *ui) sowPause(sowID string) {
	if r := u.sowRunOf(sowID); r != nil && r.playing {
		r.playing = false
		u.sowRunChanged(sowID)
	}
}

// sowSendNext starts the agent on the statement of work's next task, or
// stops the run if there is none or it can't be started.
func (u *ui) sowSendNext(r *sowRun) {
	c := u.componentByID(r.compID)
	var s *SoW
	if c != nil {
		s = u.board.ContextFor("c:" + c.ID).FindSoW(r.sowID)
	}
	p, t := s.nextTask()
	switch {
	case s == nil:
		r.playing = false
		return
	case t == nil:
		r.playing = false
		u.toast.show("Statement of work finished: " + s.Name)
		return
	}
	set := &u.board.Settings
	prompt := agentPrompt(sowTaskPrompt(s, p, t), remoteapi.Extras{Subagents: set.AgentSubagents, Review: set.AgentReview, Commit: set.AgentCommit})
	prompt = set.WithExtraContext(prompt)
	argv := u.board.AgentArgvWith(prompt, u.board.lastAgentChoice())
	if argv == nil {
		r.playing = false
		return
	}
	u.launchAgent(c, prompt, func() {
		tab := u.openTab(c, tabSpec{title: agentName(u.board), argv: argv, task: t.ID})
		r.taskID, r.session = t.ID, tab.Session
		t.Session = tab.Session
		s.touch()
		u.save()
		u.toast.show("Sent to " + agentName(u.board) + ": " + clip(oneLine(t.Text), 60))
	}, func() {
		r.playing = false
		u.sowRunChanged(r.sowID)
		u.toast.show("Prompt denied; statement of work paused")
	})
}

// sowAgentDone runs when the agent in session reports it has finished.
// If that is a task being played it is ticked off as done, and the next
// one is sent, unless the run was paused or that task ended its phase.
func (u *ui) sowAgentDone(session string) {
	for _, r := range u.sowRuns {
		if r.session != session || session == "" {
			continue
		}
		var phase *SoWPhase
		if s := u.sowOf(r); s != nil {
			p, _, t := s.FindTask(r.taskID)
			if t != nil {
				t.Done, t.Session = true, ""
				phase = p
			}
			s.touch()
			u.save()
		}
		r.taskID, r.session = "", ""
		switch {
		case !r.playing:
			u.toast.show("Statement of work paused after its task finished")
		case phase != nil && phase.finished() && !u.sowOf(r).finished():
			r.playing = false
			u.toast.show("Phase finished, statement of work paused: " + clip(oneLine(phase.Name), 60))
		default:
			u.sowSendNext(r)
		}
		u.sowRunChanged(r.sowID)
	}
}

// sowTerminalEnded runs when the terminal of session has ended. Detaching
// ends the terminal but not the session, and the agent goes on, so the run
// is left tied to it. If the session has gone, without the agent having
// said it was done, the run stops and the task is left not done.
func (u *ui) sowTerminalEnded(session string) {
	if session == "" || sowSessionAlive(session) {
		return
	}
	for _, r := range u.sowRuns {
		if r.session != session {
			continue
		}
		u.sowClearTask(r)
		r.playing = false
		u.toast.show("Statement of work stopped: the terminal of its task ended")
		u.sowRunChanged(r.sowID)
	}
}

// sowOf is the statement of work r plays, nil if it has gone.
func (u *ui) sowOf(r *sowRun) *SoW {
	ctx := u.board.ContextFor("c:" + r.compID)
	if ctx == nil {
		return nil
	}
	return ctx.FindSoW(r.sowID)
}

// sowClearTask unties r from its task and terminal, taking the task's in
// progress mark off (it is left not done).
func (u *ui) sowClearTask(r *sowRun) {
	if s := u.sowOf(r); s != nil {
		if _, _, t := s.FindTask(r.taskID); t != nil && t.Session == r.session {
			t.Session = ""
			u.save()
		}
	}
	r.taskID, r.session = "", ""
}

// restoreSoWRuns runs when the board starts: every task marked in progress
// is tied back to its terminal's session as a paused run if the session is
// still running, so the agent finishing it ticks it off; otherwise the mark
// is cleared and the task left not done.
func (u *ui) restoreSoWRuns() {
	changed := false
	for _, c := range u.board.Components {
		ctx := u.board.ContextFor("c:" + c.ID)
		if ctx == nil {
			continue
		}
		for _, s := range ctx.SoWs {
			for _, p := range s.Phases {
				for _, t := range p.Tasks {
					if t.Session == "" {
						continue
					}
					if t.Done || !sowSessionAlive(t.Session) || u.sowRunOf(s.ID).running() {
						t.Session, changed = "", true
						continue
					}
					if u.sowRuns == nil {
						u.sowRuns = map[string]*sowRun{}
					}
					u.sowRuns[s.ID] = &sowRun{compID: c.ID, sowID: s.ID, taskID: t.ID, session: t.Session}
				}
			}
		}
	}
	if changed {
		u.save()
	}
}

// finished reports whether p has no task left to do (ignored ones don't
// count).
func (p *SoWPhase) finished() bool {
	for _, t := range p.Tasks {
		if !t.Ignored && !t.Done {
			return false
		}
	}
	return true
}

// finished reports whether s has no task left to do.
func (s *SoW) finished() bool {
	_, t := s.nextTask()
	return t == nil
}

// sowRunChanged redraws the statement of work page if it shows that one.
func (u *ui) sowRunChanged(sowID string) {
	if v := u.sow; v != nil && v.id == sowID {
		v.rebuild()
	}
}

// updatePlay shows the Play or Pause button for the run's state.
func (v *sowView) updatePlay() {
	if v.u.sowPlaying(v.id) {
		v.playBtn.SetText("Pause")
		v.playBtn.SetIcon(theme.MediaPauseIcon())
	} else {
		v.playBtn.SetText("Play")
		v.playBtn.SetIcon(theme.MediaPlayIcon())
	}
	s := v.sow()
	_, next := s.nextTask()
	r := v.u.sowRunOf(v.id)
	running := r != nil && r.running()
	setEnabled(v.playBtn, v.u.sowPlaying(v.id) || running || next != nil)
}

// togglePlay plays the statement of work, or pauses it if it is playing.
func (v *sowView) togglePlay() {
	v.flush()
	if v.u.sowPlaying(v.id) {
		v.u.sowPause(v.id)
		return
	}
	if c := v.u.componentByID(v.compID); c != nil {
		v.u.sowPlay(c, v.id)
	}
}

// runNote words the run's state for the summary line, "" if it has none.
func (v *sowView) runNote() string {
	r := v.u.sowRunOf(v.id)
	switch {
	case r == nil:
		return ""
	case r.running() && r.playing:
		return " · playing"
	case r.running():
		return " · paused, finishing its task"
	}
	return ""
}
