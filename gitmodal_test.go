package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestSummarizeGit(t *testing.T) {
	out := "# branch.oid abc1234567\x00# branch.head main\x00" +
		"1 .M N... 100644 100644 100644 h h a.go\x00" +
		"1 D. N... 100644 000000 000000 h h gone.go\x00" +
		"1 .D N... 100644 100644 000000 h h gone2.go\x00" +
		"1 A. N... 000000 100644 100644 h h added.go\x00" +
		"1 MM N... 100644 100644 100644 h h a.go\x00" +
		"2 R. N... 100644 100644 100644 h h R100 new.go\x00old.go\x00" +
		"? u1.txt\x00? dir/u2.txt\x00"
	g := &gitInfo{}
	parseGitStatus(g, []byte(out))
	s := summarizeGit(g)
	if s.Branch != "main" {
		t.Errorf("branch %q", s.Branch)
	}
	if want := []string{"gone.go", "gone2.go"}; !reflect.DeepEqual(s.Deleted, want) {
		t.Errorf("deleted %v", s.Deleted)
	}
	if want := []string{"u1.txt", "dir/u2.txt", "added.go"}; !reflect.DeepEqual(s.Created, want) {
		t.Errorf("created %v", s.Created)
	}
	if want := []string{"a.go", "new.go"}; !reflect.DeepEqual(s.Changed, want) {
		t.Errorf("changed %v", s.Changed)
	}
	s.Tag = ""
	txt := gitSummaryText(s)
	for _, w := range []string{"Tag:     none", "Changed: 2", "New:     3", "Deleted: 2"} {
		if !strings.Contains(txt, w) {
			t.Errorf("missing %q in %q", w, txt)
		}
	}
}

func TestSummarizeGitDetached(t *testing.T) {
	if s := summarizeGit(&gitInfo{OID: "abcdef1234567"}); !strings.HasPrefix(s.Branch, "(detached at ") {
		t.Errorf("branch %q", s.Branch)
	}
}
