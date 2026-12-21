package main

import (
	"github.com/penguinpowernz/projectboard/remoteapi"
	"strings"
	"testing"
)

// playTestSoW opens a statement of work with tasks a1 a2 a3 | b1 on c.
func playTestSoW(t *testing.T, u *ui, c *Component) *sowView {
	t.Helper()
	v := openTestSoW(t, u, c)
	s, err := parseSoW([]byte(sowTestJSON))
	if err != nil {
		t.Fatal(err)
	}
	v.replace(s)
	return v
}

func taskNamed(s *SoW, text string) *SoWTask {
	for _, p := range s.Phases {
		for _, t := range p.Tasks {
			if t.Text == text {
				return t
			}
		}
	}
	return nil
}

func TestSoWNextTaskSkipsIgnoredAndDone(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	s := playTestSoW(t, u, c).sow()
	taskNamed(s, "a1").Done = true
	taskNamed(s, "a2").Ignored = true
	if p, task := s.nextTask(); task == nil || task.Text != "a3" || p.Name != "One" {
		t.Fatalf("next task = %v, want a3 of One", task)
	}
	taskNamed(s, "a3").Done = true
	if p, task := s.nextTask(); task == nil || task.Text != "b1" || p.Name != "Two" {
		t.Fatalf("next task = %v, want b1 of Two", task)
	}
	taskNamed(s, "b1").Ignored = true
	if _, task := s.nextTask(); task != nil {
		t.Fatalf("next task = %v, want none", task.Text)
	}
	var nilSoW *SoW
	if _, task := nilSoW.nextTask(); task != nil {
		t.Fatal("a nil statement of work has a task")
	}
}

func TestSoWTaskPrompt(t *testing.T) {
	s := &SoW{Name: "Release", Description: "Ship it"}
	p := s.AddPhase("Build")
	p.Description = "Compile"
	task := p.AddTask("Write the parser")
	task.Description = "Be lenient"
	got := sowTaskPrompt(s, p, task)
	for _, want := range []string{"Release", "Ship it", "Build", "Compile", "Write the parser", "Be lenient"} {
		if !strings.Contains(got, want) {
			t.Errorf("prompt lacks %q:\n%s", want, got)
		}
	}
}

func TestSoWDoneIsKeptAndCounted(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	s := playTestSoW(t, u, c).sow()
	taskNamed(s, "a1").Done = true
	if !strings.Contains(s.summary(), "1 done") {
		t.Errorf("summary %q doesn't count the done task", s.summary())
	}
	if tot, ign, dn := s.taskCounts(); tot != 4 || ign != 0 || dn != 1 {
		t.Errorf("counts = %d %d %d", tot, ign, dn)
	}
}

// A task that finishes while paused is ticked off and nothing is sent.
func TestSoWPausedRunSendsNothing(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	v := playTestSoW(t, u, c)
	task := taskNamed(v.sow(), "a1")
	u.sowRuns = map[string]*sowRun{v.id: {compID: c.ID, sowID: v.id, taskID: task.ID, session: "pb-x"}}

	u.sowAgentDone("pb-other") // someone else's agent
	if task.Done {
		t.Fatal("another session's agent finished the task")
	}
	u.sowAgentDone("pb-x")
	r := u.sowRuns[v.id]
	if !task.Done || r.running() || r.playing {
		t.Fatalf("done=%v running=%v playing=%v after a paused run's task finished", task.Done, r.running(), r.playing)
	}
	if taskNamed(v.sow(), "a2").Done {
		t.Fatal("the next task was run while paused")
	}
	if len(u.TerminalTabs()) != 0 {
		t.Fatal("a terminal was opened while paused")
	}
}

func TestSoWTerminalEndedStopsRun(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	fakeSessions(t)
	v := playTestSoW(t, u, c)
	task := taskNamed(v.sow(), "a1")
	u.sowRuns = map[string]*sowRun{v.id: {compID: c.ID, sowID: v.id, playing: true, taskID: task.ID, session: "pb-x"}}
	u.sowTerminalEnded("pb-x")
	if r := u.sowRuns[v.id]; r.playing || r.running() || task.Done {
		t.Fatalf("run %+v done=%v after its terminal ended", r, task.Done)
	}
}

func TestSoWPlayPauseButton(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	v := openTestSoW(t, u, c)
	if !v.playBtn.Disabled() {
		t.Fatal("Play is enabled with nothing to run")
	}
	v.replace(mustSoW(t, sowTestJSON))
	if v.playBtn.Disabled() || v.playBtn.Text != "Play" {
		t.Fatalf("Play button %q disabled=%v", v.playBtn.Text, v.playBtn.Disabled())
	}
	u.board.Settings.AgentInOSTerminal = true
	v.togglePlay()
	if u.sowPlaying(v.id) {
		t.Fatal("played with the agent set to an OS terminal")
	}
	u.board.Settings.AgentInOSTerminal = false
	u.sowRuns = map[string]*sowRun{v.id: {compID: c.ID, sowID: v.id, playing: true, taskID: "x", session: "pb-x"}}
	v.rebuild()
	if v.playBtn.Text != "Pause" {
		t.Fatalf("button %q while playing", v.playBtn.Text)
	}
	v.togglePlay()
	if u.sowPlaying(v.id) || v.playBtn.Text != "Play" {
		t.Fatalf("still playing after Pause (button %q)", v.playBtn.Text)
	}
	if !u.sowRuns[v.id].running() {
		t.Fatal("pausing ended the running task")
	}
}

func mustSoW(t *testing.T, js string) *SoW {
	t.Helper()
	s, err := parseSoW([]byte(js))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// fakeSessions stands in for tmux: only the named sessions are running.
func fakeSessions(t *testing.T, alive ...string) {
	t.Helper()
	old := sowSessionAlive
	sowSessionAlive = func(s string) bool {
		for _, a := range alive {
			if a == s {
				return true
			}
		}
		return false
	}
	t.Cleanup(func() { sowSessionAlive = old })
}

// The task that ends its phase pauses the run instead of sending the next.
func TestSoWPhaseEndPauses(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	fakeSessions(t)
	v := playTestSoW(t, u, c)
	s := v.sow()
	taskNamed(s, "a1").Done = true
	taskNamed(s, "a2").Ignored = true
	a3 := taskNamed(s, "a3")
	a3.Session = "pb-x"
	u.sowRuns = map[string]*sowRun{v.id: {compID: c.ID, sowID: v.id, playing: true, taskID: a3.ID, session: "pb-x"}}

	u.sowAgentDone("pb-x")
	r := u.sowRuns[v.id]
	if !a3.Done || a3.inProgress() || a3.Session != "" {
		t.Fatalf("a3 done=%v session=%q after it finished", a3.Done, a3.Session)
	}
	if r.playing || r.running() {
		t.Fatalf("run playing=%v running=%v after its phase ended", r.playing, r.running())
	}
	if len(u.TerminalTabs()) != 0 {
		t.Fatal("the next phase was started")
	}
}

func TestSoWPhaseFinished(t *testing.T) {
	p := &SoWPhase{Tasks: []*SoWTask{{Text: "a", Done: true}, {Text: "b", Ignored: true}}}
	if !p.finished() {
		t.Fatal("a phase with only done and ignored tasks isn't finished")
	}
	p.Tasks = append(p.Tasks, &SoWTask{Text: "c"})
	if p.finished() {
		t.Fatal("a phase with a task to do is finished")
	}
}

// Detaching ends the terminal but not the session: the run stays tied.
func TestSoWDetachKeepsRun(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	fakeSessions(t, "pb-x")
	v := playTestSoW(t, u, c)
	task := taskNamed(v.sow(), "a1")
	task.Session = "pb-x"
	u.sowRuns = map[string]*sowRun{v.id: {compID: c.ID, sowID: v.id, playing: true, taskID: task.ID, session: "pb-x"}}
	u.sowTerminalEnded("pb-x")
	if r := u.sowRuns[v.id]; !r.playing || !r.running() || !task.inProgress() {
		t.Fatalf("run %+v in progress=%v after detaching", r, task.inProgress())
	}
}

func TestSoWTerminalGoneClearsInProgress(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	fakeSessions(t)
	v := playTestSoW(t, u, c)
	task := taskNamed(v.sow(), "a1")
	task.Session = "pb-x"
	u.sowRuns = map[string]*sowRun{v.id: {compID: c.ID, sowID: v.id, playing: true, taskID: task.ID, session: "pb-x"}}
	u.sowTerminalEnded("pb-x")
	if task.inProgress() || task.Done {
		t.Fatalf("task session=%q done=%v after its session ended", task.Session, task.Done)
	}
}

// After a restart an in-progress task is tied back to its live session as
// a paused run; one whose session has gone loses the mark.
func TestSoWRestoreRuns(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	fakeSessions(t, "pb-live")
	v := playTestSoW(t, u, c)
	s := v.sow()
	a1 := taskNamed(s, "a1")
	a1.Session = "pb-live"
	other, err := u.board.EnsureContext("c:" + c.ID).AddSoW("Other")
	if err != nil {
		t.Fatal(err)
	}
	gone := other.AddPhase("P").AddTask("gone")
	gone.Session = "pb-gone"
	u.sowRuns = nil

	u.restoreSoWRuns()
	r := u.sowRunOf(v.id)
	if r == nil || r.playing || r.taskID != a1.ID || r.session != "pb-live" {
		t.Fatalf("restored run %+v", r)
	}
	if !a1.inProgress() {
		t.Fatal("the live task lost its in-progress mark")
	}
	if gone.Session != "" || u.sowRunOf(other.ID) != nil {
		t.Fatalf("task with a gone session kept %q / got a run", gone.Session)
	}
	u.sowAgentDone("pb-live")
	if !a1.Done || a1.Session != "" {
		t.Fatalf("restored task done=%v session=%q after the agent finished", a1.Done, a1.Session)
	}
}

func TestSoWStatusInProgressWhenStarted(t *testing.T) {
	s := &SoW{}
	task := s.AddPhase("P").AddTask("a")
	if s.status() != sowStatusNotStarted {
		t.Fatalf("status %q", s.status())
	}
	task.Session = "pb-x"
	if s.status() != sowStatusInProgress {
		t.Fatalf("status %q with a task in progress", s.status())
	}
}

func TestSoWPausesBetweenOption(t *testing.T) {
	var nilSoW *SoW
	if nilSoW.pausesBetween() {
		t.Fatal("nil SoW pauses")
	}
	if !(&SoW{}).pausesBetween() || (&SoW{NoPhasePause: true}).pausesBetween() {
		t.Fatal("pausesBetween should default on and follow NoPhasePause")
	}
}

// With the pause off the run goes on to the next phase (it tries to send
// it, which stops the run only if the agent can't be started).
func TestSoWNoPhasePauseSendsNext(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	fakeSessions(t)
	v := playTestSoW(t, u, c)
	s := v.sow()
	s.NoPhasePause = true
	for _, n := range []string{"a1", "a2"} {
		taskNamed(s, n).Done = true
	}
	a3 := taskNamed(s, "a3")
	a3.Session = "pb-x"
	r := &sowRun{compID: c.ID, sowID: v.id, playing: true, taskID: a3.ID, session: "pb-x"}
	u.sowRuns = map[string]*sowRun{v.id: r}
	u.sowAgentDone("pb-x")
	if !a3.Done {
		t.Fatal("a3 not done")
	}
	if r.endPhase != "" {
		t.Fatalf("endPhase %q", r.endPhase)
	}
	// the pause toast is what a paused phase end shows; it must not appear
	if strings.Contains(u.toast.msg.Text, "Phase finished") {
		t.Fatal("paused despite NoPhasePause")
	}
}

func TestSoWNextStepKinds(t *testing.T) {
	s := &SoW{Name: "W", EndPrompt: "  review it  "}
	p1 := s.AddPhase("One")
	a, b := p1.AddTask("a"), p1.AddTask("b")
	p2 := s.AddPhase("Two")
	p2.Batch = true
	c, d := p2.AddTask("c"), p2.AddTask("d")
	e := p2.AddTask("e")
	e.Ignored = true
	p3 := s.AddPhase("Three")
	p3.AddTask("f").Ignored = true // nothing to do: no end step either

	st := s.nextStep()
	if st.kind != stepTask || st.tasks[0] != a {
		t.Fatalf("step %+v, want task a", st)
	}
	a.Done = true
	if st = s.nextStep(); st.kind != stepTask || st.tasks[0] != b {
		t.Fatalf("step %+v, want task b", st)
	}
	b.Done = true
	if st = s.nextStep(); st.kind != stepEnd || st.phase != p1 {
		t.Fatalf("step %+v, want end of One", st)
	}
	p1.EndSent = true
	if st = s.nextStep(); st.kind != stepBatch || len(st.tasks) != 2 || st.tasks[0] != c || st.tasks[1] != d {
		t.Fatalf("step %+v, want batch c d", st)
	}
	c.Done, d.Done = true, true
	if st = s.nextStep(); st.kind != stepEnd || st.phase != p2 {
		t.Fatalf("step %+v, want end of Two", st)
	}
	if s.finished() {
		t.Fatal("finished with an end step to do")
	}
	p2.EndSent = true
	if s.nextStep() != nil || !s.finished() {
		t.Fatal("not finished after every step")
	}
	s.EndPrompt = " "
	p1.EndSent, p2.EndSent = false, false
	if s.nextStep() != nil {
		t.Fatal("a blank end prompt made a step")
	}
}

func TestSoWStepPrompts(t *testing.T) {
	s := &SoW{Name: "Rel", EndPrompt: "check for bugs"}
	p := s.AddPhase("Build")
	p.Batch = true
	t1, t2 := p.AddTask("first thing"), p.AddTask("second thing")
	t2.Description = "careful"
	set := &Settings{AgentSubagents: true, AgentCommit: true}

	batch := (&sowStep{kind: stepBatch, phase: p, tasks: []*SoWTask{t1, t2}}).prompt(s, set)
	for _, want := range []string{"Rel", "Build", "1. first thing", "2. second thing", "careful", remoteapi.SubagentsText, remoteapi.CommitText} {
		if !strings.Contains(batch, want) {
			t.Errorf("batch prompt lacks %q:\n%s", want, batch)
		}
	}
	single := (&sowStep{kind: stepTask, phase: p, tasks: []*SoWTask{t1}}).prompt(s, set)
	if strings.Contains(single, remoteapi.SubagentsText) || !strings.Contains(single, remoteapi.CommitText) || !strings.Contains(single, "first thing") {
		t.Errorf("single task prompt wrong:\n%s", single)
	}
	end := (&sowStep{kind: stepEnd, phase: p}).prompt(s, set)
	if strings.Contains(end, remoteapi.SubagentsText) || !strings.Contains(end, "check for bugs") || !strings.Contains(end, "Build") || !strings.Contains(end, "Rel") {
		t.Errorf("end prompt wrong:\n%s", end)
	}
}

// Every task of a batch shares the session; the agent finishing ticks them
// all off, the end step then runs before the pause.
func TestSoWBatchDoneThenEndStepThenPause(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	fakeSessions(t)
	v := playTestSoW(t, u, c)
	s := v.sow()
	s.EndPrompt = "review"
	p := s.Phases[0]
	p.Batch = true
	a1, a2, a3 := taskNamed(s, "a1"), taskNamed(s, "a2"), taskNamed(s, "a3")
	for _, x := range []*SoWTask{a1, a2, a3} {
		x.Session = "pb-b"
	}
	r := &sowRun{compID: c.ID, sowID: v.id, taskID: a1.ID, session: "pb-b"} // paused
	u.sowRuns = map[string]*sowRun{v.id: r}
	u.sowAgentDone("pb-b")
	for _, x := range []*SoWTask{a1, a2, a3} {
		if !x.Done || x.Session != "" {
			t.Fatalf("%s done=%v session=%q", x.Text, x.Done, x.Session)
		}
	}
	if st := s.nextStep(); st.kind != stepEnd || st.phase != p {
		t.Fatalf("next step %+v, want the end step", st)
	}

	// the end step finishing marks the phase and the run pauses after it
	r.session, r.endPhase, r.playing = "pb-e", p.ID, true
	u.sowAgentDone("pb-e")
	if !p.EndSent || r.endPhase != "" || r.running() {
		t.Fatalf("EndSent=%v run %+v", p.EndSent, r)
	}
	if r.playing {
		t.Fatal("run kept playing past the end of the phase")
	}
	if st := s.nextStep(); st == nil || st.phase.Name != "Two" {
		t.Fatalf("next step %+v, want phase Two", st)
	}
}

// Clearing and restoring work on every task of a batch.
func TestSoWBatchClearAndRestore(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	fakeSessions(t, "pb-b")
	v := playTestSoW(t, u, c)
	s := v.sow()
	a1, a2 := taskNamed(s, "a1"), taskNamed(s, "a2")
	a1.Session, a2.Session = "pb-b", "pb-b"
	u.sowRuns = nil
	u.restoreSoWRuns()
	if a1.Session != "pb-b" || a2.Session != "pb-b" {
		t.Fatalf("restore dropped batch sessions: %q %q", a1.Session, a2.Session)
	}
	r := u.sowRunOf(v.id)
	u.sowClearTask(r)
	if a1.Session != "" || a2.Session != "" || r.running() {
		t.Fatalf("clear left %q %q", a1.Session, a2.Session)
	}
	a1.Session, a2.Session = "pb-b", "pb-b"
	u.sowAgentDone("pb-b") // nothing tied to it any more
	if a1.Done {
		t.Fatal("untied run finished a task")
	}
}

func TestSoWChoiceUsedForArgv(t *testing.T) {
	s := &SoW{Model: "sonnet", Effort: "low"}
	p := s.AddPhase("P")
	if got := s.choiceFor(p, AgentChoice{Model: "opus"}); got.Model != "sonnet" {
		t.Fatalf("choice %+v", got)
	}
	p.Model = "haiku"
	if got := s.choiceFor(p, AgentChoice{}); got.Model != "haiku" {
		t.Fatalf("choice %+v", got)
	}
}

func TestSoWDonePhasesSkipped(t *testing.T) {
	s := mustSoW(t, sowTestJSON)
	one, two := s.Phases[0], s.Phases[1]
	one.Done = true
	if st := s.nextStep(); st == nil || st.phase != two || st.tasks[0].Text != "b1" {
		t.Fatalf("step %+v, want b1 of Two", st)
	}
	if p, tk := s.nextTask(); p != two || tk.Text != "b1" {
		t.Fatalf("nextTask %v %v", p, tk)
	}
	s.EndPrompt = "review"
	one.EndSent = false
	if st := s.nextStep(); st.kind != stepTask || st.phase != two {
		t.Fatalf("a done phase's end prompt was sent: %+v", st)
	}
	two.Done = true
	if st := s.nextStep(); st != nil && st.phase != s.Phases[2] {
		t.Fatalf("step %+v with everything done", st)
	}
	s.Phases[2].Done = true
	if !s.finished() || s.nextStep() != nil {
		t.Fatal("not finished with every phase done")
	}
	if p, tk := s.nextTask(); p != nil || tk != nil {
		t.Fatal("nextTask in a finished SoW")
	}
}

func TestSoWPartlyDonePhaseContinues(t *testing.T) {
	s := mustSoW(t, sowTestJSON)
	taskNamed(s, "a1").Done = true
	taskNamed(s, "a2").Done = true
	if st := s.nextStep(); st.phase != s.Phases[0] || st.tasks[0].Text != "a3" {
		t.Fatalf("step %+v, want a3", st)
	}
}

func TestSoWNextStepFromPhase(t *testing.T) {
	s := mustSoW(t, sowTestJSON)
	one, two := s.Phases[0], s.Phases[1]
	if st := s.nextStepFrom(two.ID); st.phase != two || st.tasks[0].Text != "b1" {
		t.Fatalf("step %+v, want b1 though One is not done", st)
	}
	if st := s.nextStepFrom(""); st.phase != one {
		t.Fatalf("step %+v, want phase One", st)
	}
	// the named phase is played even when done; later done ones are not
	two.Done = true
	if st := s.nextStepFrom(two.ID); st == nil || st.phase != two {
		t.Fatalf("step %+v, want the done phase Two", st)
	}
	if st := s.nextStepFrom(one.ID); st.phase != one {
		t.Fatalf("step %+v", st)
	}
	one.Done = true
	if st := s.nextStepFrom(one.ID); st.phase != one {
		t.Fatalf("named done phase One ignored: %+v", st)
	}
	// nothing pending in the named phase: move on to the later ones
	for _, tk := range one.Tasks {
		tk.Done = true
	}
	two.Done = false
	if st := s.nextStepFrom(one.ID); st == nil || st.phase != two {
		t.Fatalf("step %+v, want Two after One has nothing left", st)
	}
	// earlier phases are not considered
	taskNamed(s, "b1").Done = true
	one.Done = false
	one.Tasks[0].Done = false
	if st := s.nextStepFrom(two.ID); st != nil {
		t.Fatalf("step %+v, want none after Two", st)
	}
}

func TestSoWPhasePlayable(t *testing.T) {
	s := mustSoW(t, sowTestJSON)
	one, three := s.Phases[0], s.Phases[2]
	if !s.phasePlayable(one) || s.phasePlayable(three) || s.phasePlayable(nil) {
		t.Fatal("wrong playable")
	}
	one.Done = true // done phases can still be played on purpose
	if !s.phasePlayable(one) {
		t.Fatal("done phase with tasks not playable")
	}
	for _, tk := range one.Tasks {
		tk.Done = true
	}
	if s.phasePlayable(one) {
		t.Fatal("nothing left but playable")
	}
	s.EndPrompt = "review"
	if !s.phasePlayable(one) {
		t.Fatal("pending end prompt not playable")
	}
	one.EndSent = true
	if s.phasePlayable(one) {
		t.Fatal("end sent but playable")
	}
}

func TestSoWRunMarksPhaseDone(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	fakeSessions(t)
	v := playTestSoW(t, u, c)
	s := v.sow()
	one := s.Phases[0]
	s.EndPrompt = "review"
	for _, n := range []string{"a1", "a2"} {
		taskNamed(s, n).Done = true
	}
	a3 := taskNamed(s, "a3")
	a3.Session = "pb-x"
	r := &sowRun{compID: c.ID, sowID: v.id, taskID: a3.ID, session: "pb-x"}
	u.sowRuns = map[string]*sowRun{v.id: r}
	u.sowAgentDone("pb-x")
	if one.Done {
		t.Fatal("phase done before its end prompt was sent")
	}
	r.session, r.endPhase = "pb-e", one.ID
	u.sowAgentDone("pb-e")
	if !one.Done || !one.EndSent {
		t.Fatalf("Done=%v EndSent=%v after the end step", one.Done, one.EndSent)
	}
	if s.Phases[1].Done {
		t.Fatal("next phase marked done")
	}

	// without an end prompt the last task finishing marks it
	s2 := s.Phases[1]
	s.EndPrompt = ""
	b1 := taskNamed(s, "b1")
	b1.Session = "pb-y"
	r.taskID, r.session = b1.ID, "pb-y"
	u.sowAgentDone("pb-y")
	if !s2.Done {
		t.Fatal("phase not done after its last task")
	}
}

func TestSoWPlayPhaseRetargetsRunningRun(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	fakeSessions(t, "pb-x")
	v := playTestSoW(t, u, c)
	s := v.sow()
	two := s.Phases[1]
	a1 := taskNamed(s, "a1")
	a1.Session = "pb-x"
	r := &sowRun{compID: c.ID, sowID: v.id, taskID: a1.ID, session: "pb-x"}
	u.sowRuns = map[string]*sowRun{v.id: r}

	u.sowPlayPhase(c, v.id, "nope")
	if r.playing || r.fromPhase != "" {
		t.Fatal("unknown phase accepted")
	}
	u.sowPlayPhase(c, v.id, two.ID)
	if !r.playing || r.fromPhase != two.ID || !r.running() {
		t.Fatalf("run %+v", r)
	}
	if len(u.TerminalTabs()) != 0 {
		t.Fatal("started a second task while one was running")
	}
	u.sowPause(v.id)
	u.sowPlay(c, v.id)
	if r.fromPhase != "" || !r.playing {
		t.Fatalf("plain play kept fromPhase: %+v", r)
	}
}

func TestSoWFinishedClearsFromPhase(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	fakeSessions(t)
	v := playTestSoW(t, u, c)
	s := v.sow()
	for _, p := range s.Phases {
		p.Done = true
	}
	r := &sowRun{compID: c.ID, sowID: v.id, playing: true, fromPhase: s.Phases[0].ID}
	u.sowRuns = map[string]*sowRun{v.id: r}
	u.sowSendNext(r) // phase One is played though done
	if r.fromPhase != s.Phases[0].ID && r.fromPhase != "" {
		t.Fatalf("fromPhase %q", r.fromPhase)
	}
	for _, p := range s.Phases {
		for _, tk := range p.Tasks {
			tk.Done = true
		}
	}
	r.playing = true
	u.sowSendNext(r)
	if r.playing || r.fromPhase != "" {
		t.Fatalf("run %+v after finishing", r)
	}
}

func TestSoWDoneJSONRoundTrip(t *testing.T) {
	s := mustSoW(t, `{"phases":[{"name":"A","done":true,"tasks":["x"]},{"name":"B","tasks":["y"]}]}`)
	if !s.Phases[0].Done || s.Phases[1].Done {
		t.Fatal("done not read")
	}
	s2 := mustSoW(t, s.JSON())
	if !s2.Phases[0].Done || s2.Phases[1].Done {
		t.Fatalf("done not round-tripped: %s", s.JSON())
	}
}

// A phase played from its Play button is forced only for the first step:
// once it is done it is skipped like any other, and not sent again.
func TestSoWPlayedPhaseNotReplayedWhenDone(t *testing.T) {
	s := mustSoW(t, `{"phases":[{"name":"One","tasks":[{"text":"a1"},{"text":"a2"}]},{"name":"Two","tasks":[{"text":"b1"}]}]}`)
	one := s.Phases[0]
	one.Done = true // marked done, yet it has tasks left
	if st := s.nextStepAt(one.ID, true); st == nil || st.phase != one {
		t.Fatalf("forced step %+v, want phase One", st)
	}
	if st := s.nextStepAt(one.ID, false); st == nil || st.phase.Name != "Two" {
		t.Fatalf("unforced step %+v, want phase Two", st)
	}
}

func TestSoWPlayTaskRefusals(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	fakeSessions(t, "pb-x")
	v := playTestSoW(t, u, c)
	s := v.sow()
	a1, a2, a3 := taskNamed(s, "a1"), taskNamed(s, "a2"), taskNamed(s, "a3")
	one := s.Phases[0]

	a2.Done, a3.Ignored = true, true
	u.sowPlayTask(c, v.id, one.ID, a2.ID)
	u.sowPlayTask(c, v.id, one.ID, a3.ID)
	u.board.Settings.AgentInOSTerminal = true
	u.sowPlayTask(c, v.id, one.ID, a1.ID)
	u.board.Settings.AgentInOSTerminal = false
	if len(u.TerminalTabs()) != 0 || a1.inProgress() || u.sowPlaying(v.id) {
		t.Fatal("a task that must not run was sent")
	}

	// one task of the SoW already running
	b1 := taskNamed(s, "b1")
	b1.Session = "pb-x"
	u.sowRuns = map[string]*sowRun{v.id: {compID: c.ID, sowID: v.id, taskID: b1.ID, session: "pb-x"}}
	u.sowPlayTask(c, v.id, one.ID, a1.ID)
	if len(u.TerminalTabs()) != 0 || a1.inProgress() {
		t.Fatal("a second task was started while one was running")
	}
}

// A task played alone is ticked off when the agent finishes, and nothing
// else is sent.
func TestSoWPlayedTaskTickedOffWithoutContinuing(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	fakeSessions(t)
	v := playTestSoW(t, u, c)
	s := v.sow()
	a1 := taskNamed(s, "a1")
	a1.Session = "pb-x"
	u.sowRuns = map[string]*sowRun{v.id: {compID: c.ID, sowID: v.id, taskID: a1.ID, session: "pb-x"}}
	u.sowAgentDone("pb-x")
	if !a1.Done || taskNamed(s, "a2").inProgress() || u.sowPlaying(v.id) || len(u.TerminalTabs()) != 0 {
		t.Fatal("a played task did not just finish")
	}
}

func TestSoWRowPlayButtonDisabled(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	v := playTestSoW(t, u, c)
	s := v.sow()
	taskNamed(s, "a1").Done = true
	taskNamed(s, "a2").Ignored = true
	v.rebuild()
	rows := v.cards[0].rows
	if !rows[0].play.Disabled() || !rows[1].play.Disabled() || rows[2].play.Disabled() {
		t.Fatal("row play buttons wrong for done, ignored and pending tasks")
	}
}

func TestSoWDonePhaseCollapsed(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	v := playTestSoW(t, u, c)
	one := v.sow().Phases[0]
	if v.cards[0].collapsed {
		t.Fatal("phase not done is collapsed")
	}
	v.cards[0].done.SetChecked(true)
	if !v.cards[0].collapsed {
		t.Fatal("ticking Phase done did not collapse the card")
	}
	v.cards[0].fold.OnTapped()
	if v.cards[0].collapsed {
		t.Fatal("expanding did not stick")
	}
	v.rebuild()
	if v.cards[0].collapsed {
		t.Fatal("expansion lost on rebuild")
	}
	v.cards[0].fold.OnTapped()
	if !v.cards[0].collapsed || !one.Done {
		t.Fatal("collapse failed")
	}
	if v.cards[0].list == nil || v.cards[0].add == nil || len(v.cards[0].rows) == 0 {
		t.Fatal("hidden card widgets not populated")
	}
}
