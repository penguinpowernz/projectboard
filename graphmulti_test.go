package main

import "testing"

func TestNodesInRect(t *testing.T) {
	ns := []*gnode{{id: "a", x: 0, y: 0}, {id: "b", x: 50, y: 50}, {id: "c", x: -10, y: 5}}
	got := nodesInRect(ns, 20, 20, -40, -40) // dragged up and left
	if len(got) != 2 || got[0].id != "a" || got[1].id != "c" {
		t.Fatalf("got %+v", got)
	}
	if got := nodesInRect(ns, 100, 100, 5, 5); len(got) != 0 {
		t.Fatalf("expected none, got %d", len(got))
	}
}

func TestSetMultiAndIsMulti(t *testing.T) {
	g := &GraphView{}
	a, b := &gnode{id: "a"}, &gnode{id: "b"}
	g.setMulti([]*gnode{a})
	if !g.isMulti(a) || g.isMulti(b) || len(g.multiRing) != 1 {
		t.Fatal("selection not recorded")
	}
	g.setMulti(nil)
	if g.isMulti(a) || len(g.multiRing) != 0 {
		t.Fatal("selection not cleared")
	}
}
