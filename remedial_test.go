package main

import (
	"strings"
	"testing"
)

func TestRemedialPrompt(t *testing.T) {
	if got := remedialPrompt(remedialOpts{Fix: true, Commit: true}); got != "" {
		t.Errorf("nothing to review: got %q", got)
	}
	cases := []struct {
		name     string
		o        remedialOpts
		has, not []string
	}{
		{"report only", remedialOpts{Bugs: true, Commit: true},
			[]string{"for bugs.", "only report"}, []string{"Fix each", "Commit the changes", "security", "dead code"}},
		{"two", remedialOpts{Bugs: true, Security: true},
			[]string{"for bugs and security issues."}, nil},
		{"three fix", remedialOpts{Bugs: true, Security: true, DeadCode: true, Fix: true},
			[]string{"for bugs, security issues and dead code.", "Fix each"}, []string{"only report", "Commit the changes"}},
		{"fix commit", remedialOpts{DeadCode: true, Fix: true, Commit: true},
			[]string{"for dead code.", "Fix each", "Commit the changes"}, []string{"only report"}},
		{"context", remedialOpts{Bugs: true, Context: "  focus on pkg/x \n"},
			[]string{"Additional context:\nfocus on pkg/x"}, nil},
	}
	for _, c := range cases {
		got := remedialPrompt(c.o)
		for _, s := range c.has {
			if !strings.Contains(got, s) {
				t.Errorf("%s: %q lacks %q", c.name, got, s)
			}
		}
		for _, s := range c.not {
			if strings.Contains(got, s) {
				t.Errorf("%s: %q has %q", c.name, got, s)
			}
		}
	}
	if strings.Contains(remedialPrompt(remedialOpts{Bugs: true, Context: " \n"}), "Additional context") {
		t.Error("blank context should be omitted")
	}
}
