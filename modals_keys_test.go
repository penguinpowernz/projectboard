package main

import (
	"path/filepath"
	"testing"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
)

func TestActionKeysShift(t *testing.T) {
	var got string
	keys := map[rune]func(){}
	setKey(keys, keyAction{key: 't'}, func() { got = "t" })
	setKey(keys, keyAction{key: 'T'}, func() { got = "T" })
	setKey(keys, keyAction{key: 'f'}, func() { got = "f" })
	setKey(keys, keyAction{key: 'R', disabled: true}, func() { got = "R" })
	setKey(keys, keyAction{key: 'r'}, func() { got = "r" })

	for _, c := range []struct {
		in   rune
		want string
	}{{'t', "t"}, {'T', "T"}, {'f', "f"}, {'F', "f"}, {'r', "r"}, {'R', ""}, {'x', ""}} {
		got = ""
		if f := lookupKey(keys, c.in); f != nil {
			f()
		}
		if got != c.want {
			t.Errorf("key %q ran %q, want %q", c.in, got, c.want)
		}
	}
	if l := keyLabel('t'); l != "T" {
		t.Errorf("keyLabel('t') = %q", l)
	}
	if l := keyLabel('T'); l != "⇧T" {
		t.Errorf("keyLabel('T') = %q", l)
	}
}

// TestCtxHotkeysDontCollide checks that the context drawer's add hotkeys
// are distinct and that no action grid or graph action bar uses one, so
// they can be passed on to the drawer. The one exception is a component's
// a (start agent), which deliberately takes the agent task hotkey: its
// picker can add tasks too.
func TestCtxHotkeysDontCollide(t *testing.T) {
	b := &Board{Components: []*Component{{ID: "c1", Path: "/tmp"}}, Projects: []*Project{{ID: "p1"}}}
	u := &ui{board: b}
	seen := map[rune]bool{}
	for _, k := range ctxKeys {
		if seen[k] {
			t.Errorf("context hotkey %q used twice", k)
		}
		seen[k] = true
	}
	lists := map[string][]keyAction{
		"component": u.componentKeyActions(b.Components[0]),
		"project":   u.projectKeyActions(b.Projects[0]),
		"folder":    u.folderKeyActions("/tmp"),
	}
	for name, actions := range lists {
		for _, a := range actions {
			if name == "component" && a.key == 'a' {
				continue
			}
			if unicode.IsLower(a.key) && isCtxHotkey(a.key) {
				t.Errorf("%s action %q (%s) collides with a context hotkey", name, a.key, a.label)
			}
		}
	}
}

// TestActionGridCtxHotkey checks that a context hotkey typed on a
// component's actions grid closes it and puts the cursor in the drawer's
// add box for that component, popping the drawer out.
func TestActionGridCtxHotkey(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: "/tmp/a"}, {ID: "c2", Name: "two", Path: "/tmp/b"}},
	}
	u := newUI(a, b)
	u.showContext("c:c2", false)
	u.setContextDrawer(false)

	u.componentActions(b.Components[0])
	top := modals.top()
	if top == nil || top.onRune == nil {
		t.Fatal("no actions grid open")
	}
	if !top.onRune('K') { // Caps Lock: still the task hotkey
		t.Fatal("task hotkey not taken by the grid")
	}
	if modals.top() != nil {
		t.Fatal("grid still open")
	}
	if u.ctx.key != "c:c1" || !u.ctx.pane.Visible() {
		t.Fatalf("drawer shows %q (visible %v), want c:c1 shown", u.ctx.key, u.ctx.pane.Visible())
	}
	var task *ctxSection
	for _, s := range u.ctx.sections {
		if s.noun == "task" {
			task = s
		}
	}
	if f := u.win.Canvas().Focused(); f != fyne.Focusable(task.add) {
		t.Fatalf("focus on %T, want the task add box", f)
	}
}

func TestEscTextAreaCtrlEnterShortcut(t *testing.T) {
	e := newEscTextArea(3)
	n := 0
	e.onSubmit = func() { n++ }
	for _, k := range []fyne.KeyName{fyne.KeyReturn, fyne.KeyEnter} {
		e.TypedShortcut(&desktop.CustomShortcut{KeyName: k, Modifier: fyne.KeyModifierShortcutDefault})
	}
	if n != 2 {
		t.Fatalf("Ctrl+Enter/Ctrl+numpad Enter submitted %d times, want 2", n)
	}
	e.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyReturn, Modifier: fyne.KeyModifierShift})
	if n != 2 {
		t.Fatal("Shift+Enter submitted")
	}
}
