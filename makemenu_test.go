package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMakeTargetsAndMenu(t *testing.T) {
	dir := t.TempDir()
	mf := "COMMIT := $(shell x)\n.PHONY: build\n\nfoo: bar\n\techo hi\nbuild:\n\tgo build\npush:\nclean:\n%.o: %.c\nall: build\ndeb: build\nzed:\n"
	os.WriteFile(filepath.Join(dir, "Makefile"), []byte(mf), 0o644)
	got := makeTargets(dir)
	want := []string{"foo", "build", "push", "clean", "all", "deb", "zed"}
	if len(got) != len(want) {
		t.Fatalf("targets %v, want %v", got, want)
	}
	names, keys := makeMenuTargets(got, 12)
	if names[0] != "all" || keys[0] != 'a' || names[1] != "build" || keys[1] != 'b' ||
		names[2] != "clean" || names[3] != "deb" || names[4] != "push" {
		t.Errorf("order %v keys %q", names, string(keys))
	}
	if len(names) != 7 {
		t.Errorf("names %v", names)
	}
	n, _ := makeMenuTargets(got, 3)
	if len(n) != 3 {
		t.Errorf("limit: %v", n)
	}
}
