package main

import (
	"testing"
	"time"
)

func TestBandOf(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		age  time.Duration
		want string
	}{
		{0, "Today"},
		{-time.Hour, "Today"}, // modified in the future
		{23 * time.Hour, "Today"},
		{3 * ageDay, "Past week"},
		{20 * ageDay, "Past month"},
		{200 * ageDay, "Past year"},
		{ageYear - time.Second, "Past year"},
		{ageYear, "1–1½ years ago"},
		{15 * 30 * ageDay, "1–1½ years ago"},
		{ageYear + ageHalfYear, "1½–2 years ago"},
		{2*ageYear - time.Second, "1½–2 years ago"},
		{2 * ageYear, "2–2½ years ago"},
		{2*ageYear + ageHalfYear, "2½–3 years ago"},
		{3*ageYear - time.Second, "2½–3 years ago"},
		{3 * ageYear, "Over 3 years ago"},
		{20 * ageYear, "Over 3 years ago"},
	}
	for _, c := range cases {
		got := ageBands[bandOf(now, now.Add(-c.age))].name
		if got != c.want {
			t.Errorf("age %v: band %q, want %q", c.age, got, c.want)
		}
	}
}

func TestAgeBandsOrdered(t *testing.T) {
	last := ageBands[len(ageBands)-1]
	if last.maxAge != 0 {
		t.Fatalf("last band %q must be unbounded", last.name)
	}
	if prev := ageBands[len(ageBands)-2].maxAge; prev != 3*ageYear {
		t.Fatalf("bounded bands should end at 3 years, got %v", prev)
	}
	for i := 1; i < len(ageBands)-1; i++ {
		if ageBands[i].maxAge <= ageBands[i-1].maxAge {
			t.Errorf("band %q not after %q", ageBands[i].name, ageBands[i-1].name)
		}
	}
}
