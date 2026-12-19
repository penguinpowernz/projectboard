package main

import (
	"image/color"
	"slices"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
)

func TestGraphTermsFrom(t *testing.T) {
	comps := []*Component{{ID: "c1"}, {ID: "c2"}}
	panes := []tmuxPane{
		{Session: "pb-c1_3", Command: "claude", Task: "t3"},
		{Session: "pb-c1", Command: "bash"},
		{Session: "pb-c2_2", Command: "zsh"},
		{Session: "other", Command: "vim"},
		{Session: "pb-c9", Command: "bash"}, // no such component
	}
	tabs := []*termTab{{CompID: "c1", N: 1, Session: "pb-c1", Task: "t1"}}
	got := graphTermsFrom(panes, comps, tabs)
	if len(got) != 2 {
		t.Fatalf("want terminals for 2 components, got %+v", got)
	}
	c1 := got["c1"]
	if len(c1) != 2 || c1[0].n != 1 || c1[1].n != 3 {
		t.Fatalf("c1's terminals should be tabs 1 and 3 in order, got %+v", c1)
	}
	if c1[0].task != "t1" {
		t.Fatalf("an open tab's task should count when tmux has none, got %q", c1[0].task)
	}
	if c1[1].task != "t3" || c1[1].command != "claude" || c1[1].session != "pb-c1_3" {
		t.Fatalf("tab 3 = %+v", c1[1])
	}
	if c2 := got["c2"]; len(c2) != 1 || c2[0].n != 2 || c2[0].compID != "c2" {
		t.Fatalf("c2's terminals = %+v", c2)
	}
	if !sameGraphTerms(got, graphTermsFrom(panes, comps, tabs)) {
		t.Fatal("the same panes should give the same terminals")
	}
	if sameGraphTerms(got, graphTermsFrom(panes[:1], comps, tabs)) {
		t.Fatal("fewer panes should differ")
	}
}

func TestTermOffsetsDistinct(t *testing.T) {
	seen := map[[2]float32]bool{}
	for i := 0; i < 6; i++ {
		x, y := termOffset(componentRadius, i)
		d := sqrt(x*x + y*y)
		if abs(d-(componentRadius+termGap+termRadius)) > 0.01 {
			t.Fatalf("dot %d is %v from its component", i, d)
		}
		if seen[[2]float32{x, y}] {
			t.Fatalf("dot %d overlaps another", i)
		}
		seen[[2]float32{x, y}] = true
	}
}

// Terminal dots follow their component through rebuilds, their task shows
// on a click, and the pulse runs only while the graph runs and has dots.
func TestGraphTerminalDots(t *testing.T) {
	u, b := armTestUI(t)
	g := u.graph
	b.EnsureContext("c:c1").AgentTasks = []*ContextItem{{ID: "t1", Text: "fix the\nflux capacitor"}}

	g.setTerms(map[string][]graphTerm{
		"c1": {{compID: "c1", session: "pb-c1", n: 1, task: "t1"}, {compID: "c1", session: "pb-c1_2", n: 2}},
		"zz": {{compID: "zz", session: "pb-zz", n: 1}}, // not on the graph
	})
	if len(g.termNodes) != 2 {
		t.Fatalf("want 2 dots, got %d", len(g.termNodes))
	}
	c1 := graphNode(t, g, "c:c1")
	for _, tn := range g.termNodes {
		if tn.parent != c1 || !slices.Contains(g.objs, fyne.CanvasObject(tn.w)) ||
			!slices.Contains(g.objs, fyne.CanvasObject(tn.line)) {
			t.Fatalf("dot %+v not drawn for c1", tn.t)
		}
	}
	if g.termAnim != nil {
		t.Fatal("the pulse should not run while the graph is stopped")
	}

	if s := g.termTaskText(g.termNodes[0].t); !strings.Contains(s, "fix the flux capacitor") || !strings.Contains(s, "#1") {
		t.Fatalf("task text = %q", s)
	}
	if s := g.termTaskText(g.termNodes[1].t); !strings.Contains(s, "no agent task") {
		t.Fatalf("a terminal with no task says %q", s)
	}

	u.refresh() // rebuilds the graph: new nodes, new dots
	if len(g.termNodes) != 2 || g.termNodes[0].parent != graphNode(t, g, "c:c1") {
		t.Fatal("dots should be rebuilt for the rebuilt component node")
	}

	g.termsBusy = true // keep Start from asking the real tmux
	g.Start()
	if g.termAnim == nil {
		t.Fatal("the pulse should run while the graph runs and has dots")
	}
	g.setTerms(map[string][]graphTerm{})
	if len(g.termNodes) != 0 || g.termAnim != nil {
		t.Fatal("no terminals: no dots and no pulse")
	}
	g.setTerms(map[string][]graphTerm{"c2": {{compID: "c2", session: "pb-c2", n: 1}}})
	if g.termAnim == nil {
		t.Fatal("dots again: the pulse should run again")
	}
	g.Stop()
	if g.termAnim != nil {
		t.Fatal("stopping the graph should stop the pulse")
	}
}

func TestTermTitleLabelOnHover(t *testing.T) {
	if got := termTitle(graphTerm{n: 2, title: "build"}); got != "build" {
		t.Fatalf("title = %q", got)
	}
	if got := termTitle(graphTerm{n: 2}); got != "Terminal #2" {
		t.Fatalf("fallback title = %q", got)
	}
	panes := []tmuxPane{{Session: "pb-c1_3", Command: "bash", Title: "build"}}
	got := graphTermsFrom(panes, []*Component{{ID: "c1"}}, nil)
	if got["c1"][0].title != "build" {
		t.Fatalf("title not carried from the pane: %+v", got["c1"])
	}

	g := &GraphView{}
	tn := &termNode{t: got["c1"][0]}
	tn.label = canvas.NewText(termTitle(tn.t), termGreen)
	tn.label.Hide()
	c := canvas.NewCircle(termGreen)
	tn.w = newTermNodeWidget(g, tn, c)
	tn.w.MouseIn(&desktop.MouseEvent{})
	if !tn.label.Visible() {
		t.Fatal("label should show while hovered")
	}
	tn.w.MouseOut()
	if tn.label.Visible() {
		t.Fatal("label should hide when the mouse leaves")
	}
}

func TestTermColor(t *testing.T) {
	cases := []struct {
		cmd, state string
		want       color.NRGBA
	}{
		{"bash", "", termWhite},
		{"bash", stateDone, termWhite}, // a stale state: the agent has gone
		{"vim", "", termGreen},
		{"claude", "", termGreen},
		{"claude", stateActive, termYellow},
		{"claude", stateDone, termBlue},
		{"claude", stateAttention, termPurple},
	}
	for _, c := range cases {
		if got := termColor(graphTerm{command: c.cmd, state: c.state}); got != c.want {
			t.Errorf("termColor(%q, %q) = %v, want %v", c.cmd, c.state, got, c.want)
		}
	}
	panes := []tmuxPane{{Session: "pb-c1", Command: "claude", State: stateDone}}
	got := graphTermsFrom(panes, []*Component{{ID: "c1"}}, nil)
	if got["c1"][0].state != stateDone {
		t.Errorf("state not carried from the pane: %+v", got["c1"])
	}
}
