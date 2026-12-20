package main

import (
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"
)

func TestSoWStatus(t *testing.T) {
	task := func(done, ign bool) *SoWTask { return &SoWTask{Text: "x", Done: done, Ignored: ign} }
	for _, tc := range []struct {
		name  string
		tasks []*SoWTask
		want  string
		prog  string
	}{
		{"none", nil, sowStatusEmpty, "0 / 0 tasks"},
		{"only ignored", []*SoWTask{task(false, true)}, sowStatusEmpty, "0 / 0 tasks"},
		{"fresh", []*SoWTask{task(false, false), task(false, false)}, sowStatusNotStarted, "0 / 2 tasks"},
		{"part", []*SoWTask{task(true, false), task(false, false)}, sowStatusInProgress, "1 / 2 tasks"},
		{"all", []*SoWTask{task(true, false), task(false, true)}, sowStatusDone, "1 / 1 tasks"},
	} {
		s := &SoW{Phases: []*SoWPhase{{Tasks: tc.tasks}}}
		if got := s.status(); got != tc.want {
			t.Errorf("%s: status %q, want %q", tc.name, got, tc.want)
		}
		if got := s.progress(); got != tc.prog {
			t.Errorf("%s: progress %q, want %q", tc.name, got, tc.prog)
		}
	}
}

func TestSoWsPage(t *testing.T) {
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
			"c:c1": {SoWs: []*SoW{{ID: "s1", Name: "Release", Used: 1,
				Phases: []*SoWPhase{{ID: "ph", Tasks: []*SoWTask{{ID: "t1", Text: "a", Done: true}, {ID: "t2", Text: "b"}}}}}}},
			"c:c2": {SoWs: []*SoW{{ID: "s2", Name: "Docs", Used: 2}}},
		},
	}
	u := newUI(a, b)
	u.setView(viewSoWs)
	p := u.sowsPage
	if !p.pane.Visible() || u.cardsPane.Visible() {
		t.Fatal("statements of work page not shown")
	}
	if n := len(p.rows.Objects); n != 2 {
		t.Fatalf("%d rows, want 2", n)
	}
	rows := u.sowsRows()
	if rows[0].sow.ID != "s2" || rows[1].sow.ID != "s1" {
		t.Fatalf("not most recently used first: %s, %s", rows[0].sow.ID, rows[1].sow.ID)
	}
	if got := u.sowStatusOf(rows[1].sow); got != sowStatusInProgress {
		t.Fatalf("status %q", got)
	}
	p.filter.SetText("progress")
	if n := len(p.rows.Objects); n != 1 {
		t.Fatalf("%d rows filtered by status, want 1", n)
	}
	p.filter.SetText("alpha")
	if n := len(p.rows.Objects); n != 1 {
		t.Fatalf("%d rows filtered by project, want 1", n)
	}
	u.setView(viewCards)
	if p.pane.Visible() {
		t.Fatal("page still shown")
	}
}
