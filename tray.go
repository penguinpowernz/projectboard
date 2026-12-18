package main

import (
	"bufio"
	"fmt"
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

// socketPath is where the running instance listens for show/toggle requests.
func socketPath() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, fmt.Sprintf("projectboard-%d.sock", os.Getuid()))
}

// sendToRunning passes cmd to an already-running instance. It reports false
// when no instance is listening, so the caller should start one.
func sendToRunning(cmd string) bool {
	conn, err := net.DialTimeout("unix", socketPath(), time.Second)
	if err != nil {
		return false
	}
	defer conn.Close()
	_, err = fmt.Fprintln(conn, cmd)
	return err == nil
}

// listen accepts show/toggle requests from later invocations. A stale socket
// left by a crashed instance is removed first (sendToRunning already found
// nobody answering on it).
func (u *ui) listen() {
	path := socketPath()
	os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		fyne.LogError("listening for --toggle requests", err)
		return
	}
	u.app.Lifecycle().SetOnStopped(func() { ln.Close(); os.Remove(path) })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(conn).ReadString('\n')
			conn.Close()
			line = strings.TrimSpace(line)
			if st, session, ok := parseStateCmd(line); ok {
				fyne.Do(func() { u.agentStateReported(st, session) })
				continue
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
	}()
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
