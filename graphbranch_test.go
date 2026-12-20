package main

import (
	"os/exec"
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
