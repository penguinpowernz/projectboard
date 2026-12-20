package main

import "testing"

func TestToggleCoupling(t *testing.T) {
	b := &Board{Components: []*Component{{ID: "a"}, {ID: "b"}, {ID: "c"}}}
	if b.ToggleCoupling("a", "a") {
		t.Fatal("self link made")
	}
	if !b.ToggleCoupling("a", "b") || !b.Coupled("b", "a") {
		t.Fatal("link not made")
	}
	b.ToggleCoupling("b", "c")
	if b.ToggleCoupling("b", "a") || b.Coupled("a", "b") {
		t.Fatal("link not removed")
	}
	b.RemoveComponent("c")
	if len(b.Couplings) != 0 {
		t.Fatalf("links to removed component kept: %v", b.Couplings)
	}
}
