package main

import (
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func TestItemPages(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:     filepath.Join(t.TempDir(), "board.json"),
		Projects: []*Project{{ID: "p1", Name: "Alpha", Color: "#ff0000"}},
		Components: []*Component{
			{ID: "c1", Name: "zeta", Path: "/tmp/z", ProjectID: "p1"},
			{ID: "c2", Name: "beta", Path: "/tmp/b"},
		},
		Contexts: map[string]*Context{
			"c:c1": {Tasks: []*ContextItem{{ID: "1", Text: "fix the build"}, {ID: "2", Text: "ship", Done: true}}},
			"c:c2": {Tasks: []*ContextItem{{ID: "3", Text: "write docs"}}, Reminders: []*ContextItem{{ID: "4", Text: "call"}}},
			"p:p1": {Tasks: []*ContextItem{{ID: "5", Text: "plan"}}},
		},
	}
	u := newUI(a, b)
	u.setView(viewTasks)
	p := u.itemPages[viewTasks]
	if !p.pane.Visible() || u.cardsPane.Visible() {
		t.Fatal("tasks page not shown")
	}
	if n := len(p.rows.Objects); n != 4 {
		t.Fatalf("%d task rows, want 4", n)
	}
	// Project Alpha's own task first, then its component, unassigned last.
	rows := u.itemRows(p.section)
	got := []string{}
	for _, r := range rows {
		got = append(got, r.item.Text)
	}
	want := []string{"plan", "fix the build", "ship", "write docs"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order %v, want %v", got, want)
		}
	}

	p.hide.SetChecked(true)
	if n := len(p.rows.Objects); n != 3 {
		t.Fatalf("%d rows hiding done, want 3", n)
	}
	p.hide.SetChecked(false)

	p.filter.SetText("alpha")
	if n := len(p.rows.Objects); n != 3 {
		t.Fatalf("%d rows filtered by project, want 3", n)
	}
	p.filter.SetText("docs beta")
	if n := len(p.rows.Objects); n != 1 {
		t.Fatalf("%d rows filtered by text and component, want 1", n)
	}

	u.setView(viewReminders)
	if n := len(u.itemPages[viewReminders].rows.Objects); n != 1 {
		t.Fatalf("%d reminder rows, want 1", n)
	}

	// Leaving a view for the terminals page and back starts and stops
	// its polling.
	u.setView(viewTerminals)
	if u.terms.stop == nil || !u.terms.pane.Visible() {
		t.Fatal("terminals page not shown or not polling")
	}
	u.setView(viewCards)
	if u.terms.stop != nil {
		t.Fatal("terminals page still polling")
	}
}

func TestTerminalsByActivity(t *testing.T) {
	now := time.Unix(1700000000, 0)
	terms := []runningTerminal{
		{Session: "old", Active: now.Add(-time.Hour)},
		{Session: "unknown"},
		{Session: "new", Active: now.Add(-time.Second)},
	}
	sortTerminalsByActivity(terms)
	if terms[0].Session != "new" || terms[1].Session != "old" || terms[2].Session != "unknown" {
		t.Fatalf("order %v", terms)
	}
	for d, want := range map[time.Duration]string{time.Second: "now", 42 * time.Second: "42s ago",
		5 * time.Minute: "5m ago", 3 * time.Hour: "3h ago", 50 * time.Hour: "2d ago"} {
		if got := agoText(now, now.Add(-d)); got != want {
			t.Errorf("agoText(%v) = %q, want %q", d, got, want)
		}
	}
	if agoText(now, time.Time{}) != "?" {
		t.Error("zero time should be ?")
	}
}

func TestAgentTasksPage(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path: filepath.Join(t.TempDir(), "board.json"),
		Projects: []*Project{
			{ID: "p0", Name: "Outer", Color: "#00ff00"},
			{ID: "p1", Name: "Inner", Color: "#ff0000", ParentID: "p0"},
		},
		Components: []*Component{{ID: "c1", Name: "zeta", Path: "/tmp/z", ProjectID: "p1"}},
		Contexts: map[string]*Context{
			"c:c1": {AgentTasks: []*ContextItem{{ID: "1", Text: "refactor"}}},
			"p:p1": {AgentTasks: []*ContextItem{{ID: "2", Text: "plan"}}},
		},
	}
	u := newUI(a, b)
	u.setView(viewAgentTasks)
	p := u.itemPages[viewAgentTasks]
	if n := len(p.rows.Objects); n != 2 {
		t.Fatalf("%d agent task rows, want 2", n)
	}
	plays := func(o fyne.CanvasObject) int {
		n := 0
		walkObjects(t, o, func(o fyne.CanvasObject) {
			if b, ok := o.(*kbButton); ok && b.Icon == theme.MediaPlayIcon() {
				n++
			}
		})
		return n
	}
	// The project's own task has no folder to run in; the component's does.
	if n := plays(p.rows.Objects[0]); n != 0 {
		t.Fatalf("project's agent task has %d play buttons, want 0", n)
	}
	if n := plays(p.rows.Objects[1]); n != 1 {
		t.Fatalf("component's agent task has %d play buttons, want 1", n)
	}
	labels := map[string]bool{}
	walkObjects(t, p.rows.Objects[1], func(o fyne.CanvasObject) {
		if l, ok := o.(*widget.Label); ok {
			labels[l.Text] = true
		}
	})
	if !labels["Inner"] || labels["Outer › Inner"] {
		t.Fatalf("project column %v, want only the direct parent", labels)
	}
}

func TestAgentTasksPageDoneHasNoPlay(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Projects:   []*Project{{ID: "p1", Name: "Inner", Color: "#ff0000"}},
		Components: []*Component{{ID: "c1", Name: "zeta", Path: "/tmp/z", ProjectID: "p1"}},
		Contexts: map[string]*Context{
			"c:c1": {AgentTasks: []*ContextItem{{ID: "1", Text: "open"}, {ID: "2", Text: "closed", Done: true, ClosedAt: 1}}},
		},
	}
	u := newUI(a, b)
	u.setView(viewAgentTasks)
	p := u.itemPages[viewAgentTasks]
	p.hide.SetChecked(false)
	if n := len(p.rows.Objects); n != 2 {
		t.Fatalf("%d agent task rows, want 2", n)
	}
	for i, want := range []int{1, 0} { // open first, done last
		n := 0
		walkObjects(t, p.rows.Objects[i], func(o fyne.CanvasObject) {
			if b, ok := o.(*kbButton); ok && b.Icon == theme.MediaPlayIcon() {
				n++
			}
		})
		if n != want {
			t.Fatalf("row %d has %d play buttons, want %d", i, n, want)
		}
	}
}

// walkObjects calls f on o and everything inside it, widgets' parts too.
func walkObjects(t *testing.T, o fyne.CanvasObject, f func(fyne.CanvasObject)) {
	f(o)
	switch v := o.(type) {
	case *fyne.Container:
		for _, c := range v.Objects {
			walkObjects(t, c, f)
		}
	case fyne.Widget:
		r := test.TempWidgetRenderer(t, v)
		for _, c := range r.Objects() {
			walkObjects(t, c, f)
		}
	}
}
