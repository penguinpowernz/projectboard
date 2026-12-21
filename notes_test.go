package main

import (
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
)

func TestNotesNewestFirst(t *testing.T) {
	a := &ContextItem{ID: "a", Created: 10}
	b := &ContextItem{ID: "b", Created: 30}
	c := &ContextItem{ID: "c"}
	d := &ContextItem{ID: "d", Created: 20}
	e := &ContextItem{ID: "e"}
	in := []*ContextItem{a, c, b, e, d}
	got := notesNewestFirst(in)
	want := []*ContextItem{b, d, a, c, e}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("pos %d is %s, want %s", i, got[i].ID, want[i].ID)
		}
	}
	orig := []*ContextItem{a, c, b, e, d}
	for i := range orig {
		if in[i] != orig[i] {
			t.Fatal("input was reordered")
		}
	}
}

func TestNoteDate(t *testing.T) {
	it := &ContextItem{Created: time.Date(2026, 3, 5, 9, 7, 0, 0, time.Local).Unix()}
	if got := noteDate(it); got != "05/03" {
		t.Fatalf("noteDate %q, want 05/03", got)
	}
	if noteDate(&ContextItem{}) != "" || noteFullDate(&ContextItem{}) != "" {
		t.Fatal("untimestamped note should have no date")
	}
}

func TestAddItemStampsCreated(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "thing", Path: "/tmp/x"}},
	}
	u := newUI(a, b)
	u.showInfoPage(b.Components[0])
	var notes *ctxSection
	for _, s := range u.info.sections {
		if s.id == "notes" {
			notes = s
		}
	}
	before := time.Now().Unix()
	if !u.info.addItem(notes, "hello") {
		t.Fatal("addItem failed")
	}
	items := b.ContextFor("c:c1").Notes
	if len(items) != 1 || items[0].Created < before {
		t.Fatalf("note not stamped: %+v", items)
	}
}
