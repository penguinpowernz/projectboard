package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseDebControl(t *testing.T) {
	c := parseDebControl("Package: foo\nVersion: 1.2-3\nInstalled-Size: 100\nDepends: a, b (>= 1) | c,\n d\nPre-Depends: e\nDescription: x\n  long\n\nPackage: other\n")
	if c.Package != "foo" || c.Version != "1.2-3" || c.SizeKB != 100 || c.Deps != 4 {
		t.Fatalf("got %+v", c)
	}
	if c := parseDebControl("Package: bar\n"); c.SizeKB != -1 || c.Deps != 0 {
		t.Fatalf("got %+v", c)
	}
}

func TestFindDebControls(t *testing.T) {
	d := t.TempDir()
	for _, p := range []string{"dpkg/DEBIAN/control", "vendor/x/DEBIAN/control", ".hid/DEBIAN/control", "a/control"} {
		f := filepath.Join(d, p)
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte("Package: p\n"), 0o644)
	}
	got := findDebControls(d)
	if len(got) != 1 || got[0] != filepath.Join(d, "dpkg/DEBIAN/control") {
		t.Fatalf("got %v", got)
	}
}
