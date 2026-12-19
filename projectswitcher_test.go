package main

import "testing"

func TestSwitcherWidth(t *testing.T) {
	if got := switcherWidth(false, 900, 1000); got != 900 {
		t.Errorf("hint-fit width = %v, want 900", got)
	}
	if got := switcherWidth(true, 900, 1600); got != 800 {
		t.Errorf("half width = %v, want 800", got)
	}
	if got := switcherWidth(true, 900, 600); got != 480 {
		t.Errorf("half width on a small window = %v, want 480", got)
	}
}
