package main

import (
	"reflect"
	"testing"
)

func TestLinkedCluster(t *testing.T) {
	links := []Coupling{{"a", "b"}, {"c", "b"}, {"x", "y"}}
	if got := linkedCluster(links, "a"); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("got %v", got)
	}
	if got := linkedCluster(links, "z"); !reflect.DeepEqual(got, []string{"z"}) {
		t.Fatalf("got %v", got)
	}
	cyc := []Coupling{{"a", "b"}, {"b", "a"}, {"b", "c"}, {"c", "a"}}
	if got := linkedCluster(cyc, "c"); len(got) != 3 {
		t.Fatalf("cycle: %v", got)
	}
}

func mk(id string, x, y float32) *cnode {
	return &cnode{id: "k:" + id, comp: &Component{ID: id}, x: x, y: y}
}

func TestCnodesInRectAndMove(t *testing.T) {
	ns := []*cnode{mk("a", 0, 0), mk("b", 50, 50), mk("c", 200, 0)}
	got := cnodesInRect(ns, 60, 60, -80, -80) // dragged up and left
	if len(got) != 2 || got[0] != ns[0] || got[1] != ns[1] {
		t.Fatalf("got %v", got)
	}
	if len(cnodesInRect(ns, 300, 300, 10, 10)) != 0 {
		t.Fatal("expected none")
	}
	moveCnodes(got, 20, -10, 2)
	if ns[0].x != 10 || ns[0].y != -5 || ns[1].x != 60 || ns[2].x != 200 {
		t.Fatalf("bad move %v %v %v", ns[0], ns[1], ns[2])
	}
	if by := cnodesByID(ns, []string{"c", "a"}); len(by) != 2 || !hasCnode(by, ns[2]) || hasCnode(by, ns[1]) {
		t.Fatalf("byID %v", by)
	}
}
