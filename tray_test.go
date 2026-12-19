package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSocketPathFallbackIsPrivate(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("TMPDIR", tmp)
	p := socketPath()
	if p == "" || filepath.Dir(p) == tmp {
		t.Fatalf("socket %q should be in a private subdirectory of %s", p, tmp)
	}
	fi, err := os.Stat(filepath.Dir(p))
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("dir = %v, %v; want mode 0700", fi, err)
	}
	if socketPath() != p {
		t.Error("path not stable across calls")
	}
}

func TestPrivateDirRefusesUnsafe(t *testing.T) {
	tmp := t.TempDir()

	open := filepath.Join(tmp, "open")
	if err := os.Mkdir(open, 0o755); err != nil {
		t.Fatal(err)
	}
	os.Chmod(open, 0o755)
	if _, err := privateDir(open); err == nil {
		t.Error("world-accessible dir accepted")
	}

	target := filepath.Join(tmp, "target")
	os.Mkdir(target, 0o700)
	link := filepath.Join(tmp, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := privateDir(link); err == nil {
		t.Error("symlink accepted")
	}

	file := filepath.Join(tmp, "file")
	os.WriteFile(file, nil, 0o600)
	if _, err := privateDir(file); err == nil {
		t.Error("regular file accepted")
	}

	if _, err := privateDir(filepath.Join(tmp, "new")); err != nil {
		t.Errorf("fresh dir: %v", err)
	}
}
