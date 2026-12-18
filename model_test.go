package main

import "testing"

func TestWithExtraContext(t *testing.T) {
	s := Settings{}
	if got := s.WithExtraContext("do it"); got != "do it" {
		t.Fatalf("got %q", got)
	}
	s.ExtraContext = " never install npm packages \n"
	if got, want := s.WithExtraContext("do it\n"), "do it\n\nExtra context:\nnever install npm packages"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got := s.WithExtraContext(" "); got != " " {
		t.Fatalf("blank prompt got %q", got)
	}
}
