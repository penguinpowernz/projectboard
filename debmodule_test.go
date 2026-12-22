package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDebianModule(t *testing.T) {
	found := false
	for _, f := range moduleFactories {
		if f(nil).ID() == "debian" {
			found = true
		}
	}
	if !found {
		t.Fatal("debian module not registered")
	}
	d := t.TempDir()
	m := newDebianModule(nil).(*debianModule)
	m.Load(&Component{Path: d}, false)
	if len(m.box.Objects) != 1 || m.Title() == "Debian" {
		t.Fatalf("empty: %v %q", m.box.Objects, m.Title())
	}
	os.MkdirAll(filepath.Join(d, "DEBIAN"), 0o755)
	os.WriteFile(filepath.Join(d, "DEBIAN", "control"), []byte("Package: foo\nVersion: 1\n"), 0o644)
	m.Load(&Component{Path: d}, false)
	if len(m.box.Objects) != 1 || m.Title() != "Debian" {
		t.Fatalf("found: %v %q", m.box.Objects, m.Title())
	}
}

func TestParseDebFields(t *testing.T) {
	in := "# c\nPackage: foo\nVersion: 1.0\nDepends: a (>= 1),\n b | c,\n d\nDescription: short\n long line\n .\n more\n\nPackage: bar\nbogus\n"
	got := parseDebFields(in)
	want := []debField{
		{"Package", "foo"}, {"Version", "1.0"}, {"Depends", "a (>= 1)\nb | c\nd"},
		{"Description", "short\nlong line\n\nmore"}, {"Package", "bar"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %q want %q", i, got[i], want[i])
		}
	}
	if len(parseDebFields("")) != 0 || len(parseDebFields(" orphan\n")) != 0 {
		t.Error("expected no fields")
	}
}
