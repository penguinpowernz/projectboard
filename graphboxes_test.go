package main

import "testing"

func TestNormRect(t *testing.T) {
	x, y, w, h := normRect(10, 20, -30, -5)
	if x != -20 || y != 15 || w != 30 || h != 5 {
		t.Fatalf("got %v %v %v %v", x, y, w, h)
	}
	x, y, w, h = normRect(1, 2, 3, 4)
	if x != 1 || y != 2 || w != 3 || h != 4 {
		t.Fatalf("got %v %v %v %v", x, y, w, h)
	}
}

func TestRemoveGraphBox(t *testing.T) {
	b := &Board{GraphBoxes: []*GraphBox{{ID: "a"}, {ID: "b"}, {ID: "c"}}}
	b.RemoveGraphBox("b")
	if len(b.GraphBoxes) != 2 || b.GraphBoxes[0].ID != "a" || b.GraphBoxes[1].ID != "c" {
		t.Fatalf("got %+v", b.GraphBoxes)
	}
	b.RemoveGraphBox("missing")
	if len(b.GraphBoxes) != 2 {
		t.Fatal("removed a box that wasn't asked for")
	}
}
