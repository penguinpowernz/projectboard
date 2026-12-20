package main

import (
	"testing"

	"fyne.io/fyne/v2"
)

func TestVisibleWorldAndClamp(t *testing.T) {
	g := &GraphView{scale: 2, offset: fyne.NewPos(100, 0)}
	g.size = fyne.NewSize(400, 200)
	// centre screen = (300,100); world x range = (0-300)/2..(400-300)/2
	r, ok := g.visibleWorld(10)
	if !ok || r.minX != -140 || r.maxX != 40 || r.minY != -40 || r.maxY != 40 {
		t.Fatalf("rect %+v ok=%v", r, ok)
	}
	if x, y := clampToRect(r, 500, -500); x != 40 || y != -40 {
		t.Fatalf("clamp %v %v", x, y)
	}
	if x, y := nearInView(r, 0, 0); x != 0 || y != 0 {
		t.Fatalf("inside moved %v %v", x, y)
	}
	if x, y := nearInView(r, 999, 0); x != -50 || y != 0 {
		t.Fatalf("outside should centre, got %v %v", x, y)
	}
	if _, ok := (&GraphView{scale: 1}).visibleWorld(0); ok {
		t.Fatal("zero size should report false")
	}
}
