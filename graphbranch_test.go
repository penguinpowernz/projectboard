package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCurrentBranch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	if b := currentBranch(dir); b != "" {
		t.Fatalf("non-repo: got %q", b)
	}
	if out, err := exec.Command("git", "-C", dir, "init", "-q", "-b", "feat").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if b := currentBranch(dir); b != "feat" {
		t.Fatalf("got %q, want feat", b)
	}
}

func TestBranchLabelDirtyAsterisk(t *testing.T) {
	dir := t.TempDir()
	for _, a := range [][]string{{"init", "-q", "-b", "feat"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "x"}} {
		if _, err := runGit(dir, a...); err != nil {
			t.Fatal(err)
		}
	}
	if b := branchLabel(dir); b != "feat" {
		t.Fatalf("clean: got %q", b)
	}
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b := branchLabel(dir); b != "feat*" {
		t.Fatalf("dirty: got %q", b)
	}
}
