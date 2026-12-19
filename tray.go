package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/systray"
)

// Commands a second invocation sends to the running instance over the socket.
const (
	cmdShow   = "show"
	cmdToggle = "toggle"
)

// socketPath is where the running instance listens for show/toggle (and
// hook) requests, "" if no safe place for it could be found. It is in
// $XDG_RUNTIME_DIR (private to the user); without one it is in a private
// directory of our own under the temp dir, never loose in the shared
// directory where another user could take the name first.
func socketPath() string {
	name := fmt.Sprintf("projectboard-%d.sock", os.Getuid())
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, name)
	}
	dir, err := privateDir(filepath.Join(os.TempDir(), fmt.Sprintf("projectboard-%d", os.Getuid())))
	if err != nil {
		return ""
	}
	return filepath.Join(dir, name)
}

// privateDir makes sure dir is a real directory (not a symlink) owned by
// us that no one else can enter, creating it if need be.
func privateDir(dir string) (string, error) {
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		return "", err
	}
	fi, err := os.Lstat(dir) // Lstat: a symlink planted there is refused
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%s is accessible to others (%v)", dir, fi.Mode().Perm())
	}
	if !ownedByUs(fi) {
		return "", fmt.Errorf("%s is owned by someone else", dir)
	}
	return dir, nil
}

// sendToRunning passes cmd to an already-running instance. It reports false
// when no instance is listening, so the caller should start one.
func sendToRunning(cmd string) bool {
	path := socketPath()
	if path == "" {
		return false
	}
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return false
	}
	defer conn.Close()
	_, err = fmt.Fprintln(conn, cmd)
	return err == nil
}

// listen accepts show/toggle requests from later invocations. A stale socket
// left by a crashed instance is removed first; only the holder of the
// instance lock (claimInstance) gets here, so it is nobody else's socket.
func (u *ui) listen() {
	path := socketPath()
	if path == "" {
		fyne.LogError("listening for --toggle requests", fmt.Errorf("no private directory for the socket"))
		return
	}
	os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		fyne.LogError("listening for --toggle requests", err)
		return
	}
	u.app.Lifecycle().SetOnStopped(func() { ln.Close(); os.Remove(path) }) // lock still held, so it is ours
	go u.serve(ln)
}

// Limits on what a client of the socket may do. The commands are a few words.
const (
	connReadLimit    = 512
	connReadDeadline = 2 * time.Second
)

// instanceLock is held for the life of the process once claimed.
var instanceLock *os.File

// claimInstance takes the single-instance lock. When another instance holds
// it, that one is starting up (or running): cmd is sent to it, retrying for
// a couple of seconds, and false is returned so this process exits instead
// of starting a second board.
func claimInstance(cmd string) bool {
	path := socketPath()
	if path == "" {
		return true
	}
	f, err := acquireInstanceLock(path + ".lock")
	if err == nil {
		instanceLock = f
		return true
	}
	if !errors.Is(err, errLockHeld) {
		fyne.LogError("locking the instance", err)
		return true
	}
	for i := 0; i < 10; i++ {
		if sendToRunning(cmd) {
			return false
		}
		time.Sleep(200 * time.Millisecond)
	}
	fyne.LogError("another instance is starting", fmt.Errorf("it never answered on %s", path))
	return false
}

// serve accepts connections on ln until it is closed, each in its own
// goroutine so a stalled client blocks no one else.
func (u *ui) serve(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go u.handleConn(conn)
	}
}

// handleConn reads one bounded line from conn within a deadline and acts on it.
func (u *ui) handleConn(conn net.Conn) {
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(connReadDeadline))
	line, err := bufio.NewReader(io.LimitReader(conn, connReadLimit)).ReadString('\n')
	if err != nil {
		return // too long, no newline, or too slow
	}
	line = strings.TrimSpace(line)
	if st, session, ok := parseStateCmd(line); ok {
		fyne.Do(func() { u.agentStateReported(st, session) })
		return
	}
	switch line {
	case cmdToggle:
		fyne.Do(u.summonWindow)
	case cmdShow:
		fyne.Do(func() {
			if !u.shown || !u.focused {
				u.summonWindow()
			}
		})
	}
}

// setupTray adds the system tray icon and makes closing the window hide it
// to the tray. It reports false when the platform has no tray, in which case
// closing the window quits as before.
func (u *ui) setupTray() bool {
	desk, ok := u.app.(desktop.App)
	if !ok {
		return false
	}
	desk.SetSystemTrayMenu(fyne.NewMenu("Project Board",
		fyne.NewMenuItem("Show / Hide", u.toggleWindow),
		// Fyne appends a Quit item itself.
	))
	desk.SetSystemTrayIcon(theme.GridIcon())
	desk.SetSystemTrayWindow(u.win)                         // close button hides to the tray
	systray.SetOnTapped(func() { fyne.Do(u.toggleWindow) }) // left click toggles
	u.win.SetCloseIntercept(u.hideWindow)

	lc := u.app.Lifecycle()
	lc.SetOnEnteredForeground(func() { u.focused = true })
	lc.SetOnExitedForeground(func() { u.focused = false })
	return true
}

// toggleWindow is the tray's show/hide: clicking the tray takes focus away
// from the window, so it goes by visibility alone.
func (u *ui) toggleWindow() {
	if u.shown {
		u.hideWindow()
		return
	}
	u.showWindow()
}

// summonWindow is --toggle (a keyboard shortcut, which leaves focus where it
// was). A focused window hides. Anything else brings the window to the user:
// a window left on another virtual desktop, or buried under other windows, is
// hidden and shown again, which maps it afresh on the current desktop.
func (u *ui) summonWindow() {
	switch {
	case u.shown && u.focused:
		u.hideWindow()
	case u.shown:
		u.hideWindow()
		// Give the window manager a moment to see the unmap before the
		// remap, or it may treat the pair as a no-op.
		time.AfterFunc(80*time.Millisecond, func() { fyne.Do(u.showWindow) })
	default:
		u.showWindow()
	}
}

func (u *ui) showWindow() {
	u.win.Show()
	u.win.RequestFocus()
	u.shown = true
}

func (u *ui) hideWindow() {
	u.win.Hide()
	u.shown = false
	u.focused = false
}
