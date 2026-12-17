package main

import (
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
)

func TestIsShellCommand(t *testing.T) {
	t.Setenv("SHELL", "/usr/local/bin/myshell")
	for cmd, want := range map[string]bool{
		"bash": true, "-zsh": true, "fish": true, "myshell": true, "": true,
		"claude": false, "vim": false, "go": false, "node": false, "tmux": false,
	} {
		if got := isShellCommand(cmd); got != want {
			t.Errorf("isShellCommand(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestTerminalItem(t *testing.T) {
	c := &Component{ID: "c1", Name: "api"}
	busy := terminalItem(runningTerminal{Comp: c, N: 2, Command: "claude", PWD: "/srv/api"}, "Work")
	if !strings.Contains(busy.label, "api #2") || !strings.Contains(busy.label, "running claude") ||
		!strings.Contains(busy.label, "/srv/api") || !strings.Contains(busy.label, "not open") {
		t.Errorf("busy label %q", busy.label)
	}
	if !strings.Contains(busy.match, "Work") || !strings.Contains(busy.match, "claude") {
		t.Errorf("busy match %q", busy.match)
	}
	idle := terminalItem(runningTerminal{Comp: c, N: 1, Command: "bash", PWD: "/srv", Tab: &termTab{}}, "")
	if !strings.Contains(idle.label, "idle (bash)") || strings.Contains(idle.label, "not open") {
		t.Errorf("idle label %q", idle.label)
	}
}

// TestSwitcherKeys checks a switcher's item keys: the plain key acts only
// while the filter is empty, Ctrl+key (Ctrl+X arriving as cut) always, a
// keep-open action reloads the items, and a closing one closes the modal.
func TestSwitcherKeys(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	u := newUI(a, b)

	names := []string{"alpha", "beta", "gamma"}
	load := func() []switcherItem {
		items := make([]switcherItem, len(names))
		for i, n := range names {
			items[i] = switcherItem{label: n, match: n}
		}
		return items
	}
	var killed, opened []string
	u.showSwitcher(switcher{
		title: "t", hint: "h", empty: "none",
		items: load(), reload: load,
		choose: func(int) {},
		keys: []switcherKey{
			{r: 'x', name: fyne.KeyX, fn: func(i int) {
				killed = append(killed, names[i])
				names = append(names[:i:i], names[i+1:]...)
			}},
			{r: 'b', name: fyne.KeyB, close: true, fn: func(i int) { opened = append(opened, names[i]) }},
		},
	})
	e, ok := u.win.Canvas().Focused().(*switcherEntry)
	if !ok {
		t.Fatalf("focus on %T", u.win.Canvas().Focused())
	}
	e.TypedRune('x') // empty filter: kills alpha
	if strings.Join(killed, ",") != "alpha" || e.Text != "" {
		t.Fatalf("killed %v, text %q", killed, e.Text)
	}
	e.TypedRune('g') // filters
	e.TypedRune('x') // typed, not an action
	if e.Text != "gx" || len(killed) != 1 {
		t.Fatalf("text %q, killed %v", e.Text, killed)
	}
	e.SetText("gam")
	e.TypedShortcut(&fyne.ShortcutCut{}) // Ctrl+X while filtering
	if strings.Join(killed, ",") != "alpha,gamma" {
		t.Fatalf("killed %v", killed)
	}
	e.SetText("")
	e.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyB, Modifier: fyne.KeyModifierShortcutDefault})
	if strings.Join(opened, ",") != "beta" {
		t.Fatalf("opened %v", opened)
	}
	if modals.top() != nil {
		t.Fatal("modal still open after a closing key")
	}
}
