package main

import (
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
