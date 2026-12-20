package main

import (
	"reflect"
	"testing"
)

func TestTouchMRU(t *testing.T) {
	var mru []string
	mru = touchMRU(mru, "a")
	mru = touchMRU(mru, "b")
	mru = touchMRU(mru, "a")
	if want := []string{"a", "b"}; !reflect.DeepEqual(mru, want) {
		t.Fatalf("got %v want %v", mru, want)
	}
}

func TestOrderByMRU(t *testing.T) {
	ids := []string{"a", "b", "c", "d"}
	// A opened, then B: A first, B (current) omitted, unused in board order.
	got := orderByMRU(ids, []string{"b", "a"}, "b")
	if want := []int{0, 2, 3}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	// Stale MRU ids are ignored; no MRU keeps board order.
	got = orderByMRU(ids, []string{"zz", "d"}, "")
	if want := []int{3, 0, 1, 2}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if got = orderByMRU([]string{"a"}, []string{"a"}, "a"); len(got) != 0 {
		t.Fatalf("got %v want empty", got)
	}
}
