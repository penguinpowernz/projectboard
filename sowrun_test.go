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
