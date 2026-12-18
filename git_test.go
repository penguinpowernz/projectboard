package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"
)

func TestParseGitStatus(t *testing.T) {
	out := "# branch.oid 1234567890abcdef\x00" +
		"# branch.head main\x00" +
		"# branch.upstream origin/main\x00" +
		"# branch.ab +2 -3\x00" +
		"1 M. N... 100644 100644 100644 aaa bbb staged.go\x00" +
		"1 .M N... 100644 100644 100644 aaa bbb dir/with space.go\x00" +
		"1 MM N... 100644 100644 100644 aaa bbb both.go\x00" +
		"2 R. N... 100644 100644 100644 aaa bbb R100 new.go\x00old.go\x00" +
		"u UU N... 100644 100644 100644 100644 aaa bbb ccc conflict.go\x00" +
		"? fresh.txt\x00"
	g := &gitInfo{}
	parseGitStatus(g, []byte(out))

	if g.Branch != "main" || g.Upstream != "origin/main" || g.Ahead != 2 || g.Behind != 3 || g.OID != "1234567890abcdef" {
		t.Fatalf("branch header: %+v", g)
	}
	paths := func(fs []gitFile) []string {
		var p []string
		for _, f := range fs {
			p = append(p, f.Path)
		}
		return p
	}
	eq := func(name string, got, want []string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: got %q, want %q", name, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s: got %q, want %q", name, got, want)
			}
		}
	}
	eq("staged", paths(g.Staged), []string{"staged.go", "both.go", "new.go"})
	eq("unstaged", paths(g.Unstaged), []string{"dir/with space.go", "both.go"})
	eq("untracked", paths(g.Untracked), []string{"fresh.txt"})
	eq("conflicted", paths(g.Conflicted), []string{"conflict.go"})
	if g.Staged[2].From != "old.go" {
		t.Fatalf("rename from: %q", g.Staged[2].From)
	}
	if g.Clean() {
		t.Fatal("should not be clean")
	}
}

func TestParseGitStatusDetachedInitial(t *testing.T) {
	g := &gitInfo{}
	parseGitStatus(g, []byte("# branch.oid (initial)\x00# branch.head (detached)\x00"))
	if g.Branch != "" || g.OID != "" || !g.Clean() {
		t.Fatalf("got %+v", g)
	}
}

func TestParseGitRemotes(t *testing.T) {
	out := "origin\tgit@example.com:a/b.git (fetch)\norigin\tgit@example.com:a/b.git (push)\n" +
		"up\thttps://example.com/c.git (fetch)\nup\thttps://example.com/d.git (push)\n"
	rs := parseGitRemotes(out)
	if len(rs) != 2 || rs[0] != (gitRemote{"origin", "git@example.com:a/b.git"}) || rs[1] != (gitRemote{"up", "https://example.com/c.git"}) {
		t.Fatalf("got %+v", rs)
	}
}

func TestReadGitInfo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Not a repository yet.
	g, err := readGitInfo(dir)
	if err != nil || g.Repo {
		t.Fatalf("plain folder: %+v, %v", g, err)
	}

	git("init", "-q", "-b", "trunk")
	write("a.txt", "a")
	git("add", "a.txt")
	git("commit", "-q", "-m", "first commit")
	git("remote", "add", "origin", "https://example.com/repo.git")
	write("a.txt", "changed")
	write("b.txt", "new")

	g, err = readGitInfo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !g.Repo || g.Branch != "trunk" || g.Subject != "first commit" || g.Hash == "" {
		t.Fatalf("repo: %+v", g)
	}
	if len(g.Unstaged) != 1 || g.Unstaged[0].Path != "a.txt" || len(g.Untracked) != 1 || g.Untracked[0].Path != "b.txt" {
		t.Fatalf("changes: %+v", g)
	}
	if len(g.Remotes) != 1 || g.Remotes[0].URL != "https://example.com/repo.git" {
		t.Fatalf("remotes: %+v", g.Remotes)
	}
	if got := gitTitle(g); got != "Git · trunk · 2 changed" {
		t.Fatalf("title: %q", got)
	}
}

// TestGitViewRender draws the section for a busy repository, a clean one
// and a plain folder without panicking.
func TestGitViewRender(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	g := newGitView()
	g.dir = "/src/repo/sub"
	busy := &gitInfo{Repo: true, Root: "/src/repo", Branch: "feature/x", OID: "abc1234567", Upstream: "origin/feature/x",
		Ahead: 1, Behind: 2, Hash: "abc1234", Subject: "a subject", Author: "T", When: "2 hours ago",
		Staged: []gitFile{{Code: "R.", Path: "b", From: "a"}}, Unstaged: []gitFile{{Code: ".M", Path: "c"}},
		Conflicted: []gitFile{{Code: "UU", Path: "d"}}, Stashes: 2,
		Remotes: []gitRemote{{"origin", "https://example.com/r.git"}}}
	for i := 0; i < 12; i++ {
		busy.Untracked = append(busy.Untracked, gitFile{Code: "??", Path: "new"})
	}
	g.render(busy, nil)
	if len(g.obj.Objects) < 10 {
		t.Fatalf("busy repo drew only %d rows", len(g.obj.Objects))
	}
	g.render(&gitInfo{Repo: true, Branch: "main"}, nil)
	g.render(&gitInfo{}, nil)
	if len(g.obj.Objects) != 1 {
		t.Fatalf("plain folder drew %d rows", len(g.obj.Objects))
	}
}

// TestDrawerGitSection checks the drawer shows the git section first for a
// component and drops it for a project.
func TestDrawerGitSection(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Projects:   []*Project{{ID: "p1", Name: "proj", Color: "#336699"}},
		Components: []*Component{{ID: "c1", Name: "thing", Path: t.TempDir(), ProjectID: "p1"}},
	}
	u := newUI(a, b)
	u.showContext("c:c1", true)
	if ids := u.ctx.list.shownIDs(); len(ids) == 0 || ids[0] != "git" {
		t.Fatalf("git section isn't first for a component: %v", ids)
	}
	u.showContext("p:p1", true)
	for _, id := range u.ctx.list.shownIDs() {
		if id == "git" {
			t.Fatal("git section shown for a project")
		}
	}
	u.showContext("c:c1", true)
	n := 0
	for _, id := range u.ctx.list.shownIDs() {
		if id == "git" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("git section in the drawer %d times", n)
	}
}
