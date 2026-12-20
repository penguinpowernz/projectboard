package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestTouchRemoteDeviceUpdatesMemoryWithoutSaving(t *testing.T) {
	p := filepath.Join(t.TempDir(), "board.json")
	b := &Board{path: p}
	b.Settings.RemoteAPI.Devices = []*RemoteDevice{{ID: "d1"}}
	now := time.Date(2026, 12, 21, 1, 2, 3, 0, time.UTC)

	if !b.TouchRemoteDevice("d1", "10.0.0.5:4000", now) {
		t.Fatal("known device not found")
	}
	if b.TouchRemoteDevice("nope", "x", now) {
		t.Fatal("unknown device reported as found")
	}
	d := b.Settings.RemoteAPI.Devices[0]
	if !d.LastSeen.Equal(now) || d.LastAddr != "10.0.0.5:4000" {
		t.Fatalf("not updated in memory: %+v", d)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("touch wrote the board file (err=%v)", err)
	}

	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "10.0.0.5:4000") {
		t.Fatalf("next save should carry LastAddr: %s", data)
	}
}
