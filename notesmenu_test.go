package main

import (
	"strings"
	"testing"
	"time"
)

func TestNotesActionInComponentActions(t *testing.T) {
	u, _ := armTestUI(t)
	c := u.componentByID("c1")
	seen := map[rune]bool{}
	var notes *keyAction
	acts := u.componentKeyActions(c)
	for i, a := range acts {
		if seen[a.key] {
			t.Errorf("duplicate action key %q", a.key)
		}
		seen[a.key] = true
		if a.key == 'n' {
			notes = &acts[i]
		}
	}
	if notes == nil {
		t.Fatal("no n action")
	}
	if notes.short != "Notes…" || len(notes.sub) == 0 {
		t.Fatalf("n = %q with %d sub actions", notes.short, len(notes.sub))
	}
	subKeys := map[rune]bool{}
	for _, a := range notes.sub {
		subKeys[a.key] = true
	}
	if !subKeys['n'] || !subKeys['l'] {
		t.Errorf("sub-menu keys %v, want n and l", subKeys)
	}
}

func TestNotesItemsNewestFirst(t *testing.T) {
	old := time.Date(2024, 3, 5, 12, 0, 0, 0, time.Local)
	recent := time.Date(2024, 11, 20, 9, 30, 0, 0, time.Local)
	items := notesItems([]*ContextItem{
		{ID: "a", Text: "undated"},
		{ID: "b", Text: "old note", Created: old.Unix()},
		{ID: "c", Text: "recent\nnote", Created: recent.Unix()},
	})
	if len(items) != 3 {
		t.Fatalf("got %d items", len(items))
	}
	if items[0].label != "20/11  recent note" || items[1].label != "05/03  old note" || items[2].label != "undated" {
		t.Errorf("labels %q, %q, %q", items[0].label, items[1].label, items[2].label)
	}
	if !strings.Contains(items[0].match, "November 2024") || !strings.Contains(items[0].full, "recent\nnote") {
		t.Errorf("match %q, full %q", items[0].match, items[0].full)
	}
}

func TestNotesNewShowsAddBox(t *testing.T) {
	u, _ := armTestUI(t)
	c := u.componentByID("c1")
	u.newNote(c) // must not panic with no real drawer focus
	if got := len(notesItems(nil)); got != 0 {
		t.Errorf("no notes gave %d items", got)
	}
}
