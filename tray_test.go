package main

import (
	"errors"
	"fmt"
	"fyne.io/fyne/v2/test"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func startTestServer(t *testing.T) (*ui, string) {
	t.Helper()
	a := test.NewApp()
	t.Cleanup(a.Quit)
	u := newUI(a, &Board{path: filepath.Join(t.TempDir(), "board.json")})
	dir, err := os.MkdirTemp("", "pb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go u.serve(ln)
	return u, path
}

func TestStalledClientDoesNotBlockOthers(t *testing.T) {
	u, path := startTestServer(t)
	stalled, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer stalled.Close() // connects, sends nothing

	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(c, cmdShow)
	c.Close()
	deadline := time.Now().Add(time.Second)
	for !u.shown && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !u.shown {
		t.Fatal("show was not handled while another client stalled")
	}
}

func TestOverlongLineIgnored(t *testing.T) {
	u, path := startTestServer(t)
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	// "show" padded past the limit, newline only after it.
	fmt.Fprint(c, cmdShow+strings.Repeat(" ", connReadLimit)+"\n")
	c.Close()
	time.Sleep(200 * time.Millisecond)
	if u.shown {
		t.Fatal("overlong line was acted on")
	}
}

func TestInstanceLockExclusive(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.lock")
	f, err := acquireInstanceLock(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquireInstanceLock(p); !errors.Is(err, errLockHeld) {
		t.Fatalf("second lock err = %v, want errLockHeld", err)
	}
	f.Close()
	f2, err := acquireInstanceLock(p)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	f2.Close()
}
