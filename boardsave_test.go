package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveNewBoardIsPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sub")
	b := &Board{path: filepath.Join(dir, "board.json")}
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(b.path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %v, want 0600", fi.Mode().Perm())
	}
	di, _ := os.Stat(dir)
	if di.Mode().Perm() != 0o700 {
		t.Errorf("dir mode = %v, want 0700", di.Mode().Perm())
	}
}

func TestSaveKeepsExistingMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "board.json")
	if err := os.WriteFile(p, []byte("{}"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o640); err != nil {
		t.Fatal(err)
	}
	b := &Board{path: p}
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v, want 0640", fi.Mode().Perm())
	}
}

func TestSaveFollowsSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.json")
	link := filepath.Join(dir, "board.json")
	if err := os.WriteFile(real, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	b := &Board{path: link, Settings: defaultSettings()}
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link was replaced: %v %v", fi, err)
	}
	got, _ := os.ReadFile(real)
	if string(got) == "{}" || !strings.Contains(string(got), "Projects") && !strings.Contains(string(got), "projects") {
		t.Errorf("real.json not updated: %q", got)
	}
}

func TestSaveLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	b := &Board{path: filepath.Join(dir, "board.json")}
	for i := 0; i < 2; i++ {
		if err := b.Save(); err != nil {
			t.Fatal(err)
		}
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 || ents[0].Name() != "board.json" {
		var n []string
		for _, e := range ents {
			n = append(n, e.Name())
		}
		t.Errorf("unexpected files: %v", n)
	}
}
