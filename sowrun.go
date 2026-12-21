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
	playing       bool   // the next step is sent when the current one finishes
	taskID        string // the task running (the first of a batch), "" if none
	session       string // the terminal it runs in
	endPhase      string // the phase whose end prompt is running, "" if none
	fromPhase     string // the phase the run was played from, "" for the first not done
	fromSent      bool   // a step has been sent since the run was played, so fromPhase is no longer forced
}

// running reports whether a task of the run is running.
func (r *sowRun) running() bool { return r != nil && r.session != "" }

// nextTask is the first task that is neither ignored nor done, with its
// phase; nil if there is none.
func (s *SoW) nextTask() (*SoWPhase, *SoWTask) {
	if s != nil {
		for _, p := range s.Phases {
			if p.Done {
				continue
			}
			for _, t := range p.Tasks {
				if !t.Ignored && !t.Done {
					return p, t
				}
			}
		}
	}
	return nil, nil
}

// Kinds of step a run sends to the agent.
const (
	stepTask  = iota // one task
	stepBatch        // all of a Batch phase's pending tasks at once
	stepEnd          // the SoW's end prompt for a finished phase
)

// sowStep is one prompt a run sends to the agent.
type sowStep struct {
	kind  int
	phase *SoWPhase
	tasks []*SoWTask // the task, or the batch; none for an end step
}

// pending are the tasks of p that are neither ignored nor done.
func (p *SoWPhase) pending() []*SoWTask {
	var out []*SoWTask
	for _, t := range p.Tasks {
		if !t.Ignored && !t.Done {
			out = append(out, t)
		}
	}
	return out
}

// endPending reports whether p still needs the end prompt sent: there is
// one, it hasn't been, and the phase has a task that isn't ignored.
func (s *SoW) endPending(p *SoWPhase) bool {
	if s == nil || p == nil || p.EndSent || strings.TrimSpace(s.EndPrompt) == "" {
		return false
	}
	for _, t := range p.Tasks {
		if !t.Ignored {
			return true
		}
	}
	return false
}

// nextStep is what a run sends next, nil if the statement of work is
// finished: for the first phase with something left (done phases are
// skipped), its next task (or all of them if it is a batch), or once they
// are done its end prompt.
func (s *SoW) nextStep() *sowStep { return s.nextStepFrom("") }

// nextStepFrom is nextStep starting at the phase with that id and going on
// to the later ones; "" (or an unknown id) starts at the first. The named
// phase is played even if it is marked done.
func (s *SoW) nextStepFrom(phaseID string) *sowStep { return s.nextStepAt(phaseID, true) }

// nextStepAt is nextStepFrom; force says whether the named phase is played
// even if it is marked done. A run forces it only for its first step: once
// that phase has been played it is done like any other, and mustn't be sent
// again.
func (s *SoW) nextStepAt(phaseID string, force bool) *sowStep {
	if s == nil {
		return nil
	}
	start := 0
	named := false
	for i, p := range s.Phases {
		if phaseID != "" && p.ID == phaseID {
			start, named = i, true
		}
	}
	for i := start; i < len(s.Phases); i++ {
		p := s.Phases[i]
		if p.Done && !(force && named && i == start) {
			continue
		}
		if pend := p.pending(); len(pend) > 0 {
			if p.Batch {
				return &sowStep{kind: stepBatch, phase: p, tasks: pend}
			}
			return &sowStep{kind: stepTask, phase: p, tasks: pend[:1]}
		}
		if s.endPending(p) {
			return &sowStep{kind: stepEnd, phase: p}
		}
	}
	return nil
}

// phasePlayable reports whether playing p would send anything: it has a
// task that is neither ignored nor done, or an end prompt still to send.
func (s *SoW) phasePlayable(p *SoWPhase) bool {
	return p != nil && (len(p.pending()) > 0 || s.endPending(p))
}

// sowContext writes the statement of work and phase context of a prompt.
func sowContext(b *strings.Builder, s *SoW, p *SoWPhase) {
	if n := strings.TrimSpace(s.Name); n != "" {
		fmt.Fprintf(b, "\n\nStatement of work: %s", n)
	}
	if d := strings.TrimSpace(s.Description); d != "" {
		fmt.Fprintf(b, "\n%s", d)
	}
	if p != nil {
		fmt.Fprintf(b, "\n\nPhase: %s", strings.TrimSpace(p.Name))
		if d := strings.TrimSpace(p.Description); d != "" {
			fmt.Fprintf(b, "\n%s", d)
		}
	}
}

// sowBatchPrompt is what the agent is told for the tasks of the Batch
// phase p: all of them, numbered, to be done together.
func sowBatchPrompt(s *SoW, p *SoWPhase, tasks []*SoWTask) string {
	var b strings.Builder
	b.WriteString("You are working through a statement of work. Do all of the tasks of this phase.")
	sowContext(&b, s, p)
	b.WriteString("\n\nYour tasks:")
	for i, t := range tasks {
		fmt.Fprintf(&b, "\n\n%d. %s", i+1, strings.TrimSpace(t.Text))
		if d := strings.TrimSpace(t.Description); d != "" {
			fmt.Fprintf(&b, "\nDetails: %s", d)
		}
	}
	return b.String()
}

// sowEndPrompt is what the agent is told at the end of phase p.
func sowEndPrompt(s *SoW, p *SoWPhase) string {
	var b strings.Builder
	b.WriteString("You are working through a statement of work. The tasks of this phase are done; now do the end of phase step.")
	sowContext(&b, s, p)
	fmt.Fprintf(&b, "\n\nEnd of phase step:\n%s", strings.TrimSpace(s.EndPrompt))
	return b.String()
}

// prompt is what the agent is told for the step, with the extra
// instructions the settings choose. Only a batch is told to use subagents.
func (st *sowStep) prompt(s *SoW, set *Settings) string {
	e := remoteapi.Extras{Review: set.AgentReview, Commit: set.AgentCommit}
	var task string
	switch st.kind {
	case stepBatch:
		task, e.Subagents = sowBatchPrompt(s, st.phase, st.tasks), true
	case stepEnd:
		task = sowEndPrompt(s, st.phase)
	default:
		task = sowTaskPrompt(s, st.phase, st.tasks[0])
	}
	return set.WithExtraContext(agentPrompt(task, e))
}

// sowTaskPrompt is what the agent is told for task t of phase p of s: the
// task and its details, with the statement of work and the phase for
// context. The agent's extra instructions are added after it.
func sowTaskPrompt(s *SoW, p *SoWPhase, t *SoWTask) string {
	var b strings.Builder
	b.WriteString("You are working through a statement of work, one task at a time.")
	sowContext(&b, s, p)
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
	u.sowPlayFrom(c, sowID, "")
}

// sowPlayFrom is sowPlay and sowPlayPhase: phaseID "" resumes at the first
// phase not done.
func (u *ui) sowPlayFrom(c *Component, sowID, phaseID string) {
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
	r.fromPhase, r.fromSent = phaseID, false
	r.playing = true
	if !r.running() {
		u.sowSendNext(r)
	}
	u.sowRunChanged(sowID)
}

// sowPlayPhase is sowPlay starting at one phase, even if it is marked done or
// an earlier phase isn't, and going on to the later ones. If a task is
// running it just carries on from it, with the run now aimed at that phase.
func (u *ui) sowPlayPhase(c *Component, sowID, phaseID string) {
	if c == nil || u.componentByID(c.ID) != c {
		return
	}
	if s := u.board.ContextFor("c:" + c.ID).FindSoW(sowID); s == nil || s.Phase(phaseID) == nil {
		return
	}
	u.sowPlayFrom(c, sowID, phaseID)
}

// sowPlayTask sends just one task to the agent, through the same prompt
// preflight as a played run, without starting a continuing run: the task is
// ticked off when the agent finishes (sowAgentDone) but nothing more is sent.
func (u *ui) sowPlayTask(c *Component, sowID, phaseID, taskID string) {
	if c == nil || u.componentByID(c.ID) != c {
		return
	}
	s := u.board.ContextFor("c:" + c.ID).FindSoW(sowID)
	if s == nil {
		return
	}
	p := s.Phase(phaseID)
	_, _, t := s.FindTask(taskID)
	if p == nil || t == nil || t.Done || t.Ignored {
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
	if r.running() {
		u.toast.show("A task of this statement of work is already running")
		return
	}
	st := &sowStep{kind: stepTask, phase: p, tasks: []*SoWTask{t}}
	prompt := st.prompt(s, &u.board.Settings)
	argv := u.board.AgentArgvWith(prompt, s.choiceFor(p, u.board.lastAgentChoice()))
	if argv == nil {
		return
	}
	u.launchAgent(c, prompt, func() {
		tab := u.openTab(c, tabSpec{title: agentName(u.board), argv: argv, task: t.ID})
		r.playing = false
		r.taskID, r.session, r.endPhase = t.ID, tab.Session, ""
		p.Done = false
		t.Session = tab.Session
		s.touch()
		u.save()
		u.toast.show("Sent to " + agentName(u.board) + ": " + clip(oneLine(t.Text), 60))
		u.sowRunChanged(sowID)
	}, nil)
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
	if s == nil {
		r.playing = false
		return
	}
	st := s.nextStepAt(r.fromPhase, !r.fromSent)
	switch {
	case st == nil:
		r.playing, r.fromPhase, r.fromSent = false, "", false
		u.toast.show("Statement of work finished: " + s.Name)
		return
	}
	set := &u.board.Settings
	prompt := st.prompt(s, set)
	argv := u.board.AgentArgvWith(prompt, s.choiceFor(st.phase, u.board.lastAgentChoice()))
	if argv == nil {
		r.playing = false
		return
	}
	u.launchAgent(c, prompt, func() {
		tabTask, what := "", "end of phase "+strings.TrimSpace(st.phase.Name)
		if st.kind != stepEnd {
			t := st.tasks[0]
			tabTask, what = t.ID, oneLine(t.Text)
			if st.kind == stepBatch {
				what = fmt.Sprintf("%d tasks of %s", len(st.tasks), strings.TrimSpace(st.phase.Name))
			}
		}
		tab := u.openTab(c, tabSpec{title: agentName(u.board), argv: argv, task: tabTask})
		r.taskID, r.session, r.endPhase = tabTask, tab.Session, ""
		r.fromSent = true
		if st.kind != stepEnd {
			st.phase.Done = false // playing a done phase reopens it
		}
		if st.kind == stepEnd {
			r.endPhase = st.phase.ID
		}
		for _, t := range st.tasks {
			t.Session = tab.Session
		}
		s.touch()
		u.save()
		u.toast.show("Sent to " + agentName(u.board) + ": " + clip(what, 60))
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
		s := u.sowOf(r)
		if s != nil {
			if r.endPhase != "" {
				for _, p := range s.Phases {
					if p.ID == r.endPhase {
						p.EndSent, phase = true, p
					}
				}
			} else {
				tasks := s.tasksOfSession(session)
				if _, _, t := s.FindTask(r.taskID); t != nil && len(tasks) == 0 {
					tasks = []*SoWTask{t}
				}
				for _, t := range tasks {
					p, _, _ := s.FindTask(t.ID)
					t.Done, t.Session = true, ""
					phase = p
				}
			}
			if phase != nil && phase.finished() && !s.endPending(phase) {
				phase.Done = true
			}
			s.touch()
			u.save()
		}
		r.taskID, r.session, r.endPhase = "", "", ""
		switch {
		case !r.playing:
			u.toast.show("Statement of work paused after its task finished")
		case phase != nil && s.pausesBetween() && phase.finished() && !s.endPending(phase) && !s.finished():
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
	if s := u.sowOf(r); s != nil && r.session != "" {
		cleared := false
		for _, t := range s.tasksOfSession(r.session) {
			t.Session, cleared = "", true
		}
		if cleared {
			u.save()
		}
	}
	r.taskID, r.session, r.endPhase = "", "", ""
}

// tasksOfSession are the tasks marked in progress in that session: one, or
// all of a batch.
func (s *SoW) tasksOfSession(session string) []*SoWTask {
	var out []*SoWTask
	if s != nil && session != "" {
		for _, p := range s.Phases {
			for _, t := range p.Tasks {
				if t.Session == session {
					out = append(out, t)
				}
			}
		}
	}
	return out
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
					if r := u.sowRunOf(s.ID); t.Done || !sowSessionAlive(t.Session) || (r.running() && r.session != t.Session) {
						t.Session, changed = "", true
						continue
					} else if r.running() {
						continue // another task of the same batch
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
	return s.nextStep() == nil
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
	next := s.nextStep()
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
