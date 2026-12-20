package main

import (
	"fmt"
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
// pressed again.
//
// A run is only kept in memory: after the board restarts nothing is
// playing, but the tasks ticked off as done are kept with the board. If
// the terminal of the running task is closed before the agent said it was
// done, the run stops and the task is left as it was.

// sowRun is what playing one statement of work is doing.
type sowRun struct {
	compID, sowID string
	playing       bool   // the next task is sent when the current one finishes
	taskID        string // the task running, "" if none
	session       string // the terminal it runs in
}

// running reports whether a task of the run is running.
func (r *sowRun) running() bool { return r.session != "" }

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
	if r.running() && !tmuxHasSession(r.session) {
		r.taskID, r.session = "", "" // its terminal has gone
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
	prompt := agentPrompt(sowTaskPrompt(s, p, t), agentExtras{subagents: set.AgentSubagents, review: set.AgentReview, commit: set.AgentCommit})
	prompt = set.WithExtraContext(prompt)
	argv := u.board.AgentArgvWith(prompt, u.board.lastAgentChoice())
	if argv == nil {
		r.playing = false
		return
	}
	u.launchAgent(c, prompt, func() {
		tab := u.openTab(c, tabSpec{title: agentName(u.board), argv: argv, task: t.ID})
		r.taskID, r.session = t.ID, tab.Session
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
// one is sent unless the run was paused.
func (u *ui) sowAgentDone(session string) {
	for _, r := range u.sowRuns {
		if r.session != session || session == "" {
			continue
		}
		if s := u.board.ContextFor("c:" + r.compID).FindSoW(r.sowID); s != nil {
			if _, _, t := s.FindTask(r.taskID); t != nil {
				t.Done = true
			}
			s.touch()
			u.save()
		}
		r.taskID, r.session = "", ""
		if r.playing {
			u.sowSendNext(r)
		} else {
			u.toast.show("Statement of work paused after its task finished")
		}
		u.sowRunChanged(r.sowID)
	}
}

// sowTerminalEnded runs when the terminal of session has ended. If a task
// being played was running in it without the agent having said it was done,
// the run stops, leaving the task as it was.
func (u *ui) sowTerminalEnded(session string) {
	for _, r := range u.sowRuns {
		if r.session != session || session == "" {
			continue
		}
		r.taskID, r.session, r.playing = "", "", false
		u.toast.show("Statement of work stopped: the terminal of its task ended")
		u.sowRunChanged(r.sowID)
	}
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
