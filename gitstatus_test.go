package main

import (
	"errors"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"
)

func TestGitStatusGroups(t *testing.T) {
	info := &gitInfo{Repo: true,
		Staged:     []gitFile{{Code: "M.", Path: "a"}, {Code: "R.", Path: "b", From: "old"}, {Code: "MM", Path: "c"}, {Code: "D.", Path: "gone"}},
		Unstaged:   []gitFile{{Code: ".D", Path: "d"}, {Code: "MM", Path: "c"}, {Code: ".M", Path: "e"}},
		Conflicted: []gitFile{{Code: "UU", Path: "f"}},
		Untracked:  []gitFile{{Code: "??", Path: "g"}},
	}
	want := map[string][]string{
		"conflicted": {"f"},
		"staged":     {"a", "c", "gone"},
		"renamed":    {"b"},
		"modified":   {"c", "e"},
		"deleted":    {"d"},
		"new":        {"g"},
	}
	order := []string{"conflicted", "staged", "renamed", "modified", "deleted", "new"}
	groups := gitStatusGroups(info)
	if len(groups) != len(order) {
		t.Fatalf("got %d groups, want %d", len(groups), len(order))
	}
	for i, g := range groups {
		if g.Label != order[i] {
			t.Fatalf("group %d is %q, want %q", i, g.Label, order[i])
		}
		var paths []string
		for _, f := range g.Files {
			paths = append(paths, f.Path)
		}
		if len(paths) != len(want[g.Label]) {
			t.Fatalf("%s: got %q, want %q", g.Label, paths, want[g.Label])
		}
		for j := range paths {
			if paths[j] != want[g.Label][j] {
				t.Fatalf("%s: got %q, want %q", g.Label, paths, want[g.Label])
			}
		}
	}

	// Empty groups are left out.
	only := gitStatusGroups(&gitInfo{Repo: true, Untracked: []gitFile{{Code: "??", Path: "x"}}})
	if len(only) != 1 || only[0].Label != "new" {
		t.Fatalf("untracked only: %+v", only)
	}
	if gitStatusGroups(nil) != nil {
		t.Fatal("nil info should give no groups")
	}
}

func TestGitStatusTitle(t *testing.T) {
	busy := &gitInfo{Repo: true,
		Staged:    []gitFile{{Code: "MM", Path: "c"}, {Code: "A.", Path: "n"}},
		Unstaged:  []gitFile{{Code: "MM", Path: "c"}},
		Untracked: []gitFile{{Code: "??", Path: "g"}, {Code: "??", Path: "h"}},
	}
	cases := []struct {
		info *gitInfo
		err  error
		want string
	}{
		{nil, nil, "Git status"},
		{&gitInfo{Repo: true}, errors.New("boom"), "Git status"},
		{&gitInfo{}, nil, "Git status · not a repo"},
		{&gitInfo{Repo: true, Branch: "main"}, nil, "Git status · clean"},
		{busy, nil, "Git status · 4 changed"}, // c counted once
	}
	for _, c := range cases {
		if got := gitStatusTitle(c.info, c.err); got != c.want {
			t.Errorf("gitStatusTitle(%+v, %v) = %q, want %q", c.info, c.err, got, c.want)
		}
	}
}

// TestGitStatusModuleRender draws the module for a busy repository, a
// clean one, a plain folder and an error, and copies a file's path.
func TestGitStatusModuleRender(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	u := &ui{app: a}
	m := newGitStatusModule(u).(*gitStatusModule)
	if m.ID() != "git-status" || m.Title() != "Git status" {
		t.Fatalf("new module: %q %q", m.ID(), m.Title())
	}

	busy := &gitInfo{Repo: true, Root: "/src/repo",
		Staged:     []gitFile{{Code: "R.", Path: "b", From: "a"}, {Code: "M.", Path: "s"}},
		Unstaged:   []gitFile{{Code: ".M", Path: "c"}, {Code: ".D", Path: "d"}},
		Conflicted: []gitFile{{Code: "UU", Path: "e"}}}
	for i := 0; i < 12; i++ {
		busy.Untracked = append(busy.Untracked, gitFile{Code: "??", Path: "new"})
	}
	m.info = busy
	m.render()
	// Summary row, then 6 headings, 5 single files and 8 new files plus "… more".
	if got := len(m.obj.Objects); got != 1+6+5+gitMaxFiles+1 {
		t.Fatalf("busy repo drew %d rows", got)
	}
	m.copyPath(gitFile{Path: "dir/x.go"})
	if got, want := a.Clipboard().Content(), filepath.Join("/src/repo", "dir", "x.go"); got != want {
		t.Fatalf("clipboard %q, want %q", got, want)
	}

	for _, s := range []struct {
		info *gitInfo
		err  error
	}{{&gitInfo{Repo: true}, nil}, {&gitInfo{}, nil}, {nil, errors.New("boom")}} {
		m.info, m.err = s.info, s.err
		m.render()
		if len(m.obj.Objects) != 1 {
			t.Fatalf("%+v %v drew %d rows", s.info, s.err, len(m.obj.Objects))
		}
	}
}

// TestGitStatusModuleLoad loads a plain folder and hears about it.
func TestGitStatusModuleLoad(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	m := newGitStatusModule(&ui{app: a})
	done := make(chan struct{}, 1)
	m.SetOnChanged(func() { done <- struct{}{} })
	m.Load(&Component{Path: t.TempDir()}, false)
	<-done
	if m.Title() != "Git status · not a repo" && m.Title() != "Git status" {
		t.Fatalf("title %q", m.Title())
	}
}
