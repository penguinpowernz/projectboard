package main

import (
	"os"
	"path/filepath"
	"strings"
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
	if !strings.Contains(m.label.Text, "No DEBIAN/control") || m.Title() == "Debian" {
		t.Fatalf("empty: %q %q", m.label.Text, m.Title())
	}
	os.MkdirAll(filepath.Join(d, "DEBIAN"), 0o755)
	os.WriteFile(filepath.Join(d, "DEBIAN", "control"), []byte("Package: foo\nVersion: 1\n"), 0o644)
	m.Load(&Component{Path: d}, false)
	if !strings.Contains(m.label.Text, "Package: foo") || m.Title() != "Debian" {
		t.Fatalf("found: %q %q", m.label.Text, m.Title())
	}
}
